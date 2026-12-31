//go:build vivahead

package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui/video"
)

func makeTestPNG(t testing.TB, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImagePasteModesAndSettingsValidation(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 29, 18, 5, 1, 0, time.UTC)

	// Default Obsidian mode saves next to the current Markdown file.
	obs, err := resolveImagePasteTarget(moduleSettings{}, root, "docs/guide.md", now)
	if err != nil {
		t.Fatal(err)
	}
	if obs.workspacePath != "docs/Pasted image 20261229180501.png" ||
		obs.markdownLink != "![Pasted image](Pasted%20image%2020261229180501.png)" {
		t.Fatalf("obsidian target = %+v", obs)
	}

	// Obsidian wikilink syntax option.
	wiki, err := resolveImagePasteTarget(moduleSettings{ImagePasteSyntax: imageSyntaxWikilink}, root, "docs/guide.md", now)
	if err != nil {
		t.Fatal(err)
	}
	if wiki.markdownLink != "![[Pasted image 20261229180501.png]]" {
		t.Fatalf("wikilink target = %+v", wiki)
	}

	// Custom workspace-relative folder.
	customWS, err := resolveImagePasteTarget(moduleSettings{
		ImagePasteMode: imagePasteModeCustom,
		ImagePasteDir:  "assets/images",
	}, root, "docs/guide.md", now)
	if err != nil {
		t.Fatal(err)
	}
	if customWS.workspacePath != "assets/images/image-20261229-180501.png" ||
		customWS.markdownLink != "![Pasted image](../assets/images/image-20261229-180501.png)" {
		t.Fatalf("custom workspace target = %+v", customWS)
	}

	// Custom document-relative folder with ${filename} placeholder.
	customDoc, err := resolveImagePasteTarget(moduleSettings{
		ImagePasteMode: imagePasteModeCustom,
		ImagePasteDir:  "./${filename}.assets",
	}, root, "docs/guide.md", now)
	if err != nil {
		t.Fatal(err)
	}
	if customDoc.workspacePath != "docs/guide.assets/image-20261229-180501.png" ||
		customDoc.markdownLink != "![Pasted image](guide.assets/image-20261229-180501.png)" {
		t.Fatalf("custom doc target = %+v", customDoc)
	}

	// Reject traversal or absolute paths.
	for _, bad := range []string{"../outside", "/etc/images", "a/../../b"} {
		if _, err := validateImagePasteDir(bad); err == nil {
			t.Errorf("accepted invalid dir %q", bad)
		}
	}
}

func TestClipboardImagePasteWritesFileAndRespectsToggle(t *testing.T) {
	root := t.TempDir()
	pngData := makeTestPNG(t, 24, 24, color.RGBA{0x35, 0x74, 0xd4, 0xff})
	now := time.Date(2026, 12, 29, 18, 10, 0, 0, time.UTC)

	h, s := openLiveEditor(t, "# Note\n\n")
	w := h.w
	w.rootPath = root
	w.path = "docs/note.md"
	w.nowFunc = func() time.Time { return now }
	w.clipboardImage = func() ([]byte, error) { return pngData, nil }

	// Disabled toggle must skip clipboard image paste.
	if err := w.m.settings.update(func(s *moduleSettings) { s.DisableImagePaste = true }); err != nil {
		t.Fatal(err)
	}
	if w.tryPasteClipboardImage() {
		t.Fatal("pasted image while DisableImagePaste was true")
	}

	// Enable paste and trigger.
	if err := w.m.settings.update(func(s *moduleSettings) { s.DisableImagePaste = false }); err != nil {
		t.Fatal(err)
	}
	end := w.sourceView.TextSnapshot().Len()
	w.sourceView.SetSelection(end, end)
	if !w.tryPasteClipboardImage() {
		t.Fatal("tryPasteClipboardImage returned false")
	}
	h.dispatch()
	h.acceptEdit()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	wantFile := filepath.Join(root, "docs", "Pasted image 20261229181000.png")
	if _, err := os.Stat(wantFile); err != nil {
		t.Fatalf("saved image missing at %s: %v", wantFile, err)
	}
	if !strings.Contains(w.draftText(), "![Pasted image](Pasted%20image%2020261229181000.png)") {
		t.Fatalf("inserted markdown = %q", w.draftText())
	}
}

