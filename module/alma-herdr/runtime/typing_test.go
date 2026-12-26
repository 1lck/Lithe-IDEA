package runtime

import (
	"fmt"
	"strings"
	"testing"

	"alma-herdr/core"
	"alma-herdr/pty"
)

// typeTo has a message typed into a CLI whose input box shows what box returns
// after so many Enters, and returns what the CLI got.
func typeTo(t *testing.T, agent core.AgentKind, text string, box func(enters int) string) (sent bool, got []string) {
	t.Helper()
	rule := strings.Repeat("─", 40)
	mock := pty.NewMockPTY(agent, 80, 12)
	draw := func(held string) {
		mock.SetScreen(strings.Join([]string{"", rule, "❯ " + held, rule, "  ? for shortcuts"}, "\n"))
	}
	draw("")
	enters := 0
	mock.OnSend(func(in pty.MockInput) {
		got = append(got, fmt.Sprintf("%s %s", in.Kind, in.Text+strings.Join(in.Keys, "")))
		if in.Kind == pty.MockInputKeys {
			enters++
		}
		draw(box(enters))
	})
	b := New(Config{})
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
			sent, got := typeTo(t, core.AgentClaude, tc.text, func(enters int) string {
				if enters < 2 {
					return tc.held
				}
				return `Try "fix lint errors", or go on`
			})
			want := []string{"text " + tc.text, "entered", "keys enter", "keys enter"}
			if !sent || strings.Join(got, "|") != strings.Join(want, "|") {
				t.Fatalf("sent %v, typed %q", sent, got)
			}
		})
	}
}

func TestAMessageThatNeverLeavesTheBoxIsNotSent(t *testing.T) {
	t.Parallel()
	sent, got := typeTo(t, core.AgentCodex, "please have a look at the relay", func(int) string { return "please have a look at the relay" })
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
		sent, got := typeTo(t, agent, "/model opus", func(int) string { return "/model opus" })
		if !sent || strings.Join(got, "|") != want {
			t.Errorf("%s: sent %v, typed %q", agent, sent, got)
		}
	}
	if _, got := typeTo(t, core.AgentClaude, "/Users/me/a.png is wrong", func(enters int) string { return "" }); got[0] != "text /Users/me/a.png is wrong" {
		t.Errorf("a path: typed %q", got)
	}
}
