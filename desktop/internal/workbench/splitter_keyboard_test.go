package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agentstest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func splitterHit(t *testing.T, h *harness, id gfx.ID) gfx.Hit {
	t.Helper()
	if id.IsZero() {
		t.Fatal("splitter ID is zero")
	}
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.ID == id {
			return hit
		}
	}
	t.Fatalf("splitter hit %v not found in snapshot", id)
	return gfx.Hit{}
}

func focusSplitter(t *testing.T, h *harness, id gfx.ID) {
	t.Helper()
	hit := splitterHit(t, h, id)
	h.sendClick(center(hit.Bounds))
	if got := h.driver.Snapshot().Focused; got != id {
		t.Fatalf("focused = %v, want splitter %v", got, id)
	}
}

// TestSplitterKeyboardResizesAndPersistsShellPanels verifies that Viva Page-routed arrow
// keys on focused workbench shell splitters resize the panes immediately, persist to
// ui-layout.json, and survive reopen (#1821 item 5).
func TestSplitterKeyboardResizesAndPersistsShellPanels(t *testing.T) {
	dir := newTestRepository(t)
	prefs := t.TempDir()

	h := newLayoutHarness(t, prefs)
	if err := h.driver.Resize(1400, 800); err != nil {
		t.Fatal(err)
	}
	h.openLog(t, dir)
	if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
		h.click(center(h.button(itemProject)))
		h.settle()
	}

	leftBefore := h.app.layout.frame.leftW
	focusSplitter(t, h, h.app.layout.split[shellSplitLeft].ID)
	h.key(gfx.KeyRight)
	if got := h.app.layout.frame.leftW; got != leftBefore+16 {
		t.Fatalf("left tool window width after Right = %v, want %v", got, leftBefore+16)
	}

	bottomBefore := h.app.layout.frame.bottomH
	focusSplitter(t, h, h.app.layout.split[shellSplitBottom].ID)
	h.key(gfx.KeyUp)
	if got := h.app.layout.frame.bottomH; got != bottomBefore+16 {
		t.Fatalf("bottom tool window height after Up = %v, want %v", got, bottomBefore+16)
	}

	closeWindowViaRequest(t, h)
	h.app.shutdownSessions()

	saved := savedLayout(t, prefs)
	if got := saved.Sizes[layoutShellLeft]; got != leftBefore+16 {
		t.Fatalf("saved %s = %v, want %v", layoutShellLeft, got, leftBefore+16)
	}
	if got := saved.Sizes[layoutShellBottom]; got != bottomBefore+16 {
		t.Fatalf("saved %s = %v, want %v", layoutShellBottom, got, bottomBefore+16)
	}

	again := newLayoutHarness(t, prefs)
	if err := again.driver.Resize(1400, 800); err != nil {
		t.Fatal(err)
	}
	again.openLog(t, dir)
	if !again.app.chrome.isOpen(catalogIndex[itemProject]) {
		again.click(center(again.button(itemProject)))
		again.settle()
	}
	if got := again.app.layout.frame.leftW; got != leftBefore+16 {
		t.Fatalf("reopened left tool window width = %v, want %v", got, leftBefore+16)
	}
	if got := again.app.layout.frame.bottomH; got != bottomBefore+16 {
		t.Fatalf("reopened bottom tool window height = %v, want %v", got, bottomBefore+16)
	}
}

