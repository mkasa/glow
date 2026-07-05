package translate

import "strings"

// Batch is a group of consecutive translatable segments that are sent to
// the LLM as one request. Runs are broken by non-translatable segments
// (code blocks etc.), so a batch is always contiguous markdown.
type Batch struct {
	Start, End int    // inclusive segment indices
	Source     string // segments joined with their inner separators
	Context    string // truncated preceding original text, as sent to the API
}

func translatableSegment(s Segment) bool {
	return s.Translate && strings.TrimSpace(s.Text) != ""
}

// BuildBatches groups translatable segments into batches of up to size
// segments, each carrying the (truncated) original text that precedes it as
// translation context.
func BuildBatches(segs []Segment, size int) []Batch {
	if size < 1 {
		size = 1
	}
	var (
		batches   []Batch
		preceding strings.Builder
		open      = -1 // index into batches of the batch being filled
		count     int
	)
	for i, s := range segs {
		if translatableSegment(s) {
			if open < 0 {
				batches = append(batches, Batch{
					Start:   i,
					End:     i,
					Context: TruncateContext(preceding.String()),
				})
				open = len(batches) - 1
			} else {
				batches[open].End = i
			}
			if count++; count == size {
				open, count = -1, 0
			}
		} else {
			open, count = -1, 0
		}
		preceding.WriteString(s.Text)
		preceding.WriteString(s.Sep)
	}
	for bi := range batches {
		b := &batches[bi]
		var sb strings.Builder
		for i := b.Start; i <= b.End; i++ {
			sb.WriteString(segs[i].Text)
			if i < b.End {
				sb.WriteString(segs[i].Sep)
			}
		}
		b.Source = sb.String()
	}
	return batches
}

// JoinBatches reassembles the document, substituting results[k] for batch
// k's segment range when it is non-empty. Untranslated regions and pending
// batches keep their original text, so the output is always the exact
// source with completed translations spliced in.
func JoinBatches(segs []Segment, batches []Batch, results []string) string {
	var b strings.Builder
	next := 0 // index of the next batch to consider
	for i := 0; i < len(segs); i++ {
		if next < len(batches) && batches[next].Start == i {
			batch := batches[next]
			if next < len(results) && results[next] != "" {
				b.WriteString(results[next])
			} else {
				b.WriteString(batch.Source)
			}
			b.WriteString(segs[batch.End].Sep)
			i = batch.End
			next++
			continue
		}
		b.WriteString(segs[i].Text)
		b.WriteString(segs[i].Sep)
	}
	return b.String()
}
