//go:build vivahead && lithevisual

package workbench

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func visualPNG(t *testing.T, width, height int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for x := range width {
		for y := range height {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestVisualMarkdownRemoteImages(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	remoteBytes := visualPNG(t, 120, 48, color.RGBA{R: 46, G: 134, B: 193, A: 255})
	localBytes := visualPNG(t, 120, 48, color.RGBA{R: 46, G: 170, B: 90, A: 255})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(remoteBytes)
	}))
	t.Cleanup(server.Close)

	for _, look := range []struct{ theme, language string }{
		{"light", "en-US"},
		{"dark", "en-US"},
		{"light", "zh-Hans"},
		{"dark", "zh-Hans"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:                       themeChoice(look.theme),
				Language:                    look.language,
				DisableMarkdownRemoteImages: true,
			}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:    &testKernel{Client: core.NewClient()},
				Store:     prefs,
				Languages: []string{look.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1000, 620
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "local.png"), localBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			mdURL := server.URL + "/md.png"
			htmlURL := server.URL + "/html.png"
			readme := filepath.Join(root, "README.md")
			doc := "# Markdown Images\n\nLocal workspace image:\n\n![local-badge](local.png)\n\nRemote Markdown image:\n\n![remote-md-alt](" + mdURL + ")\n\nEmbedded HTML image:\n\n<img src=\"" + htmlURL + "\" alt=\"remote-html-alt\">\n"
			if err := os.WriteFile(readme, []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
			h.open(root)
			h.app.openFile(h.app.project, readme)
			h.settle()
			d := h.app.project.docs.byPath(readme)
			if d == nil || d.markdown == nil {
				t.Fatal("missing markdown preview state")
			}
			s := d.markdown
			waitAll := func() {
				awaitStateWithin(t, h, 10*time.Second, "markdown images to settle", func() bool {
					for _, dest := range []string{"local.png", mdURL, htmlURL} {
						img := s.images[dest]
						if img == nil || img.loading {
							return false
						}
					}
					return true
				})
				h.settle()
			}
			waitAll()
			if err := session.Screenshot(filepath.Join(out, "markdown-remote-off-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
			h.app.setDisableMarkdownRemoteImages(false)
			h.settle()
			waitAll()
			if err := session.Screenshot(filepath.Join(out, "markdown-remote-on-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
