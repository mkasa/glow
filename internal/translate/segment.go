// Package translate provides LLM-based markdown translation: lossless
// block segmentation, provider clients (Azure OpenAI, OpenAI, Anthropic),
// and a SQLite result cache.
package translate

import (
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Segment is one top-level block of a markdown document plus the verbatim
// separator bytes (blank lines) that follow it. Concatenating Text+Sep of
// all segments in order reproduces the source exactly.
type Segment struct {
	Text      string
	Sep       string
	Translate bool
}

// Join reassembles segments into the exact source they were produced from,
// substituting override[i] for segment i's Text when it is non-empty.
// Pass nil to reproduce the original source.
func Join(segs []Segment, override []string) string {
	var b strings.Builder
	for i, s := range segs {
		if override != nil && i < len(override) && override[i] != "" {
			b.WriteString(override[i])
		} else {
			b.WriteString(s.Text)
		}
		b.WriteString(s.Sep)
	}
	return b.String()
}

type srcLine struct {
	start, end int // byte offsets into src; end is exclusive and includes the newline
	blank      bool
}

func splitSourceLines(src string) []srcLine {
	var lines []srcLine
	for pos := 0; pos < len(src); {
		nl := strings.IndexByte(src[pos:], '\n')
		end := len(src)
		if nl >= 0 {
			end = pos + nl + 1
		}
		lines = append(lines, srcLine{
			start: pos,
			end:   end,
			blank: strings.TrimSpace(src[pos:end]) == "",
		})
		pos = end
	}
	return lines
}

// nodeExtent returns the smallest and largest byte offsets goldmark recorded
// for a block node and its descendants. Some nodes (thematic breaks, empty
// code fences) record no positions at all; ok is false for those.
func nodeExtent(n ast.Node) (lo, hi int, ok bool) {
	lo, hi = -1, -1
	add := func(start, stop int) {
		if lo < 0 || start < lo {
			lo = start
		}
		if stop > hi {
			hi = stop
		}
	}
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if c.Type() == ast.TypeBlock {
			ls := c.Lines()
			for i := 0; i < ls.Len(); i++ {
				seg := ls.At(i)
				add(seg.Start, seg.Stop)
			}
		}
		switch t := c.(type) {
		case *ast.FencedCodeBlock:
			// An empty fence with an info string has no content lines, but
			// the info segment sits on the opening fence line.
			if t.Info != nil {
				add(t.Info.Segment.Start, t.Info.Segment.Stop)
			}
		case *ast.HTMLBlock:
			if t.HasClosure() {
				add(t.ClosureLine.Start, t.ClosureLine.Stop)
			}
		}
		return ast.WalkContinue, nil
	})
	return lo, hi, lo >= 0
}

func translatableKind(n ast.Node) bool {
	switch n.Kind() {
	case ast.KindFencedCodeBlock, ast.KindCodeBlock, ast.KindHTMLBlock, ast.KindThematicBreak:
		return false
	}
	return true
}

// lineIndex maps a byte offset to the index of the line containing it.
func lineIndex(lines []srcLine, off int) int {
	i := sort.Search(len(lines), func(i int) bool { return lines[i].end > off })
	if i == len(lines) {
		return len(lines) - 1
	}
	return i
}

type span struct {
	lo, hi    int // inclusive line indices
	translate bool
}

// SegmentMarkdown splits src into top-level markdown blocks. Block
// boundaries come from the goldmark AST; lines goldmark reports no position
// for (fence delimiters, setext underlines, thematic breaks) are attached to
// the adjacent block or become standalone untranslated segments, so the
// round-trip invariant Join(segs, nil) == src always holds.
func SegmentMarkdown(src string) []Segment {
	if src == "" {
		return nil
	}
	lines := splitSourceLines(src)

	doc := goldmark.New().Parser().Parse(text.NewReader([]byte(src)))
	var spans []span
	for c := doc.FirstChild(); c != nil; c = c.NextSibling() {
		bLo, bHi, ok := nodeExtent(c)
		if !ok {
			continue // no recorded position; the ownership sweep picks it up
		}
		spans = append(spans, span{
			lo:        lineIndex(lines, bLo),
			hi:        lineIndex(lines, bHi-1),
			translate: translatableKind(c),
		})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })

	// Defensively merge overlapping spans (should not happen, but the
	// invariant must survive parser surprises).
	merged := spans[:0]
	for _, s := range spans {
		if n := len(merged); n > 0 && s.lo <= merged[n-1].hi {
			if s.hi > merged[n-1].hi {
				merged[n-1].hi = s.hi
			}
			merged[n-1].translate = merged[n-1].translate || s.translate
		} else {
			merged = append(merged, s)
		}
	}
	spans = merged

	// Line ownership: -1 = unowned.
	owner := make([]int, len(lines))
	for i := range owner {
		owner[i] = -1
	}
	for si, s := range spans {
		for i := s.lo; i <= s.hi && i < len(lines); i++ {
			owner[i] = si
		}
	}

	// Forward pass: a non-blank unowned line directly below an owned line
	// belongs to that block (closing fences, setext underlines, HTML tails).
	for i := 1; i < len(lines); i++ {
		if owner[i] == -1 && !lines[i].blank && owner[i-1] >= 0 {
			owner[i] = owner[i-1]
			spans[owner[i]].hi = i
		}
	}
	// Backward pass: a non-blank unowned line directly above an owned line
	// belongs to that block (opening fences).
	for i := len(lines) - 2; i >= 0; i-- {
		if owner[i] == -1 && !lines[i].blank && owner[i+1] >= 0 {
			owner[i] = owner[i+1]
			spans[owner[i]].lo = i
		}
	}
	// Remaining non-blank unowned runs (thematic breaks, empty fences with
	// no info string) become standalone untranslated spans.
	for i := 0; i < len(lines); i++ {
		if owner[i] != -1 || lines[i].blank {
			continue
		}
		s := span{lo: i, hi: i, translate: false}
		for i+1 < len(lines) && owner[i+1] == -1 && !lines[i+1].blank {
			i++
			s.hi = i
		}
		spans = append(spans, s)
		for j := s.lo; j <= s.hi; j++ {
			owner[j] = len(spans) - 1
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })

	// Emit segments in line order. Every non-blank line is owned by now, so
	// the bytes between consecutive spans are exactly the blank lines that
	// form the separator.
	var segs []Segment
	if len(spans) == 0 {
		return []Segment{{Text: "", Sep: src, Translate: false}}
	}
	if first := spans[0]; first.lo > 0 {
		segs = append(segs, Segment{
			Text: "",
			Sep:  src[lines[0].start:lines[first.lo].start],
		})
	}
	for i, s := range spans {
		sepEnd := len(src)
		if i+1 < len(spans) {
			sepEnd = lines[spans[i+1].lo].start
		}
		segs = append(segs, Segment{
			Text:      src[lines[s.lo].start:lines[s.hi].end],
			Sep:       src[lines[s.hi].end:sepEnd],
			Translate: s.translate,
		})
	}
	return segs
}
