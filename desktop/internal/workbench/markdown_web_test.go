package workbench

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/webpreview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// fakePreview stands in for a web page, which the headless driver cannot open: it keeps what the
// host sends once the page is ready, as webpreview.Page drops what is sent before.
type fakePreview struct {
	id        gfx.NativeViewID
	config    webpreview.Config
	ready     bool
	sent      []any
	documents [][]byte
	mimes     []string
	closed    bool
	// reloads, backs and forwards count what the host asked of the page's history.
	reloads, backs, forwards int
	canGoBack, canGoForward  bool
	loading                  bool
	title                    string
	processFailure           app.WebProcessFailure
	loadFailure              string
	currentPath              string
	focused                  int
}

func (f *fakePreview) ID() gfx.NativeViewID { return f.id }
func (f *fakePreview) Ready() bool          { return f.ready }
func (f *fakePreview) Close()               { f.closed = true }
func (f *fakePreview) FileURL() string {
	return webpreview.Origin + "file/" + filepath.Base(f.config.File)
}

func (f *fakePreview) Send(message any) {
	if f.ready && !f.closed {
		f.sent = append(f.sent, message)
	}
}

func (f *fakePreview) SetDocument(data []byte, mime string) {
	f.documents = append(f.documents, data)
	f.mimes = append(f.mimes, mime)
}

func (f *fakePreview) Reload()                               { f.reloads++ }
func (f *fakePreview) Back()                                 { f.backs++ }
func (f *fakePreview) Forward()                              { f.forwards++ }
func (f *fakePreview) CanGoBack() bool                       { return f.canGoBack }
func (f *fakePreview) CanGoForward() bool                    { return f.canGoForward }
func (f *fakePreview) IsLoading() bool                       { return f.loading }
func (f *fakePreview) Title() string                         { return f.title }
func (f *fakePreview) Crashed() bool                         { return f.processFailure != app.WebProcessNoFailure }
func (f *fakePreview) ProcessFailure() app.WebProcessFailure { return f.processFailure }
func (f *fakePreview) LoadFailure() string                   { return f.loadFailure }
func (f *fakePreview) CurrentPath() string                   { return f.currentPath }
func (f *fakePreview) Focus()                                { f.focused++ }

// load is the page finishing loading: it is ready and says so.
func (f *fakePreview) load() {
	f.ready = true
	f.config.OnMessage(webpreview.Message{Type: "ready"})
}

// sentOf is what the host sent the page of type T, in order.
func sentOf[T any](f *fakePreview) []T {
	var out []T
	for _, message := range f.sent {
		if typed, ok := message.(T); ok {
			out = append(out, typed)
		}
	}
	return out
}

// fakePreviews makes h's web host ready and its previews open fakes, listed as they open.
func fakePreviews(h *harness) *[]*fakePreview {
	pages := &[]*fakePreview{}
	h.config.Web.OnReady()
	h.app.previews.open = func(config webpreview.Config) (previewView, error) {
		page := &fakePreview{id: gfx.NativeViewID(len(*pages) + 1), config: config}
		*pages = append(*pages, page)
		return page, nil
	}
	return pages
}

// longMarkdownHeadings are the headings the web page reports for longMarkdown.
func longMarkdownHeadings() []webpreview.Heading {
	headings := make([]webpreview.Heading, 0, 40)
	for i := 1; i <= 40; i++ {
		headings = append(headings, webpreview.Heading{Level: 2, Text: fmt.Sprintf("Part %d", i), Line: 5*(i-1) + 1})
	}
	return headings
}

