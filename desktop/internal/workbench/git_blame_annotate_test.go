package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestBuildBlameAnnotateBlocksGroupsCommitsAndRanksAge(t *testing.T) {
	t1 := time.Date(2025, 1, 10, 10, 0, 0, 0, time.UTC).Unix()
	t2 := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC).Unix()
	t3 := time.Date(2026, 6, 23, 15, 30, 0, 0, time.UTC).Unix()
	lines := []core.GitBlameLine{
		{Line: 1, Hash: "aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111", AuthorName: "Alice", AuthorTime: t1},
		{Line: 2, Hash: "aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111", AuthorName: "Alice", AuthorTime: t1},
		{Line: 3, Hash: "bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222", AuthorName: "Bob", AuthorTime: t2},
		{Line: 4, Hash: "0000000000000000000000000000000000000000", AuthorName: "Not Committed Yet", AuthorTime: t3},
		{Line: 5, Hash: "0000000000000000000000000000000000000000", AuthorName: "Not Committed Yet", AuthorTime: t3},
		{Line: 6, Hash: "cccc3333cccc3333cccc3333cccc3333cccc3333", AuthorName: "Carol", AuthorTime: t3},
	}
	blocks := buildBlameAnnotateBlocks(lines)
	if len(blocks) != 4 {
		t.Fatalf("got %d blocks, want 4: %+v", len(blocks), blocks)
	}
	if blocks[0].startLine != 0 || blocks[0].endLine != 1 || blocks[0].authorName != "Alice" || blocks[0].ageBucket != 7 {
		t.Fatalf("block[0] = %+v, want lines 0..1 Alice oldest bucket 7", blocks[0])
	}
	if blocks[1].startLine != 2 || blocks[1].endLine != 2 || blocks[1].authorName != "Bob" || blocks[1].ageBucket <= 0 || blocks[1].ageBucket >= 7 {
		t.Fatalf("block[1] = %+v, want line 2 Bob mid bucket", blocks[1])
	}
	if !blocks[2].uncommitted || blocks[2].startLine != 3 || blocks[2].endLine != 4 {
		t.Fatalf("block[2] = %+v, want uncommitted lines 3..4", blocks[2])
	}
	if blocks[3].startLine != 5 || blocks[3].endLine != 5 || blocks[3].authorName != "Carol" || blocks[3].ageBucket != 0 {
		t.Fatalf("block[3] = %+v, want line 5 Carol newest bucket 0", blocks[3])
	}
}

