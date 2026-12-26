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
		lang:      i18n.LanguageEnglish,
		rawSource: "---\ntitle: Meta\n---\n\n# Chapter 1\n",
		version:   1,
	}
	w.rebuildDocument()
	if len(w.headings) != 1 || w.headings[0].text != "Chapter 1" || w.headings[0].line != 5 {
		t.Fatalf("headings = %+v, want single Chapter 1 at line 5", w.headings)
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
