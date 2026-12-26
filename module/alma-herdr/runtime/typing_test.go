package runtime

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/pty"
)

// typeTo has a message typed into a CLI, and returns what the CLI got. After
// every input, react is told how often Enter was pressed so far and draws what
// the input box shows.
func typeTo(t *testing.T, agent core.AgentKind, text string, pause time.Duration, react func(enters int, box func(held string))) (sent bool, got []string) {
	t.Helper()
	rule := strings.Repeat("─", 40)
	mock := pty.NewMockPTY(agent, 80, 12)
	box := func(held string) {
		mock.SetScreen(strings.Join([]string{"", rule, "❯ " + held, rule, "  ? for shortcuts"}, "\n"))
	}
	box("")
	enters := 0
	mock.OnSend(func(in pty.MockInput) {
		got = append(got, fmt.Sprintf("%s %s", in.Kind, in.Text+strings.Join(in.Keys, "")))
		if in.Kind == pty.MockInputKeys {
			enters++
		}
		react(enters, box)
	})
	b := New(Config{KeyGroupPause: pause})
	t.Cleanup(func() { _ = b.Close() })
	sent, _ = b.typeMessage(mock, agent, outMessage{text: text}, func() { got = append(got, "entered") })
	return sent, got
}

func TestEnterIsPressedAgainWhileTheMessageIsInTheBox(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, text, held string }{
		{"text", "please have a look at the relay", "please have a look at the relay"},
		{"short text", "go on", "go on"},
		{"folded paste", strings.Repeat("line\n", 20), "[Pasted text #1 +20 lines]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sent, got := typeTo(t, core.AgentClaude, tc.text, 0, func(enters int, box func(string)) {
				if box(tc.held); enters == 2 {
					box(`Try "fix lint errors", or go on`)
				}
			})
			want := []string{"text " + tc.text, "entered", "keys enter", "keys enter"}
			if !sent || strings.Join(got, "|") != strings.Join(want, "|") {
				t.Fatalf("sent %v, typed %q", sent, got)
			}
		})
	}
}

// The first Enter comes while Codex still reads a long paste, and is a line
// break in it. The box is empty then, but the message has not been sent.
func TestEnterIsPressedAgainOnceASlowPasteIsThere(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("a line of a long message\n", 60)
	sent, got := typeTo(t, core.AgentClaude, text, 20*time.Millisecond, func(enters int, box func(string)) {
		if enters == 1 {
			time.AfterFunc(60*time.Millisecond, func() { box("[Pasted text #1 +60 lines]") })
		} else if enters == 2 {
			box("")
		}
	})
	if !sent || strings.Join(got[1:], "|") != "entered|keys enter|keys enter" {
		t.Fatalf("sent %v, typed %q", sent, got[1:])
	}
}

func TestAMessageThatNeverLeavesTheBoxIsNotSent(t *testing.T) {
	t.Parallel()
	sent, got := typeTo(t, core.AgentCodex, "please have a look at the relay", 0, func(_ int, box func(string)) { box("please have a look at the relay") })
	if sent || len(got) != 2+enterTries {
		t.Fatalf("sent %v, typed %q", sent, got)
	}
}

// Claude runs a command that is typed, and reads one that is pasted.
func TestACommandIsTypedAndEnteredOnce(t *testing.T) {
	t.Parallel()
	for agent, want := range map[core.AgentKind]string{
		core.AgentClaude: "typed /model opus|entered|keys enter",
		core.AgentPi:     "text /model opus|entered|keys enter",
	} {
		sent, got := typeTo(t, agent, "/model opus", 0, func(_ int, box func(string)) { box("/model opus") })
		if !sent || strings.Join(got, "|") != want {
			t.Errorf("%s: sent %v, typed %q", agent, sent, got)
		}
	}
	if _, got := typeTo(t, core.AgentClaude, "/Users/me/a.png is wrong", 0, func(int, func(string)) {}); got[0] != "text /Users/me/a.png is wrong" {
		t.Errorf("a path: typed %q", got)
	}
}
