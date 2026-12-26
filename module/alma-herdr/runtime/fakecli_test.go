//go:build unix

package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/transcript"
)

// TestMain doubles as a stand-in for a coding CLI: a program in a real terminal
// with a trust dialog, an input box, and a transcript in Claude's or Codex's
// format and place. It costs no tokens and needs no login.
func TestMain(m *testing.M) {
	if kind := os.Getenv("HERDR_FAKE_CLI"); kind != "" {
		runFakeCLI(kind)
		return
	}
	os.Exit(m.Run())
}

func runFakeCLI(kind string) {
	if out, err := exec.Command("stty", "-f", "/dev/tty", "raw", "-echo").CombinedOutput(); err != nil {
		if out2, err := exec.Command("stty", "-F", "/dev/tty", "raw", "-echo").CombinedOutput(); err != nil {
			fmt.Printf("stty: %s %s", out, out2)
			os.Exit(1)
		}
	}
	args := strings.Join(os.Args[1:], " ")
	after := func(flag string) string {
		_, rest, ok := strings.Cut(args, flag+" ")
		if !ok {
			return ""
		}
		id, _, _ := strings.Cut(rest, " ")
		return id
	}
	cwd, _ := os.Getwd()
	home := os.Getenv("HERDR_FAKE_HOME")
	resumed := true
	var id, path string
	if kind == "claude" {
		if id = after("--resume"); id == "" {
			id, resumed = after("--session-id"), false
		}
		path = filepath.Join(home, ".claude", "projects", transcript.ClaudeProjectDir(cwd), id+".jsonl")
	} else {
		if id = after("resume"); id == "" {
			id, resumed = fmt.Sprintf("codex-%d", os.Getpid()), false
		}
		path = filepath.Join(home, ".codex", "sessions", "2026", "12", "25", "rollout-2026-12-25T00-00-00-"+id+".jsonl")
	}

	write := func(v any) {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			os.Exit(1)
		}
		defer f.Close()
		_ = json.NewEncoder(f).Encode(v)
	}
	seq := 0
	say := func(role, text string) {
		seq++
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if kind == "claude" {
			write(map[string]any{
				"type": role, "uuid": fmt.Sprintf("%d-%d", os.Getpid(), seq), "timestamp": now, "cwd": cwd,
				"message": map[string]any{"role": role, "model": "claude-test-1", "content": []any{map[string]any{"type": "text", "text": text}}},
			})
			return
		}
		blockType := map[string]string{"user": "input_text", "assistant": "output_text"}[role]
		write(map[string]any{"type": "response_item", "timestamp": now, "payload": map[string]any{
			"type": "message", "role": role, "content": []any{map[string]any{"type": blockType, "text": text}},
		}})
	}
	draw := func(rows ...string) { fmt.Print("\x1b[2J\x1b[H" + strings.Join(rows, "\r\n")) }
	rule := strings.Repeat("─", 40)
	idle := func() { draw("fake "+kind, rule, "❯ ", rule, "  ? for shortcuts") }

	in := bufio.NewReader(os.Stdin)
	readKey := func() byte {
		c, err := in.ReadByte()
		if err != nil {
			os.Exit(0)
		}
		return c
	}
	if !resumed {
		draw("Trust this folder?", " ❯ Yes, I trust this folder", "   No, exit", " enter to confirm · esc to cancel")
		for readKey() != '\r' {
		}
	}
	fmt.Print("\x1b[?2004h")
	idle()
	var line strings.Builder
	for {
		c := readKey()
		held := line.String()
		// A return inside a paste is a line break, not the Enter key.
		pasting := strings.LastIndex(held, "\x1b[200~") > strings.LastIndex(held, "\x1b[201~")
		if c != '\r' || pasting {
			line.WriteByte(c)
			continue
		}
		text := strings.NewReplacer("\x1b[200~", "", "\x1b[201~", "", "\r", "\n").Replace(held)
		line.Reset()
		if kind == "codex" && seq == 0 && !resumed {
			write(map[string]any{"type": "session_meta", "timestamp": time.Now().UTC().Format(time.RFC3339Nano), "payload": map[string]any{"id": id, "cwd": cwd}})
		}
		say("user", text)
		if text == "fail" {
			idle()
			continue
		}
		draw("✶ Thinking… (1s · esc to interrupt)", rule, "❯ ", rule, "  ? for shortcuts")
		time.Sleep(150 * time.Millisecond)
		say("assistant", fmt.Sprintf("you said %q (resumed=%v)", text, resumed))
		idle()
	}
}

// TestConversationInRealTerminal goes the whole way a user does: start a CLI,
// answer its trust dialog, talk to it, close the app, open it again and go on
// with the same conversation.
func TestConversationInRealTerminal(t *testing.T) {
	for _, agent := range []core.AgentKind{core.AgentClaude, core.AgentCodex} {
		t.Run(string(agent), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cwd := filepath.Join(home, "proj")
			if err := os.Mkdir(cwd, 0o755); err != nil {
				t.Fatal(err)
			}

			b := fakeBackend(t, home)
			sess, err := b.CreateSession(ctx, core.LaunchSpec{Agent: agent, Cwd: cwd, InitialPrompt: "first\nmessage"})
			if err != nil {
				t.Fatal(err)
			}
			current := func() core.Session { s, _ := b.Session(sess.ID); return s }

			waitFor(t, "the trust dialog", func() bool { return current().PendingPrompt != nil })
			if err := b.AnswerPrompt(ctx, sess.ID, core.PromptAnswer{OptionIndex: 0}); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the first reply in the chat", func() bool {
				return strings.Contains(texts(b.ChatPage(sess.ID, 0)), "assistant: you said")
			})
			waitFor(t, "the turn to end", func() bool { return current().Status == core.StatusDone })
			if got := texts(b.ChatPage(sess.ID, 0)); strings.Count(got, "user: ") != 1 {
				t.Fatalf("the sent message must show once:\n%s", got)
			}
			if err := b.SendMessage(ctx, sess.ID, "second"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the second reply", func() bool {
				return strings.Contains(texts(b.ChatPage(sess.ID, 0)), `you said "second"`)
			})
			if n := len(b.Sessions()); n != 1 {
				t.Fatalf("%d sessions, want the one conversation", n)
			}
			waitFor(t, "the turn to end", func() bool { return current().Status == core.StatusDone })
			if err := b.SendMessage(ctx, sess.ID, "fail"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "a notice about the missing reply", func() bool {
				return strings.HasSuffix(texts(b.ChatPage(sess.ID, 0)), "stopped without a reply. Terminal shows why.")
			})
			if err := b.SendMessage(ctx, sess.ID, "again"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the reply in place of the notice", func() bool {
				got := texts(b.ChatPage(sess.ID, 0))
				return strings.Contains(got, `you said "again"`) && !strings.Contains(got, "without a reply")
			})
			_ = b.Close()

			b = fakeBackend(t, home)
			list := b.Sessions()
			if len(list) != 1 || list[0].Attached || list[0].Cwd != cwd {
				t.Fatalf("after reopening: %+v", list)
			}
			sess = list[0]
			if err := b.SendMessage(ctx, sess.ID, "second"); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "a reply from the resumed conversation", func() bool {
				return strings.Contains(texts(b.ChatPage(sess.ID, 0)), `you said "second" (resumed=true)`)
			})
			if got := texts(b.ChatPage(sess.ID, 0)); strings.Count(got, "user: ") != 5 {
				t.Fatalf("want five messages, each once:\n%s", got)
			}
			if n := len(b.Sessions()); n != 1 {
				t.Fatalf("%d sessions after resuming, want 1", n)
			}
		})
	}
}