// TestSplitterKeyboardResizesAndPersistsCommitAndLogSplitters covers commit area,
// Git log detail, and layoutMemory-tracked splitters (log refs) under keyboard moves.
func TestSplitterKeyboardResizesAndPersistsCommitAndLogSplitters(t *testing.T) {
	dir := newTestRepository(t)
	prefs := t.TempDir()

	h := newLayoutHarness(t, prefs)
	if err := h.driver.Resize(1400, 800); err != nil {
		t.Fatal(err)
	}
	p := h.openLog(t, dir)
	if !p.log.showDetails {
		p.log.showDetails = true
		h.settle()
	}

	// 1. Git Log detail splitter (chosenSize: layoutGitLogDetails).
	detailBefore := h.app.logView.detailWidth
	focusSplitter(t, h, h.app.logView.detailSplit.ID)
	h.key(gfx.KeyLeft)
	if got := h.app.logView.detailWidth; got != detailBefore+16 {
		t.Fatalf("log detailWidth after Left = %v, want %v", got, detailBefore+16)
	}

	// 2. Git Log reference tree splitter (a.split: layoutGitLogRefs).
	refsBefore := h.app.logView.refSplit.Pos
	focusSplitter(t, h, h.app.logView.refSplit.ID)
	h.key(gfx.KeyRight)
	if got := h.app.logView.refSplit.Pos; got != refsBefore+16 {
		t.Fatalf("log refSplit.Pos after Right = %v, want %v", got, refsBefore+16)
	}

	// 3. Commit tool window splitter (commitView + chosenSize: commit.area).
	if !h.app.chrome.isOpen(catalogIndex[itemCommit]) {
		h.click(center(h.button(itemCommit)))
		h.settle()
	}
	commitBefore := h.app.commitView.areaHeight
	focusSplitter(t, h, h.app.commitView.split.ID)
	h.key(gfx.KeyUp)
	if got := h.app.commitView.areaHeight; got != commitBefore+16 {
		t.Fatalf("commit areaHeight after Up = %v, want %v", got, commitBefore+16)
	}

	closeWindowViaRequest(t, h)
	h.app.shutdownSessions()

	saved := savedLayout(t, prefs)
	if got := saved.Sizes[layoutGitLogDetails]; got != detailBefore+16 {
		t.Fatalf("saved %s = %v, want %v", layoutGitLogDetails, got, detailBefore+16)
	}
	if got := saved.Sizes[layoutGitLogRefs]; got != refsBefore+16 {
		t.Fatalf("saved %s = %v, want %v", layoutGitLogRefs, got, refsBefore+16)
	}
	if got := saved.Sizes["commit.area"]; got != commitBefore+16 {
		t.Fatalf("saved commit.area = %v, want %v", got, commitBefore+16)
	}
}

// TestSplitterKeyboardDoesNotClobberPreferredSizeOnNarrowResize ensures narrowing a window
// and pressing an arrow key at a clamped boundary never overwrites preferred sizes.
func TestSplitterKeyboardDoesNotClobberPreferredSizeOnNarrowResize(t *testing.T) {
	dir := newTestRepository(t)
	prefs := t.TempDir()

	h := newLayoutHarness(t, prefs)
	if err := h.driver.Resize(1400, 800); err != nil {
		t.Fatal(err)
	}
	h.openLog(t, dir)
	if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
		h.click(center(h.button(itemProject)))
		h.settle()
	}

	// Widen the left panel well past what an 860px window can hold alongside shellEditorMin.
	focusSplitter(t, h, h.app.layout.split[shellSplitLeft].ID)
	for range 10 {
		h.key(gfx.KeyRight)
	}
	wantLeft := h.app.layout.left
	if wantLeft <= 350 {
		t.Fatalf("expected widened left width > 350, got %v", wantLeft)
	}

	// Shrink the window so leftW is clamped below wantLeft.
	if err := h.driver.Resize(820, 520); err != nil {
		t.Fatal(err)
	}
	if h.app.layout.frame.leftW >= wantLeft {
		t.Fatalf("expected narrow clamp below %v, got %v", wantLeft, h.app.layout.frame.leftW)
	}

	// Pressing Right at the clamped boundary must not overwrite wantLeft.
	focusSplitter(t, h, h.app.layout.split[shellSplitLeft].ID)
	h.key(gfx.KeyRight)
	if h.app.layout.left != wantLeft {
		t.Fatalf("narrow-boundary KeyRight clobbered layout.left = %v, want %v", h.app.layout.left, wantLeft)
	}

	// Growing the window back restores the wider preference.
	if err := h.driver.Resize(1400, 800); err != nil {
		t.Fatal(err)
	}
	if got := h.app.layout.frame.leftW; got != wantLeft {
		t.Fatalf("restored leftW after regrow = %v, want %v", got, wantLeft)
	}
}

