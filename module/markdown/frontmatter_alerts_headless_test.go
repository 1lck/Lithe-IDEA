//go:build vivahead

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestFrontMatterAndGitHubAlerts(t *testing.T) {
	const doc = "---\n# Metadata\ntitle: Release notes\nstatus: Draft\ntags: [CLI,API]\n---\n# Publishing\n\n" +
		"> [!NOTE]\n> Builds run on every commit.\n\n> [!tip]\n> Reuse the build cache.\n\n" +
		"> [!IMPORTANT]\n> Review the changelog.\n\n> [!WARNING]\n> Check the target branch.\n\n" +
		"> [!CAUTION]\n> Published versions cannot be replaced.\n"
	src := utf8BOM + strings.ReplaceAll(doc, "\n", "\r\n")
	for _, tc := range []struct {
		name     string
		mode     viewMode
		lang     i18n.Language
		theme    app.Appearance
		expanded bool
		readOnly bool
	}{
		{"live-light-en", modePreview, i18n.English, app.AppearanceLight, false, false},
		{"live-dark-zh", modePreview, i18n.Chinese, app.AppearanceDark, true, true},
		{"split-light-en", modeSplit, i18n.English, app.AppearanceLight, true, false},
		{"split-dark-zh", modeSplit, i18n.Chinese, app.AppearanceDark, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &settingsStore{data: moduleSettings{DefaultViewMode: string(tc.mode), FrontMatterExpanded: tc.expanded}}
				w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: tc.lang}
				w.initHandlers()
				t.Cleanup(w.close)
				w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "release.md", Text: src, ReadOnly: tc.readOnly})
				s := openHeadlessWindow(t, w, 1100, 760)
				s.SetSystemAppearance(tc.theme)
				check := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				synctest.Wait()
				check(s.Frame())
				if w.mode != tc.mode || w.sourceView == nil {
					t.Fatalf("expected %s editor, got %s", tc.mode, w.mode)
				}
				if len(w.headings) != 1 || w.headings[0].text != "Publishing" || w.headings[0].line != 7 {
					t.Fatalf("outline with BOM and CRLF: %+v", w.headings)
				}
				if tc.mode == modePreview && w.sourceView.HiddenPrefixLines() != 6 {
					t.Fatal("raw YAML shown alongside the front matter card")
				}
				for _, kind := range alertKindsOrder {
					if !s.HasText(alertDisplayLabel(tc.lang, kind)) {
						t.Fatalf("missing %s title in %s: %v", kind, tc.mode, s.Texts())
					}
				}
				if dir := os.Getenv("LITHE_MD_VISUAL_OUT"); dir != "" {
					check(os.MkdirAll(dir, 0o755))
					check(s.Advance(300 * time.Millisecond))
					check(s.Screenshot(filepath.Join(dir, "issue-3330-"+tc.name+".png")))
				}
				for _, expanded := range []bool{tc.expanded, !tc.expanded} {
					// Only the expanded card formats the third property as a list.
					if !s.HasText(tr(tc.lang, "fm.title")) || s.HasText("CLI, API") != expanded {
						t.Fatalf("expected expanded=%v: %v", expanded, s.Texts())
					}
					if s.HasText(tr(tc.lang, "fm.editSource")) != (expanded && !tc.readOnly) {
						t.Fatalf("unexpected source editing controls: %v", s.Texts())
					}
					action := "fm.expand"
					if expanded {
						action = "fm.collapse"
					}
					check(s.ClickLabel(tr(tc.lang, action)))
					check(s.Frame())
				}
				if w.fmExpanded != tc.expanded {
					t.Fatal("second click did not restore the initial card state")
				}
				if w.sourceView.TextSnapshot().String() != src || len(w.edits) != 0 {
					t.Fatal("toggling front matter modified the source")
				}

				// An invalid replacement must also clear the previous card and hidden lines.
				const invalid = "---\n# Introduction\ntitle: [unclosed\n---\n\n> Plain quote\n>\n> [!NOTE]\n\n~~~\n> [!TIP]\n~~~"
				w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "release.md", Text: invalid, ReadOnly: tc.readOnly})
				check(s.Frame())
				if w.sourceView.HiddenPrefixLines() != 0 || s.HasText(tr(tc.lang, "fm.title")) ||
					len(w.headings) != 1 || w.headings[0].text != "Introduction" || w.headings[0].line != 2 {
					t.Fatalf("invalid YAML hid Markdown: headings=%+v texts=%v", w.headings, s.Texts())
				}
				if s.HasText(alertDisplayLabel(tc.lang, "note")) || s.HasText(alertDisplayLabel(tc.lang, "tip")) {
					t.Fatalf("ordinary quote or code example rendered as an alert: %v", s.Texts())
				}
			})
		})
	}
}

