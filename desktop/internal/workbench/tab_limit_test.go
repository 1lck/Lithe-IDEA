package workbench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/documentio"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
)

func openTabLimitDoc(t *testing.T, h *harness, p *project, root, name string) *document {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	h.app.openFile(p, path)
	h.await("open tab "+name, func() bool {
		d := p.docs.byPath(path)
		return d != nil && p.selectedDocument(p.docs.group) == d && !d.checking && !d.checkPending
	})
	doc := p.docs.byPath(path)
	if doc == nil {
		t.Fatalf("document %s did not open", name)
	}
	return doc
}

func openDocNames(p *project) []string {
	names := make([]string, len(p.docs.list))
	for i, d := range p.docs.list {
		names[i] = d.name
	}
	slices.Sort(names)
	return names
}

func typeInDocument(t *testing.T, d *document, text string) {
	t.Helper()
	input := d.view.TextInput(app.TextInputContext{ID: d.hit})
	if input == nil {
		t.Fatalf("document %s has no text input", d.name)
	}
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: text}); err != nil {
		t.Fatal(err)
	}
}

func TestEditorTabLimitEvictsLeastRecentlyUsedAndTieBreaksByID(t *testing.T) {
	root := t.TempDir()
	names := []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt"}
	writeTreeFiles(t, root, names...)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	limit := 3
	h.app.settings.EditorTabLimit = &limit
	h.open(root)
	p := h.app.project

	docA := openTabLimitDoc(t, h, p, root, "a.txt")
	docB := openTabLimitDoc(t, h, p, root, "b.txt")
	_ = openTabLimitDoc(t, h, p, root, "c.txt")

	// Touching a.txt makes b.txt the least recently used tab.
	h.app.selectDocument(p, docA.id)
	if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "b.txt", "c.txt"}) {
		t.Fatalf("initial open docs = %v", got)
	}

	_ = openTabLimitDoc(t, h, p, root, "d.txt")
	if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "c.txt", "d.txt"}) || p.docs.find(docB.id) != nil {
		t.Fatalf("after opening d.txt, docs = %v, want b.txt evicted", got)
	}

	docE := openTabLimitDoc(t, h, p, root, "e.txt")
	if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "d.txt", "e.txt"}) {
		t.Fatalf("after opening e.txt, docs = %v, want c.txt evicted", got)
	}

	// Equal recency counters must tie-break by lowest document ID.
	docD := p.docs.byPath(filepath.Join(root, "d.txt"))
	docA.used = 10
	docD.used = 10
	docE.used = 20
	lower := 2
	h.app.settings.EditorTabLimit = &lower
	h.app.enforceTabLimit(p, docE)
	if got := openDocNames(p); !slices.Equal(got, []string{"d.txt", "e.txt"}) {
		t.Fatalf("after tie-broken eviction, docs = %v, want a.txt evicted", got)
	}
}

func TestEditorTabLimitOldestPolicyEvictsFirstOpened(t *testing.T) {
	root := t.TempDir()
	names := []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt"}
	writeTreeFiles(t, root, names...)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	limit := 3
	h.app.settings.EditorTabLimit = &limit
	h.app.settings.EditorTabPolicy = core.TabPolicyOldest
	h.open(root)
	p := h.app.project

	docA := openTabLimitDoc(t, h, p, root, "a.txt")
	_ = openTabLimitDoc(t, h, p, root, "b.txt")
	_ = openTabLimitDoc(t, h, p, root, "c.txt")

	// Even when a.txt was touched most recently, oldest policy evicts a.txt first.
	h.app.selectDocument(p, docA.id)

	_ = openTabLimitDoc(t, h, p, root, "d.txt")
	if got := openDocNames(p); !slices.Equal(got, []string{"b.txt", "c.txt", "d.txt"}) {
		t.Fatalf("after opening d.txt under oldest policy, docs = %v, want a.txt evicted", got)
	}

	_ = openTabLimitDoc(t, h, p, root, "e.txt")
	if got := openDocNames(p); !slices.Equal(got, []string{"c.txt", "d.txt", "e.txt"}) {
		t.Fatalf("after opening e.txt under oldest policy, docs = %v, want b.txt evicted", got)
	}
}

