package workbench

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/editorperf"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// BenchmarkLargeDocumentEncoding reads and writes a large document in another encoding: the
// file decoded by Core a segment at a time into the rope, and the rope encoded a segment at a
// time for a save. The text is lines of Chinese among lines of ASCII, as a log is, of
// LITHE_EDITOR_PERF_LARGE_BYTES bytes in UTF-8; "MB/s" is of the file's bytes.
func BenchmarkLargeDocumentEncoding(b *testing.B) {
	size := editorperf.Large()
	var text strings.Builder
	for i := 0; text.Len() < size.Bytes; i++ {
		if i%4 == 0 {
			text.WriteString("2026-12-04 10:00:00 警告 这是一行简体中文的日志内容，用来检测编码\n")
		} else {
			text.WriteString("2026-12-04 10:00:00 INFO request served in 12 ms, 200 OK, 5120 bytes\n")
		}
	}
	kernel := core.NewClient()
	for _, encoding := range []string{"gbk", "utf-16le", "utf-8-bom"} {
		bom := encoding != "gbk"
		// Written through the rope, since Core takes no file of this size whole.
		source := &encodedRope{ctx: context.Background(), kernel: kernel, text: rope.FromString(text.String()), encoding: encoding, bom: bom}
		path := filepath.Join(b.TempDir(), "log.txt")
		file, err := os.Create(path)
		if err != nil {
			b.Fatal(err)
		}
		written, err := source.WriteTo(file)
		if err = errors.Join(err, file.Close()); err != nil {
			b.Fatal(err)
		}
		b.Run("read/"+encoding+"/"+size.Name, func(b *testing.B) {
			b.SetBytes(written)
			for b.Loop() {
				read, err := openLargeDocument(context.Background(), kernel, path, largeDocumentMaxBytes)
				if err != nil || !strings.HasPrefix(read.encoding, encoding) {
					b.Fatalf("encoding %q, error %v", read.encoding, err)
				}
			}
		})
		// Include the open request and the first headless frame with the document, not
		// project startup, closing the previous tab, or GPU rasterization.
		b.Run("firstFrame/"+encoding+"/"+size.Name, func(b *testing.B) {
			h := newHarness(b, &testKernel{Client: kernel})
			h.open(filepath.Dir(path))
			h.app.searchPreferences.MaxFileBytes = largeTestBudget
			p := h.app.project
			b.SetBytes(written)
			for b.Loop() {
				h.app.openFile(p, path)
				h.settleUntil("large document open", func() bool { return p.docs.byPath(path) != nil })
				b.StopTimer()
				d := p.docs.byPath(path)
				if !d.large || !strings.HasPrefix(d.encoding, encoding) || d.view.TextSnapshot().Len() != text.Len() {
					b.Fatalf("large = %t, encoding %q, bytes %d", d.large, d.encoding, d.view.TextSnapshot().Len())
				}
				h.app.closeDocument(p, d.id)
				h.settleUntil("large document close", func() bool { return p.docs.byPath(path) == nil })
				b.StartTimer()
			}
		})
		b.Run("write/"+encoding+"/"+size.Name, func(b *testing.B) {
			b.SetBytes(written)
			for b.Loop() {
				out := &encodedRope{ctx: context.Background(), kernel: kernel, text: source.text, encoding: encoding, bom: bom}
				if _, err := out.WriteTo(io.Discard); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
