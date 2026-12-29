package workbench

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// pngOf encodes an opaque width×height PNG.
func pngOf(t *testing.T, width, height int) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	for x := range width {
		for y := range height {
			picture.Set(x, y, color.RGBA{R: 200, G: 40, B: 10, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

// TestMarkdownPreviewShowsRelativeAndRemoteImages: the page beside the source loads, as Core
// resolves them, an image beside the file and one served over http, and gives up on a missing
// download, a format it cannot decode, an image outside the workspace and another scheme, which
// keep their alt text.
func TestMarkdownPreviewShowsRelativeAndRemoteImages(t *testing.T) {
	remote := pngOf(t, 3, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/remote.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(remote)
	}))
	t.Cleanup(server.Close)

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	outside := t.TempDir()
	root := filepath.Join(outside, "work")
	if err := os.MkdirAll(filepath.Join(root, "img"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "img", "local.png"), pngOf(t, 4, 5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "outside.png"), pngOf(t, 2, 2), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "logo.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	readme := filepath.Join(root, "README.md")
	text := "# Pictures\n\n![local](img/local.png)\n\n![remote](" + server.URL + "/remote.png)\n\n![gone](" + server.URL +
		"/gone.png)\n\n![vector](logo.svg)\n\n![escape](../outside.png)\n\n![other](ftp://example.com/a.png)\n"
	if err := os.WriteFile(readme, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	h.app.openFile(h.app.project, readme)
	h.settle()
	p := h.app.project
	d := p.docs.byPath(readme)
	if d == nil || d.markdown == nil {
		t.Fatal("the Markdown file did not open beside its page")
	}
	s := d.markdown
	loaded := func() bool {
		if len(s.images) != 6 {
			return false
		}
		for _, image := range s.images {
			if image.loading {
				return false
			}
		}
		return true
	}
	awaitStateWithin(t, h, 20*time.Second, "the images to load", loaded)

	local := s.images["img/local.png"]
	if local == nil || local.failed || local.bitmap.Width != 4 || local.bitmap.Height != 5 {
		t.Fatalf("the image beside the file is %+v", local)
	}
	if over := s.images[server.URL+"/remote.png"]; over == nil || over.failed || over.bitmap.Width != 3 || over.bitmap.Height != 2 {
		t.Fatalf("the downloaded image is %+v", over)
	}
	for _, destination := range []string{server.URL + "/gone.png", "logo.svg", "../outside.png", "ftp://example.com/a.png"} {
		if image := s.images[destination]; image == nil || !image.failed {
			t.Fatalf("the image %q is %+v, want failed", destination, image)
		}
	}
	if _, ok := h.app.markdownImageBitmap(p, d, s, "img/local.png"); !ok {
		t.Fatal("the loaded image is not handed to the view")
	}
	if _, ok := h.app.markdownImageBitmap(p, d, s, server.URL+"/gone.png"); ok {
		t.Fatal("a failed image is handed to the view")
	}
	h.settle()
	for _, alt := range []string{"gone", "vector", "escape", "other"} {
		if !h.shows(alt) {
			t.Fatalf("the alt text %q of an image that cannot be shown is missing: %v", alt, h.driver.Snapshot().Labels)
		}
	}
}

// TestMarkdownRemoteImagesDisabledColdStartReopenScrollAndReenable verifies that turning off
// network images blocks Markdown and embedded HTML external image fetches across cold start,
// scrolling/relayout, and reopen, while preserving local workspace images and alt text, and that
// toggling the setting applies live and persists to settings.json.
func TestMarkdownRemoteImagesDisabledColdStartReopenScrollAndReenable(t *testing.T) {
	remotePNG := pngOf(t, 3, 2)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(remotePNG)
	}))
	t.Cleanup(server.Close)

	preferences := store.At(t.TempDir())
	if err := os.MkdirAll(preferences.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(preferences.Dir(), settingsFile), []byte(`{"theme":"dark","disableMarkdownRemoteImages":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()},
		Store:  preferences,
	})
	outside := t.TempDir()
	root := filepath.Join(outside, "work")
	if err := os.MkdirAll(filepath.Join(root, "img"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "img", "local.png"), pngOf(t, 4, 5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "outside.png"), pngOf(t, 2, 2), 0o600); err != nil {
		t.Fatal(err)
	}
	readme := filepath.Join(root, "README.md")
	mdURL := server.URL + "/md.png"
	htmlInlineURL := server.URL + "/html-inline.png"
	htmlBlockURL := server.URL + "/html-block.png"
	scrollURL := server.URL + "/scroll.png"
	text := "# Pictures\n\n" +
		"![local](img/local.png)\n\n" +
		"![escape](../outside.png)\n\n" +
		"![md-remote](" + mdURL + ")\n\n" +
		"<img src=\"" + htmlInlineURL + "\" alt=\"html-inline\">\n\n" +
		"<p><img src=\"" + htmlBlockURL + "\" alt=\"html-block\"></p>\n\n" +
		strings.Repeat("Spacer line for scrolling.\n\n", 18) +
		"![scroll-remote](" + scrollURL + ")\n"
	if err := os.WriteFile(readme, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	h.app.openFile(h.app.project, readme)
	h.settle()
	p := h.app.project
	d := p.docs.byPath(readme)
	if d == nil || d.markdown == nil {
		t.Fatal("the Markdown file did not open beside its page")
	}
	s := d.markdown
	waitImages := func(destinations ...string) {
		t.Helper()
		awaitStateWithin(t, h, 20*time.Second, "the image entries to settle", func() bool {
			for _, dest := range destinations {
				img := s.images[dest]
				if img == nil || img.loading {
					return false
				}
			}
			return true
		})
	}
	waitImages("img/local.png", "../outside.png", mdURL, htmlInlineURL, htmlBlockURL, scrollURL)
	if got := hits.Load(); got != 0 {
		t.Fatalf("expected 0 external image requests on cold start, got %d", got)
	}
	if local := s.images["img/local.png"]; local == nil || local.failed || local.bitmap.Width != 4 || local.bitmap.Height != 5 {
		t.Fatalf("local image = %+v, want loaded 4x5", local)
	}
	if esc := s.images["../outside.png"]; esc == nil || !esc.failed {
		t.Fatalf("escape image = %+v, want failed", esc)
	}
	for _, alt := range []string{"escape", "md-remote", "html-inline", "html-block"} {
		if !h.shows(alt) {
			t.Fatalf("alt text %q missing when remote images are disabled: %v", alt, h.driver.Snapshot().Labels)
		}
	}

	// Scroll and relayout must still make zero external requests.
	s.scroll = s.height
	if err := h.driver.Resize(1200, 760); err != nil {
		t.Fatal(err)
	}
	h.settle()
	s.scroll = 0
	h.settle()
	if got := hits.Load(); got != 0 {
		t.Fatalf("expected 0 external image requests after scroll/resize, got %d", got)
	}

	// Close and reopen must still make zero external requests.
	h.app.closeDocument(p, d.id)
	h.settle()
	h.app.openFile(p, readme)
	h.settle()
	d = p.docs.byPath(readme)
	if d == nil || d.markdown == nil {
		t.Fatal("reopened Markdown file has no preview state")
	}
	s = d.markdown
	waitImages("img/local.png", mdURL, htmlInlineURL, htmlBlockURL, scrollURL)
	if got := hits.Load(); got != 0 {
		t.Fatalf("expected 0 external image requests after reopen, got %d", got)
	}

	// Re-enabling loads remote Markdown and HTML images live and persists settings.json.
	h.app.setDisableMarkdownRemoteImages(false)
	h.settle()
	waitImages("img/local.png", mdURL, htmlInlineURL, htmlBlockURL, scrollURL)
	if got := hits.Load(); got == 0 {
		t.Fatal("expected external image requests after re-enabling")
	}
	for _, dest := range []string{mdURL, htmlInlineURL, htmlBlockURL, scrollURL} {
		if img := s.images[dest]; img == nil || img.failed || !img.remote || img.bitmap.Width != 3 || img.bitmap.Height != 2 {
			t.Fatalf("remote image %q after enable = %+v, want loaded remote 3x2", dest, img)
		}
	}
	rawSettings, err := os.ReadFile(filepath.Join(preferences.Dir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(rawSettings, &saved); err != nil {
		t.Fatal(err)
	}
	if val, _ := saved["disableMarkdownRemoteImages"].(bool); val {
		t.Fatalf("expected disableMarkdownRemoteImages persisted false, got %s", rawSettings)
	}

	// Disabling while open drops remote bitmaps, restores alt text, keeps local bitmap, and
	// makes no further external requests on scroll.
	hitsAfterEnable := hits.Load()
	h.app.setDisableMarkdownRemoteImages(true)
	h.settle()
	if local := s.images["img/local.png"]; local == nil || local.failed || local.bitmap.Width != 4 {
		t.Fatalf("local image should stay loaded after disabling remote images: %+v", local)
	}
	for _, dest := range []string{mdURL, htmlInlineURL, htmlBlockURL, scrollURL} {
		if _, ok := h.app.markdownImageBitmap(p, d, s, dest); ok {
			t.Fatalf("remote image %q bitmap should not be handed out after disable", dest)
		}
	}
	s.scroll = s.height
	h.settle()
	s.scroll = 0
	h.settle()
	waitImages(mdURL, htmlInlineURL, htmlBlockURL, scrollURL)
	if got := hits.Load(); got != hitsAfterEnable {
		t.Fatalf("expected no new external requests after disable (%d -> %d)", hitsAfterEnable, got)
	}
	for _, alt := range []string{"md-remote", "html-inline", "html-block"} {
		if !h.shows(alt) {
			t.Fatalf("alt text %q missing after toggling remote images off: %v", alt, h.driver.Snapshot().Labels)
		}
	}
}

// TestMarkdownRemoteImagesToggleOffCancelsInFlightAndDiscardsStale verifies that turning the
// switch off while an external fetch is in flight cancels the HTTP request context, discards late
// responses, and allows immediate reload when turned back on.
func TestMarkdownRemoteImagesToggleOffCancelsInFlightAndDiscardsStale(t *testing.T) {
	remotePNG := pngOf(t, 3, 2)
	var hits atomic.Int32
	entered := make(chan struct{}, 1)
	reqCancelled := make(chan struct{}, 1)
	release := make(chan struct{})
	releaseAll := sync.OnceFunc(func() { close(release) })
	defer releaseAll()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := hits.Add(1)
		if count == 1 {
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				select {
				case reqCancelled <- struct{}{}:
				default:
				}
			case <-release:
			}
			<-release
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(remotePNG)
	}))
	t.Cleanup(server.Close)

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	readme := filepath.Join(root, "README.md")
	remoteURL := server.URL + "/slow.png"
	if err := os.WriteFile(readme, []byte("# Slow\n\n![slow-remote]("+remoteURL+")\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	h.app.openFile(h.app.project, readme)
	h.settle()
	p := h.app.project
	d := p.docs.byPath(readme)
	if d == nil || d.markdown == nil {
		t.Fatal("the Markdown file did not open beside its page")
	}
	s := d.markdown
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("in-flight remote image request did not start")
	}

	h.app.setDisableMarkdownRemoteImages(true)
	select {
	case <-reqCancelled:
	case <-time.After(10 * time.Second):
		t.Fatal("toggling remote images off did not cancel in-flight HTTP request")
	}
	releaseAll()
	h.settle()
	awaitStateWithin(t, h, 10*time.Second, "cancelled image to settle", func() bool {
		img := s.images[remoteURL]
		return img != nil && !img.loading
	})
	if img := s.images[remoteURL]; img == nil || !img.failed || img.bitmap.Width != 0 {
		t.Fatalf("expected cancelled remote image discarded/failed, got %+v", img)
	}
	if !h.shows("slow-remote") {
		t.Fatalf("expected alt text after cancellation, got labels %v", h.driver.Snapshot().Labels)
	}

	// Re-enabling immediately loads cleanly without 30s negative-cache poisoning.
	h.app.setDisableMarkdownRemoteImages(false)
	h.settle()
	awaitStateWithin(t, h, 10*time.Second, "re-enabled image to load", func() bool {
		img := s.images[remoteURL]
		return img != nil && !img.loading && !img.failed
	})
	if img := s.images[remoteURL]; img == nil || img.bitmap.Width != 3 || img.bitmap.Height != 2 {
		t.Fatalf("expected reloaded 3x2 bitmap after re-enable, got %+v", img)
	}
}
