package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"alma-herdr/transcript"
)

func writeCodex(t *testing.T, home, id, lines string) {
	t.Helper()
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "20")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	text := `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"/work/` + id + `"}}` + "\n" + lines
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-20T11-00-00-"+id+".jsonl"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestUntitledSessionsAreNamedWithoutKeepingTheirMessages(t *testing.T) {
	home := t.TempDir()
	writeCodex(t, home, "asked", `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Fix the build"}]}}`+"\n")
	writeCodex(t, home, "blank", "")
	b := New(Config{DiscoverOptions: transcript.DiscoverOptions{HomeDir: home}})
	defer b.Close()
	if err := b.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	if n := len(b.Sessions()); n != 2 {
		t.Fatalf("%d sessions before their files were read, want 2", n)
	}
	b.loadUntitled(context.Background())
	got := b.Sessions()
	if len(got) != 1 || got[0].TurnTitle != "Fix the build" {
		t.Fatalf("sessions = %+v, want the one with a message, named by it", got)
	}
	if st := b.sessions[got[0].ID]; st.loaded || len(st.items) != 0 {
		t.Errorf("naming the session kept %d of its messages", len(st.items))
	}
	if page := b.ChatPage(got[0].ID, 80); len(page.Items) != 1 {
		t.Errorf("opened, it has %d messages, want 1", len(page.Items))
	}
}

func TestListsFollowTheState(t *testing.T) {
	home := t.TempDir()
	writeCodex(t, home, "one", `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}}`+"\n")
	b := New(Config{DiscoverOptions: transcript.DiscoverOptions{HomeDir: home}})
	defer b.Close()
	if err := b.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	counts := func(sessions, archived, workspaces int) {
		t.Helper()
		if s, a, w := len(b.Sessions()), len(b.ArchivedSessions()), len(b.Workspaces()); s != sessions || a != archived || w != workspaces {
			t.Fatalf("%d sessions, %d archived, %d workspaces; want %d, %d, %d", s, a, w, sessions, archived, workspaces)
		}
	}
	counts(1, 0, 1)
	id := b.Sessions()[0].ID
	if err := b.SetArchived(id, true); err != nil {
		t.Fatal(err)
	}
	counts(0, 1, 1)
	if err := b.SetArchived(id, false); err != nil {
		t.Fatal(err)
	}
	b.AddWorkspace("/work/two")
	counts(1, 0, 2)
}