// TestMarkdownWebPageRendersCoreHTMLAndScrollsWithTheSource: a Markdown file's page is a web page
// given Core's HTML once it loads, with the line at the editor's top; the Contents button turns
// the page's own outline on and off, a heading chosen there leads the source, the source and the
// page lead each other without either echoing the other, an edit is rendered again, and the page
// coming back after the source was shown alone takes up the source's line.
func TestMarkdownWebPageRendersCoreHTMLAndScrollsWithTheSource(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	pages := fakePreviews(h)
	d := openMarkdown(t, h, longMarkdown())
	s := d.markdown
	if len(*pages) != 1 || s == nil || s.web == nil {
		t.Fatalf("the Markdown file opened %d web pages, state %+v", len(*pages), s)
	}
	page := (*pages)[0]
	if page.config.Page != webpreview.MarkdownPage || controlShown(h, i18n.Shared(h.app.language(), "desktop.markdown.preview")) {
		t.Fatal("the page is not the web Markdown page, or the native page is shown beside it")
	}
	h.await("Core's HTML", func() bool { return s.web.html != "" })
	if !strings.Contains(s.web.html, "data-sourcepos") || !strings.Contains(s.web.html, "Part 12") {
		t.Fatalf("the page's HTML is not Core's rendering of the source: %.200q", s.web.html)
	}

	page.load()
	if setups := sentOf[markdownPageSetup](page); len(setups) != 1 || setups[0].Strings["empty"] == "" || len(setups[0].Theme.Variables) == 0 {
		t.Fatalf("the loaded page was given %+v, want its strings and theme", setups)
	}
	if renders := sentOf[markdownPageRender](page); len(renders) != 1 || renders[0].HTML != s.web.html || renders[0].Revision != d.view.Revision() {
		t.Fatalf("the loaded page was given renders %+v", len(renders))
	}
	if scrolls := sentOf[markdownPageScroll](page); len(scrolls) != 1 || scrolls[0].Line != 1 {
		t.Fatalf("the loaded page was scrolled %+v, want to line 1", scrolls)
	}

	if outlines := sentOf[markdownPageOutline](page); len(outlines) != 1 || outlines[0].Open {
		t.Fatalf("the loaded page was told its outline is %+v, want closed", outlines)
	}

	// The page draws its contents itself: the button turns its outline on, and the host draws no
	// list of its own.
	page.config.OnMessage(webpreview.Message{Type: "rendered", Revision: d.view.Revision(), Headings: longMarkdownHeadings()})
	h.settle()
	h.click(center(h.hitLabeled(i18n.Shared(h.app.language(), "desktop.markdown.contents"))))
	h.settle()
	if outlines := sentOf[markdownPageOutline](page); !s.contentsOpen || len(outlines) != 2 || !outlines[1].Open {
		t.Fatalf("Contents told the page %+v, want its outline shown", outlines)
	}
	for _, label := range h.driver.Snapshot().Labels {
		if label.Value == "Part 12" {
			t.Fatalf("the host drew the headings over the web page at %v", label.Bounds)
		}
	}
	// Part 12 chosen in the outline, the page scrolls itself there and leads the source.
	page.config.OnMessage(webpreview.Message{Type: "scrolled", Line: 56})
	h.settle()
	if line := editorTopLine(d); line != 55 {
		t.Fatalf("the source's top line is %d, want the heading's line 55", line)
	}
	if scrolls := sentOf[markdownPageScroll](page); len(scrolls) != 1 {
		t.Fatalf("the page was scrolled back after a heading was chosen in it: %+v", scrolls)
	}
	// Closed in the page, the outline is not shown when the button is drawn again, and the page
	// is not told what it did itself.
	page.config.OnMessage(webpreview.Message{Type: "outline", Open: false})
	h.settle()
	if outlines := sentOf[markdownPageOutline](page); s.contentsOpen || len(outlines) != 2 {
		t.Fatalf("the page closed its outline, the host has it open %v and told the page %+v", s.contentsOpen, outlines)
	}

	source := editorRect(h, d)
	lineHeight := d.view.LineHeight()
	if err := h.driver.Scroll(gfx.ScrollEvent{X: source.X + 20, Y: source.Y + 20, DeltaY: 40 * lineHeight, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	scrolls := sentOf[markdownPageScroll](page)
	if editorTopLine(d) != 95 || len(scrolls) != 2 || math.Abs(scrolls[1].Line-96) > 0.01 {
		t.Fatalf("the source at line %d scrolled the page %+v, want to line 96", editorTopLine(d), scrolls)
	}

	page.config.OnMessage(webpreview.Message{Type: "scrolled", Line: 46})
	h.settle()
	h.settle()
	if line := editorTopLine(d); line != 45 {
		t.Fatalf("the source's top line is %d after the page scrolled, want 45", line)
	}
	if got := len(sentOf[markdownPageScroll](page)); got != 2 {
		t.Fatalf("the page was scrolled back after it led the source: %d scrolls", got)
	}

	h.app.post(func(a *App) { a.insertForTest(d, "\n## Appendix\n") })
	h.settle()
	h.await("the edit's rendering", func() bool { return len(sentOf[markdownPageRender](page)) == 2 })
	if renders := sentOf[markdownPageRender](page); !strings.Contains(renders[1].HTML, "Appendix") || renders[1].Revision != d.view.Revision() {
		t.Fatalf("the edit was rendered as %+v", renders[1].Revision)
	}

	language := h.app.language()
	mode := func(id string) { h.click(center(h.hitLabeled(i18n.Shared(language, id)))) }
	mode("editor.markdownSourceView")
	editor := editorRect(h, d)
	_, scroll := d.view.ScrollOffset()
	if err := h.driver.Scroll(gfx.ScrollEvent{X: editor.X + 40, Y: editor.Y + 20, DeltaY: 20*lineHeight - scroll, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	mode("editor.markdownPreviewView")
	h.settle()
	scrolls = sentOf[markdownPageScroll](page)
	if last := scrolls[len(scrolls)-1]; math.Abs(last.Line-21) > 0.01 || page.closed || len(*pages) != 1 {
		t.Fatalf("the page came back at line %v (closed %v, %d pages), want the source's line 21", last.Line, page.closed, len(*pages))
	}
}

// TestMarkdownWebPageFollowsLinksAndServesImagesAsCoreResolvesThem: the page's links and the
// addresses it navigates to are followed as Core resolves them, its images resolve against the
// file inside the workspace, and the page closes with its file.
func TestMarkdownWebPageFollowsLinksAndServesImagesAsCoreResolvesThem(t *testing.T) {
	var opened []string
	previous := openURL
	openURL = func(address string) error { opened = append(opened, address); return nil }
	t.Cleanup(func() { openURL = previous })

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	pages := fakePreviews(h)
	outside := t.TempDir()
	root := filepath.Join(outside, "work")
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	guide := filepath.Join(root, "docs", "guide.md")
	readme := filepath.Join(root, "README.md")
	for path, data := range map[string][]byte{
		guide:                                []byte("# Guide\n"),
		readme:                               []byte("[Guide](docs/guide.md)\n\n![logo](docs/logo.png)\n"),
		filepath.Join(root, "docs/logo.png"): pngOf(t, 2, 2),
		filepath.Join(outside, "secret.png"): pngOf(t, 2, 2),
	} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, readme)
	h.settle()
	d := p.docs.byPath(readme)
	if d == nil || len(*pages) != 1 {
		t.Fatalf("the Markdown file opened %d web pages", len(*pages))
	}
	page := (*pages)[0]
	page.load()

	page.config.OnMessage(webpreview.Message{Type: "link", Href: "https://example.com/x"})
	h.settle()
	page.config.Follow("https://example.com/y")
	h.settle()
	page.config.OnMessage(webpreview.Message{Type: "link", Href: "file:///etc/hosts"})
	h.settle()
	if want := []string{"https://example.com/x", "https://example.com/y"}; !slices.Equal(opened, want) {
		t.Fatalf("opened %v, want %v", opened, want)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	logo, err := page.config.Resolve(ctx, "docs/logo.png")
	if err != nil || logo.Kind != "file" || logo.MIME != "image/png" {
		t.Fatalf("the page's image resolved to %+v, %v", logo, err)
	}
	if secret, err := page.config.Resolve(ctx, "../secret.png"); err != nil || secret.Kind != "none" {
		t.Fatalf("an image outside the workspace resolved to %+v, %v", secret, err)
	}

	page.config.OnMessage(webpreview.Message{Type: "link", Href: "docs/guide.md"})
	awaitStateWithin(t, h, 8*time.Second, "the linked file in the editor", func() bool {
		shown := p.selectedDocument(p.docs.group)
		return shown != nil && filepath.Clean(shown.path) == filepath.Clean(guide)
	})
	h.settle()
	if page.closed {
		t.Fatal("the page closed while its file is open in a tab not shown")
	}
	h.app.closeDocument(p, d.id)
	h.settle()
	if !page.closed {
		t.Fatal("the page stayed open after its file closed")
	}
}

// TestPreviewPagesKeepTheHiddenOnesUpToTheLimit: pages of tabs not shown stay open up to
// previewPagesKept, the one shown longest ago closing past it; a closed page opens again when its
// tab is shown.
func TestPreviewPagesKeepTheHiddenOnesUpToTheLimit(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	pages := fakePreviews(h)
	root := t.TempDir()
	var paths []string
	for i := range previewPagesKept + 2 {
		path := filepath.Join(root, fmt.Sprintf("note%d.md", i))
		if err := os.WriteFile(path, []byte(fmt.Sprintf("# Note %d\n", i)), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	h.open(root)
	p := h.app.project
	for _, path := range paths {
		h.app.openFile(p, path)
		h.settle()
		h.settle()
	}
	open := func() int {
		count := 0
		for _, page := range *pages {
			if !page.closed {
				count++
			}
		}
		return count
	}
	if len(*pages) != len(paths) || open() != previewPagesKept+1 || !(*pages)[0].closed {
		t.Fatalf("%d pages opened and %d are open, the first closed %v; want %d open with the first closed",
			len(*pages), open(), (*pages)[0].closed, previewPagesKept+1)
	}

	h.app.openFile(p, paths[0])
	h.settle()
	h.settle()
	if len(*pages) != len(paths)+1 || (*pages)[len(paths)].closed || !(*pages)[1].closed || open() != previewPagesKept+1 {
		t.Fatalf("showing the first tab again: %d pages, %d open, the second closed %v", len(*pages), open(), (*pages)[1].closed)
	}
	if d := p.docs.byPath(paths[0]); d == nil || d.markdown == nil || d.markdown.web == nil || d.markdown.web.entry.view != (*pages)[len(paths)] {
		t.Fatal("the first file did not take the page opened again")
	}
}

// TestMarkdownPageIsNativeOnceAWebPageCannotOpen: a page that cannot be opened leaves the
// preview to the page Viva draws, and no other page is tried.
func TestMarkdownPageIsNativeOnceAWebPageCannotOpen(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.config.Web.OnReady()
	tries := 0
	h.app.previews.open = func(webpreview.Config) (previewView, error) {
		tries++
		return nil, errors.New("the system has no web engine")
	}
	d := openMarkdown(t, h, "# Title\n\n## Second part\n")
	if tries != 1 || !h.app.previews.failed || d.markdown == nil || d.markdown.web != nil {
		t.Fatalf("tries = %d, failed = %v", tries, h.app.previews.failed)
	}
	if !controlShown(h, i18n.Shared(h.app.language(), "desktop.markdown.preview")) || len(d.markdown.headings) != 2 {
		t.Fatal("the native page is not shown with its headings")
	}
	other := filepath.Join(filepath.Dir(d.path), "OTHER.md")
	if err := os.WriteFile(other, []byte("# Other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openFile(h.app.project, other)
	h.settle()
	h.settle()
	if tries != 1 {
		t.Fatalf("another page was tried after one failed: %d tries", tries)
	}
}

// TestMarkdownWebRemoteImagesSettingGatesAndReopensAtScrollLine verifies that the web preview
// omits Remote when disabled, preserves the scroll line when reopening on toggle, disables the
// shared Remote cache on toggle off, and propagates the setting across openTabs().
func TestMarkdownWebRemoteImagesSettingGatesAndReopensAtScrollLine(t *testing.T) {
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
	pages := fakePreviews(h)

	root := t.TempDir()
	localPath := filepath.Join(root, "local.png")
	if err := os.WriteFile(localPath, pngOf(t, 2, 2), 0o600); err != nil {
		t.Fatal(err)
	}
	readme := filepath.Join(root, "README.md")
	remoteURL := server.URL + "/web.png"
	if err := os.WriteFile(readme, []byte("# Web\n\n![local](local.png)\n\n![remote]("+remoteURL+")\n\n<img src=\""+remoteURL+"\" alt=\"html\">\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openFile(p, readme)
	h.settle()
	if len(*pages) != 1 {
		t.Fatalf("opened %d web pages, want 1", len(*pages))
	}
	first := (*pages)[0]
	if first.config.Remote != nil {
		t.Fatal("disabled web preview must not receive a Remote fetcher")
	}
	first.load()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	remoteRef, err := first.config.Resolve(ctx, remoteURL)
	if err != nil || remoteRef.Kind != "remote" {
		t.Fatalf("remote ref = %+v, %v", remoteRef, err)
	}
	if _, _, err := webpreview.LoadResource(ctx, remoteRef, first.config.Remote); !errors.Is(err, webpreview.ErrNotLoaded) {
		t.Fatalf("disabled LoadResource(remote) = %v, want ErrNotLoaded", err)
	}
	localRef, err := first.config.Resolve(ctx, "local.png")
	if err != nil || localRef.Kind != "file" {
		t.Fatalf("local ref = %+v, %v", localRef, err)
	}
	if data, mime, err := webpreview.LoadResource(ctx, localRef, first.config.Remote); err != nil || mime != "image/png" || len(data) == 0 {
		t.Fatalf("local LoadResource = len=%d mime=%q err=%v", len(data), mime, err)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("expected 0 HTTP hits while disabled, got %d", got)
	}

	// Register a sibling tab sharing windowSessions so openTabs() covers multi-tab sync.
	origSessions := h.app.sessions
	sibling := &App{
		invalidator:           h.app.invalidator,
		settingsPublication:   h.app.settingsPublication,
		settingsAppGeneration: h.app.settingsAppGeneration,
		settings:              h.app.settings.clone(),
		settingsBase:          h.app.settingsBase.clone(),
	}
	h.app.sessions = &windowSessions{
		webReady: true,
		active:   h.app,
		list:     []*App{h.app, sibling},
		configs:  map[*App]app.Config{},
	}
	t.Cleanup(func() { h.app.sessions = origSessions })

	d := p.docs.byPath(readme)
	if d == nil {
		t.Fatal("missing README document")
	}
	// In Preview-only mode, ready preserves w.line instead of re-reading the split editor's top line.
	d.pageMode = pageOnly
	first.config.OnMessage(webpreview.Message{Type: "scrolled", Line: 12.5})
	h.app.setDisableMarkdownRemoteImages(false)
	h.settle()
	if !first.closed {
		t.Fatal("old web preview was not closed when enabling remote images")
	}
	if sibling.settings.DisableMarkdownRemoteImages {
		t.Fatal("sibling tab did not receive DisableMarkdownRemoteImages=false")
	}
	if len(*pages) != 2 {
		t.Fatalf("expected reopened web page (2 total), got %d", len(*pages))
	}
	second := (*pages)[1]
	if second.config.Remote == nil || !second.config.Remote.Enabled() {
		t.Fatal("enabled web preview did not receive an enabled Remote fetcher")
	}
	second.load()
	scrolls := sentOf[markdownPageScroll](second)
	if len(scrolls) == 0 || scrolls[len(scrolls)-1].Line != 12.5 {
		t.Fatalf("expected reopened web preview to preserve scroll line 12.5, got %+v", scrolls)
	}
	if data, mime, err := webpreview.LoadResource(ctx, remoteRef, second.config.Remote); err != nil || mime != "image/png" || len(data) == 0 {
		t.Fatalf("enabled LoadResource(remote) = len=%d mime=%q err=%v", len(data), mime, err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected 1 HTTP hit after enable, got %d", got)
	}

	h.app.setDisableMarkdownRemoteImages(true)
	h.settle()
	if !second.closed {
		t.Fatal("enabled web preview was not closed when disabling remote images")
	}
	if h.app.previews.remote.Enabled() {
		t.Fatal("shared Remote fetcher stayed enabled after disable")
	}
	if !sibling.settings.DisableMarkdownRemoteImages {
		t.Fatal("sibling tab did not receive DisableMarkdownRemoteImages=true")
	}
	if len(*pages) != 3 {
		t.Fatalf("expected third web page after disable, got %d", len(*pages))
	}
	third := (*pages)[2]
	if third.config.Remote != nil {
		t.Fatal("reopened disabled web preview must not receive a Remote fetcher")
	}
	third.load()
	scrolls = sentOf[markdownPageScroll](third)
	if len(scrolls) == 0 || scrolls[len(scrolls)-1].Line != 12.5 {
		t.Fatalf("expected disabled web preview to preserve scroll line 12.5, got %+v", scrolls)
	}
	if _, _, err := webpreview.LoadResource(ctx, remoteRef, third.config.Remote); !errors.Is(err, webpreview.ErrNotLoaded) {
		t.Fatalf("re-disabled LoadResource(remote) = %v, want ErrNotLoaded", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected no additional HTTP hits after re-disable, got %d", got)
	}
}
