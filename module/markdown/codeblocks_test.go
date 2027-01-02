package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
)

func TestScanFenceBlocksHandlesBackticksTildesQuotesCRLFAndUnclosed(t *testing.T) {
	src := "```go title=demo\r\nfmt.Println(\"中文🙂\")\r\n```\r\n\r\n> ~~~python\n> print(1)\n> ~~~\n\n```sh\necho unclosed\n"
	blocks := scanFenceBlocks(src)
	if len(blocks) != 3 {
		t.Fatalf("got %d fence blocks, want 3", len(blocks))
	}
	if blocks[0].Lang != "go" || blocks[0].Line != 1 {
		t.Fatalf("block[0] = %+v, want lang=go line=1", blocks[0])
	}
	if blocks[1].Lang != "python" || blocks[1].Line != 5 {
		t.Fatalf("block[1] = %+v, want lang=python line=5", blocks[1])
	}
	if blocks[2].Lang != "sh" || blocks[2].End != len(src) {
		t.Fatalf("block[2] = %+v, want unclosed block ending at EOF", blocks[2])
	}
}

func TestCodeBlockIndexingIsolatesIdenticalBlocks(t *testing.T) {
	dir := t.TempDir()
	store, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{
		m:         &module{settings: store},
		rawSource: "```go\nx := 1\n```\n\n```go\nx := 1\n```\n\n```\n```\n",
		version:   1,
	}
	w.rebuildDocument()
	if len(w.code.blocks) != 3 {
		t.Fatalf("got %d indexed code blocks, want 3", len(w.code.blocks))
	}
	b0, b1, b2 := w.code.blocks[0], w.code.blocks[1], w.code.blocks[2]
	if b0.key == b1.key {
		t.Fatalf("identical code blocks should have distinct keys: %+v vs %+v", b0.key, b1.key)
	}
	if b2.language != "" || b2.text != "" {
		t.Fatalf("empty unnamed code block = %+v, want empty language and text", b2)
	}
	// Folding middle block leaves first and third blocks untouched.
	w.code.options = map[codeBlockKey]codeBlockOptions{b1.key: {folded: true, numbers: true}}
	if w.codeOptions(b0.key).folded || !w.codeOptions(b1.key).folded || w.codeOptions(b2.key).folded {
		t.Fatalf("middle block fold leaked into neighbors")
	}
}

func TestSettingsStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.update(func(s *moduleSettings) {
		s.CodeLineNumbersByDefault = true
		s.DisableCodeWrapByDefault = true
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.get()
	if !got.CodeLineNumbersByDefault || !got.DisableCodeWrapByDefault {
		t.Fatalf("reloaded settings = %+v, want both true", got)
	}
}

func TestSettingsStoreRejectsCorruptJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSettingsStore(dir); err == nil {
		t.Fatal("expected loadSettingsStore to fail on corrupt settings.json")
	}
}

type settingNode struct {
	ID, Type, Tone string
	Value          any
	Children       []settingNode
}

func decodeSettingsView(t *testing.T, result lithe.ViewResult) []settingNode {
	t.Helper()
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct{ View []settingNode }
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	return payload.View
}

func findSetting(nodes []settingNode, id string) *settingNode {
	for i := range nodes {
		if nodes[i].ID == id {
			return &nodes[i]
		}
		if child := findSetting(nodes[i].Children, id); child != nil {
			return child
		}
	}
	return nil
}

func TestSettingsViewShowsWidthOnlyForCustomPreset(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := &module{settings: store}
	for _, step := range []struct{ node, choice, wantWidth string }{
		{},
		{settingContentWidth, "custom", "760"},
		{settingCustomWidth, "932", "932"},
		{settingContentWidth, "full", ""},
		{settingContentWidth, "custom", "932"},
	} {
		event := &lithe.ViewEvent{Kind: lithe.ViewOpen, Language: "en"}
		if step.node != "" {
			event.Kind, event.Node, event.Value = lithe.ViewChange, step.node, step.choice
		}
		res, err := m.settingsView(event, nil)
		if err != nil {
			t.Fatal(err)
		}
		field := findSetting(decodeSettingsView(t, res), settingCustomWidth)
		if step.wantWidth == "" {
			if field != nil {
				t.Errorf("%+v: unexpected custom width field: %+v", step, field)
			}
		} else if field == nil || field.Value != step.wantWidth {
			t.Errorf("%+v: width field = %+v", step, field)
		}
	}
}

