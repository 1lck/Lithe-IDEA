package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/prompt"
	"alma-herdr/theme"

	"github.com/vivaui/viva/headless"
)

// menu picks an item of the menu of a row.
func menu(t *testing.T, sess *headless.Session, row, item string) {
	t.Helper()
	if err := errors.Join(sess.RightClickLabel(row), sess.Rest()); err != nil {
		t.Fatalf("menu of %s: %v", row, err)
	}
	click(t, sess, item)
}

func TestPutAwayReadReopenAndDelete(t *testing.T) {
	a, sess := openTestSession(t, Options{Mode: theme.ModeLight})
	const id, title = "s-omp-hosts", "Hosts list refactor"
	click(t, sess, title)
	menu(t, sess, title, "Archive")
	if a.ActiveSessionID() == id || slices.ContainsFunc(a.listedSessions(), func(s core.Session) bool { return s.ID == id }) {
		t.Fatal("an archived conversation must leave the list and the page")
	}

	// Among the past ones it can be read, but not written to.
	click(t, sess, "Past chats")
	click(t, sess, title)
	if a.ActiveSessionID() != id || fields(sess) != 0 || !sess.HasText("Reopen") {
		t.Fatalf("a past conversation must open to be read: active = %q, %d message boxes", a.ActiveSessionID(), fields(sess))
	}
	click(t, sess, "Back to conversations")
	if a.ActiveSessionID() == id {
		t.Fatal("the list does not have the past conversation that is still open")
	}
	click(t, sess, "Past chats")
	click(t, sess, title)
	click(t, sess, "Reopen "+title)
	if a.ActiveSessionID() != id || fields(sess) != 1 || sess.HasText("Reopen") {
		t.Fatal("a reopened conversation must be in the list and open")
	}

	menu(t, sess, title, "Delete")
	click(t, sess, "Cancel")
	if _, ok := a.Backend().Session(id); !ok {
		t.Fatal("Cancel deleted the conversation")
	}
	menu(t, sess, title, "Delete")
	click(t, sess, "Remove")
	if _, ok := a.Backend().Session(id); ok {
		t.Fatal("the conversation is still there")
	}
}

// The buttons in a row are not the row: they do not open it.
func TestThePermissionOfARowIsSwitchedWithoutOpeningIt(t *testing.T) {
	a, sess := openTestSession(t, Options{Mode: theme.ModeLight})
	open := a.ActiveSessionID()
	click(t, sess, "Flaky deploy check: Auto mode")
	click(t, sess, "Full access")
	await(t, sess, "the new tier", func() bool {
		s, _ := a.Backend().Session("s-codex-deploy")
		return s.EffectivePermissionMode() == core.PermissionBypass
	})
	if a.ActiveSessionID() != open {
		t.Fatalf("%q was opened", a.ActiveSessionID())
	}
}

func TestPermissionLabels(t *testing.T) {
	for mode, want := range map[string]string{
		core.PermissionAsk: "Ask every time", core.PermissionAuto: "Auto mode", core.PermissionBypass: "Full access",
		"plan": "Plan", "": "Permission mode",
	} {
		if got := permLabel(mode); got != want {
			t.Errorf("permLabel(%q) = %q, want %q", mode, got, want)
		}
	}
}

type failingLaunchBackend struct {
	*DemoStore
	launchErr error
	attempts  int
}

func (b *failingLaunchBackend) CreateSession(_ context.Context, spec core.LaunchSpec) (core.Session, error) {
	b.attempts++
	if b.launchErr != nil {
		return core.Session{}, b.launchErr
	}
	return b.DemoStore.CreateSession(context.Background(), spec)
}

func TestMissingCLILaunchShowsFriendlyErrorWithRetryAndDismiss(t *testing.T) {
	backend := &failingLaunchBackend{
		DemoStore: NewDemoStore(),
		launchErr: errors.New(`cannot start "pi": No such file or directory (os error 2)`),
	}
	_, sess := openTestSession(t, Options{Backend: backend, Mode: theme.ModeLight})

	if err := sess.ClickLabel("New chat"); err != nil {
		t.Fatalf("open launcher: %v", err)
	}
	if err := sess.ClickLabel("New pi chat"); err != nil {
		t.Fatalf("click New pi session: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after failed launch: %v", err)
	}
	if !sess.HasText("pi CLI not found") {
		t.Fatalf("expected friendly missing-CLI title, texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Retry"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	if backend.attempts != 2 {
		t.Fatalf("retry attempts = %d, want 2", backend.attempts)
	}
	if err := sess.ClickLabel("Dismiss"); err != nil {
		t.Fatalf("click dismiss: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after dismiss: %v", err)
	}
	if sess.HasText("pi CLI not found") {
		t.Fatal("launch error banner should disappear after Dismiss")
	}
}

func TestCodexFooterWithSpacesInModelName(t *testing.T) {
	screen := "\n› fix the layout\n\n  GPT-6.3 Astra high · ~/Dev/OpenRes/Lithe-core-rust\n"
	model, effort := prompt.CodexFooter(screen)
	if model != "GPT-6.3 Astra" || effort != "high" {
		t.Fatalf("CodexFooter = (%q, %q), want (%q, %q)", model, effort, "GPT-6.3 Astra", "high")
	}
}

func TestComposerSlashAndMentionCompletion(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ui", "chat_panel.go"), []byte("package ui\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := NewDemoStore()
	for i := range store.sessions {
		store.sessions[i].Cwd = dir
	}
	a, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight, Workspace: dir})
	a.files.folders = map[string]*folderFiles{dir: {at: time.Now(), list: listFiles(dir)}}
	ps := a.pane(a.ActiveSessionID())
	pick := func(label string) {
		t.Helper()
		if err := errors.Join(sess.Frame(), sess.Rest(), sess.ClickLabel(label), sess.Rest()); err != nil {
			t.Fatalf("click %s: %v; texts=%v", label, err, sess.Texts())
		}
	}

	ps.draft = "/comp"
	pick("/compact")
	if ps.draft != "/compact " {
		t.Fatalf("draft = %q, want %q", ps.draft, "/compact ")
	}
	ps.draft = "/rel" // the project's own
	pick("/release")
	if ps.draft != "/release " {
		t.Fatalf("draft = %q, want %q", ps.draft, "/release ")
	}
	ps.draft = "ask @expl"
	pick("@Explore")
	if !strings.HasPrefix(ps.draft, "ask @") || !strings.Contains(ps.draft, "Explore") {
		t.Fatalf("draft = %q, want the subagent in it", ps.draft)
	}
	ps.draft = "check @chat_p"
	pick("chat_panel.go")
	if ps.draft != "check @ui/chat_panel.go " {
		t.Fatalf("draft = %q, want the file by its path", ps.draft)
	}
}
