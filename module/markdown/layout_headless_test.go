//go:build vivahead

package main

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestSplitSwapPreservesSourceRatioHorizontalAndVertical(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	store, err := loadSettingsStore(t.TempDir())
	check(err)
	check(store.update(func(s *moduleSettings) {
		s.DefaultViewMode = string(modeSplit)
		s.SplitPlacement = "right"
		s.SplitRatioH = 0.5
		s.SplitRatioV = 0.5
	}))

	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-1",
		Path:       "notes/split.md",
		Version:    1,
		Text:       "# Split Ratio\n\nBody paragraph.\n",
	})

	cfg := w.config()
	cfg.Width, cfg.Height = 1000, 640
	session, err := headless.Open(cfg, nil, headless.Options{})
	check(err)
	defer session.Close()
	check(session.Frame())
	check(session.Frame())

	// Drag horizontal splitter from ~50% to ~70% so source occupies 70% (preview on right).
	bar, err := session.Locate(tr(w.lang, "layout.resize"))
	check(err)
	cx := bar.Bounds.X + bar.Bounds.Width/2
	cy := bar.Bounds.Y + bar.Bounds.Height/2
	span := float64(w.splitH.state.Span)
	targetX := float32(0.70 * span)
	check(session.Press(cx, cy))
	check(session.Move(targetX, cy))
	check(session.Release(targetX, cy))
	check(session.Frame())

	wantRatio := store.get().SplitRatioH
	if math.Abs(wantRatio-0.70) > 0.03 {
		t.Fatalf("SplitRatioH after drag = %.4f, want ~0.70", wantRatio)
	}

	// Swap preview from right to left in the SAME window: source must still occupy ~70%.
	check(store.update(func(s *moduleSettings) { s.SplitPlacement = "left" }))
	w.wakes.Invalidate()
	check(session.Frame())
	check(session.Frame())

	if gotSourceShare := 1 - float64(w.splitH.state.Ratio); math.Abs(gotSourceShare-wantRatio) > 0.03 {
		t.Fatalf("after right->left swap: split.Ratio=%.4f (source share=%.4f), want source share ~%.4f",
			w.splitH.state.Ratio, gotSourceShare, wantRatio)
	}
	if w.area.Width <= 0 || math.Abs(float64(w.area.Width)/span-(1-wantRatio)) > 0.04 {
		t.Fatalf("after right->left swap: preview width=%.1f of %.1f, want ~%.1f (30%%)",
			w.area.Width, span, (1-wantRatio)*span)
	}

	// Swap back from left to right: source remains ~70%.
	check(store.update(func(s *moduleSettings) { s.SplitPlacement = "right" }))
	w.wakes.Invalidate()
	check(session.Frame())
	check(session.Frame())
	if gotSourceShare := float64(w.splitH.state.Ratio); math.Abs(gotSourceShare-wantRatio) > 0.03 {
		t.Fatalf("after left->right swap: split.Ratio=%.4f, want ~%.4f", gotSourceShare, wantRatio)
	}

	// Switch to vertical split (preview on bottom), drag source to ~70%, then swap bottom -> top.
	check(store.update(func(s *moduleSettings) { s.SplitPlacement = "bottom" }))
	w.wakes.Invalidate()
	check(session.Frame())
	check(session.Frame())

	vbar, err := session.Locate(tr(w.lang, "layout.resize"))
	check(err)
	vx := vbar.Bounds.X + vbar.Bounds.Width/2
	vy := vbar.Bounds.Y + vbar.Bounds.Height/2
	vSpan := float64(w.splitV.state.Span)
	topY := vbar.Bounds.Y - w.splitV.state.Pos
	targetY := topY + float32(0.70*vSpan)
	check(session.Press(vx, vy))
	check(session.Move(vx, targetY))
	check(session.Release(vx, targetY))
	check(session.Frame())

	wantV := store.get().SplitRatioV
	if math.Abs(wantV-0.70) > 0.04 {
		t.Fatalf("SplitRatioV after drag = %.4f, want ~0.70", wantV)
	}

	check(store.update(func(s *moduleSettings) { s.SplitPlacement = "top" }))
	w.wakes.Invalidate()
	check(session.Frame())
	check(session.Frame())

	if gotSourceShare := 1 - float64(w.splitV.state.Ratio); math.Abs(gotSourceShare-wantV) > 0.04 {
		t.Fatalf("after bottom->top swap: splitV.Ratio=%.4f (source share=%.4f), want source share ~%.4f",
			w.splitV.state.Ratio, gotSourceShare, wantV)
	}
	if w.area.Height <= 0 || math.Abs(float64(w.area.Height)/vSpan-(1-wantV)) > 0.05 {
		t.Fatalf("after bottom->top swap: preview height=%.1f of %.1f, want ~%.1f (30%%)",
			w.area.Height, vSpan, (1-wantV)*vSpan)
	}
}

