package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// BenchmarkLargeDocument measures what a large document costs against a real file: reading it
// into a rope, comparing the file with the rope, saving an edit of it, and reading a Markdown
// text for the cuts of its windows. The file is editorperf's large size, 10 MiB unless
// LITHE_EDITOR_PERF_LARGE_BYTES says otherwise, up to 1 GiB:
//
//	LITHE_EDITOR_PERF_LARGE_BYTES=1GiB scripts/desktop/desktop-go.sh test ./internal/workbench \
//	    -run '^$' -bench '^BenchmarkLargeDocument' -benchmem -count 3
//
// It is not one of the editor baseline's benchmarks (BenchmarkEditor*): it writes a file of the
// size it measures, which a run of the baseline should not need room for.
func BenchmarkLargeDocument(b *testing.B) {
	size := editorperf.Large()
	limit := int64(largeDocumentMaxBytes)
	for _, kind := range []editorperf.Kind{editorperf.Go, editorperf.Markdown} {
		data := editorperf.Text(kind, size.Bytes)
		name := string(kind) + "/" + size.Name
		path := filepath.Join(b.TempDir(), "document")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			b.Fatal(err)
		}
		b.Run("Read/"+name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			var text rope.Rope
			before := editorperf.LiveHeap()
			for b.Loop() {
				content, err := readLargeDocument(context.Background(), path, limit)
				if err != nil {
					b.Fatal(err)
				}
				text = content.Snapshot()
			}
			b.StopTimer()
			// What one document keeps alive, the file's bytes in the rope and the rope's own.
			b.ReportMetric(float64(int64(editorperf.LiveHeap())-int64(before)), "retained-B")
			if text.Len() != len(data) {
				b.Fatalf("read %d bytes of %d", text.Len(), len(data))
			}
		})
		content, err := readLargeDocument(context.Background(), path, limit)
		if err != nil {
			b.Fatal(err)
		}
		text := content.Snapshot()
		b.Run("Matches/"+name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				if same, err := documentio.Matches(path, text, limit); err != nil || !same {
					b.Fatalf("the file matches its text: %t, %v", same, err)
				}
			}
		})
		b.Run("Save/"+name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			// Each save writes the other of two texts over the one the file holds, as a save of
			// an edit in the middle of the document does.
			on, next := text, text.Insert(text.Len()/2, []byte("edited\n"))
			for b.Loop() {
				if err := documentio.WriteGuardedText(path, next, on, nil, limit); err != nil {
					b.Fatal(err)
				}
				on, next = next, on
			}
			b.StopTimer()
			if err := documentio.WriteGuardedText(path, text, on, nil, limit); err != nil {
				b.Fatal(err)
			}
		})
		if kind != editorperf.Markdown {
			continue
		}
		b.Run("MarkdownCuts/"+name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := scanMarkdownCuts(context.Background(), text); err != nil {
					b.Fatal(err)
				}
			}
		})
		cuts, err := scanMarkdownCuts(context.Background(), text)
		if err != nil {
			b.Fatal(err)
		}
		b.Run("MarkdownWindow/"+name, func(b *testing.B) {
			b.ReportAllocs()
			at := 0
			for b.Loop() {
				// A window somewhere else each time, as a scroll through the file takes them.
				at = (at + text.Len()/7) % text.Len()
				window := cuts.window(at)
				if source := window.source(text); len(source) == 0 {
					b.Fatal("an empty window")
				}
			}
		})
	}
}