func TestBlameAnnotateToggleHoverJumpAndContextMenu(t *testing.T) {
	dir := newTestRepository(t)
	filePath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(filePath, []byte("package main\n\nfunc main() {\n\tprintln(\"v1\")\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "main.go")
	gitRun(t, dir, "commit", "-m", "Initial main implementation")
	firstHash := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))

	if err := os.WriteFile(filePath, []byte("package main\n\nfunc main() {\n\tprintln(\"v1\")\n\tprintln(\"v2\")\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "main.go")
	gitRun(t, dir, "commit", "-m", "Add second print statement")
	secondHash := strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))

	// Add an uncommitted line on disk so blame reports both committed and uncommitted blocks.
	if err := os.WriteFile(filePath, []byte("package main\n\nfunc main() {\n\tprintln(\"v1\")\n\tprintln(\"v2\")\n\tprintln(\"wip\")\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.app.openFile(p, filePath)
	h.settleChain()
	d := p.docs.byPath(filePath)
	if d == nil {
		t.Fatal("expected main.go to open")
	}
	h.app.focusDocument(d.id)
	h.redraw()
	textLeftBefore := d.view.TextLeft()

	// Toggle Annotate with Git Blame ON.
	h.app.toggleBlameAnnotate(p, d, surfaceContextMenu)
	h.settleChain()
	h.redraw()
	if !d.annotate.active || d.annotate.loading || len(d.annotate.blocks) < 3 {
		t.Fatalf("unexpected annotate state: active=%v loading=%v blocks=%+v", d.annotate.active, d.annotate.loading, d.annotate.blocks)
	}
	if !d.view.BlameGutterActive() {
		t.Fatal("expected editorview blame gutter to be active")
	}
	if d.view.TextLeft() <= textLeftBefore {
		t.Fatalf("expected textLeft to shift right for annotation gutter: before=%v after=%v", textLeftBefore, d.view.TextLeft())
	}

	// Hover over line 4 (0-based index 4: println("v2"), secondHash) and verify hover card opens
	// and loads the commit subject.
	blameX := textLeftBefore + 24
	line4Y := d.view.LineTop(4) + d.view.LineHeight()/2
	if err := h.driver.Move(blameX, line4Y); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.redraw()
	if !d.annotate.hoverOpen {
		t.Fatal("expected blame hover card to be open")
	}
	if _, ok := p.blame.details[secondHash]; !ok {
		t.Fatalf("expected commit detail cached for %s", secondHash)
	}
	if !h.shows("Add second print statement") {
		t.Fatal("expected hover card to show commit subject")
	}
	if !h.shows(shortHash(secondHash)) {
		t.Fatalf("expected hover card to show short hash %s", shortHash(secondHash))
	}

	// Click on line 0 (firstHash) and verify Git Log opens and selects firstHash.
	line0Y := d.view.LineTop(0) + d.view.LineHeight()/2
	h.click(gfx.Point{X: blameX, Y: line0Y})
	h.settleChain()
	h.redraw()
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) || h.app.layout.gitTab != gitTabLog {
		t.Fatalf("expected Git Log tab open, got open=%v tab=%v", h.app.chrome.isOpen(catalogIndex[itemGit]), h.app.layout.gitTab)
	}
	if p.log.selected != firstHash {
		t.Fatalf("log.selected = %q, want %q", p.log.selected, firstHash)
	}
	if d.annotate.hoverOpen {
		t.Fatal("expected hover card to close after clicking annotation block")
	}

	// Right-click on the annotation gutter shows Close Annotations, Show in Git Log, Show Diff,
	// Show Line History and Copy Revision Number.
	if err := h.driver.ClickButton(blameX, line0Y, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	h.settle()
	lang := h.app.language()
	for _, key := range []string{
		"git.blame.hide",
		"desktop.git.blame.showInLog",
		"git.blame.showDiff",
		"desktop.editorMenu.lineHistory",
		"git.blame.copyRevision",
	} {
		want := i18n.Shared(lang, key)
		if !h.hasPopupItem(want) {
			t.Errorf("expected blame gutter context menu to contain %q (%s)", want, key)
		}
	}

	// Toggle OFF restores the original textLeft width.
	h.app.toggleBlameAnnotate(p, d, surfaceContextMenu)
	h.redraw()
	if d.view.BlameGutterActive() {
		t.Fatal("expected blame gutter to be closed")
	}
	if d.view.TextLeft() != textLeftBefore {
		t.Fatalf("expected textLeft to restore to %v, got %v", textLeftBefore, d.view.TextLeft())
	}
}

func TestCopyRevisionToClipboardLogsFailure(t *testing.T) {
	saved := blameCopyText
	clipboardErr := errors.New("clipboard unavailable")
	blameCopyText = func(string) error { return clipboardErr }
	t.Cleanup(func() { blameCopyText = saved })

	logger := &locateCaptureLog{}
	a := &App{
		logSink: logger,
		chrome:  newChromeState(),
		text:    i18n.For(i18n.English),
		now:     time.Now,
	}
	a.copyBlameRevision(blameAnnotateBlock{hash: strings.Repeat("a", 40)}, surfaceContextMenu)

	if got := logger.find(operationFailedEvent, "clipboard_copy", ""); got != 1 {
		t.Fatalf("clipboard_copy operationFailed events = %d, want 1", got)
	}
	if a.notice != clipboardErr.Error() {
		t.Fatalf("notice = %q, want %q", a.notice, clipboardErr.Error())
	}
	logger.mu.Lock()
	defer logger.mu.Unlock()
	var actionOp, failOp string
	for _, ev := range logger.events {
		switch ev.event {
		case "app.action.performed":
			actionOp = ev.op
		case operationFailedEvent:
			failOp = ev.op
		}
	}
	if actionOp == "" || failOp != actionOp {
		t.Fatalf("operationFailed op = %q, want action op %q", failOp, actionOp)
	}
}