func TestSettingsViewRejectsInvalidWidthAndRestoresLastValue(t *testing.T) {
	for _, input := range []string{"359", "2401", "abc"} {
		store := &settingsStore{data: moduleSettings{ContentWidthPreset: "custom", CustomContentWidth: 932}}
		m := &module{settings: store}
		res, err := m.settingsView(&lithe.ViewEvent{Kind: lithe.ViewChange, Node: settingCustomWidth, Value: input, Language: "en"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		nodes := decodeSettingsView(t, res)
		field := findSetting(nodes, settingCustomWidth+".1")
		if field == nil || field.Value != "932" || nodes[0].Tone != "error" || store.get().CustomContentWidth != 932 {
			t.Errorf("invalid width %q should show an error and restore the saved value, field = %+v", input, field)
		}
	}
}

func TestSettingsViewSurfacesSaveFailureAndRevertsNodeID(t *testing.T) {
	for _, tc := range []struct {
		name            string
		initial, choice any
		saved           func(moduleSettings) bool
	}{
		{settingCodeWrap, true, false, func(s moduleSettings) bool { return s.DisableCodeWrapByDefault }},
		{settingCodeLineNumbers, false, true, func(s moduleSettings) bool { return s.CodeLineNumbersByDefault }},
		{settingFrontMatterOpen, false, true, func(s moduleSettings) bool { return s.FrontMatterExpanded }},
		{settingContentWidth, "wide", "narrow", func(s moduleSettings) bool { return s.ContentWidthPreset == "narrow" }},
		{settingCustomWidth, "760", "932", func(s moduleSettings) bool { return s.CustomContentWidth == 932 }},
		{settingSplitPlacement, "right", "top", func(s moduleSettings) bool { return s.SplitPlacement == "top" }},
		{settingDefaultMode, "preview", "source", func(s moduleSettings) bool { return s.DefaultViewMode == "source" }},
		{settingRememberMode, false, true, func(s moduleSettings) bool { return s.RememberFileMode }},
		{settingSlashMenu, true, false, func(s moduleSettings) bool { return s.DisableSlashMenu }},
		{settingToolbar, false, true, func(s moduleSettings) bool { return s.ShowFormattingToolbar }},
		{settingEquationNumbers, true, false, func(s moduleSettings) bool { return s.HideEquationNumbers }},
		{settingFloatingBar, true, false, func(s moduleSettings) bool { return s.HideFloatingBar }},
		{settingSyncScroll, true, false, func(s moduleSettings) bool { return s.DisableSyncScroll }},
		{settingSourceLineNums, false, true, func(s moduleSettings) bool { return s.ShowSourceLineNumbers }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Point settings.json inside a regular file so atomic write fails portably across OSes.
			blocker := filepath.Join(t.TempDir(), "not-a-dir")
			if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			store := &settingsStore{path: filepath.Join(blocker, "settings.json")}
			if tc.name == settingCustomWidth {
				store.data.ContentWidthPreset = "custom"
			}
			m := &module{settings: store}

			res, err := m.settingsView(&lithe.ViewEvent{
				Kind:     lithe.ViewChange,
				Node:     tc.name,
				Value:    tc.choice,
				Language: "en-US",
			}, nil)
			if err != nil {
				t.Fatalf("settingsView returned error: %v", err)
			}
			if tc.saved(store.get()) {
				t.Fatal("failed save must not mutate persisted settings")
			}
			nodes := decodeSettingsView(t, res)
			if len(nodes) == 0 {
				t.Fatal("expected rendered nodes")
			}
			if nodes[0].Type != "banner" || nodes[0].Tone != "error" {
				t.Fatalf("first node = %#v, want error banner", nodes[0])
			}
			reverted := findSetting(nodes, tc.name+".1")
			if reverted == nil || reverted.Value != tc.initial {
				t.Fatalf("reverted control = %#v, want id=%s.1 value=%v", reverted, tc.name, tc.initial)
			}

			// Subsequent successful update on a writable directory accepts the suffixed node ID.
			store.path = filepath.Join(t.TempDir(), "settings.json")
			res, err = m.settingsView(&lithe.ViewEvent{
				Kind:     lithe.ViewChange,
				Node:     tc.name + ".1",
				Value:    tc.choice,
				Language: "zh-CN",
			}, nil)
			if err != nil {
				t.Fatalf("settingsView retry returned error: %v", err)
			}
			if !tc.saved(store.get()) {
				t.Fatal("retry with suffixed node ID did not persist setting")
			}
			nodes = decodeSettingsView(t, res)
			if len(nodes) == 0 || nodes[0].Type == "banner" {
				t.Fatalf("unexpected error banner after successful save: %#v", nodes)
			}
		})
	}
}

func TestRefreshAsyncCoalescesConcurrentRefreshesAndRunsFinalUpdate(t *testing.T) {
	store, err := loadSettingsStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	posted := make(chan func(), 4)
	var calls atomic.Int32

	w := &previewWindow{
		m:     &module{settings: store},
		docID: "doc-a",
		wakes: new(app.Invalidator),
		lang:  i18n.English,
		fetchSnapshot: func(_ lithe.WorkspaceContext, _ string) (*documentSnapshot, error) {
			n := calls.Add(1)
			if n == 1 {
				close(firstStarted)
				<-releaseFirst
				return &documentSnapshot{DocumentID: "doc-a", Path: "notes/A.md", Version: 1, Text: "# v1\n"}, nil
			}
			return &documentSnapshot{DocumentID: "doc-a", Path: "notes/A.md", Version: 2, Text: "# v2\n"}, nil
		},
		postUI: func(fn func()) { posted <- fn },
	}

	w.refreshAsync()
	select {
	case <-firstStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("first refresh did not start")
	}

	// Multiple refreshes arriving during an in-flight load coalesce into one follow-up.
	w.refreshAsync()
	w.refreshAsync()
	if !w.loading || !w.refreshPending {
		t.Fatalf("expected loading=true and refreshPending=true, got loading=%v pending=%v", w.loading, w.refreshPending)
	}

	close(releaseFirst)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("first refresh did not post completion")
	}
	if w.version != 1 || !w.loading || w.refreshPending {
		t.Fatalf("after first completion version=%d loading=%v pending=%v, want v1 loading=true pending=false",
			w.version, w.loading, w.refreshPending)
	}

	select {
	case fn := <-posted:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("coalesced follow-up refresh did not complete")
	}
	if w.version != 2 || w.rawSource != "# v2\n" || w.loading || w.refreshPending {
		t.Fatalf("final state version=%d raw=%q loading=%v pending=%v, want v2 idle",
			w.version, w.rawSource, w.loading, w.refreshPending)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("fetch calls = %d, want 2 (coalesced)", got)
	}
}
