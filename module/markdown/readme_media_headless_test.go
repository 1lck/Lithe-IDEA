//go:build vivahead

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/markdown"
)

func TestReadmeHTMLInLiveEditor(t *testing.T) {
	const source = `# Guide

<div align="center">
  <img src="https://example.org/icon.png" width="112">

  <h1>Studio</h1>

  <p>Links</p>
</div>

<details>
<summary>More screenshots</summary>

Some text

</details>

<a id="getting-started"></a>

## Setup

` + "```html\n</details>\n```"
	h := newTestHost(t)
	w := h.w
	w.m.settings.data.DisableRemoteImages = true
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: source})
	s := openHeadlessWindow(t, w, 1000, 760)
	checkLayout(t, s.Frame())
	checkLayout(t, s.Frame())
	for _, line := range []int{15, 17} {
		if !w.sourceView.DocBlockRendered(line) {
			t.Errorf("HTML-only line %d is showing source", line)
		}
	}
	if !s.HasText("More screenshots") || !s.HasText("Some text") || !s.HasText("Setup") || strings.Count(strings.Join(s.Texts(), " "), "</details>") != 1 || s.HasText(`<a id="getting-started"></a>`) {
		t.Errorf("missing summary, contents or literal sample: %v", s.Texts())
	}
	if w.htmlBlockAlign(5) != markdown.AlignCenter || w.htmlBlockAlign(7) != markdown.AlignCenter || w.htmlBlockAlign(13) != markdown.AlignLeft {
		t.Error("alignment did not follow the div")
	}
	w.jumpAnchor("getting-started")
	_, at := w.sourceView.Selection()
	if line := w.sourceView.TextSnapshot().LineOf(at); line != 19 {
		t.Errorf("anchor jumped to line %d", line)
	}
	if w.draftText() != source {
		t.Fatal("preview changed the Markdown source")
	}
}

func TestReadmePictureInTable(t *testing.T) {
	const source = `# Sponsors

<table><tr><td align="center"><a href="https://example.org"><picture>
 <source media="(prefers-color-scheme: dark)" srcset="dark.png">
 <source media="(prefers-color-scheme: light)" srcset="light.png">
 <img width="64" alt="Logo" src="fallback.png">
 </picture></a></td><td>正文</td></tr></table>`
	h := newTestHost(t)
	w := h.w
	w.rootID = "root"
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: source})
	s := openHeadlessWindow(t, w, 960, 500)
	for _, theme := range []struct {
		appearance app.Appearance
		name       string
	}{{app.AppearanceLight, "light.png"}, {app.AppearanceDark, "dark.png"}} {
		s.SetSystemAppearance(theme.appearance)
		checkLayout(t, s.Frame())
		checkLayout(t, s.Frame())
		if strings.Contains(strings.Join(s.Texts(), " "), "<picture") {
			t.Errorf("raw markup: %q", s.Texts())
		}
		id, params := h.request("workspace/readFile")
		if got := params["resource"].(object)["path"]; got != theme.name {
			t.Fatalf("picture selected %q, want %q", got, theme.name)
		}
		h.reply(id, object{"base64": makeTestPNG(t, 160, 160, color.RGBA{25, 35, 45, 255})})
		h.dispatch()
		checkLayout(t, s.Frame())
		if img := w.images[theme.name]; img == nil || img.Width != 64 {
			t.Fatalf("picture lost img width")
		}
	}
	cells := w.doc.Cells(&w.doc.Blocks[1])
	spans := w.doc.CellSpans(cells[0])
	if len(spans) != 1 || spans[0].Text != "Logo" || spans[0].Link != "https://example.org" {
		t.Fatalf("picture cell spans = %+v", spans)
	}
}

