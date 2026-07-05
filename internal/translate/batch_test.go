package translate

import (
	"strings"
	"testing"
)

const batchDoc = `# Title

Para one.

Para two.

Para three.

Para four.

` + "```\ncode here\n```" + `

Para five.

Para six.
`

func TestBuildBatches(t *testing.T) {
	segs := SegmentMarkdown(batchDoc)
	batches := BuildBatches(segs, 3)

	// Translatable segments: Title, one, two, three, four, five, six = 7,
	// but the code block breaks the run after "four":
	// [Title, one, two] [three, four] [five, six]
	if len(batches) != 3 {
		t.Fatalf("got %d batches: %+v", len(batches), batches)
	}

	wantSources := []struct{ first, last string }{
		{"# Title", "Para two."},
		{"Para three.", "Para four."},
		{"Para five.", "Para six."},
	}
	for i, w := range wantSources {
		if !strings.HasPrefix(batches[i].Source, w.first) || !strings.Contains(batches[i].Source, w.last) {
			t.Errorf("batch %d source = %q, want %q..%q", i, batches[i].Source, w.first, w.last)
		}
	}
	for i, b := range batches {
		if strings.Contains(b.Source, "code here") {
			t.Errorf("batch %d contains code block: %q", i, b.Source)
		}
	}

	// Context is the original text preceding the batch.
	if batches[0].Context != "" {
		t.Errorf("first batch context = %q, want empty", batches[0].Context)
	}
	if !strings.Contains(batches[1].Context, "Para two.") {
		t.Errorf("batch 1 context missing preceding text: %q", batches[1].Context)
	}
	if !strings.Contains(batches[2].Context, "code here") {
		t.Errorf("batch 2 context should include the code block: %q", batches[2].Context)
	}
}

func TestBuildBatchesSizeOne(t *testing.T) {
	segs := SegmentMarkdown(batchDoc)
	batches := BuildBatches(segs, 1)
	for _, b := range batches {
		if b.Start != b.End {
			t.Errorf("size-1 batch spans segments %d..%d", b.Start, b.End)
		}
	}
	if len(batches) != 7 {
		t.Errorf("got %d batches, want 7", len(batches))
	}
	// Degenerate sizes clamp to 1.
	if got := BuildBatches(segs, 0); len(got) != 7 {
		t.Errorf("size 0 should clamp to 1, got %d batches", len(got))
	}
}

func TestJoinBatchesRoundTrip(t *testing.T) {
	for name, src := range segmentCorpus {
		t.Run(name, func(t *testing.T) {
			segs := SegmentMarkdown(src)
			for _, size := range []int{1, 2, 3, 100} {
				batches := BuildBatches(segs, size)
				results := make([]string, len(batches))
				if got := JoinBatches(segs, batches, results); got != src {
					t.Errorf("size %d: empty results round trip failed:\nsrc: %q\ngot: %q", size, src, got)
				}
			}
		})
	}
}

func TestJoinBatchesSubstitution(t *testing.T) {
	segs := SegmentMarkdown(batchDoc)
	batches := BuildBatches(segs, 3)
	results := make([]string, len(batches))
	results[1] = "三段落目。\n\n四段落目。\n"

	got := JoinBatches(segs, batches, results)
	for _, want := range []string{"# Title", "Para one.", "三段落目。", "四段落目。", "code here", "Para five."} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	for _, gone := range []string{"Para three.", "Para four."} {
		if strings.Contains(got, gone) {
			t.Errorf("output still contains %q", gone)
		}
	}
	// Blank-line separation around the substituted region survives.
	if !strings.Contains(got, "四段落目。\n\n```") {
		t.Errorf("separator after substituted batch lost:\n%q", got)
	}
}

func FuzzJoinBatchesRoundTrip(f *testing.F) {
	for _, src := range segmentCorpus {
		f.Add(src, 3)
	}
	f.Fuzz(func(t *testing.T, src string, size int) {
		segs := SegmentMarkdown(src)
		batches := BuildBatches(segs, size)
		results := make([]string, len(batches))
		if got := JoinBatches(segs, batches, results); got != src {
			t.Errorf("round trip failed for %q size %d: got %q", src, size, got)
		}
	})
}
