package main

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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
	alerts := scanGitHubAlerts(doc)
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
