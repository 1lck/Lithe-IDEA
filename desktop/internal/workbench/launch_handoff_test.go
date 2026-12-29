package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// The inbox keeps the launches that come before the window opens, in order and up to its bound,
// then hands the window every later one; closing it releases the claim once and drops the rest.
func TestLaunchInboxQueuesUntilTheWindowAndReleasesOnce(t *testing.T) {
	var nilInbox *LaunchInbox
	if nilInbox.attach(func([]string) {}) != 0 || nilInbox.close() != 0 {
		t.Fatal("a process without a claim reported launches")
	}
	inbox := NewLaunchInbox()
	releases := 0
	inbox.Claimed(func() { releases++ })
	for index := range maxQueuedLaunches + 2 {
		inbox.Receive([]string{"--", strconv.Itoa(index)})
	}
	var delivered []string
	dropped := inbox.attach(func(args []string) { delivered = append(delivered, args[1]) })
	if dropped != 2 || len(delivered) != maxQueuedLaunches || delivered[0] != "0" || delivered[maxQueuedLaunches-1] != strconv.Itoa(maxQueuedLaunches-1) {
		t.Fatalf("attach delivered %q and dropped %d", delivered, dropped)
	}
	inbox.Receive([]string{"--", "later"})
	if delivered[len(delivered)-1] != "later" {
		t.Fatalf("a launch after the window opened was not delivered: %q", delivered)
	}
	if inbox.close() != 0 || releases != 1 {
		t.Fatalf("close released the claim %d times", releases)
	}
	inbox.Receive([]string{"--", "closing"})
	if delivered[len(delivered)-1] != "later" {
		t.Fatal("a launch was delivered after the window loop ended")
	}
	if inbox.close() != 1 || releases != 1 {
		t.Fatalf("a second close released %d times or lost the dropped launch", releases)
	}
}

// A later start's folder opens as a project and its file in an editor-only tab of this window. A
// folder handed while that tab is shown goes to a project tab, even the folder the file is in, a
// folder already open is shown again, and arguments that are not a launch open nothing and say so.
func TestHandedLaunchesOpenInTheRunningWindow(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	alpha, beta = resolvedPath(t, alpha), resolvedPath(t, beta)
	file := filepath.Join(beta, "中文 notes.txt")
	if err := os.WriteFile(file, []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inbox := NewLaunchInbox()
	h.app.launches = inbox
	h.app.attachLaunches()
	t.Cleanup(h.app.closeLaunches)
	s := h.app.sessions

	inbox.Receive([]string{"--", alpha})
	h.await("handed folder", func() bool { return h.app.project != nil && h.app.project.root == alpha })
	h.settleTabs()
	inbox.Receive([]string{"--", file})
	h.await("handed file", func() bool {
		return s.active.documentOnly && s.active.project != nil && s.active.project.docs.byPath(file) != nil
	})
	h.settleTabs()
	inbox.Receive([]string{"--", beta})
	h.await("folder of the shown file", func() bool {
		return !s.active.documentOnly && s.active.project != nil && s.active.project.root == beta
	})
	h.settleTabs()
	inbox.Receive([]string{"--", alpha})
	h.await("folder already open", func() bool { return s.active == h.app })
	if len(s.list) != 3 {
		t.Fatalf("handed launches made %d tabs, want 3", len(s.list))
	}
	// A file handed while a project tab is shown gets an editor-only tab of its own, beside the
	// project and the other editor-only tab of the same folder.
	second := filepath.Join(beta, "second.txt")
	if err := os.WriteFile(second, []byte("second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inbox.Receive([]string{"--", second})
	h.await("second file of the folder", func() bool {
		return s.active.documentOnly && s.active.project != nil && s.active.project.docs.byPath(second) != nil
	})
	h.settleTabs()
	if len(s.list) != 4 {
		t.Fatalf("handed launches made %d tabs, want 4", len(s.list))
	}

	// A process started for another window keeps its own; arguments that ask for one are refused.
	shown := s.active
	refused := h.app.text.Errors.OpenFailed(errLaunchNotHandedOff.Error())
	inbox.Receive([]string{"--new-window", "--", beta})
	h.await("refused launch", func() bool {
		return slices.ContainsFunc(shown.notifications.list, func(n *notification) bool { return n.text == refused })
	})
	if len(s.list) != 4 || s.active != shown {
		t.Fatal("a refused launch opened or switched a tab")
	}
}

// Finder's Open With on a folder opens it as a project, as a handed launch does.
func TestSystemDocumentFolderOpensAsProject(t *testing.T) {
	h, alpha, _ := newTabsHarness(t)
	alpha = resolvedPath(t, alpha)
	h.app.openSystemDocument(alpha)
	h.await("system folder", func() bool { return h.app.project != nil && h.app.project.root == alpha })
	if h.app.documentOnly || len(h.app.sessions.list) != 1 {
		t.Fatal("a folder from Finder opened as a document")
	}
}

// resolvedPath is path without symbolic links, as a launch resolves it; a temporary folder on
// macOS is reached through one.
func resolvedPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}
