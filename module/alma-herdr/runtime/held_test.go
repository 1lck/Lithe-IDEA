//go:build unix

package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/hc/hctest"
	"alma-herdr/transcript"
)

func TestHeldTerminal(t *testing.T) {
	for _, name := range []string{"fixture", "installed"} {
		t.Run(name, func(t *testing.T) {
			var dial hc.Dialer
			if name == "installed" {
				dial = hctest.Real(t)
			} else {
				dial = hctest.New(t).Dial
			}
			checkHeld(t, dial)
		})
	}
}

func checkHeld(t *testing.T, dial hc.Dialer) {
	ctx := context.Background()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.Args[0], filepath.Join(home, "codex")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))
	open := func(folder string) *LiveBackend {
		b := New(Config{Core: dial, Project: folder, PollInterval: 30 * time.Millisecond,
			DiscoverOptions: transcript.DiscoverOptions{HomeDir: home}})
		t.Cleanup(func() { _ = b.Close() })
		if err := b.Start(ctx); err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := open(home)
	s, err := b.CreateSession(ctx, core.LaunchSpec{Agent: core.AgentCodex, Cwd: home,
		Env: []string{"HERDR_FAKE_CLI=codex", "HERDR_FAKE_HOME=" + home}})
	if err != nil {
		t.Fatal(err)
	}
	address := b.sessions[s.ID].driver.(*hc.Terminal).Address()
	waitFor(t, "trust prompt", func() bool { s, _ := b.Session(s.ID); return s.PendingPrompt != nil })
	if err := b.AnswerPrompt(ctx, s.ID, core.PromptAnswer{OptionIndex: 0}); err != nil {
		t.Fatal(err)
	}
	send := func(id, text string) {
		if err := b.SendMessage(ctx, id, text); err != nil {
			t.Fatal(err)
		}
		waitFor(t, text, func() bool {
			return strings.Contains(texts(b.ChatPage(id, 0)), `you said "`+text+`"`)
		})
	}
	send(s.ID, "before")
	if err := b.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	s, _ = b.Session(s.ID)
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	other := open(t.TempDir())
	for _, s := range other.Sessions() {
		if s.Attached {
			t.Fatal("terminal leaked across projects")
		}
	}
	b = open(home)
	got := b.Sessions()
	if len(got) != 1 || !got[0].Attached || got[0].SessionID != s.SessionID || got[0].TranscriptPath != s.TranscriptPath {
		t.Fatalf("expected a single restored conversation, got %+v", got)
	}
	id := got[0].ID
	term := b.sessions[id].driver.(*hc.Terminal)
	if term.Address() != address {
		t.Fatal("new terminal instead of original")
	}
	send(id, "after")
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
}
