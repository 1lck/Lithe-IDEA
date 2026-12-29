package main

import (
	"fmt"
	"testing"
)

func TestThreeMarkdownModes(t *testing.T) {
	if len(editorModes) != 3 || editorModes[0].mode != modeSource || editorModes[1].mode != modePreview || editorModes[2].mode != modeSplit {
		t.Fatal("expected plain text, editable preview and split")
	}
	for _, tc := range []struct {
		stored string
		want   viewMode
	}{
		{"", modePreview}, {"live", modePreview}, {"preview", modePreview},
		{"source", modeSource}, {"split", modeSplit},
	} {
		s := moduleSettings{DefaultViewMode: tc.stored}
		if got := resolveLayout(s, 0, 0, 0, ""); got.EffectiveMode != tc.want {
			t.Errorf("default %q became %q", tc.stored, got.EffectiveMode)
		}
		s = moduleSettings{RememberFileMode: true, FileModes: []fileModeEntry{{Path: "a.md", Mode: tc.stored}}}
		if got := resolveLayout(s, 0, 0, 0, "a.md"); !got.FromFileMemory || got.EffectiveMode != tc.want {
			t.Errorf("remembered %q became %q", tc.stored, got.EffectiveMode)
		}
	}
}

func TestLayoutContentWidthAndNarrowAdaptation(t *testing.T) {
	s := moduleSettings{ContentWidthPreset: "standard"}
	wide := resolveLayout(s, 1200, 14, 0, "")
	if wide.MaxWidth != 760 || wide.ContentWidth != 760 || wide.OffsetX != 206 {
		t.Fatalf("standard wide = %+v, want max=760 content=760 offset=206", wide)
	}
	narrow := resolveLayout(s, 528, 14, 0, "")
	if narrow.ContentWidth != 500 || narrow.OffsetX != 0 {
		t.Fatalf("narrow viewport = %+v, want content=500 offset=0", narrow)
	}
	full := resolveLayout(moduleSettings{ContentWidthPreset: "full"}, 1400, 14, 0, "")
	if full.MaxWidth != 0 || full.ContentWidth != 1372 || full.OffsetX != 0 {
		t.Fatalf("full width = %+v", full)
	}
}

func TestLayoutPerFileMemoryPrecedenceFallbackAndMRUBound(t *testing.T) {
	var entries []fileModeEntry
	for i := 0; i < maxRememberedFiles+20; i++ {
		entries = upsertFileMode(entries, fmt.Sprintf("/repo/doc%d.md", i), modePreview)
	}
	if len(entries) != maxRememberedFiles {
		t.Fatalf("len(entries) = %d, want %d", len(entries), maxRememberedFiles)
	}
	entries = upsertFileMode(entries, "/repo/README.md", modeSource)
	s := moduleSettings{
		DefaultViewMode:  "split",
		RememberFileMode: true,
		FileModes:        entries,
	}
	r := resolveLayout(s, 0, 0, 0, "/repo/README.md")
	if r.EffectiveMode != modeSource || !r.FromFileMemory {
		t.Fatalf("expected remembered source mode, got %+v", r)
	}
	s.RememberFileMode = false
	off := resolveLayout(s, 0, 0, 0, "/repo/README.md")
	if off.EffectiveMode != modeSplit || off.FromFileMemory {
		t.Fatalf("expected default split when memory disabled, got %+v", off)
	}
}

func TestLayoutFourWaySplitAndMinimumPaneClamp(t *testing.T) {
	for _, tc := range []struct {
		placement    string
		vertical     bool
		previewFirst bool
	}{
		{"right", false, false},
		{"left", false, true},
		{"bottom", true, false},
		{"top", true, true},
	} {
		r := resolveLayout(moduleSettings{
			SplitPlacement: tc.placement,
			SplitRatioH:    0.95,
			SplitRatioV:    0.05,
		}, 0, 0, 400, "")
		if r.Vertical != tc.vertical || r.PreviewFirst != tc.previewFirst {
			t.Fatalf("%s: got vertical=%v previewFirst=%v", tc.placement, r.Vertical, r.PreviewFirst)
		}
		if r.ActiveRatio < 0.45 || r.ActiveRatio > 0.55 {
			t.Fatalf("%s: active ratio %v did not honor 180px minimum pane", tc.placement, r.ActiveRatio)
		}
	}
}

func TestModeMemoryWorkspaceIsolation(t *testing.T) {
	a, b := modeMemoryKey("one", "README.md"), modeMemoryKey("two", "README.md")
	s := moduleSettings{RememberFileMode: true, FileModes: upsertFileMode(nil, a, modeSource)}
	if !resolveLayout(s, 0, 0, 0, a).FromFileMemory || resolveLayout(s, 0, 0, 0, b).FromFileMemory {
		t.Fatal("mode memory crossed workspace boundary")
	}
}
