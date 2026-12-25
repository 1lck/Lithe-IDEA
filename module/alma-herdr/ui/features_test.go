package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"alma-herdr/core"
	"alma-herdr/prompt"
	"alma-herdr/theme"
)

func TestArchiveRestoreAndDeleteWithConfirmation(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight})

	// Active session ("Relay backoff") shows Archive and Delete buttons.
	if err := sess.ClickLabel("Archive Relay backoff"); err != nil {
		t.Fatalf("click archive: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after archive: %v", err)
	}
	if app.ActiveSessionID() == "s-claude-relay" {
		t.Fatal("archived session should no longer be active")
	}
	if !sess.HasText("Archived") {
		t.Fatal("expected collapsible Archived section after archiving")
	}

	// Expand Archived section and restore it.
	if err := sess.ClickLabel("Archived section"); err != nil {
		t.Fatalf("expand Archived section: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after expand archived: %v", err)
	}
	if err := sess.ClickLabel("Restore Relay backoff"); err != nil {
		t.Fatalf("click restore: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after restore: %v", err)
	}
	if app.ActiveSessionID() != "s-claude-relay" {
		t.Fatalf("restored session should become active, got %q", app.ActiveSessionID())
	}

	// Delete requires two-step confirmation; Cancel keeps it, Remove hides it.
	if err := sess.ClickLabel("Delete Relay backoff"); err != nil {
		t.Fatalf("click delete: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after delete click: %v", err)
	}
	if !sess.HasText("Remove") || !sess.HasText("Cancel") {
		t.Fatalf("expected inline delete confirmation buttons; texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Cancel delete"); err != nil {
		t.Fatalf("click cancel delete: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after cancel: %v", err)
	}
	if app.ActiveSessionID() != "s-claude-relay" {
		t.Fatal("cancelling delete should keep session")
	}

	if err := sess.ClickLabel("Delete Relay backoff"); err != nil {
		t.Fatalf("click delete again: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest before confirm: %v", err)
	}
	if err := sess.ClickLabel("Confirm delete"); err != nil {
		t.Fatalf("click confirm delete: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after confirm delete: %v", err)
	}
	if _, ok := app.Backend().Session("s-claude-relay"); ok {
		t.Fatal("deleted session should not be returned by backend")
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

	if err := sess.ClickLabel("+ New session"); err != nil {
		t.Fatalf("open launcher: %v", err)
	}
	if err := sess.ClickLabel("New pi session"); err != nil {
		t.Fatalf("click New pi session: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after failed launch: %v", err)
	}
	if !sess.HasText("pi CLI not found") {
		t.Fatalf("expected friendly missing-CLI title, texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Retry launch"); err != nil {
		t.Fatalf("click retry: %v", err)
	}
	if backend.attempts != 2 {
		t.Fatalf("retry attempts = %d, want 2", backend.attempts)
	}
	if err := sess.ClickLabel("Dismiss launch error"); err != nil {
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
	if err := os.MkdirAll(filepath.Join(dir, "ui"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ui", "chat_panel.go"), []byte("package ui\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".claude", "commands"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "commands", "release.md"), []byte("# release\n"), 0644); err != nil {
		t.Fatal(err)
	}

	store := NewDemoStore()
	for i := range store.sessions {
		store.sessions[i].Cwd = dir
	}
	app, sess := openTestSession(t, Options{Backend: store, Mode: theme.ModeLight, Workspace: dir})
	ps := app.pane(app.ActiveSessionID())

	// 1. Trigger '/' via toolbar button and pick a command.
	if err := sess.ClickLabel("Slash command"); err != nil {
		t.Fatalf("click Slash command: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after slash click: %v", err)
	}
	if !sess.HasText("/compact") {
		t.Fatalf("expected /compact in slash completion popup; texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Insert /compact"); err != nil {
		t.Fatalf("click Insert /compact: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after insert slash: %v", err)
	}
	if ps.draft != "/compact " {
		t.Fatalf("draft = %q, want %q", ps.draft, "/compact ")
	}

	// Custom project command is discovered when filtered.
	ps.draft = "/rel"
	if err := sess.Frame(); err != nil {
		t.Fatalf("Frame for custom command: %v", err)
	}
	if !sess.HasText("/release") {
		t.Fatalf("expected custom project command /release; texts=%v", sess.Texts())
	}

	// 2. Trigger '@' mention and pick workspace file.
	ps.draft = "check @chat_p"
	if err := sess.Frame(); err != nil {
		t.Fatalf("Frame for mention: %v", err)
	}
	if !sess.HasText("chat_panel.go") {
		t.Fatalf("expected workspace file chat_panel.go in @ popup; texts=%v", sess.Texts())
	}
	if err := sess.ClickLabel("Insert chat_panel.go"); err != nil {
		t.Fatalf("click Insert chat_panel.go: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest after insert mention: %v", err)
	}
	if !strings.HasSuffix(ps.draft, "@ui/chat_panel.go ") {
		t.Fatalf("draft = %q, want suffix %q", ps.draft, "@ui/chat_panel.go ")
	}
}
