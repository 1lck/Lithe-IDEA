package main

import (
	"math"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestFrontMatterBOMCRLFUnclosedAndThematicBreak(t *testing.T) {
	bomDoc := utf8BOM + "---\r\ntitle: \"Guide\"\r\ntags:\r\n  - go\r\n  - viva\r\n---\r\n\r\n# Real Heading\r\n"
	fm := parseLeadingFrontMatter(bomDoc)
	if fm == nil {
		t.Fatal("expected closed BOM + CRLF front matter")
	}
	if len(fm.Entries) != 2 || fm.Entries[0].Key != "title" || fm.Entries[0].Value != "Guide" || fm.Entries[1].Value != "go, viva" {
		t.Fatalf("unexpected entries: %+v", fm.Entries)
	}
	if rest := bomDoc[fm.End:]; rest != "\r\n# Real Heading\r\n" {
		t.Fatalf("unexpected remainder: %q", rest)
	}

	if parseLeadingFrontMatter("---\ntitle: unclosed\n# Heading\n") != nil {
		t.Fatal("unclosed leading --- must not be treated as front matter")
	}
	if parseLeadingFrontMatter("# Heading\n\n---\ntitle: body\n---\n") != nil {
		t.Fatal("body thematic break must not be treated as front matter")
	}
}

func TestFrontMatterExcludedFromOutlineAndLineOffsetsPreserved(t *testing.T) {
	dir := t.TempDir()
	store, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{
		m:         &module{settings: store},
		lang:      i18n.English,
		rawSource: "---\ntitle: Meta\n---\n\n# Chapter 1\n",
		version:   1,
	}
	w.rebuildDocument()
	if len(w.headings) != 1 || w.headings[0].text != "Chapter 1" || w.headings[0].line != 5 {
		t.Fatalf("headings = %+v, want single Chapter 1 at line 5", w.headings)
	}
}

func TestInvalidYAMLFrontMatterFallsBackToFullMarkdownAndKeepsOutline(t *testing.T) {
	dir := t.TempDir()
	store, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name      string
		src       string
		wantFirst headingItem
		wantNext  headingItem
	}{
		{
			name:      "unclosed flow sequence in YAML",
			src:       "---\n# Introduction\n\ntitle: [unclosed\n---\n\n## Getting Started\n",
			wantFirst: headingItem{level: 1, text: "Introduction", line: 2},
			wantNext:  headingItem{level: 2, text: "Getting Started", line: 7},
		},
		{
			name:      "comment-only heading between horizontal rules",
			src:       "---\n# Introduction\n---\n\n## Getting Started\n",
			wantFirst: headingItem{level: 1, text: "Introduction", line: 2},
			wantNext:  headingItem{level: 2, text: "Getting Started", line: 5},
		},
		{
			name:      "non-mapping scalar between horizontal rules",
			src:       "---\n# Introduction\n\njust plain prose\n---\n\n## Getting Started\n",
			wantFirst: headingItem{level: 1, text: "Introduction", line: 2},
			wantNext:  headingItem{level: 2, text: "Getting Started", line: 7},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if fm := parseLeadingFrontMatter(tc.src); fm != nil {
				t.Fatalf("expected invalid/non-mapping YAML to be rejected, got %+v", fm)
			}
			w := &previewWindow{
				m:         &module{settings: store},
				lang:      i18n.English,
				rawSource: tc.src,
				version:   1,
			}
			w.rebuildDocument()
			if w.frontMatter != nil || w.fmOffset != 0 || w.fmLines != 0 || w.source != tc.src {
				t.Fatalf("expected full source rendered as Markdown: fm=%+v offset=%d lines=%d", w.frontMatter, w.fmOffset, w.fmLines)
			}
			if len(w.headings) != 2 {
				t.Fatalf("headings = %+v, want 2 headings (%q and %q)", w.headings, tc.wantFirst.text, tc.wantNext.text)
			}
			if w.headings[0].level != tc.wantFirst.level || w.headings[0].text != tc.wantFirst.text || w.headings[0].line != tc.wantFirst.line {
				t.Fatalf("headings[0] = %+v, want %+v", w.headings[0], tc.wantFirst)
			}
			if w.headings[1].level != tc.wantNext.level || w.headings[1].text != tc.wantNext.text || w.headings[1].line != tc.wantNext.line {
				t.Fatalf("headings[1] = %+v, want %+v", w.headings[1], tc.wantNext)
			}
		})
	}
}

func TestScanGitHubAlertsAllFiveKindsAndIgnoresFencesAndPlainQuotes(t *testing.T) {
	doc := "> [!NOTE]\n> One\n\n> [!tip]\n> Two\n\n> [!IMPORTANT]\n> Three\n\n> [!WARNING]\n> Four\n\n> [!CAUTION]\n> Five\n\n```md\n> [!WARNING]\n> Inside fence\n```\n\n> Plain quote\n> [!NOTE]\n> Mid-quote ignored\n"
	alerts := scanGitHubAlerts(doc, scanFenceBlocks(doc))
	if len(alerts) != 5 {
		t.Fatalf("got %d alerts, want 5: %+v", len(alerts), alerts)
	}
	want := []string{"note", "tip", "important", "warning", "caution"}
	for i, k := range want {
		if alerts[i].Kind != k {
			t.Fatalf("alert[%d] = %q, want %q", i, alerts[i].Kind, k)
		}
		light, _ := alertPalette(k, false)
		dark, _ := alertPalette(k, true)
		if light == dark {
			t.Fatalf("alert %q should have distinct light/dark accent colors", k)
		}
	}
}