func TestReopenSamePathAndVersionUpdatesBothSourceAndPreview(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()

	firstText := "# First Heading\n\nAlpha body\n"
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-1",
		Path:       "notes/reopened.md",
		Version:    1,
		Text:       firstText,
	})

	cfg := w.config()
	cfg.Width, cfg.Height = 960, 520
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if w.sourceView == nil || w.sourceView.TextSnapshot().String() != firstText {
		t.Fatalf("initial source pane = %q, want %q", w.sourceView.TextSnapshot().String(), firstText)
	}

	// Reopen at the same path and same version (1), with a new DocumentID and new text.
	secondText := "# Second Heading\n\nBeta body\n"
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-2",
		Path:       "notes/reopened.md",
		Version:    1,
		Text:       secondText,
	})
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}

	if w.source != secondText || len(w.headings) != 1 || w.headings[0].text != "Second Heading" {
		t.Fatalf("preview did not update: source=%q headings=%+v", w.source, w.headings)
	}
	if got := w.sourceView.TextSnapshot().String(); got != secondText {
		t.Fatalf("source pane stayed stale after same-path same-version reopen: got %q, want %q", got, secondText)
	}
}

func TestModeMemoryAndSplitRatioSurfaceSaveFailure(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	check(os.WriteFile(blocker, []byte("x"), 0o600))

	store := &settingsStore{
		path: filepath.Join(blocker, "settings.json"),
		data: moduleSettings{
			DefaultViewMode:  string(modeSplit),
			RememberFileMode: true,
			SplitPlacement:   "right",
			SplitRatioH:      0.5,
		},
	}
	w := &previewWindow{m: &module{settings: store}, wakes: new(app.Invalidator), lang: i18n.English}
	w.initHandlers()
	w.applySnapshot(&documentSnapshot{
		DocumentID: "doc-1",
		Path:       "notes/save-fail.md",
		Version:    1,
		Text:       "# Save Failure\n\nBody\n",
	})

	cfg := w.config()
	cfg.Width, cfg.Height = 960, 520
	session, err := headless.Open(cfg, nil, headless.Options{})
	check(err)
	defer session.Close()
	check(session.Frame())

	// Failing mode-memory save surfaces banner without mutating persisted FileModes.
	check(session.ClickLabel(tr(w.lang, "mode.preview")))
	check(session.Frame())
	if w.saveError == "" {
		t.Fatal("expected saveError banner when persisting remembered view mode fails")
	}
	if !slices.Contains(session.Texts(), w.saveError) {
		t.Fatalf("expected saveError %q in rendered texts %v", w.saveError, session.Texts())
	}
	if len(store.get().FileModes) != 0 {
		t.Fatalf("failed mode-memory save mutated FileModes: %+v", store.get().FileModes)
	}

	// Switch back to split on a writable path: banner clears and mode persists.
	writablePath := filepath.Join(t.TempDir(), "settings.json")
	store.mu.Lock()
	store.path = writablePath
	store.mu.Unlock()
	check(session.ClickLabel(tr(w.lang, "mode.split")))
	check(session.Frame())
	if w.saveError != "" {
		t.Fatalf("successful mode save did not clear saveError: %q", w.saveError)
	}
	if len(store.get().FileModes) != 1 || store.get().FileModes[0].Mode != string(modeSplit) {
		t.Fatalf("expected persisted split mode, got %+v", store.get().FileModes)
	}

	// Failing split-ratio save surfaces banner without mutating persisted SplitRatioH.
	store.mu.Lock()
	store.path = filepath.Join(blocker, "settings.json")
	store.mu.Unlock()
	bar, err := session.Locate(tr(w.lang, "layout.resize"))
	check(err)
	cx := bar.Bounds.X + bar.Bounds.Width/2
	cy := bar.Bounds.Y + bar.Bounds.Height/2
	check(session.Press(cx, cy))
	check(session.Move(cx+120, cy))
	check(session.Release(cx+120, cy))
	check(session.Frame())
	if w.saveError == "" {
		t.Fatal("expected saveError banner when persisting split ratio fails")
	}
	if !slices.Contains(session.Texts(), w.saveError) {
		t.Fatalf("expected split saveError %q in rendered texts %v", w.saveError, session.Texts())
	}
	if store.get().SplitRatioH != 0.5 {
		t.Fatalf("failed split ratio save mutated SplitRatioH to %v", store.get().SplitRatioH)
	}
}
