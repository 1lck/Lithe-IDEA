package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestEverywhereFindsPagesAndOpensSelectedFile(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.everywhereView.delay = 0
	root := t.TempDir()
	for i := 0; i < 60; i++ {
		name := filepath.Join(root, fmt.Sprintf("file-%02d.txt", i))
		if err := os.WriteFile(name, []byte("content token\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h.open(root)
	h.click(center(h.button(itemTitleSearch)))
	if focused := h.driver.Snapshot().Focused; focused != everywhereQueryID {
		t.Fatalf("opening global search focused %v instead of its query", focused)
	}
	at := center(h.hit(everywhereQueryID))
	if err := h.driver.Click(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("file-"); err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return !p.everywhere.loading && len(p.everywhere.matches) == everywherePageSize })
	if p.everywhere.cursor == nil {
		t.Fatal("first page did not offer a continuation")
	}
	// The preview shows the selected file's name too; a row below the first is only in the list.
	area := center(h.pageHit("file-05.txt").Bounds)
	if err := h.driver.Scroll(gfx.ScrollEvent{X: area.X, Y: area.Y, DeltaY: 20000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	// Scrolling to the end of the list loads the next page; there is no button for it.
	awaitDocumentState(t, h, func() bool { return !p.everywhere.loading && len(p.everywhere.matches) == 60 })
	if p.everywhere.cursor != nil {
		t.Fatal("last page unexpectedly has a continuation")
	}
	// The first result is out of the virtualized viewport after loading the
	// second page. Resetting the list must paint it immediately, not on a
	// later mouse movement or a second Pump.
	firstLabel := searchMatchLabel(p.everywhere.matches[0])
	firstVisible := func() bool {
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Role == gfx.RoleOption && hit.Label == firstLabel && hit.Bounds.Height > 0 {
				return true
			}
		}
		return false
	}
	if firstVisible() {
		t.Fatal("the initial global-search result remained visible at the end")
	}
	h.app.everywhereView.list.ScrollTo(0, ui.ListStart)
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !firstVisible() {
		t.Fatal("Search Everywhere ScrollTo did not paint the first result in its request frame")
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return p.docs.byPath(filepath.Join(root, "file-00.txt")) != nil })
	if h.app.everywhereView.open {
		t.Fatal("opening a result did not close the search")
	}
}

func TestEverywhereOpensWithFileSearchShortcut(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	handled, err := h.driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'o')
	if err != nil || !handled {
		t.Fatalf("shortcut: handled=%v error=%v", handled, err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if !h.app.everywhereView.open || h.driver.Snapshot().Focused != everywhereQueryID {
		t.Fatal("shortcut did not open and focus global search")
	}
}

func TestEverywhereAllFindsAnnotationTextAndTextTabRetainsQuery(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.everywhereView.delay = 0
	root := t.TempDir()
	var source strings.Builder
	source.WriteString("class Demo {\n")
	for i := range 8 {
		fmt.Fprintf(&source, "    @XxlJob(\"demo%d\")\n    void task%d() {}\n", i, i)
	}
	source.WriteString("}\n")
	if err := os.WriteFile(filepath.Join(root, "Demo.java"), []byte(source.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.click(center(h.button(itemTitleSearch)))
	if err := h.driver.Type("@xxl"); err != nil {
		t.Fatal(err)
	}
	h.await("All annotation search", func() bool {
		return p.everywhere.query == "@xxl" && !p.everywhere.loading
	})
	assertMatches := func() {
		t.Helper()
		if p.everywhere.failed || len(p.everywhere.matches) != 8 {
			t.Fatalf("annotation search: failed=%v, matches=%+v; want eight content rows", p.everywhere.failed, p.everywhere.matches)
		}
		for i, match := range p.everywhere.matches {
			if match.Kind != "content" || match.Path != "Demo.java" || match.Line == nil || *match.Line != i*2+2 {
				t.Fatalf("annotation match %d = %+v", i, match)
			}
		}
		if got := h.app.everywhereView.query.Text(); got != "@xxl" {
			t.Fatalf("query changed to %q", got)
		}
	}
	assertMatches()
	if len(p.docs.list) != 0 {
		t.Fatal("search opened the fixture instead of reading its disk contents")
	}

	// All now searches contents by default. Its source filter can still hide them;
	// switching to Text must keep the original query and search contents independently.
	h.clickShared("native.filterResults")
	text := i18n.Shared(h.app.language(), "desktop.everywhere.text")
	if hit := h.pageHit(text); hit.Role != gfx.RoleCheckbox || !hit.Checked {
		t.Fatalf("Text source is not initially checked: %+v", hit)
	}
	h.clickNamed(text)
	h.await("All with its Text source hidden", func() bool { return !p.everywhere.loading })
	if p.everywhere.failed || len(p.everywhere.matches) != 0 || h.pageHit(text).Checked {
		t.Fatalf("hidden Text source: failed=%v, matches=%+v", p.everywhere.failed, p.everywhere.matches)
	}
	h.clickShared("native.filterResults")
	h.clickShared("desktop.everywhere.text")
	h.await("Text annotation search", func() bool {
		return p.everywhere.scope == 5 && !p.everywhere.loading
	})
	assertMatches()
}

func TestEverywhereTextScopeFindsContentAndClosesWithEscape(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.everywhereView.delay = 0
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("first\nunique token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	h.click(center(h.button(itemTitleSearch)))
	h.clickShared("desktop.everywhere.text")
	if err := h.driver.Advance(time.Second / 30); err != nil {
		t.Fatal(err)
	}
	at := center(h.hit(everywhereQueryID))
	if err := h.driver.Click(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("unique"); err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return !p.everywhere.loading && len(p.everywhere.matches) == 1 })
	match := p.everywhere.matches[0]
	if match.Kind != "content" || match.Line == nil || *match.Line != 2 {
		t.Fatalf("content result = %+v", match)
	}
	if !p.everywhere.watchAvailable {
		t.Skip("recursive filesystem notifications are unavailable")
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("unique changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool {
		return !p.everywhere.loading && len(p.everywhere.matches) == 1 && p.everywhere.matches[0].Line != nil && *p.everywhere.matches[0].Line == 1
	})
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if h.app.everywhereView.open {
		t.Fatal("Escape did not close global search")
	}
	if p.everywhere.watchAttached || (p.search.watch != nil && !p.tree.recursiveWatch) {
		t.Fatal("closing global search retained its filesystem watch")
	}
}

func TestEverywhereTracksNewAndRemovedFiles(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.everywhereView.delay = 0
	root := t.TempDir()
	h.open(root)
	h.click(center(h.button(itemTitleSearch)))
	at := center(h.hit(everywhereQueryID))
	if err := h.driver.Click(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("needle"); err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.everywhere.watchReady && !p.everywhere.loading })
	if !p.everywhere.watchAvailable {
		t.Skip("recursive filesystem notifications are unavailable")
	}
	dir := filepath.Join(root, "nested")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "needle.txt"), []byte("sample"), 0o600); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool {
		return !p.everywhere.loading && len(p.everywhere.matches) == 1 && p.everywhere.matches[0].Path == "nested/needle.txt"
	})
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	awaitDocumentState(t, h, func() bool { return !p.everywhere.loading && len(p.everywhere.matches) == 0 })
}

func TestSearchPanelsShareAndReleaseOneTreeWatch(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.searchView.delay, h.app.everywhereView.delay = 0, 0
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "needle.txt"), []byte("needle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	h.click(center(h.button(itemFind)))
	at := center(h.hit(searchQueryID))
	if err := h.driver.Click(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("needle"); err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	awaitDocumentState(t, h, func() bool { return p.search.watchReady && !p.search.loading })
	if !p.search.watchAvailable {
		t.Skip("recursive filesystem notifications are unavailable")
	}
	slot := p.search.watch
	h.app.openEverywhere(p)
	h.app.everywhereView.query.SetText("needle")
	h.app.updateEverywhere(p, "needle", 0)
	awaitDocumentState(t, h, func() bool { return !p.everywhere.loading && len(p.everywhere.matches) > 0 })
	if p.search.watch != slot || !p.search.watchAttached || !p.everywhere.watchAttached {
		t.Fatal("search panels did not share their tree watch")
	}
	if err := os.WriteFile(filepath.Join(root, "needle-new.txt"), []byte("needle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	containsNew := func(matches []core.WorkspaceSearchMatch) bool {
		for _, match := range matches {
			if match.Path == "needle-new.txt" {
				return true
			}
		}
		return false
	}
	awaitDocumentState(t, h, func() bool {
		return !p.search.loading && !p.everywhere.loading && containsNew(p.search.matches) && containsNew(p.everywhere.matches)
	})
	h.app.closeEverywhere(p)
	if p.search.watch != slot {
		t.Fatal("closing global search stopped the sidebar watch")
	}
	h.app.openEverywhere(p)
	h.app.everywhereView.query.SetText("needle")
	h.app.updateEverywhere(p, "needle", 0)
	awaitDocumentState(t, h, func() bool { return !p.everywhere.loading && len(p.everywhere.matches) > 0 })
	h.app.cancelProjectSearch(p)
	if p.search.watch != slot {
		t.Fatal("closing sidebar search stopped the global watch")
	}
	h.app.closeEverywhere(p)
	if p.search.watchAttached || p.everywhere.watchAttached || (p.search.watch != nil && !p.tree.recursiveWatch) || (p.tree.recursiveWatch && p.search.watch != slot) {
		t.Fatal("closing the last search did not preserve only the tree's watch")
	}
}

func TestSearchPanelsBothResyncAfterLostWatchEvents(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	h.app.openEverywhere(p)
	old := &lostSearchWatch{}
	slot := &documentWatch{}
	slot.finish(old, nil)
	replaceSearchWatchForTest(p, slot)
	p.search.watchAttached = true
	p.search.want = searchQuery{text: "needle"}
	p.everywhere.watchAttached, p.everywhere.query = true, "needle"
	h.app.drainProjectSearchWatch(p, slot)
	if !old.closed || p.search.watch == nil || p.search.watch == slot || p.search.watchReady || p.everywhere.watchReady {
		t.Fatal("both searches must wait for the replacement watch")
	}
	if !p.search.fullResync || !p.everywhere.fullResync || !p.search.loading || !p.everywhere.loading {
		t.Fatal("lost events did not schedule both searches for a full resync")
	}
	replacement := p.search.watch
	h.app.cancelProjectSearch(p)
	h.app.closeEverywhere(p)
	if p.search.watchAttached || p.everywhere.watchAttached || (p.search.watch != nil && !p.tree.recursiveWatch) || (p.tree.recursiveWatch && p.search.watch != replacement) {
		t.Fatal("replacement watch did not follow the remaining tree owner")
	}
}

type delayedEverywhereKernel struct {
	*testKernel
	started chan string
	release chan struct{}
}

func (*delayedEverywhereKernel) InvalidateWorkspaceSearch(context.Context, string) error { return nil }
func (k *delayedEverywhereKernel) SearchEverywherePage(_ context.Context, request core.EverywhereSearchRequest) (core.EverywhereSearchPage, error) {
	k.started <- request.Query
	if request.Query == "first" {
		<-k.release
	}
	return core.EverywhereSearchPage{Matches: []core.WorkspaceSearchMatch{{Kind: "file", Path: request.Query}}}, nil
}

func TestEverywhereSerializesQueriesAndDropsOldResults(t *testing.T) {
	k := &delayedEverywhereKernel{testKernel: &testKernel{Client: core.NewClient()}, started: make(chan string, 2), release: make(chan struct{})}
	h := newHarness(t, k)
	h.app.everywhereView.delay = 0
	h.open(t.TempDir())
	p := h.app.project
	h.app.openEverywhere(p)
	h.app.everywhereView.query.SetText("first")
	h.app.updateEverywhere(p, "first", 0)
	defer func() {
		select {
		case <-k.release:
		default:
			close(k.release)
		}
	}()
	awaitDocumentState(t, h, func() bool { return p.everywhere.running })
	select {
	case got := <-k.started:
		if got != "first" {
			t.Fatal(got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first search did not start")
	}
	h.app.everywhereView.query.SetText("second")
	h.app.updateEverywhere(p, "second", 0)
	select {
	case got := <-k.started:
		t.Fatalf("overlapping search: %s", got)
	default:
	}
	close(k.release)
	awaitDocumentState(t, h, func() bool {
		return !p.everywhere.loading && len(p.everywhere.matches) == 1 && p.everywhere.matches[0].Path == "second"
	})
}

func TestEverywhereLeavesCompositionKeysToInputMethod(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	h.click(center(h.button(itemTitleSearch)))
	at := center(h.hit(everywhereQueryID))
	if err := h.driver.Click(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Compose("候选"); err != nil {
		t.Fatal(err)
	}
	p := h.app.project
	p.everywhere.matches = []core.WorkspaceSearchMatch{{Kind: "file", Path: "file.txt"}}
	for _, key := range []gfx.Key{gfx.KeyEnter, gfx.KeyEscape, gfx.KeyUp, gfx.KeyDown} {
		result := h.app.everywhereKey(p, gfx.KeyEvent{Target: everywhereQueryID, Key: key})
		if result.Handled || !h.app.everywhereView.open {
			t.Fatalf("composition key %v was intercepted", key)
		}
	}
}

func TestEverywhereRejectsRepeatedOrDuplicatePages(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	current, next := "cursor", "next"
	for _, returned := range []*string{&current, &next} {
		p.everywhere = everywhereSearch{generation: 1, cursor: &current, matches: []core.WorkspaceSearchMatch{{Kind: "file", Path: "file.txt"}}}
		h.app.finishEverywhere(p, 1, true, core.EverywhereSearchPage{Matches: []core.WorkspaceSearchMatch{{Kind: "file", Path: "file.txt"}}, NextCursor: returned}, nil, false)
		if !p.everywhere.failed || p.everywhere.cursor != nil || len(p.everywhere.matches) != 1 {
			t.Fatalf("non-advancing page accepted: %+v", p.everywhere)
		}
	}
}

type countedEverywhereKernel struct{ *cleanupSearchKernel }

func (*countedEverywhereKernel) SearchEverywherePage(context.Context, core.EverywhereSearchRequest) (core.EverywhereSearchPage, error) {
	return core.EverywhereSearchPage{}, nil
}

func TestEverywhereReusesIndexAcrossQueries(t *testing.T) {
	k := &countedEverywhereKernel{cleanupSearchKernel: &cleanupSearchKernel{testKernel: &testKernel{Client: core.NewClient()}}}
	h := newHarness(t, k)
	h.app.everywhereView.delay = 0
	h.open(t.TempDir())
	p := h.app.project
	h.app.openEverywhere(p)
	for _, query := range []string{"first", "second"} {
		h.app.everywhereView.query.SetText(query)
		h.app.updateEverywhere(p, query, 0)
		awaitDocumentState(t, h, func() bool { return !p.everywhere.loading })
		if !p.everywhere.watchAvailable {
			t.Skip("recursive filesystem notifications are unavailable")
		}
	}
	if got := k.invalidations.Load(); got != 1 {
		t.Fatalf("invalidations for two queries = %d, want 1", got)
	}
}

func TestEverywhereFallsBackWhenSharedWatchCannotStart(t *testing.T) {
	k := &countedEverywhereKernel{cleanupSearchKernel: &cleanupSearchKernel{testKernel: &testKernel{Client: core.NewClient()}}}
	h := newHarness(t, k)
	h.app.everywhereView.delay = 0
	h.open(t.TempDir())
	p := h.app.project
	h.app.openEverywhere(p)
	slot := &documentWatch{}
	replaceSearchWatchForTest(p, slot)
	p.everywhere.watchAttached = true
	slot.finish(nil, errors.New("watch unavailable"))
	h.app.drainProjectSearchWatch(p, slot)
	for _, query := range []string{"first", "second"} {
		h.app.everywhereView.query.SetText(query)
		h.app.updateEverywhere(p, query, 0)
		awaitDocumentState(t, h, func() bool { return !p.everywhere.loading })
	}
	if k.invalidations.Load() != 2 {
		t.Fatalf("fallback invalidations = %d, want 2", k.invalidations.Load())
	}
}

type interruptedEverywhereKernel struct {
	*countedEverywhereKernel
	started chan struct{}
}

func (*interruptedEverywhereKernel) FilterWorkspaceChanges(_ context.Context, paths []string) ([]string, error) {
	return paths, nil
}
func (k *interruptedEverywhereKernel) UpdateWorkspaceSearch(ctx context.Context, _ string, _ []string) error {
	close(k.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestEverywhereRebuildsAfterInterruptedIndexUpdate(t *testing.T) {
	k := &interruptedEverywhereKernel{countedEverywhereKernel: &countedEverywhereKernel{cleanupSearchKernel: &cleanupSearchKernel{testKernel: &testKernel{Client: core.NewClient()}}}, started: make(chan struct{})}
	h := newHarness(t, k)
	h.app.everywhereView.delay = 0
	h.open(t.TempDir())
	p := h.app.project
	h.app.openEverywhere(p)
	h.app.everywhereView.query.SetText("first")
	slot := &documentWatch{}
	slot.finish(&batchSearchWatch{names: []string{"source.go"}}, nil)
	slot.state()
	replaceSearchWatchForTest(p, slot)
	p.search.watchReady, p.search.watchAvailable = true, true
	p.everywhere.watchAttached, p.everywhere.watchReady, p.everywhere.watchAvailable = true, true, true
	p.everywhere.query = "first"
	p.everywhere.request = core.EverywhereSearchRequest{Root: p.root, Query: "first", PageSize: 50, ResultKinds: []string{"file"}}
	h.app.drainProjectSearchWatch(p, slot)
	select {
	case <-k.started:
	case <-time.After(5 * time.Second):
		t.Fatal("incremental update did not start")
	}
	h.app.everywhereView.query.SetText("second")
	h.app.updateEverywhere(p, "second", 0)
	awaitDocumentState(t, h, func() bool { return !p.everywhere.loading })
	if got := k.invalidations.Load(); got != 1 {
		t.Fatalf("invalidations after cancelled update = %d, want 1", got)
	}
}

func TestEverywhereHangsFromTheTopAndClosesOnAPressOutside(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	if handled, err := h.driver.ShortcutChord(primaryModifier()|gfx.ModifierShift, 'o'); err != nil || !handled {
		t.Fatalf("shortcut: handled=%v error=%v", handled, err)
	}
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	query := h.hit(everywhereQueryID)
	if query.Y < 84 || query.Y > 160 {
		t.Fatalf("the query field is at y=%v, want the panel at the top of the window", query.Y)
	}
	for _, primitive := range h.driver.Snapshot().Primitives {
		if primitive.Layer > 0 && primitive.Bounds.Width == float32(h.driver.Snapshot().Width) && primitive.Bounds.Height == float32(h.driver.Snapshot().Height) && primitive.Color.Alpha > 0 {
			t.Fatal("the search panel dims the window")
		}
	}
	h.click(gfx.Point{X: 4, Y: float32(h.driver.Snapshot().Height) - 4})
	if h.app.everywhereView.open {
		t.Fatal("a press outside did not close the search")
	}
}

func TestEverywhereSlashPathSearchesContentInsteadOfActions(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.everywhereView.delay = 0
	root := t.TempDir()
	path := filepath.Join(root, "routes.go")
	if err := os.WriteFile(path, []byte("const endpoint = \"/api/user/list\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	h.app.openEverywhere(p)

	h.app.everywhereView.query.SetText("/")
	if got := h.app.effectiveEverywhereScope(); got != everywhereScopeActions {
		t.Fatalf("effectiveEverywhereScope(\"/\") = %d, want %d", got, everywhereScopeActions)
	}
	h.app.everywhereView.query.SetText("/save")
	if got := h.app.effectiveEverywhereScope(); got != everywhereScopeActions {
		t.Fatalf("effectiveEverywhereScope(\"/save\") = %d, want %d", got, everywhereScopeActions)
	}
	h.app.everywhereView.scope = 5
	if got := h.app.effectiveEverywhereScope(); got != 5 {
		t.Fatalf("effectiveEverywhereScope(\"/save\") on Text tab = %d, want 5", got)
	}

	h.app.everywhereView.scope = 0
	h.app.everywhereView.query.SetText("/api/user/list")
	if got := h.app.effectiveEverywhereScope(); got != 0 {
		t.Fatalf("effectiveEverywhereScope(\"/api/user/list\") = %d, want 0", got)
	}
	h.settleChain()
	awaitDocumentState(t, h, func() bool { return !p.everywhere.loading && len(p.everywhere.matches) > 0 })
	if p.everywhere.matches[0].Path != "routes.go" {
		t.Fatalf("matches = %+v, want routes.go", p.everywhere.matches)
	}
}

func TestEverywhereQueryArrowsSelectAndOpen(t *testing.T) {
	for _, query := range []string{"Chapter", "needle"} {
		t.Run(query, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			h.app.everywhereView.delay = 0
			root := t.TempDir()
			for _, name := range []string{"ChapterA.txt", "ChapterB.txt", "ChapterC.txt"} {
				if err := os.WriteFile(filepath.Join(root, name), []byte("needle\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			h.open(root)
			h.click(center(h.button(itemTitleSearch)))
			if err := h.driver.Type(query); err != nil {
				t.Fatal(err)
			}
			p := h.app.project
			s := &p.everywhere
			h.await("three search results", func() bool { return !s.loading && len(s.matches) == 3 })
			second := filepath.Join(root, s.matches[1].Path)
			// Send keys through the focused field to exercise Viva's input routing.
			for _, step := range []struct {
				key  gfx.Key
				want int
			}{
				{gfx.KeyUp, 0}, {gfx.KeyDown, 1}, {gfx.KeyDown, 2}, {gfx.KeyDown, 2}, {gfx.KeyUp, 1},
			} {
				if err := h.driver.Key(step.key, 0); err != nil {
					t.Fatal(err)
				}
				if got := s.selected; got != step.want {
					t.Fatalf("after %v selected %d, want %d", step.key, got, step.want)
				}
				if h.driver.Snapshot().Focused != everywhereQueryID || h.app.everywhereView.query.Text() != query {
					t.Fatal("arrow changed query or focus")
				}
			}
			// Modified arrows edit the query without changing the result Enter opens.
			editor := h.app.everywhereView.queryEditor
			end := editor.RuneCount()
			primary := primaryModifier()
			moves := []gfx.Modifiers{primary, gfx.ModifierShift, primary | gfx.ModifierShift}
			if primary == gfx.ModifierMeta {
				moves = append(moves, gfx.ModifierAlt, gfx.ModifierAlt|gfx.ModifierShift)
			}
			for _, mods := range moves {
				for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown} {
					editor.MoveTo(2, false)
					if err := h.driver.Key(key, mods); err != nil {
						t.Fatal(err)
					}
					caret := 0
					if key == gfx.KeyDown {
						caret = end
					}
					anchor := caret
					if mods&gfx.ModifierShift != 0 {
						anchor = 2
					}
					if got := editor.Selection(); got.Start != min(anchor, caret) || got.End != max(anchor, caret) || editor.Caret() != caret {
						t.Fatalf("mods %v key %v: selection %v caret %d, want anchor %d caret %d", mods, key, got, editor.Caret(), anchor, caret)
					}
					if s.selected != 1 || h.driver.Snapshot().Focused != everywhereQueryID || h.app.everywhereView.query.Text() != query {
						t.Fatal("modified arrow changed result, focus or query")
					}
				}
			}
			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			awaitDocumentState(t, h, func() bool { return p.docs.byPath(second) != nil && !h.app.everywhereView.open })
		})
	}
}
