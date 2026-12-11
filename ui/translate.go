package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	"charm.land/glow/v3/internal/translate"
	"charm.land/glow/v3/utils"
	"github.com/charmbracelet/log"
)

// batchResultMsg carries one translated batch from the worker pool (or a
// terminal error / completion notice).
type batchResultMsg struct {
	generation int
	index      int
	text       string
	done       bool
	err        error
}

// translatedContentRenderedMsg is like contentRenderedMsg but deliberately
// distinct: the contentRenderedMsg handler re-arms the fsnotify file watcher
// on every receipt, and translation re-renders the document once per
// arriving batch.
type translatedContentRenderedMsg struct {
	content  string
	graphics []string
}

// translationState tracks one translation run of the current document. It
// holds only value fields and reference types, so it stays coherent across
// bubbletea's value-receiver model copies.
type translationState struct {
	generation int // bumped per run; stale worker messages are dropped
	segments   []translate.Segment
	batches    []translate.Batch
	results    []string // parallel to batches; "" = not (yet) translated
	done       int
	total      int
	showing    bool
	running    bool
	failed     bool
	ch         chan batchResultMsg
	cancel     context.CancelFunc
	targetLang string
}

// sourceBody is the document as rendered in the original view (frontmatter
// stripped), which is also what translation operates on.
func (m pagerModel) sourceBody() string {
	return string(utils.RemoveFrontmatter([]byte(m.currentDocument.Body)))
}

// displayBody is the markdown the pager should currently render: the
// original document, or the in-progress mix of translated and original
// batches when the translated view is active.
func (m pagerModel) displayBody() string {
	if m.translation.showing && len(m.translation.segments) > 0 {
		return translate.JoinBatches(m.translation.segments, m.translation.batches, m.translation.results)
	}
	return m.sourceBody()
}

// resetTranslation cancels any in-flight translation and clears the state,
// preserving the generation counter so late worker messages stay stale.
func (m *pagerModel) resetTranslation() {
	if m.translation.cancel != nil {
		m.translation.cancel()
	}
	m.translation = translationState{generation: m.translation.generation}
}