// pickAlertKind chooses a kind from the menu the alert badge has just opened.
func pickAlertKind(t *testing.T, h *testHost, s *headless.Session, kind string) {
	t.Helper()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel(alertDisplayLabel(h.w.lang, kind)); err != nil {
		t.Fatalf("alert menu does not offer %q: %v", kind, err)
	}
	h.acceptEdit()
}

func TestGitHubAlertBadgeIgnoresQuoteContinuation(t *testing.T) {
	const doc = "# Heading\n\n> Plain quote\n>\n> [!NOTE]\n> Still plain\n\n> [!TIP]\n> Advice"
	h, s := openLiveEditor(t, doc)
	w := h.w
	label := tr(w.lang, "alert.changeKind")
	hoverLine(t, h, s, 4)
	if !w.gutter.hoverValid || w.gutter.hoverLine != 4 {
		t.Fatalf("pointer did not reach the continuation: %+v", w.gutter)
	}
	if s.HasText(alertDisplayLabel(w.lang, "note")) || s.ClickLabel(label) == nil {
		t.Fatal("ordinary quote continuation exposed an alert action")
	}
	hoverLine(t, h, s, 7)
	if err := s.ClickLabel(label); err != nil {
		t.Fatalf("missing alert action at the start of a quote: %v", err)
	}
	pickAlertKind(t, h, s, "important")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if got := w.draftText(); got != strings.Replace(doc, "[!TIP]", "[!IMPORTANT]", 1) {
		t.Fatalf("changed the wrong quote: %q", got)
	}
}

func TestGitHubAlertAfterListOrTable(t *testing.T) {
	for _, tc := range []struct {
		name, before string
		alerts       int
	}{
		{"ordered list", "> Ordinary quote\n1. New item", 1},
		{"table", "> Ordinary quote\na | b\n--- | ---\none | two", 1},
		{"alerts separated by table", "> [!NOTE]\n> Intro\na | b\n--- | ---\none | two", 2},
		{"paragraph after quoted code", "> ~~~go\n> example\nPlain text", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := "# Heading\n\n" + tc.before + "\n> [!TIP]\n> Advice"
			h, s := openLiveEditor(t, doc)
			hoverLine(t, h, s, 3+strings.Count(tc.before, "\n"))
			if !s.HasText(alertDisplayLabel(h.w.lang, "tip")) {
				t.Fatalf("missing live tip after a separate block: %v", s.Texts())
			}
			if err := s.ClickLabel(tr(h.w.lang, "alert.changeKind")); err != nil {
				t.Fatalf("missing live tip action: %v", err)
			}
			pickAlertKind(t, h, s, "important")
			if err := s.Frame(); err != nil {
				t.Fatal(err)
			}
			if got := h.w.draftText(); got != strings.Replace(doc, "[!TIP]", "[!IMPORTANT]", 1) {
				t.Fatalf("changed the wrong quote: %q", got)
			}
			w, split := openCodeSplit(t, doc)
			if len(w.alerts) != tc.alerts || w.alerts[tc.alerts-1].Kind != "tip" || w.alerts[tc.alerts-1].Start != strings.Index(doc, "> [!TIP]") ||
				!split.HasText(alertDisplayLabel(w.lang, "tip")) {
				t.Fatalf("missing split tip after a separate block: %+v, %v", w.alerts, split.Texts())
			}
		})
	}
}

func TestGitHubAlertBadgeIgnoresLazyContinuation(t *testing.T) {
	for _, tc := range []struct {
		name, continuation string
	}{
		{"empty quote line", "Continuation\n>\n"},
		{"lazy line", "Continuation\n"},
		{"two lazy lines", "Continuation\nAnother line\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := "# Heading\n\n> Quote\n" + tc.continuation + "> [!NOTE]\n> Still the same quote"
			marker := 3 + strings.Count(tc.continuation, "\n")
			h, s := openLiveEditor(t, doc)
			hoverLine(t, h, s, marker)
			if !h.w.gutter.hoverValid || h.w.gutter.hoverLine != marker {
				t.Fatal("did not hover the marker")
			}
			if s.HasText(alertDisplayLabel(h.w.lang, "note")) || s.ClickLabel(tr(h.w.lang, "alert.changeKind")) == nil {
				t.Error("lazy continuation exposed an alert action")
			}
			w, split := openCodeSplit(t, doc)
			if len(w.alerts) != 0 || split.HasText(alertDisplayLabel(w.lang, "note")) {
				t.Errorf("ordinary quote became an alert in split mode: %+v", w.alerts)
			}
		})
	}
}