func TestReadmeSVGGeometryAndEmbeddedAvatar(t *testing.T) {
	png := makeTestPNG(t, 8, 8, color.RGBA{215, 47, 80, 255})
	const prefix = `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="80"><title>Contributors</title><clipPath id="clip"><circle cx="40" cy="40" r="30"/></clipPath><image width="80" height="80" clip-path="url(#clip)" href="data:image/png;base64,`
	data := prefix + base64.StdEncoding.EncodeToString(png) + `"/><title>Author</title></svg>`
	bmp := decodeImageBytes([]byte(data), 0)
	if bmp.Width != 160 || bmp.Height != 80 || bmp.Stride != 320*4 {
		t.Fatalf("SVG is %dx%d stride %d", bmp.Width, bmp.Height, bmp.Stride)
	}
	pixel := func(x, y int) []byte { i := y*bmp.Stride + x*4; return bmp.Pix[i : i+4] }
	if pixel(16, 16)[3] != 0 || pixel(220, 80)[3] != 0 || !bytes.Equal(pixel(80, 80), []byte{80, 47, 215, 255}) {
		t.Fatal("embedded avatar or clip lost")
	}
}

func TestReadmeLargeImages(t *testing.T) {
	data := makeTestPNG(t, 3840, 2174, color.RGBA{210, 83, 56, 255})
	h := newTestHost(t)
	w := h.w
	w.rootID, w.rootPath, w.path = "root", t.TempDir(), "guide.md"
	if err := os.WriteFile(filepath.Join(w.rootPath, "large.png"), data, 0600); err != nil {
		t.Fatal(err)
	}
	w.previewImage("large.png")
	id, _ := h.request("workspace/readFile")
	h.reply(id, object{"isTruncated": true, "base64": data[:100]})
	h.dispatch()
	bmp, ok := w.previewImage("large.png")
	if !ok || bmp.Width == 0 {
		t.Fatal("local preview lost a file larger than the workspace read limit")
	}
	if bmp.Width < 1024 || bmp.Width*bmp.Height > maxImagePixels {
		t.Fatalf("4K screenshot preview is %dx%d", bmp.Width, bmp.Height)
	}
	// The README has seven full-width screenshots plus about 19 MiB of
	// badges, banners, QR codes and contributor avatars in the same tab.
	if 7*len(bmp.Pix)+(19<<20) > maxImageBytes {
		t.Fatalf("screenshot previews crowd out the remaining images: %d bytes each", len(bmp.Pix))
	}
}

func TestMarkdownImagePasteEvents(t *testing.T) {
	png := makeTestPNG(t, 24, 24, color.RGBA{55, 88, 121, 255})
	h, s := openLiveEditor(t, "# Guide\n\nReplace")
	w := h.w
	w.rootPath = t.TempDir()
	w.nowFunc = func() time.Time { return time.Date(2026, 12, 29, 18, 10, 0, 0, time.UTC) }
	v := w.sourceView
	v.SetSelection(len("# Guide\n\n"), len(w.draftText()))
	checkLayout(t, s.Frame())
	checkLayout(t, s.Driver().SetClipboardImage(png))
	original := filepath.Join(w.rootPath, "Pasted image 20261229181000.png")
	if err := os.WriteFile(original, []byte("prior"), 0600); err != nil {
		t.Fatal(err)
	}
	input := w.sourceInput.Text(app.TextInputContext{ID: s.Snapshot().Focused})
	if input == nil {
		t.Fatal("missing editor input")
	}
	state, err := input.OnEvent(app.TextEvent{Kind: app.TextPasteNoText})
	if err != nil || !state.Redraw {
		t.Fatalf("paste was ignored: %+v %v", state, err)
	}
	h.dispatch()
	h.acceptEdit()
	if got := w.draftText(); got != "# Guide\n\n![Pasted image](Pasted%20image%2020261229181000-1.png)" {
		t.Fatalf("after image paste: %q", got)
	}
	if got, err := os.ReadFile(original); err != nil || string(got) != "prior" {
		t.Fatal("existing image overwritten")
	}
	external := filepath.Join(t.TempDir(), "新 图.png")
	if err := os.WriteFile(external, png, 0600); err != nil {
		t.Fatal(err)
	}
	s.Driver().SetClipboardFiles([]string{external})
	primary := "ctrl+"
	if runtime.GOOS == "darwin" {
		primary = "cmd+"
	}
	checkLayout(t, s.Keys(primary+"v"))
	h.dispatch()
	h.acceptEdit()
	if got := w.draftText(); !strings.HasSuffix(got, "![新 图](%E6%96%B0%20%E5%9B%BE.png)") {
		t.Fatalf("after file paste: %q", got)
	}
	if got, err := os.ReadFile(filepath.Join(w.rootPath, "新 图.png")); err != nil || !bytes.Equal(got, png) {
		t.Fatal("copied file not saved")
	}
}