func TestPreviewSwitchAcrossRootsResetsFrontMatter(t *testing.T) {
	w := &previewWindow{m: &module{settings: &settingsStore{}}, docID: "a", path: "README.md", scroll: 80, fmUserToggled: true, fmExpanded: true, contentsOpen: true}
	w.applySnapshot(&documentSnapshot{DocumentID: "b", Path: "README.md", Text: "---\ntitle: B\n---\n> [!TIP]\n> One\n\nText\n\n> [!NOTE]\n> Two\n"})
	if w.scroll != 0 || w.fmUserToggled || w.fmExpanded || w.contentsOpen {
		t.Fatal("inherited state from another root")
	}
	g := w.alertGroups
	if len(g) != 2 || g[0].kind != "tip" || g[1].kind != "note" || g[0].lastBlock >= g[1].firstBlock {
		t.Fatalf("alert groups: %+v", g)
	}
}

func TestGitHubAlertSplitAfterEmbed(t *testing.T) {
	// Expanding the embed shifts the rendered alert past its original byte range.
	const src = "![[screenshots/quick-start-overview.png]]\n\n> Ordinary\n\n> [!TIP]\n> Read on."
	w := &previewWindow{m: &module{settings: &settingsStore{}}, lang: i18n.English, rawSource: src}
	w.rebuildDocument()
	if len(w.alertGroups) != 1 {
		t.Fatalf("expected one alert after embed, got %+v", w.alertGroups)
	}
	g := w.alertGroups[0]
	spans := w.doc.Spans(&w.doc.Blocks[g.firstBlock])
	if len(spans) == 0 || spans[0].Text != "Tip" || spans[0].Style&alertStyle == 0 {
		t.Fatalf("alert title attached to wrong block: %+v", spans)
	}
}

func TestGitHubAlertAfterQuotedFenceExample(t *testing.T) {
	const src = "~~~md\r\n> ~~~\r\n\r\n> [!NOTE]\r\n> Example\r\n~~~\r\n\r\n> [!TIP]\r\n> Real"
	alerts := scanGitHubAlerts(src, scanFenceBlocks(src))
	if len(alerts) != 1 || alerts[0].Kind != "tip" {
		t.Fatalf("a quoted fence inside a sample must not close the outer fence: %+v", alerts)
	}
}

func TestGitHubAlertLiveAfterLongIntroduction(t *testing.T) {
	intro := strings.Repeat("Paragraph.\n\n", 12)
	src := intro + "> [!WARNING]\n> First paragraph\n>\n> Second paragraph\n\n> Ordinary quote"
	h := newTestHost(t)
	w := h.w
	w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "guide.md", Version: 1, Text: src})
	v := w.ensureSourceEditor()
	w.prepareLiveEditing(v)
	first := strings.Count(intro, "\n")
	for _, tc := range []struct {
		line int
		kind string
	}{{first, "warning"}, {first + 3, "warning"}, {first + 5, ""}} {
		if block := w.flowBlock(tc.line); block == nil || block.alert != tc.kind {
			t.Fatalf("line %d: expected %q styling, got %+v", tc.line, tc.kind, block)
		}
	}
	// A multi-paragraph paste must link the whole new range too.
	paste := "\n\n" + intro + "> [!TIP]\n> Pasted"
	if err := v.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: len(src), End: len(src)}, Text: paste}}); err != nil {
		t.Fatal(err)
	}
	id, _ := h.request("editor/applyEdits")
	h.reply(id, object{"documentID": "doc", "version": 2, "applied": true})
	h.dispatch()
	if block := w.flowBlock(v.TextSnapshot().LineCount() - 1); block == nil || block.alert != "tip" {
		t.Fatalf("pasted tip lost its styling: %+v", block)
	}
}

func TestGitHubAlertContrast(t *testing.T) {
	// WCAG relative luminance of sRGB after compositing the badge fill.
	luminance := func(c gfx.Color) float64 {
		linear := func(channel float32) float64 {
			v := float64(channel)
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(c.Red) + 0.7152*linear(c.Green) + 0.0722*linear(c.Blue)
	}
	for _, dark := range []bool{false, true} {
		editor := defaultPalette(dark).Editor
		for _, kind := range alertKindsOrder {
			accent, fill := alertPalette(kind, dark)
			for _, bg := range []gfx.Color{editor, fill.Over(editor)} {
				a, b := luminance(accent.Over(bg)), luminance(bg)
				if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < 4.5 {
					t.Errorf("%s (dark=%v) contrast %.2f on %+v, want at least 4.5", kind, dark, ratio, bg)
				}
			}
		}
	}
}

func TestGitHubAlertAfterFenceLikeTableCell(t *testing.T) {
	const src = "Name | Value\n--- | ---\n~~~ | example\n\n> ~~~go\n> x\n> ~~~\n\n> [!TIP]\n> Visible\n\n~~~md\n> [!WARNING]\n> Code\n~~~"
	w := &previewWindow{m: &module{settings: &settingsStore{}}, lang: i18n.English, rawSource: src}
	w.rebuildDocument()
	if len(w.alertGroups) != 1 || w.alertGroups[0].kind != "tip" || w.alerts[0].Start != strings.Index(src, "> [!TIP]") {
		t.Fatalf("a table cell changed the following alert: groups=%+v alerts=%+v", w.alertGroups, w.alerts)
	}
	if spans := w.doc.Spans(&w.doc.Blocks[w.alertGroups[0].firstBlock]); len(spans) == 0 || spans[0].Text != "Tip" {
		t.Fatalf("expected the actual alert title, got %+v", spans)
	}
}
