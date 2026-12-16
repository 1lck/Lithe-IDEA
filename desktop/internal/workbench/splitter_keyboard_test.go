package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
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

// TestSplitterKeyboardAgentInspectorAndNoNarrowClobber verifies keyboard resizing of the
// docked agent inspector and that narrowing the window does not overwrite its preferred width.
func TestSplitterKeyboardAgentInspectorAndNoNarrowClobber(t *testing.T) {
	conversation := sampleAgentConversation()
	fixturePrompt(conversation.transcript, "Inspect splitter")
	fixtureAccepted(conversation.transcript, 1)
	h, _ := showAgentConversationWith(t, conversation)
	if err := h.driver.Resize(1600, 860); err != nil {
		t.Fatal(err)
	}
	h.app.openAgentTab(h.app.project, conversation)
	if h.app.chrome.isOpen(catalogIndex[itemAgents]) {
		h.click(center(h.button(itemAgents)))
		h.settle()
	}
	if h.app.chrome.isOpen(catalogIndex[itemProject]) {
		h.click(center(h.button(itemProject)))
		h.settle()
	}
	in := h.app.agentInspectorOf(conversation)
	in.open = true
	h.redraw()
	h.redraw()

	before := in.width
	focusSplitter(t, h, in.split.ID)
	h.key(gfx.KeyLeft)
	if got := in.width; got != before+16 {
		t.Fatalf("agent inspector width after Left = %v, want %v", got, before+16)
	}
	wantWidth := in.width

	// Narrowing below the docked breakpoint switches the inspector to overlay without overwriting in.width.
	if err := h.driver.Resize(820, 620); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if in.width != wantWidth {
		t.Fatalf("narrow resize clobbered inspector width = %v, want %v", in.width, wantWidth)
	}

	prefsDir := h.app.store.Dir()
	closeWindowViaRequest(t, h)
	h.app.shutdownSessions()
	saved := savedLayout(t, prefsDir)
	if got := saved.Sizes["agents.inspector"]; got != wantWidth {
		t.Fatalf("saved agents.inspector = %v, want %v", got, wantWidth)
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

// TestSplitterKeyboardAgentInspectorBoundsMaxWidth verifies that the docked agent inspector
// splitter bounds Pos at agentInspectorMaxWidth so KeyLeft, KeyHome, and pointer drags never
// move split.Pos past max width and bounce back on the next frame, while End/Home still span
// [agentInspectorMinWidth, agentInspectorMaxWidth].
func TestSplitterKeyboardAgentInspectorBoundsMaxWidth(t *testing.T) {
	conversation := sampleAgentConversation()
	fixturePrompt(conversation.transcript, "Inspect max splitter")
	fixtureAccepted(conversation.transcript, 1)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &agentCore{answers: map[string]string{"agents.prompt": `{"turn":1}`}}
	var in *agentInspector
	var onKeyPos []float32
	h := newHarnessWithDriver(t, Options{
		Kernel:      &testKernel{Client: core.NewClient()},
		Store:       store.At(dir),
		Languages:   []string{"en-US"},
		AgentKernel: agents.NewClient(kernel),
	}, func(config app.Config) (*app.Driver, func(), error) {
		origOnKey := config.OnKey
		config.OnKey = func(event gfx.KeyEvent) gfx.EventResult {
			res := origOnKey(event)
			if in != nil && !event.Release {
				onKeyPos = append(onKeyPos, in.split.Pos)
			}
			return res
		}
		driver, err := app.NewDriver(config, nil)
		if err != nil {
			return nil, nil, err
		}
		return driver, driver.Close, nil
	})
	h.open(t.TempDir())
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{conversation.agent}
	v.configured = true
	v.conversations = []*agentConversation{conversation}
	if err := h.driver.Resize(1600, 860); err != nil {
		t.Fatal(err)
	}
	h.app.openAgentTab(h.app.project, conversation)
	if h.app.chrome.isOpen(catalogIndex[itemAgents]) {
		h.click(center(h.button(itemAgents)))
		h.settle()
	}
	if h.app.chrome.isOpen(catalogIndex[itemProject]) {
		h.click(center(h.button(itemProject)))
		h.settle()
	}
	in = h.app.agentInspectorOf(conversation)
	in.open = true
	h.redraw()
	h.redraw()

	wantMinPos := in.bodyWidth - shellSplitter - agentInspectorMinWidth
	wantMaxPos := in.bodyWidth - shellSplitter - agentInspectorMaxWidth
	if in.bodyWidth <= agentCenterMinWidth+shellSplitter+agentInspectorMaxWidth {
		t.Fatalf("bodyWidth = %v too narrow for max inspector test", in.bodyWidth)
	}

	focusSplitter(t, h, in.split.ID)
	h.key(gfx.KeyEnd)
	if in.width != agentInspectorMinWidth || in.split.Pos != wantMinPos {
		t.Fatalf("after KeyEnd: width=%v split.Pos=%v, want width=%v split.Pos=%v", in.width, in.split.Pos, agentInspectorMinWidth, wantMinPos)
	}

	// KeyHome jumps directly to max width without moving split.Pos past wantMaxPos before repaint.
	onKeyPos = nil
	h.key(gfx.KeyHome)
	if len(onKeyPos) == 0 || onKeyPos[len(onKeyPos)-1] != wantMaxPos {
		t.Fatalf("immediately after KeyHome (before repaint): split.Pos = %v, want %v (must not overshoot max width)", onKeyPos, wantMaxPos)
	}
	if in.width != agentInspectorMaxWidth || in.split.Pos != wantMaxPos {
		t.Fatalf("after KeyHome: width=%v split.Pos=%v, want width=%v split.Pos=%v", in.width, in.split.Pos, agentInspectorMaxWidth, wantMaxPos)
	}

	// At max width, KeyLeft and KeyHome must keep split.Pos clamped at wantMaxPos both in OnKey and after repaint.
	for _, key := range []gfx.Key{gfx.KeyLeft, gfx.KeyHome} {
		onKeyPos = nil
		h.key(key)
		if len(onKeyPos) == 0 || onKeyPos[len(onKeyPos)-1] != wantMaxPos {
			t.Fatalf("immediately after %v at max width (before repaint): split.Pos = %v, want %v", key, onKeyPos, wantMaxPos)
		}
		if in.width != agentInspectorMaxWidth || in.split.Pos != wantMaxPos {
			t.Fatalf("after %v at max width: width=%v split.Pos=%v, want width=%v split.Pos=%v", key, in.width, in.split.Pos, agentInspectorMaxWidth, wantMaxPos)
		}
	}

	// Pointer drag past max width must also clamp split.Pos at wantMaxPos while dragging.
	hit := splitterHit(t, h, in.split.ID)
	pt := center(hit.Bounds)
	if err := h.driver.Press(pt.X, pt.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Move(pt.X-120, pt.Y); err != nil {
		t.Fatal(err)
	}
	if in.split.Pos != wantMaxPos {
		t.Fatalf("during drag past max width: split.Pos = %v, want %v", in.split.Pos, wantMaxPos)
	}
	if err := h.driver.Release(pt.X-120, pt.Y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if in.width != agentInspectorMaxWidth || in.split.Pos != wantMaxPos {
		t.Fatalf("after drag release: width=%v split.Pos=%v, want width=%v split.Pos=%v", in.width, in.split.Pos, agentInspectorMaxWidth, wantMaxPos)
	}

	// KeyRight still shrinks the inspector from max width by one step.
	h.key(gfx.KeyRight)
	if in.width != agentInspectorMaxWidth-16 || in.split.Pos != wantMaxPos+16 {
		t.Fatalf("after KeyRight from max width: width=%v split.Pos=%v, want width=%v split.Pos=%v", in.width, in.split.Pos, agentInspectorMaxWidth-16, wantMaxPos+16)
	}
}
