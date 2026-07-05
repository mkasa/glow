package translate

import (
	"strings"
	"testing"
)

var segmentCorpus = map[string]string{
	"empty":                    "",
	"one para":                 "Hello world.\n",
	"no newline":               "Hello world.",
	"two paras":                "First paragraph.\n\nSecond paragraph.\n",
	"leading blanks":           "\n\n\nFirst paragraph.\n",
	"trailing blanks":          "First paragraph.\n\n\n",
	"heading and para":         "# Title\n\nSome text here.\n",
	"setext heading":           "Title\n=====\n\nBody text.\n",
	"setext level2":            "Subtitle\n--------\n\nBody.\n",
	"fence simple":             "Before.\n\n```go\nfunc main() {}\n```\n\nAfter.\n",
	"fence with blank lines":   "Intro.\n\n```\nline one\n\nline two\n\n# not a heading\n```\n\nOutro.\n",
	"fence no close":           "Text.\n\n```\ncode runs to EOF\n",
	"fence empty with info":    "A.\n\n```go\n```\n\nB.\n",
	"fence empty no info":      "A.\n\n```\n```\n\nB.\n",
	"tilde fence":              "A.\n\n~~~python\nprint('hi')\n~~~\n\nB.\n",
	"indented code":            "Para.\n\n    indented code\n    more code\n\nAfter.\n",
	"thematic break":           "Above.\n\n---\n\nBelow.\n",
	"consecutive breaks":       "Above.\n\n---\n\n***\n\nBelow.\n",
	"loose list":               "1. first item\n\n2. second item\n\n3. third item\n",
	"tight list":               "- a\n- b\n- c\n",
	"nested list":              "- outer\n  - inner one\n  - inner two\n- outer two\n",
	"multi-paragraph item":     "1. item one\n\n   continuation paragraph.\n\n2. item two\n",
	"blockquote":               "> quoted text\n> more quote\n\nplain.\n",
	"blockquote lazy":          "> quoted\nlazy continuation\n\nplain.\n",
	"html block":               "Text.\n\n<div>\n<p>html here</p>\n</div>\n\nMore text.\n",
	"table-ish":                "| a | b |\n|---|---|\n| 1 | 2 |\n",
	"crlf":                     "First.\r\n\r\nSecond.\r\n",
	"whitespace-only line sep": "First.\n   \nSecond.\n",
	"list with fence":          "- item\n\n  ```\n  code in item\n  ```\n\n- item two\n",
	"frontmatter-ish":          "---\ntitle: x\n---\n\nBody.\n",
	"only blanks":              "\n\n\n",
	"only fence":               "```\ncode\n```\n",
	"unicode":                  "こんにちは、世界。\n\n第二段落です。\n",
}

func TestSegmentRoundTrip(t *testing.T) {
	for name, src := range segmentCorpus {
		t.Run(name, func(t *testing.T) {
			segs := SegmentMarkdown(src)
			if got := Join(segs, nil); got != src {
				t.Errorf("round trip failed:\nsource: %q\ngot:    %q\nsegs:   %#v", src, got, segs)
			}
		})
	}
}

func TestSegmentTranslateFlags(t *testing.T) {
	find := func(segs []Segment, substr string) *Segment {
		for i := range segs {
			if strings.Contains(segs[i].Text, substr) {
				return &segs[i]
			}
		}
		return nil
	}

	t.Run("code fences are not translated", func(t *testing.T) {
		segs := SegmentMarkdown(segmentCorpus["fence with blank lines"])
		code := find(segs, "line one")
		if code == nil {
			t.Fatal("code segment not found")
		}
		if code.Translate {
			t.Error("fenced code block marked translatable")
		}
		if !strings.Contains(code.Text, "# not a heading") {
			t.Error("fence interior split apart")
		}
		if !strings.HasPrefix(code.Text, "```") || !strings.Contains(code.Text[3:], "```") {
			t.Errorf("fence delimiters not part of the code segment: %q", code.Text)
		}
		for _, part := range []string{"Intro.", "Outro."} {
			seg := find(segs, part)
			if seg == nil || !seg.Translate {
				t.Errorf("paragraph %q missing or not translatable", part)
			}
		}
	})

	t.Run("thematic break is not translated", func(t *testing.T) {
		segs := SegmentMarkdown(segmentCorpus["thematic break"])
		br := find(segs, "---")
		if br == nil {
			t.Fatal("thematic break segment not found")
		}
		if br.Translate {
			t.Error("thematic break marked translatable")
		}
	})

	t.Run("setext heading stays whole", func(t *testing.T) {
		segs := SegmentMarkdown(segmentCorpus["setext heading"])
		h := find(segs, "Title")
		if h == nil {
			t.Fatal("heading segment not found")
		}
		if !strings.Contains(h.Text, "=====") {
			t.Errorf("setext underline separated from heading: %q", h.Text)
		}
		if !h.Translate {
			t.Error("setext heading not translatable")
		}
	})

	t.Run("loose list is one segment", func(t *testing.T) {
		segs := SegmentMarkdown(segmentCorpus["loose list"])
		first := find(segs, "first item")
		if first == nil {
			t.Fatal("list segment not found")
		}
		if !strings.Contains(first.Text, "third item") {
			t.Errorf("loose list split across segments: %q", first.Text)
		}
	})

	t.Run("empty fence without info is untranslated", func(t *testing.T) {
		segs := SegmentMarkdown(segmentCorpus["fence empty no info"])
		for _, s := range segs {
			if strings.Contains(s.Text, "```") && s.Translate {
				t.Errorf("bare fence marked translatable: %q", s.Text)
			}
		}
	})

	t.Run("indented code is not translated", func(t *testing.T) {
		segs := SegmentMarkdown(segmentCorpus["indented code"])
		code := find(segs, "indented code")
		if code == nil {
			t.Fatal("indented code segment not found")
		}
		if code.Translate {
			t.Error("indented code block marked translatable")
		}
	})

	t.Run("html block is not translated", func(t *testing.T) {
		segs := SegmentMarkdown(segmentCorpus["html block"])
		html := find(segs, "<div>")
		if html == nil {
			t.Fatal("html segment not found")
		}
		if html.Translate {
			t.Error("html block marked translatable")
		}
	})
}

func TestJoinWithOverrides(t *testing.T) {
	src := "First.\n\nSecond.\n\nThird.\n"
	segs := SegmentMarkdown(src)
	overrides := make([]string, len(segs))
	for i, s := range segs {
		if strings.Contains(s.Text, "Second") {
			overrides[i] = "Segundo.\n"
		}
	}
	got := Join(segs, overrides)
	want := "First.\n\nSegundo.\n\nThird.\n"
	if got != want {
		t.Errorf("Join with override = %q, want %q", got, want)
	}
}

func FuzzSegmentRoundTrip(f *testing.F) {
	for _, src := range segmentCorpus {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		segs := SegmentMarkdown(src)
		if got := Join(segs, nil); got != src {
			t.Errorf("round trip failed for %q: got %q", src, got)
		}
	})
}
