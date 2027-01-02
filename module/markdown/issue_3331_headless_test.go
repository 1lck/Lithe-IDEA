//go:build vivahead

package main

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/markdown"
)

func issue3331VideoDocument() string {
	return "Plain text\n\n" + strings.Repeat("## Heading\n\nSome **text** and a [link](guide.md).\n\n", 2500) +
		"~~~\n> ~~~\n![[inside.mp4]]\n~~~\n\n![[outside.mp4]]"
}

func issue3331AdjacentFenceDocument() string {
	return strings.Replace(issue3331VideoDocument(), "Plain text\n", "Plain text\n~~~\n![[example.mp4]]\n~~~\n", 1)
}

func checkIssue3331Video(t testing.TB, w *previewWindow, src string, line int) {
	t.Helper()
	if len(w.videos) != 1 || w.videos[0].src != src || w.videos[0].line != line || w.videos[0].endLine != line {
		t.Fatalf("want only %q on line %d, got %+v", src, line, w.videos)
	}
}

func TestIssue3331LiveTypingReusesVideoIndex(t *testing.T) {
	t.Run("isolated", func(t *testing.T) { checkIssue3331Typing(t, issue3331VideoDocument()) })
	t.Run("before fence", func(t *testing.T) { checkIssue3331Typing(t, issue3331AdjacentFenceDocument()) })
	t.Run("after fence", func(t *testing.T) {
		checkIssue3331Typing(t, "~~~html\n<video>\n~~~\n"+issue3331VideoDocument())
	})
	t.Run("inside fence", func(t *testing.T) {
		checkIssue3331Typing(t, "~~~md\nPlain text\n~~~\n\n![[outside.mp4]]")
	})
}

