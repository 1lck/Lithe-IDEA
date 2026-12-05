//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualLargeDocument saves what a large document looks like, rasterized: a Go file in GBK
// over the whole-file budget, as it opens with its notice, and scrolled to its middle with
// the minimap's picture beside it. Run explicitly with lithevisual and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualLargeDocument(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	var source strings.Builder
	source.WriteString("package main\n\nimport \"fmt\"\n\n")
	for i := 0; source.Len() < 2<<20; i++ {
		source.WriteString("// 第 ")
		source.WriteString(strings.Repeat("一", 1+i%9))
		source.WriteString(" 段：大文档里的中文注释\nfunc value")
		source.WriteString(strings.Repeat("x", i%7))
		source.WriteString("(n int) string {\n\tif n > 0 {\n\t\treturn fmt.Sprintf(\"%d 项\", n)\n\t}\n\treturn \"\"\n}\n\n")
	}
	disk := encodeWhole(t, source.String(), "gbk", false)
	for _, scene := range []struct{ theme, language string }{{"light", "zh-Hans"}, {"dark", "en-US"}} {
		t.Run(scene.theme, func(t *testing.T) {
			root, path := writeEncodedLarge(t, "main.go", disk)
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": scene.theme}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{scene.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 800
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 2})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			d := openLarge(t, h, root, path)
			if !d.large || d.encoding != "gbk" {
				t.Fatalf("large = %t, encoding %q", d.large, d.encoding)
			}
			// The colors come from the highlighter's goroutine; the picture waits for the ones
			// the frame before asked for, and is painted with them.
			colored := func() {
				t.Helper()
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				// A frame asks for the colors of the lines it shows, and the one after the wait
				// is painted with them; the minimap's rows are asked for by that one in turn.
				for range 4 {
					if err := d.view.WaitColors(ctx); err != nil {
						t.Fatalf("the colors: %v", err)
					}
					if err := h.driver.Paint(); err != nil {
						t.Fatal(err)
					}
					h.settle()
				}
			}
			colored()
			if err := session.Screenshot(filepath.Join(out, "large-document-opened-"+scene.theme+".png")); err != nil {
				t.Fatal(err)
			}
			// About the middle of its lines: line 30000 at the top.
			const top = 30000
			d.view.SetScrollOffset(0, float32(top)*d.view.LineHeight())
			h.settle()
			colored()
			if err := session.Screenshot(filepath.Join(out, "large-document-middle-"+scene.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