func TestEditorTabLimitZeroDisablesEvictionAndDefaultUsesThirty(t *testing.T) {
	t.Run("zero_unlimited", func(t *testing.T) {
		root := t.TempDir()
		names := []string{"f1.txt", "f2.txt", "f3.txt", "f4.txt", "f5.txt"}
		writeTreeFiles(t, root, names...)
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		limit := 0
		h.app.settings.EditorTabLimit = &limit
		h.open(root)
		p := h.app.project
		for _, name := range names {
			_ = openTabLimitDoc(t, h, p, root, name)
		}
		if len(p.docs.list) != len(names) {
			t.Fatalf("open docs = %d, want %d with limit=0", len(p.docs.list), len(names))
		}
	})

	t.Run("nil_uses_default_30", func(t *testing.T) {
		root := t.TempDir()
		defaults, err := core.NewClient().ResolveTabLimit(context.Background(), core.TabLimitStored{})
		if err != nil {
			t.Fatal(err)
		}
		defaultLimit := defaults.DefaultLimit
		total := defaultLimit + 1
		names := make([]string, total)
		for i := range total {
			names[i] = fmt.Sprintf("f%02d.txt", i+1)
		}
		writeTreeFiles(t, root, names...)
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		if h.app.settings.EditorTabLimit != nil {
			t.Fatalf("default EditorTabLimit = %v, want nil", h.app.settings.EditorTabLimit)
		}
		h.open(root)
		p := h.app.project
		for _, name := range names[:defaultLimit] {
			_ = openTabLimitDoc(t, h, p, root, name)
		}
		if len(p.docs.list) != defaultLimit {
			t.Fatalf("open docs = %d, want %d before limit overflow", len(p.docs.list), defaultLimit)
		}
		_ = openTabLimitDoc(t, h, p, root, names[total-1])
		if len(p.docs.list) != defaultLimit {
			t.Fatalf("open docs = %d, want %d after opening 31st tab", len(p.docs.list), defaultLimit)
		}
		if p.docs.byPath(filepath.Join(root, names[0])) != nil {
			t.Fatalf("expected oldest default-limit tab %s to be evicted", names[0])
		}
	})
}