func checkIssue3331Typing(t *testing.T, source string) {
	t.Helper()
	h, s := openLiveEditor(t, source)
	w := h.w
	line := strings.Count(source, "\n")
	checkIssue3331Video(t, w, "outside.mp4", line)
	video, seq := &w.videos[0], w.docSeq
	at := strings.Index(source, "Plain text") + len("Plain")
	w.sourceView.SetSelection(at, at)
	for _, char := range " edits" {
		if err := s.Type(string(char)); err != nil {
			t.Fatal(err)
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		checkIssue3331Video(t, w, "outside.mp4", line)
		if w.docSeq != seq || &w.videos[0] != video {
			t.Fatal("ordinary typing rebuilt the preview or rescanned the video list")
		}
	}
	src := w.sourceView.TextSnapshot()
	if got := src.Line(src.LineOf(at)); got != "Plain edits text" {
		t.Fatalf("unexpected paragraph after typing: %q", got)
	}
}

func checkIssue3331Player(t *testing.T, w *previewWindow, s *headless.Session) {
	t.Helper()
	// The player mounts after the document layout frame.
	for range 3 {
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.videos) != 1 || w.videoPlayers[w.videos[0].key] == nil ||
		!s.HasText(tr(w.lang, "video.localLabel")) || !s.HasText(w.videos[0].src) {
		t.Fatalf("missing inline player in %s: %v", w.mode, s.Texts())
	}
}

func TestIssue3331LiveFenceEditsAndUndo(t *testing.T) {
	const quoted = "> ~~~md\n> > ~~~\n> ~~~\n\n~~~\n![[inside.mp4]]\n~~~\n\n![[outside.mp4]]"
	const table = "a | b\n--- | ---\n~~~ | sample\n\n![[inside.mp4]]\n\n# End"
	for _, tc := range []struct {
		name, source, old, next, before, after string
	}{
		{"table separator", "a | b\n--- | ---\n~~~ | sample\n\n![[inside.mp4]]",
			"--- | ---", "text", "inside.mp4", ""},
		{"table heading", "a | b\n--- | ---\n~~~ | sample\n\n![[inside.mp4]]",
			"a | b", "text", "inside.mp4", ""},
		{"table heading pipe", table, "|", "", "inside.mp4", ""},
		{"quoted fence", quoted, "inside.mp4", "example.mov", "outside.mp4", "outside.mp4"},
		{"outside edit", quoted + "\n\nTail", "outside.mp4", "edited.mov", "outside.mp4", "edited.mov"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, s := openLiveEditor(t, tc.source)
			w := h.w
			line := strings.Count(tc.source[:strings.Index(tc.source, tc.before)], "\n")
			checkIssue3331Video(t, w, tc.before, line)
			checkTable := func() {
				t.Helper()
				if b := w.flowBlock(0); b == nil || b.kind != markdown.Table || b.first != 0 || b.last != 2 {
					t.Fatalf("want table on lines 0–2, got %+v", b)
				}
				headings := w.live.tocEntries(w.sourceView.TextSnapshot())
				if w.live.headings != 1 || len(headings) != 1 || headings[0] != (tocEntry{line: 6, level: 1, text: "End"}) {
					t.Fatalf("want only # End on line 6, got %+v", headings)
				}
				checkIssue3331Player(t, w, s)
			}
			if tc.source == table {
				checkTable()
			}
			seq := w.docSeq
			at := strings.Index(tc.source, tc.old)
			if err := w.sourceView.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: at, End: at + len(tc.old)}, Text: tc.next}}); err != nil {
				t.Fatal(err)
			}
			h.acceptEdit()
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			if tc.after == "" {
				if len(w.videos) != 0 {
					t.Fatalf("new unclosed fence exposed a video: %+v", w.videos)
				}
				if tc.source == table && (w.live.headings != 0 || s.HasText(tr(w.lang, "video.localLabel"))) {
					t.Fatal("unclosed fence exposed the heading or player")
				}
			} else {
				checkIssue3331Video(t, w, tc.after, line)
				if w.docSeq != seq {
					t.Fatal("video edit rebuilt the entire document")
				}
			}
			if !w.sourceView.Undo() {
				t.Fatal("undo failed")
			}
			h.acceptEdit()
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			if got := w.draftText(); got != tc.source {
				t.Fatalf("undo restored %q, want %q", got, tc.source)
			}
			checkIssue3331Video(t, w, tc.before, line)
			if tc.source == table {
				checkTable()
			}
			if tc.source == quoted {
				checkIssue3331Player(t, w, s)
				w.switchViewMode(modeSplit)
				checkIssue3331Player(t, w, s)
				checkIssue3331Video(t, w, tc.before, line)
				if i := w.videos[0].docBlockIdx; i < 0 || w.doc.Blocks[i].Start != strings.Index(quoted, "![[outside.mp4]]") {
					t.Fatalf("wrong split player anchor: %+v", w.videos)
				}
			}
		})
	}
}

func TestIssue3331LiveQuotedFenceExitAndUndo(t *testing.T) {
	const quoted = "> ~~~md\n> example\n> # Title\n> ~~~"
	for _, source := range []string{quoted, quoted + "\n\n![[outside.mp4]]"} {
		for _, marker := range []string{"> example", "> # Title"} {
			t.Run(marker, func(t *testing.T) {
				h, s := openLiveEditor(t, source)
				w := h.w
				at := strings.Index(source, marker)
				if err := w.sourceView.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: at, End: at + 2}}}); err != nil {
					t.Fatal(err)
				}
				h.acceptEdit()
				if err := s.Frame(); err != nil {
					t.Fatal(err)
				}
				checkTitle := func(w *previewWindow) {
					t.Helper()
					if b := w.flowBlock(2); b == nil || b.kind != markdown.Heading || w.live.headings != 1 {
						t.Fatalf("expected heading outside the fence on line 2, got %+v", b)
					}
					entries := w.live.tocEntries(w.sourceView.TextSnapshot())
					if marker == "> # Title" {
						if len(entries) != 1 || entries[0] != (tocEntry{line: 2, level: 1, text: "Title"}) {
							t.Fatalf("missing unquoted title: %+v", entries)
						}
					} else if len(entries) != 0 {
						t.Fatalf("quoted title entered the TOC: %+v", entries)
					}
				}
				checkTitle(w)
				edited := w.draftText()
				if !w.sourceView.Undo() {
					t.Fatal("undo failed")
				}
				h.acceptEdit()
				if err := s.Frame(); err != nil {
					t.Fatal(err)
				}
				if b := w.flowBlock(2); b == nil || b.kind != markdown.Code || w.draftText() != source ||
					w.live.headings != 0 || len(w.live.tocEntries(w.sourceView.TextSnapshot())) != 0 {
					t.Fatal("undo did not restore the fenced title")
				}
				reopened, _ := openLiveEditor(t, edited)
				checkTitle(reopened.w)
			})
		}
	}
}