func TestRemoteImagesSVGBadgesHTMLAndVideoCards(t *testing.T) {
	const readmeHeader = `<div align="center">
  <img src="https://example.test/icon.png" width="112" alt="Lithe icon">
  <h1>Lithe</h1>
  <p><a href="./README.zh-CN.md"><strong>简体中文</strong></a> · <a href="#benchmarks">Benchmarks</a></p>
  <p>
    <img src="https://img.shields.io/badge/macOS-13%2B-111827?style=flat" alt="macOS 13+">
    <img src="https://img.shields.io/badge/Windows-x64-0078D4?style=flat" alt="Windows x64">
  </p>
</div>

https://github.com/user-attachments/assets/17e2325b-afed-4bbb-9926-a962f777269b

<video src="./demo.mp4" controls></video>

## Benchmarks
`
	pngData := makeTestPNG(t, 256, 256, color.RGBA{0x35, 0x74, 0xd4, 0xff})
	svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="20"><rect width="50" height="20" fill="#555"/><rect x="50" width="50" height="20" fill="#0078D4"/><text>Windows</text><text>x64</text></svg>`)

	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DefaultViewMode = string(modeSplit)
	posted := make(chan func(), 16)
	w := &previewWindow{
		m:      &module{settings: store},
		wakes:  new(app.Invalidator),
		lang:   i18n.Chinese,
		postUI: func(fn func()) { posted <- fn },
		fetchRemoteImage: func(rawURL string) ([]byte, string, error) {
			if strings.HasSuffix(rawURL, ".png") {
				return pngData, "image/png", nil
			}
			return svgData, "image/svg+xml", nil
		},
	}
	w.initHandlers()
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "README.md", Version: 1, Text: readmeHeader})

	// Check image width extraction, relative link preservation, and video detection.
	if w.imageWidths["https://example.test/icon.png"] != 112 {
		t.Fatalf("imageWidths = %+v", w.imageWidths)
	}
	if len(w.videos) != 2 || !w.videos[0].isGitHub || !w.videos[1].local || w.videos[1].src != "./demo.mp4" {
		t.Fatalf("videos = %+v", w.videos)
	}
	if w.videos[0].docBlockIdx < 0 || w.videos[1].docBlockIdx < 0 {
		t.Fatalf("videos were not bound to doc blocks: %+v", w.videos)
	}
	foundRelLink := false
	for i := range w.doc.Blocks {
		for _, sp := range w.doc.Spans(&w.doc.Blocks[i]) {
			if sp.Link == "./README.zh-CN.md" {
				foundRelLink = true
			}
		}
	}
	if !foundRelLink {
		t.Fatal("relative HTML link ./README.zh-CN.md was not preserved")
	}

	cfg := w.config()
	cfg.Width, cfg.Height = 1120, 720
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	// Drain all 3 remote image fetches (1 PNG + 2 SVG badges).
	for range 3 {
		drainPostedUI(t, posted)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	// Run one more frame so inline video players mount at the laid-out positions.
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	iconBmp := w.images["https://example.test/icon.png"]
	if iconBmp == nil || iconBmp.Width != 112 || iconBmp.Height != 112 {
		t.Fatalf("downscaled remote PNG = %+v, want 112x112", iconBmp)
	}
	if iconBmp.Stride != 224*4 {
		t.Errorf("112pt image discarded source detail: stride %d", iconBmp.Stride)
	}
	badgeBmp := w.images["https://img.shields.io/badge/Windows-x64-0078D4?style=flat"]
	if badgeBmp == nil || badgeBmp.Width <= 0 || badgeBmp.Height <= 0 {
		t.Fatalf("SVG badge bitmap = %+v", badgeBmp)
	}
	if !session.HasText(tr(w.lang, "video.githubLabel")) {
		t.Fatalf("inline video player missing in rendered UI: %v", session.Texts())
	}

	// Verify DisableRemoteImages blocks remote fetches.
	if err := store.update(func(s *moduleSettings) { s.DisableRemoteImages = true }); err != nil {
		t.Fatal(err)
	}
	w.resetImages()
	if _, ok := w.previewImage("https://example.test/icon.png"); ok || len(w.images) != 0 {
		t.Fatal("remote image loaded while DisableRemoteImages was true")
	}

	// Capture optional README visual QA screenshot when requested.
	if outDir := os.Getenv("LITHE_MD_VISUAL_OUT"); outDir != "" {
		_ = store.update(func(s *moduleSettings) { s.DisableRemoteImages = false })
		w.resetImages()
		_ = session.Frame()
		for range 3 {
			drainPostedUI(t, posted)
		}
		_ = session.Frame()
		_ = session.Frame()
		if err := session.Screenshot(filepath.Join(outDir, "readme-html-media-dark.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func makeTestAnimatedGIF(t testing.TB) []byte {
	t.Helper()
	pal := color.Palette{
		color.RGBA{0x1e, 0x29, 0x3b, 0xff},
		color.RGBA{0x38, 0xbd, 0xf8, 0xff},
		color.RGBA{0x81, 0x8c, 0xf8, 0xff},
	}
	mkFrame := func(bg, fg uint8) *image.Paletted {
		img := image.NewPaletted(image.Rect(0, 0, 160, 90), pal)
		for y := 0; y < 90; y++ {
			for x := 0; x < 160; x++ {
				if x >= 30 && x < 130 && y >= 20 && y < 70 {
					img.SetColorIndex(x, y, fg)
				} else {
					img.SetColorIndex(x, y, bg)
				}
			}
		}
		return img
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image:     []*image.Paletted{mkFrame(0, 1), mkFrame(0, 2)},
		Delay:     []int{50, 50},
		LoopCount: 0,
	}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInlineMiniVideoPlayerControlsInLiveAndSplitModes(t *testing.T) {
	gifBytes := makeTestAnimatedGIF(t)
	doc := "# Demo Video\n\nIntro paragraph.\n\nhttps://github.com/user-attachments/assets/17e2325b-afed-4bbb-9926-a962f777269b\n\nAfter video.\n"

	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store.data.DefaultViewMode = string(modePreview)
	posted := make(chan func(), 16)
	openedCount := 0
	w := &previewWindow{
		m:      &module{settings: store},
		wakes:  new(app.Invalidator),
		lang:   i18n.Chinese,
		postUI: func(fn func()) { posted <- fn },
		openVideo: func(vb videoBlock) (*video.Player, error) {
			openedCount++
			dec, err := video.NewGIFDecoder(gifBytes)
			if err != nil {
				return nil, err
			}
			return video.NewDecoder(dec), nil
		},
	}
	w.initHandlers()
	w.applySnapshot(&documentSnapshot{DocumentID: "vid-doc", Path: "README.md", Version: 1, Text: doc})
	defer w.closeVideoPlayers()

	cfg := w.config()
	cfg.Width, cfg.Height = 960, 640
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	// Frame 1 paints live DocBlocks; Frame 2 mounts inline video players.
	for range 3 {
		if err := session.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	if !session.HasText(tr(w.lang, "video.githubLabel")) {
		t.Fatalf("inline video player missing in live preview: %v", session.Texts())
	}
	if !session.HasText("1x") {
		t.Fatalf("inline video speed control missing: %v", session.Texts())
	}

	// Click Play button on the inline mini player.
	if err := session.ClickLabel(tr(w.lang, "video.play")); err != nil {
		t.Fatalf("click play: %v", err)
	}
	drainPostedUI(t, posted)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if openedCount != 1 {
		t.Fatalf("openedCount = %d, want 1", openedCount)
	}
	slot := w.videoPlayers[w.videos[0].key]
	if slot == nil || slot.player == nil || !slot.player.Playing() {
		t.Fatalf("expected active playing video slot, got %+v", slot)
	}

	// Toggle mute, cycle speed (1x -> 1.25x), and toggle loop.
	if err := session.ClickLabel(tr(w.lang, "video.mute")); err != nil {
		t.Fatalf("click mute: %v", err)
	}
	if !slot.muted {
		t.Fatal("expected slot.muted == true")
	}
	if err := session.ClickLabel(tr(w.lang, "video.speed")); err != nil {
		t.Fatalf("click speed: %v", err)
	}
	if slot.rate != 1.25 {
		t.Fatalf("slot.rate = %v, want 1.25", slot.rate)
	}
	if err := session.ClickLabel(tr(w.lang, "video.loop")); err != nil {
		t.Fatalf("click loop: %v", err)
	}
	if !slot.loop {
		t.Fatal("expected slot.loop == true")
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if !session.HasText("1.25x") || !session.HasText(tr(w.lang, "video.soundOff")) {
		t.Fatalf("updated controls missing in frame: %v", session.Texts())
	}

	if outDir := os.Getenv("LITHE_MD_VISUAL_OUT"); outDir != "" {
		if err := session.Screenshot(filepath.Join(outDir, "readme-live-video-dark.png")); err != nil {
			t.Fatal(err)
		}
	}

	// Pause via control bar and verify player stops.
	if err := session.ClickLabel(tr(w.lang, "video.pause")); err != nil {
		t.Fatalf("click pause: %v", err)
	}
	if slot.player.Playing() {
		t.Fatal("expected player to pause after clicking pause")
	}

	// Switch to Split Preview and verify the same inline mini player persists in-place.
	w.switchViewMode(modeSplit)
	for range 3 {
		if err := session.Frame(); err != nil {
			t.Fatal(err)
		}
	}
	if !session.HasText(tr(w.lang, "video.githubLabel")) || !session.HasText("1.25x") {
		t.Fatalf("inline video player missing after switching to split mode: %v", session.Texts())
	}
}

func TestSettingsViewIncludesMediaControls(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &module{settings: store}
	raw, err := json.Marshal(m.settingsNodes(i18n.Chinese, nil))
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, want := range []string{settingImagePaste, settingImagePasteMode, settingImageSyntax, settingRemoteImages} {
		if !strings.Contains(got, want) {
			t.Errorf("settings view missing %q", want)
		}
	}
}

func TestWorkspaceLinksKeepDestinationsSeparateFromTitles(t *testing.T) {
	if got := workspaceLinkDestination("guide.md (details)"); got != "guide.md" {
		t.Fatalf("parenthesized title changed the path to %q", got)
	}
	w := &previewWindow{rootID: "workspace", path: "docs/index.md"}
	for _, tc := range []struct{ raw, want string }{
		{`[Guide](guide.md "Read me")`, "guide.md"},
		{`[Guide](guide.md (Details))`, "guide.md"},
		{`[Guide](guide.md "Details ) here")`, "guide.md"},
		{`[Guide](guide.md 'Details ( here')`, "guide.md"},
		{`[Guide](guide.md "Quote \" and ) here")`, "guide.md"},
		{`[Guide](https://example.org/guide "Details ) here")`, "https://example.org/guide"},
		{`[Guide](<a%20b.md> 'Details')`, "a%20b.md"},
		{`[Guide](#intro "Introduction")`, "#intro"},
		{`[Guide](guide(v2).md#intro)`, "guide(v2).md#intro"},

		{`[Guide](<folder with spaces/guide.md>)`, "folder with spaces/guide.md"},
		{`[Guide](folder with spaces/guide.md)`, "folder with spaces/guide.md"},
		{`[Guide](../../escape.md "Outside")`, ""},
		{`[Guide](https://example.org "Offsite")`, "https://example.org"},
	} {
		var doc markdown.Document
		doc.Parse(tc.raw)
		w.restoreWorkspaceLinks(&doc, tc.raw)
		if len(doc.Blocks) != 1 {
			t.Fatalf("unexpected block count for %q", tc.raw)
		}
		spans := doc.Spans(&doc.Blocks[0])
		if len(spans) != 1 || spans[0].Text != "Guide" || spans[0].Link != tc.want {
			t.Errorf("%s produced %+v, want destination %q", tc.raw, spans, tc.want)
		}
	}
}
