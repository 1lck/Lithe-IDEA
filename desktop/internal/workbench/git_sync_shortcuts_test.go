package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

// Regression test for #2406: a user binding on git.pull opens the Pull dialog.
func TestGitPullUserShortcutOpensPullDialog(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	chord, ok := keymap.Parse(keymap.Primary|gfx.ModifierAlt, "p")
	if !ok {
		t.Fatal("failed to parse Primary+Alt+P")
	}
	h.app.settings.Keymap = h.app.settings.Keymap.With("git.pull", []keymap.Chord{chord})
	h.app.invalidator.Invalidate()
	h.settle()

	if _, err := h.driver.ShortcutChord(chord.Modifiers, 'p'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if p.log.sync.dialog != syncDialogPull {
		t.Fatal("git.pull shortcut did not open the Pull dialog")
	}
}

// Regression test for #2406: the default git.push shortcut opens the Push dialog.
func TestGitPushDefaultShortcutOpensPushDialog(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)

	if _, err := h.driver.ShortcutChord(keymap.Primary|gfx.ModifierShift, 'k'); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !p.review.push.open {
		t.Fatal("git.push default shortcut did not open the Push dialog")
	}
}

// Regression test for #2643: binding a shortcut (such as Ctrl+K) to git.commit opens the
// Commit tool window on its Changes tab and focuses the commit message field instead of
// showing an "Enter a commit message" toast without opening Commit.
func TestGitCommitShortcutOpensCommitPanelAndFocusesMessage(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.open(dir)
	p := h.app.project
	if h.app.chrome.isOpen(catalogIndex[itemCommit]) {
		t.Fatal("Commit tool window started open unexpectedly")
	}
	h.app.layout.commitTab = commitTabShelf

	// Primary+K is AI inline edit, and Primary is Ctrl outside macOS; this chord is free on every
	// platform.
	chord, ok := keymap.Parse(gfx.ModifierControl|gfx.ModifierAlt|gfx.ModifierShift, "k")
	if !ok {
		t.Fatal("failed to parse Ctrl+Alt+Shift+K")
	}
	h.app.settings.Keymap = h.app.settings.Keymap.With("git.commit", []keymap.Chord{chord})
	h.app.invalidator.Invalidate()
	h.settle()

	if _, err := h.driver.ShortcutChord(chord.Modifiers, 'k'); err != nil {
		t.Fatal(err)
	}
	h.settle()

	if !h.app.chrome.isOpen(catalogIndex[itemCommit]) {
		t.Fatalf("git.commit shortcut did not open the Commit tool window (notice=%q)", h.app.notice)
	}
	if h.app.layout.commitTab != commitTabChanges {
		t.Fatalf("commitTab = %d, want commitTabChanges (%d)", h.app.layout.commitTab, commitTabChanges)
	}
	if h.app.notice != "" {
		t.Fatalf("unexpected notice %q when opening Commit tool window", h.app.notice)
	}
	if err := h.driver.Type("Explain the change"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := p.commit.message(); got != "Explain the change" {
		t.Fatalf("commit message = %q, want %q (message field did not receive focus)", got, "Explain the change")
	}

	// Stage the change and focus away; invoking git.commit from Find Action with a draft message
	// refocuses the Commit message without committing prematurely.
	h.stageAll(p)
	h.clickNamed(h.app.text.Commit.ChangeList)
	h.settle()
	var commitCmd command
	for _, cmd := range h.app.commands() {
		if cmd.id == "git.commit" {
			commitCmd = cmd
			break
		}
	}
	if commitCmd.id == "" {
		t.Fatal("missing git.commit command")
	}
	h.app.runCommand(commitCmd, surfacePalette)
	h.settle()
	if got := gitRun(t, dir, "log", "-1", "--format=%s"); got != "initial" {
		t.Fatalf("last commit = %q, want no premature commit", got)
	}
	if h.app.notice != "" {
		t.Fatalf("unexpected notice %q after git.commit command", h.app.notice)
	}
	if err := h.driver.Type("!"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := p.commit.message(); got != "Explain the change!" {
		t.Fatalf("commit message after refocus = %q, want %q", got, "Explain the change!")
	}
}

// Regression test for #2643: invoking git.commitPush when the Commit panel is closed or the
// message is empty opens Commit on its Changes tab and focuses the message field instead of
// leaving Commit closed with an "Enter a commit message" toast.
func TestGitCommitAndPushCommandOpensCommitPanelWhenEmpty(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.open(dir)
	p := h.app.project

	var commitPushCmd command
	for _, cmd := range h.app.commands() {
		if cmd.id == "git.commitPush" {
			commitPushCmd = cmd
			break
		}
	}
	if commitPushCmd.id == "" {
		t.Fatal("missing git.commitPush command")
	}
	h.app.runCommand(commitPushCmd, surfacePalette)
	h.settle()

	if !h.app.chrome.isOpen(catalogIndex[itemCommit]) {
		t.Fatalf("git.commitPush did not open Commit tool window (notice=%q)", h.app.notice)
	}
	if h.app.layout.commitTab != commitTabChanges {
		t.Fatalf("commitTab = %d, want commitTabChanges (%d)", h.app.layout.commitTab, commitTabChanges)
	}
	if h.app.notice != "" {
		t.Fatalf("unexpected notice %q when opening Commit from closed", h.app.notice)
	}
	if err := h.driver.Type("Ready to push"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := p.commit.message(); got != "Ready to push" {
		t.Fatalf("commit message = %q, want %q", got, "Ready to push")
	}

	// When Commit is already open on Changes with an empty message, git.commitPush asks for a
	// message and focuses the field; when Commit is on another tab while open, git.commit
	// switches back to Changes without an error notice.
	p.commit.resetMessage()
	h.settle()
	h.app.runCommand(commitPushCmd, surfacePalette)
	h.settle()
	if h.app.notice != h.app.text.Commit.EnterMessage {
		t.Fatalf("notice = %q, want %q", h.app.notice, h.app.text.Commit.EnterMessage)
	}

	h.app.notice = ""
	h.app.layout.commitTab = commitTabStash
	h.settle()
	for _, cmd := range h.app.commands() {
		if cmd.id == "git.commit" {
			h.app.runCommand(cmd, surfacePalette)
			break
		}
	}
	h.settle()
	if h.app.layout.commitTab != commitTabChanges {
		t.Fatalf("commitTab after git.commit from Stash = %d, want commitTabChanges (%d)", h.app.layout.commitTab, commitTabChanges)
	}
	if h.app.notice != "" {
		t.Fatalf("unexpected notice %q after switching from Stash to Changes", h.app.notice)
	}
}