func TestIssue3331LiveVideoEdits(t *testing.T) {
	const source = "---\r\ntitle: Demo\r\n---\r\nIntro\r\n\r\n" +
		"a | b\r\n--- | ---\r\n~~~ | sample\r\n\r\n" +
		"> ~~~\r\n> > ~~~\r\n> <video src=\"quoted.mp4\"></video>\r\n\r\n" +
		"~~~\r\n![[inside.mp4]]\r\n~~~\r\n\r\n![[outside.mp4]]"
	h, s := openLiveEditor(t, source)
	w := h.w
	line := strings.Count(source, "\n")
	checkIssue3331Video(t, w, "outside.mp4", line)
	edit := func(old, next string) {
		t.Helper()
		at := strings.Index(w.draftText(), old)
		if at < 0 {
			t.Fatalf("missing %q", old)
		}
		if err := w.sourceView.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: at, End: at + len(old)}, Text: next}}); err != nil {
			t.Fatal(err)
		}
		h.acceptEdit()
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	edit("Intro", "Intro\r\nMore")
	line++
	checkIssue3331Video(t, w, "outside.mp4", line)
	edit("outside.mp4", "edited.mov")
	checkIssue3331Video(t, w, "edited.mov", line)
	edit("![[inside.mp4]]", "![[still-inside.mov]]")
	checkIssue3331Video(t, w, "edited.mov", line)
	edit("![[edited.mov]]", "<video>\r\n\r\ntext\r\n\r\n</video>")
	if len(w.videos) != 0 {
		t.Fatalf("removed video still present: %+v", w.videos)
	}
	edit("\r\ntext\r\n", "\r\n<source src=\"clip\">\r\n")
	if len(w.videos) != 1 || w.videos[0].src != "clip" || w.videos[0].line != line || w.videos[0].endLine != line+4 {
		t.Fatalf("multi-line video after editing its source: %+v", w.videos)
	}
}

func BenchmarkMarkdownLiveVideoTyping10000Lines(b *testing.B) {
	benchmarkIssue3331Typing(b, issue3331VideoDocument())
}

func BenchmarkMarkdownLiveVideoTypingAdjacentFence10000Lines(b *testing.B) {
	benchmarkIssue3331Typing(b, issue3331AdjacentFenceDocument())
}

func benchmarkIssue3331Typing(b *testing.B, source string) {
	h, s := openLiveEditor(b, source)
	v := h.w.sourceView
	line := strings.Count(source, "\n")
	checkIssue3331Video(b, h.w, "outside.mp4", line)
	if v.ActiveDocBlockCount() == 0 || v.TextSnapshot().Line(0) != "Plain text" {
		b.Fatal("missing live paragraph")
	}
	next := "p"
	b.ReportAllocs()
	for b.Loop() {
		v.SetSelection(0, 1)
		if err := s.Type(next); err != nil {
			b.Fatal(err)
		}
		if err := s.Frame(); err != nil {
			b.Fatal(err)
		}
		h.acceptEdit()
		if v.TextSnapshot().Line(0) != next+"lain text" {
			b.Fatal("edit missed paragraph")
		}
		checkIssue3331Video(b, h.w, "outside.mp4", line)
		if next == "p" {
			next = "P"
		} else {
			next = "p"
		}
	}
}