func TestEditorTabLimitProtectsPinnedDirtySavingComposingAndTabless(t *testing.T) {
	t.Run("pinned", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt", "d.txt")
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		limit := 2
		h.app.settings.EditorTabLimit = &limit
		h.open(root)
		p := h.app.project

		docA := openTabLimitDoc(t, h, p, root, "a.txt")
		_ = openTabLimitDoc(t, h, p, root, "b.txt")
		h.app.setTabPinned(p, p.docs.group, docA, true)
		if !p.documentPinned(docA) {
			t.Fatal("a.txt was not pinned")
		}

		docC := openTabLimitDoc(t, h, p, root, "c.txt")
		if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "c.txt"}) {
			t.Fatalf("after opening c.txt with a.txt pinned, docs = %v", got)
		}

		// When every existing tab is pinned, opening another spares them all.
		h.app.setTabPinned(p, p.docs.group, docC, true)
		_ = openTabLimitDoc(t, h, p, root, "d.txt")
		if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "c.txt", "d.txt"}) {
			t.Fatalf("opening d.txt evicted a pinned tab: %v", got)
		}
	})

	t.Run("dirty", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt")
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		limit := 2
		h.app.settings.EditorTabLimit = &limit
		h.app.settings.DisableAutoSave = true
		h.open(root)
		p := h.app.project

		docA := openTabLimitDoc(t, h, p, root, "a.txt")
		_ = openTabLimitDoc(t, h, p, root, "b.txt")
		typeInDocument(t, docA, "unsaved")
		if !docA.dirty() {
			t.Fatal("a.txt did not become dirty")
		}

		_ = openTabLimitDoc(t, h, p, root, "c.txt")
		if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "c.txt"}) {
			t.Fatalf("after opening c.txt with dirty a.txt, docs = %v", got)
		}
	})

	t.Run("saving", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt")
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		limit := 2
		h.app.settings.EditorTabLimit = &limit
		h.app.settings.DisableAutoSave = true
		h.open(root)
		p := h.app.project

		docA := openTabLimitDoc(t, h, p, root, "a.txt")
		_ = openTabLimitDoc(t, h, p, root, "b.txt")
		typeInDocument(t, docA, "saving")

		started := make(chan struct{})
		release := make(chan struct{})
		signalStarted := sync.OnceFunc(func() { close(started) })
		releaseWriter := sync.OnceFunc(func() { close(release) })
		t.Cleanup(releaseWriter)

		h.app.documentWriter = func(path string, data, expected []byte) error {
			if path == docA.path {
				signalStarted()
				select {
				case <-release:
				case <-time.After(8 * time.Second):
					return context.DeadlineExceeded
				}
			}
			return documentio.WriteGuarded(path, data, expected)
		}

		h.app.saveDocument(p, docA.id)
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("save of a.txt did not start")
		}
		if !docA.saving {
			t.Fatal("docA.saving was false while writer was blocked")
		}

		_ = openTabLimitDoc(t, h, p, root, "c.txt")
		if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "c.txt"}) {
			t.Fatalf("after opening c.txt while a.txt was saving, docs = %v", got)
		}

		releaseWriter()
		h.await("blocked save to complete", func() bool { return !docA.saving && !docA.dirty() })
	})

	t.Run("composing", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt", "d.txt")
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		limit := 2
		h.app.settings.EditorTabLimit = &limit
		h.open(root)
		p := h.app.project

		docA := openTabLimitDoc(t, h, p, root, "a.txt")
		_ = openTabLimitDoc(t, h, p, root, "b.txt")
		input := docA.view.TextInput(app.TextInputContext{ID: docA.hit})
		if _, err := input.OnEvent(app.TextEvent{Kind: app.TextSetMarked, Text: "zhong"}); err != nil {
			t.Fatal(err)
		}
		if !docA.view.IsComposing() {
			t.Fatal("a.txt did not enter IME composition")
		}

		_ = openTabLimitDoc(t, h, p, root, "c.txt")
		if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "c.txt"}) {
			t.Fatalf("after opening c.txt during composition, docs = %v", got)
		}

		if _, err := input.OnEvent(app.TextEvent{Kind: app.TextUnmark}); err != nil {
			t.Fatal(err)
		}
		if docA.view.IsComposing() {
			t.Fatal("a.txt stayed composing after TextUnmark")
		}
		// Now docA is clean and non-composing (and older than c.txt), so opening d.txt evicts it.
		_ = openTabLimitDoc(t, h, p, root, "d.txt")
		if got := openDocNames(p); !slices.Equal(got, []string{"c.txt", "d.txt"}) {
			t.Fatalf("after ending composition and opening d.txt, docs = %v", got)
		}
	})

	t.Run("tabless_and_attach", func(t *testing.T) {
		root := t.TempDir()
		writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt", "tabless.txt", "tabless2.txt")
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		limit := 2
		h.app.settings.EditorTabLimit = &limit
		h.open(root)
		p := h.app.project

		addTabless := func(name string) *document {
			t.Helper()
			path := filepath.Join(root, name)
			kernel, _ := h.app.kernel.(editorKernel)
			file := h.app.readTablessFile(context.Background(), kernel, h.app.documentBytesOf(p), h.app.syntaxRegistry(), path)
			if file.err != nil {
				t.Fatalf("readTablessFile(%s): %v", name, file.err)
			}
			doc := h.app.addTablessDocument(p, path, file)
			if !doc.tabless {
				t.Fatalf("expected %s tabless == true", name)
			}
			return doc
		}

		_ = openTabLimitDoc(t, h, p, root, "a.txt")
		tabless1 := addTabless("tabless.txt")

		_ = openTabLimitDoc(t, h, p, root, "b.txt")
		// docs.list has [a, tabless, b] and limit is 2: the document without a tab takes no
		// place, so the two file tabs fit and nothing closes.
		if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "b.txt", "tabless.txt"}) {
			t.Fatalf("after opening b.txt with tabless doc present, docs = %v", got)
		}

		// A third file tab evicts the least recently used tab, never the tabless document.
		_ = openTabLimitDoc(t, h, p, root, "c.txt")
		if got := openDocNames(p); !slices.Equal(got, []string{"b.txt", "c.txt", "tabless.txt"}) {
			t.Fatalf("after opening c.txt with tabless doc present, docs = %v", got)
		}

		// Attaching a tab to tabless2 makes it the third file tab: the limit spares the newly
		// attached tab (keep) and tabless1, and evicts b.txt, the least recently used.
		tabless2 := addTabless("tabless2.txt")
		if !h.app.attachDocumentTab(p, tabless2) {
			t.Fatal("attachDocumentTab(tabless2) failed")
		}
		if tabless2.tabless || tabless1.tabless != true {
			t.Fatalf("tabless states after attach: tabless1=%v tabless2=%v", tabless1.tabless, tabless2.tabless)
		}
		if got := openDocNames(p); !slices.Equal(got, []string{"c.txt", "tabless.txt", "tabless2.txt"}) {
			t.Fatalf("after attaching tab to tabless2.txt, docs = %v", got)
		}
	})
}