func TestReadmeOpeningLogo(t *testing.T) {
	const source = `<div align="center">
  <img src="logo.png" width="112">

  <h1>App</h1>
</div>`
	h, s := openLiveEditor(t, source)
	id, _ := h.request("workspace/readFile")
	h.reply(id, object{"base64": makeTestPNG(t, 128, 128, color.RGBA{0, 0, 0, 255})})
	h.dispatch()
	checkLayout(t, s.Frame())
	if !h.w.sourceView.DocBlockRendered(0) || strings.Contains(strings.Join(s.Texts(), " "), "<img") {
		t.Fatalf("opening logo is showing source: %v", s.Texts())
	}
}

func TestReadmeSVGBadgeText(t *testing.T) {
	const source = `<svg xmlns="http://www.w3.org/2000/svg" width="180" height="25"><foreignObject x="0" y="0" width="180" height="25" style="text-align:center;color:#cc0044;font-size:14px;line-height:1.5"><div xmlns="http://www.w3.org/1999/xhtml">App v1.0</div></foreignObject></svg>`
	raw, err := json.Marshal(object{"text": source})
	if err != nil {
		t.Fatal(err)
	}
	bmp := decodeImage(raw, "", "logo.svg", 0)
	if bmp.Width != 180 || bmp.Height != 25 {
		t.Fatalf("local svg dimensions %d x %d", bmp.Width, bmp.Height)
	}
	var ink int
	for i := 3; i < len(bmp.Pix); i += 4 {
		if bmp.Pix[i] > 128 {
			if x := i % bmp.Stride / 4; x < 90 || x > 270 || bmp.Pix[i-1] <= bmp.Pix[i-3] {
				t.Fatal("wrong text position or color")
			}
			ink++
		}
	}
	if ink < 40 {
		t.Fatal("badge label is empty")
	}
	if _, ok := svgResources().ResolveString("https://example.org/other.png"); ok {
		t.Fatal("external SVG resource enabled")
	}
}

func TestReadmeLoadsBeyondFirstFrame(t *testing.T) {
	h := newTestHost(t)
	w := h.w
	w.rootID, w.path = "root", "guide.md"
	png := makeTestPNG(t, 16, 16, color.RGBA{0, 0, 0, 255})
	w.fetchRemoteImage = func(string) ([]byte, string, error) { return png, "image/png", nil }
	const count = maxConcurrentImages + 3
	for i := range count {
		w.previewImage(fmt.Sprintf("https://example.org/%d.png", i))
	}
	w.previewImage("logo.png")
	if w.imageStates["logo.png"] != imgStateLoading {
		t.Fatal("local file waiting for remote badges")
	}
	id, _ := h.request("workspace/readFile")
	h.reply(id, object{"base64": png})
	for i := 0; i < count+1 && w.loadingImages != 0; i++ {
		h.dispatch()
	}
	if w.loadingImages != 0 || len(w.images) != count+1 {
		t.Fatalf("pending=%d cache=%d", w.loadingImages, len(w.images))
	}
	for name, bmp := range w.images {
		if bmp.Width != 16 {
			t.Errorf("image %q never loaded", name)
		}
	}
}