// TestSplitterKeyboardAgentInspectorIsKept verifies that the arrow keys resize the plan and
// changes beside a conversation, that a window too narrow to dock them does not overwrite the
// width, and that ui-layout.json keeps it.
func TestSplitterKeyboardAgentInspectorIsKept(t *testing.T) {
	view := agentstest.EndedView()
	agentstest.Prompt(view, "Inspect splitter")
	h := startAgentSession(t, agentstest.NewSession(view))
	if err := h.driver.Resize(1600, 860); err != nil {
		t.Fatal(err)
	}
	lang := h.app.language()
	h.clickNamed(i18n.Shared(lang, "desktop.agents.openInEditor"))
	for _, tool := range []string{itemAgents, itemProject} {
		if h.app.chrome.isOpen(catalogIndex[tool]) {
			h.click(center(h.button(tool)))
		}
	}
	h.clickNamed(i18n.Shared(lang, "desktop.agents.inspector.title"))
	h.settle()
	// The panel learns the width it has to share from the frame that first shows it.
	h.redraw()

	// The splitter is the one the conversation names as its own.
	splitter := func() (gfx.Hit, bool) {
		for _, hit := range h.driver.Snapshot().Hits {
			if _, _, ok := h.app.chat.InspectorSplitter(hit.ID); ok {
				return hit, true
			}
		}
		return gfx.Hit{}, false
	}
	handle, ok := splitter()
	if !ok {
		t.Fatal("no splitter beside the conversation")
	}
	focusSplitter(t, h, handle.ID)
	kept := func() float32 {
		t.Helper()
		width, ok := h.app.layoutMemory.size(agentchat.InspectorSize)
		if !ok {
			t.Fatal("the width is not remembered")
		}
		return width
	}
	h.key(gfx.KeyLeft)
	first := kept()
	h.key(gfx.KeyLeft)
	want := kept()
	if want != first+16 {
		t.Fatalf("width after Left = %v, want %v", want, first+16)
	}

	if err := h.driver.Resize(820, 620); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := kept(); got != want {
		t.Fatalf("a narrow window made the width %v, want %v", got, want)
	}

	prefsDir := h.app.store.Dir()
	closeWindowViaRequest(t, h)
	h.app.shutdownSessions()
	if got := savedLayout(t, prefsDir).Sizes[agentchat.InspectorSize]; got != want {
		t.Fatalf("saved width = %v, want %v", got, want)
	}
}

// TestSplitterKeyboardRapidBackAndForthAndEditorSplit checks editor split routing via
// Viva Page.splitRoute directly and rapid bidirectional keyboard moves on a shell splitter.
func TestSplitterKeyboardRapidBackAndForthAndEditorSplit(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	if err := h.driver.Resize(1200, 760); err != nil {
		t.Fatal(err)
	}
	docs, _ := h.openTabs(t, 2)
	h.rightClickAt(h.tabHit(docs[1].name))
	h.clickNamed(h.shared("desktop.contextMenu.split"))
	h.clickNamed(h.shared("desktop.contextMenu.splitMoveRight"))
	h.settle()

	p := h.app.project
	if p == nil || p.terms.layout == nil || p.terms.layout.leaf() {
		t.Fatalf("expected split editor root node, got %+v", p)
	}
	split := &p.terms.layout.state
	posBefore := split.Pos
	focusSplitter(t, h, split.ID)
	h.key(gfx.KeyRight)
	if split.Pos != posBefore+16 {
		t.Fatalf("editor split Pos after Right = %v, want %v", split.Pos, posBefore+16)
	}
	h.key(gfx.KeyLeft)
	if split.Pos != posBefore {
		t.Fatalf("editor split Pos after Left = %v, want %v", split.Pos, posBefore)
	}

	// Rapid Right then Left on left shell splitter returns to exact original width.
	if !h.app.chrome.isOpen(catalogIndex[itemProject]) {
		h.click(center(h.button(itemProject)))
		h.settle()
	}
	leftBefore := h.app.layout.frame.leftW
	focusSplitter(t, h, h.app.layout.split[shellSplitLeft].ID)
	h.key(gfx.KeyRight)
	if got := h.app.layout.frame.leftW; got != leftBefore+16 {
		t.Fatalf("leftW after Right = %v, want %v", got, leftBefore+16)
	}
	h.key(gfx.KeyLeft)
	if got := h.app.layout.frame.leftW; got != leftBefore {
		t.Fatalf("leftW after Right+Left = %v, want %v", got, leftBefore)
	}
}