// startTranslation kicks off a translation run of the current document and
// switches to the translated view. Batches arrive as batchResultMsg.
func (m *pagerModel) startTranslation() tea.Cmd {
	lang := m.common.cfg.DestinationLang
	if lang == "" {
		return m.showStatusMessage(pagerStatusMessage{"Set GLOW_DESTINATION_LANG to translate", true})
	}
	provider, err := translate.NewFromEnv(translate.Overrides{
		Provider: m.common.cfg.LLMProvider,
		Model:    m.common.cfg.LLMModel,
	})
	if err != nil {
		return m.showStatusMessage(pagerStatusMessage{err.Error(), true})
	}

	segments := translate.SegmentMarkdown(m.sourceBody())
	batches := translate.BuildBatches(segments, m.common.cfg.LLMBatchSize)
	if len(batches) == 0 {
		return m.showStatusMessage(pagerStatusMessage{"Nothing to translate", false})
	}

	cache, err := openTranslationCache()
	if err != nil {
		log.Error("error opening translation cache; continuing without cache", "error", err)
	}

	parallel := max(m.common.cfg.LLMParallel, 1)
	parallel = min(parallel, len(batches))

	m.resetTranslation()
	m.translation.generation++
	m.translation = translationState{
		generation: m.translation.generation,
		segments:   segments,
		batches:    batches,
		results:    make([]string, len(batches)),
		total:      len(batches),
		showing:    true,
		running:    true,
		// Buffered so workers never block on send: one message per batch
		// plus at most one error and one completion notice.
		ch:         make(chan batchResultMsg, len(batches)+2),
		targetLang: lang,
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.translation.cancel = cancel

	go translatePool(ctx, cancel, m.translation.generation, provider, cache, batches, lang, parallel, m.translation.ch)

	log.Info("translation started",
		"provider", provider.Name(), "model", provider.Model(),
		"lang", lang, "batches", len(batches), "parallel", parallel)

	return tea.Batch(
		awaitBatch(m.translation.ch),
		renderTranslated(*m, m.displayBody()),
	)
}

// translatePool translates batches with a pool of parallel workers, sending
// one batchResultMsg per completed batch. The first error stops the run and
// cancels the remaining work. The channel is buffered for every possible
// message and closed on exit, so nothing leaks.
func translatePool(
	ctx context.Context,
	cancel context.CancelFunc,
	generation int,
	provider translate.Provider,
	cache *translate.Cache,
	batches []translate.Batch,
	lang string,
	parallel int,
	ch chan<- batchResultMsg,
) {
	defer close(ch)
	defer cache.Close() //nolint:errcheck

	jobs := make(chan int)
	var (
		wg     sync.WaitGroup
		failed atomic.Bool
	)
	for range parallel {
		wg.Go(func() {
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				out, err := translateBatch(ctx, provider, cache, batches[idx], lang)
				if err != nil {
					if ctx.Err() == nil && failed.CompareAndSwap(false, true) {
						ch <- batchResultMsg{generation: generation, err: err}
					}
					cancel() // stop the feeder and the other workers
					return
				}
				ch <- batchResultMsg{generation: generation, index: idx, text: out}
			}
		})
	}

feed:
	for i := range batches {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()

	if ctx.Err() == nil && !failed.Load() {
		ch <- batchResultMsg{generation: generation, done: true}
	}
}

// translateBatch translates one batch, consulting the cache first.
func translateBatch(
	ctx context.Context,
	provider translate.Provider,
	cache *translate.Cache,
	batch translate.Batch,
	lang string,
) (string, error) {
	key := translate.CacheKey(provider.Model(), lang, batch.Context, batch.Source)

	out, hit, err := cache.Get(key)
	if err != nil {
		log.Error("translation cache read failed", "error", err)
	}
	if hit {
		return out, nil
	}
	out, err = provider.Translate(ctx, translate.Request{
		Context:    batch.Context,
		Source:     batch.Source,
		TargetLang: lang,
	})
	if err != nil {
		return "", fmt.Errorf("translation request failed: %w", err)
	}
	out = normalizeTranslated(out, batch.Source)
	if err := cache.Put(key, provider.Model(), lang, out); err != nil {
		log.Error("translation cache write failed", "error", err)
	}
	return out, nil
}

// normalizeTranslated trims stray leading/trailing blank space the model may
// add and restores the original block's trailing newline so reassembled
// batches keep their blank-line separation.
func normalizeTranslated(out, original string) string {
	out = strings.TrimSpace(out)
	if out == "" {
		return original // never blank out a block
	}
	if strings.HasSuffix(original, "\n") {
		out += "\n"
	}
	return out
}

func openTranslationCache() (*translate.Cache, error) {
	path, err := translate.DefaultCachePath()
	if err != nil {
		return nil, fmt.Errorf("error locating translation cache: %w", err)
	}
	cache, err := translate.OpenCache(path)
	if err != nil {
		return nil, fmt.Errorf("error opening translation cache: %w", err)
	}
	return cache, nil
}

// awaitBatch waits for the next worker message. It is re-armed by the
// update loop after every receipt, like findNextLocalFile. A closed channel
// yields a nil msg, which bubbletea ignores.
func awaitBatch(ch <-chan batchResultMsg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// renderTranslated renders markdown through glamour like renderWithGlamour,
// but returns a msg that does not re-arm the file watcher.
func renderTranslated(m pagerModel, body string) tea.Cmd {
	return func() tea.Msg {
		// Remote images are included once the document's own rendering
		// pass has fetched them; they then come from the image cache.
		s, graphics, err := glamourRender(m, body, m.remoteImagesLoaded)
		if err != nil {
			log.Error("error rendering with Glamour", "error", err)
			return errMsg{err}
		}
		return translatedContentRenderedMsg{content: s, graphics: graphics}
	}
}

// translationStatusNote decorates the status-bar note while the translated
// view is active.
func (m pagerModel) translationStatusNote(note string) string {
	t := m.translation
	if !t.showing {
		return note
	}
	var state string
	switch {
	case t.failed:
		state = "failed"
	case t.done < t.total:
		state = fmt.Sprintf("%d/%d", t.done, t.total)
	default:
		state = "translated"
	}
	return fmt.Sprintf("🌐 %s %s · %s", t.targetLang, state, note)
}