func TestMarkdownImagePasteWhileTyping(t *testing.T) {
	h, s := openLiveEditor(t, "Hello ")
	w := h.w
	w.rootPath = t.TempDir()
	w.sourceView.SetSelection(6, 6)
	png := makeTestPNG(t, 12, 12, color.RGBA{0, 0, 0, 255})
	checkLayout(t, s.Driver().SetClipboardImage(png))
	if !w.tryPasteClipboardImage() {
		t.Fatal("image paste ignored")
	}
	checkLayout(t, s.Type("more"))
	h.dispatch()
	h.acceptEdit()
	if got := w.draftText(); !strings.HasPrefix(got, "Hello ![Pasted image](") || !strings.HasSuffix(got, ".png)more") {
		t.Fatalf("typing overtook image: %q", got)
	}
	h.acceptEdit()
	if _, at := w.sourceView.Selection(); at != len(w.draftText()) {
		t.Fatal("paste moved caret away from text")
	}
}

func TestReadmePictureLiteralAndFallback(t *testing.T) {
	const markup = `<picture><source media="(prefers-color-scheme: light)" srcset="bad.png"><img src="ok.png" width="80"></picture>`
	literal := "`" + markup + "`"
	if got := preprocessRichMarkdown(literal); got != literal {
		t.Fatalf("inline code rewritten: %s", got)
	}
	body := "~~~\n" + markup + "\n~~~\n\n" + strings.Replace(markup, "<img ", "<img\n", 1) + "\n\n## Next"
	processed := preprocessRichMarkdown(body)
	if !strings.HasPrefix(processed, "~~~\n"+markup+"\n~~~") || strings.Count(processed, "\n") != strings.Count(body, "\n") {
		t.Fatalf("source lines changed: %q", processed)
	}
	h := newTestHost(t)
	w := h.w
	w.rootID, w.path = "root", "docs/guide.md"
	w.setSource(body)
	spans := w.doc.Spans(&w.doc.Blocks[1])
	if len(spans) != 1 || !strings.HasPrefix(spans[0].Image, pictureScheme) || w.headings[0].line != strings.Count(body, "\n")+1 {
		t.Fatalf("picture spans=%v headings=%v", spans, w.headings)
	}
	w.previewImage(spans[0].Image)
	id, _ := h.request("workspace/readFile")
	h.reply(id, object{"base64": []byte("corrupt image")})
	h.dispatch()
	w.previewImage(spans[0].Image)
	id, params := h.request("workspace/readFile")
	if params["resource"].(object)["path"] != "docs/ok.png" {
		t.Fatal("missing img fallback")
	}
	h.reply(id, object{"base64": makeTestPNG(t, 128, 128, color.RGBA{0, 0, 0, 255})})
	h.dispatch()
	if bmp, ok := w.previewImage(spans[0].Image); !ok || bmp.Width != 80 {
		t.Fatalf("fallback width=%d loaded=%v", bmp.Width, ok)
	}
}

func TestMarkdownImagePasteSequence(t *testing.T) {
	h, s := openLiveEditor(t, "before")
	w := h.w
	w.rootPath, w.path = t.TempDir(), "docs/guide.md"
	w.m.settings.data.ImagePasteMode = imagePasteModeCustom
	w.m.settings.data.ImagePasteSyntax = imageSyntaxWikilink
	w.nowFunc = func() time.Time { return time.Date(2026, 12, 29, 18, 10, 0, 0, time.UTC) }
	w.sourceView.SetSelection(0, 6)
	for _, c := range []color.RGBA{{255, 0, 0, 255}, {0, 0, 255, 255}} {
		checkLayout(t, s.Driver().SetClipboardImage(makeTestPNG(t, 24, 24, c)))
		if !w.tryPasteClipboardImage() {
			t.Fatal("missing paste")
		}
	}
	h.dispatch()
	h.dispatch()
	h.acceptEdit()
	h.acceptEdit()
	if got := w.draftText(); got != "![[../assets/image-20261229-181000.png]]![[../assets/image-20261229-181000-1.png]]" {
		t.Fatalf("paste order or paths: %q", got)
	}
	checkLayout(t, s.Frame())
	if !w.sourceView.DocBlockRendered(0) || strings.Contains(strings.Join(s.Texts(), " "), "![[") {
		t.Fatalf("pasted wiki images showing source: %v", s.Texts())
	}
}