func TestEditorTabLimitIgnoresTerminals(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	limit := 2
	h.app.settings.EditorTabLimit = &limit
	h.open(root)
	p := h.app.project

	_ = openTabLimitDoc(t, h, p, root, "a.txt")
	_ = openTabLimitDoc(t, h, p, root, "b.txt")

	var termTool *terminal
	if len(p.terms.list) > 0 {
		termTool = p.terms.list[0]
	} else {
		termTool = h.app.newTerminal(p, "")
	}
	termDocked := h.app.newTerminal(p, "")
	if termDocked == nil || termTool == nil {
		t.Fatal("failed to create terminals")
	}
	h.app.dropTab(terminalMember(termDocked.id), dropTarget{kind: dropJoin, group: p.docs.group})
	h.settle()
	h.frames()

	wantTerminals := len(p.terms.list)
	if wantTerminals < 2 {
		t.Fatalf("terminals = %d, want at least 2", wantTerminals)
	}
	group := p.terms.bench.Group(p.docs.group)
	if group == nil || !slices.Contains(group.Members, terminalMember(termDocked.id)) {
		t.Fatalf("docked terminal not in editor group %s: %+v", p.docs.group, group)
	}

	_ = openTabLimitDoc(t, h, p, root, "c.txt")
	if got := openDocNames(p); !slices.Equal(got, []string{"b.txt", "c.txt"}) {
		t.Fatalf("after opening c.txt with terminals open, docs = %v", got)
	}
	if len(p.terms.list) != wantTerminals {
		t.Fatalf("terminals changed to %d, want %d", len(p.terms.list), wantTerminals)
	}
	if g := p.terms.bench.GroupOf(terminalMember(termDocked.id)); g == nil || g.ID != p.docs.group {
		t.Fatalf("docked terminal left group %s: %+v", p.docs.group, g)
	}
	if g := p.terms.bench.GroupOf(terminalMember(termTool.id)); g == nil {
		t.Fatal("tool terminal was unexpectedly closed")
	}
}

func TestEditorTabLimitPersistsAndEnforcesOnLowering(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeTreeFiles(t, root, "a.txt", "b.txt", "c.txt", "d.txt")

	first := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(dir),
		Languages: []string{"en-US"},
	})
	first.open(root)
	p := first.app.project

	docA := openTabLimitDoc(t, first, p, root, "a.txt")
	_ = openTabLimitDoc(t, first, p, root, "b.txt")
	_ = openTabLimitDoc(t, first, p, root, "c.txt")
	_ = openTabLimitDoc(t, first, p, root, "d.txt")

	// Lowering the limit keeps the currently selected document and evicts excess tabs.
	first.app.selectDocument(p, docA.id)
	lower := 2
	first.app.settings.EditorTabLimit = &lower
	first.app.settings.EditorTabPolicy = core.TabPolicyOldest
	first.app.saveSettings()
	first.app.enforceTabLimit(p, p.selectedDocument(p.docs.group))

	if got := openDocNames(p); !slices.Equal(got, []string{"a.txt", "d.txt"}) {
		t.Fatalf("after lowering limit to 2 with a.txt selected, docs = %v", got)
	}

	if idle := first.app.settingsPublication.settingsSaveIdle(); idle != nil {
		select {
		case <-idle:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for settings save")
		}
	}

	var saved settings
	if found, err := first.store.Load(settingsFile, &saved); err != nil || !found {
		t.Fatalf("load saved settings: found=%v err=%v", found, err)
	}
	if saved.EditorTabLimit == nil || *saved.EditorTabLimit != 2 || saved.EditorTabPolicy != core.TabPolicyOldest {
		t.Fatalf("saved tab limit = %v policy = %q, want 2 / %q", saved.EditorTabLimit, saved.EditorTabPolicy, core.TabPolicyOldest)
	}

	reopened := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(dir),
		Languages: []string{"en-US"},
	})
	if reopened.app.settings.EditorTabLimit == nil || *reopened.app.settings.EditorTabLimit != 2 ||
		reopened.app.settings.EditorTabPolicy != core.TabPolicyOldest {
		t.Fatalf("reopened settings tab limit = %v policy = %q, want 2 / %q",
			reopened.app.settings.EditorTabLimit, reopened.app.settings.EditorTabPolicy, core.TabPolicyOldest)
	}
}

// The Settings window hands over Core's effective values. A choice equal to Core's default is
// stored as unset, so the settings file keeps the format earlier versions wrote and read.
func TestSetTabLimitStoresCoreDefaultsAsUnset(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	defaults, err := core.NewClient().ResolveTabLimit(context.Background(), core.TabLimitStored{})
	if err != nil {
		t.Fatal(err)
	}

	h.app.setTabLimit(12, core.TabPolicyOldest)
	if got := h.app.settings.EditorTabLimit; got == nil || *got != 12 || h.app.settings.EditorTabPolicy != core.TabPolicyOldest {
		t.Fatalf("explicit choice stored as %v / %q, want 12 / %q", got, h.app.settings.EditorTabPolicy, core.TabPolicyOldest)
	}

	h.app.setTabLimit(defaults.DefaultLimit, defaults.DefaultPolicy)
	if got := h.app.settings.EditorTabLimit; got != nil || h.app.settings.EditorTabPolicy != "" {
		t.Fatalf("default choice stored as %v / %q, want unset", got, h.app.settings.EditorTabPolicy)
	}
}
