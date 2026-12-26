package prompt

import (
	"os"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

// Startup screens as the CLIs draw them (claude 2.1.355, codex 0.180.0,
// agy 1.6.4, omp 19.8.14), with account details taken out.
const (
	agyHUD = `me@example.com │ demo │ ⎇ main │ Gemini Neon (High) │ ⟳ v0.3.8
⚿ Tokens 0 (in: 0, out: 0) │ ⛁ 0/1M [░░░░░░░░░░] 0%
2 MCPs
  ───────────────────────────────────────────────────────────────────
  Google 5h   [░░░░░░]   0% ~2h53m │ Claude 5h   [██████] 100% ~4h35m
  Google week [██████] 100% ~6d23h │ Claude week [░░░░░░]   0% ~2d5h
  ≈ Budget (Google): 5h $0/$2.41* │ week ~$5.18/$5.18*
  ≈ Est (Gemini Neon (High)): 5h 0/859.9k tok* │ week ~1.8M/1.8M tok*`

	agyTrust = `Accessing workspace:
/private/tmp/demo

Do you trust the contents of this project?

Antigravity CLI requires permission to read, edit, and execute files here.

> Yes, I trust this folder
  No, exit

  ↑/↓ Navigate · enter Confirm
`
	agyIdle = ` ┃ Introducing Gemini Helium
 ┃ esc to dismiss
────────────────────────────────────────────────────────────
> Auto mode: edits & safe commands auto-approved (shift+tab to cycle)
────────────────────────────────────────────────────────────
`
	claudeTrust = `────────────────────────────────────────────────────────────
 Trust this folder?
 /private/tmp/demo
 Files here can run code without asking. Learn more
 ❯ No, exit
   Yes, I trust this folder
 enter to confirm · esc to cancel`

	claudeIdle = ` ▐▛███▛█   Claude Code v2.1.355
▝▜██████▀  Opus 5.6 with xhigh effort
────────────────────────────────────────────────────────────
❯` + " " + `
────────────────────────────────────────────────────────────
  ⏵⏵ auto mode on (shift+tab to cycle) · ← for agents    ◉ xhigh · /effort`

	codexHooks = `  Hooks need review
  2 hooks are new or changed.
  Hooks can run outside the sandbox after you trust them.
› 1. Review hooks
  2. Trust all and continue
  3. Continue without trusting (hooks won't run)
  enter confirm · esc skip`

	// Codex plays an animation behind its input box when it knows the background
	// color: single braille dots drift across the rows.
	codexSparkles = `  >_ OpenAI Codex (v0.180.0)
     ~/Dev/demo
                                                 ⠈⠿⣿⣿⣿⣿⣶⣾⣿⣿⣿⣿⠟⠋⠁  ⣠⣼⣿⣿⡟
 ⠁             ⠄          ⢀              ⠁               ⡀ ⠂ ⠄               ⠄  ⠈
› Ask Codex to do anything   ⠈       ⠂                                              ⠁  ⠁⠈  ⢀
      ⠠⢀⠐        ⠄        ⠄         ⠠          ⢀     ⡀                     ⠈        ⠂
  GPT-6.3 Astra low · ~/Dev/demo
  ← for agents · ? for shortcuts                             ⚠ 4 warnings · f2 to view`

	ompIdle = ` Connected to MCP servers: demo.
 π > ◒ DeepSeek V4.1 Flash · routing group > 🗑 demo ▶─1%─────────╎┃────1M─
╰─                                              ⇧⇥ to change thinking effort`
)

func TestComposerReady(t *testing.T) {
	for _, tc := range []struct {
		name   string
		agent  core.AgentKind
		screen string
		want   bool
	}{
		{"claude idle", core.AgentClaude, claudeIdle, true},
		{"claude trust dialog", core.AgentClaude, claudeTrust, false},
		{"codex hooks dialog", core.AgentCodex, codexHooks, false},
		{"codex idle behind its animation", core.AgentCodex, codexSparkles, true},
		{"agy idle under a tall status line", core.AgentAgy, agyIdle + agyHUD, true},
		{"agy trust dialog under a tall status line", core.AgentAgy, agyTrust + agyHUD, false},
		{"omp idle", core.AgentOmp, ompIdle, true},
		{"blank", core.AgentClaude, "\n\n", false},
		{"unknown dialog", core.AgentClaude, "Something new\n  Press y to agree", false},
	} {
		if got := ComposerReady(tc.agent, tc.screen); got != tc.want {
			t.Errorf("%s: ComposerReady = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAgyTrustDialogReadsUnderStatusLine(t *testing.T) {
	p := ParsePromptForAgent(core.AgentAgy, agyTrust+agyHUD)
	if p == nil {
		t.Fatal("trust dialog not found under the status line")
	}
	var labels []string
	for _, o := range p.Options {
		labels = append(labels, o.Label)
	}
	if got := strings.Join(labels, "|"); got != "Yes, I trust this folder|No, exit" {
		t.Fatalf("options = %q", got)
	}
	if ParsePromptForAgent(core.AgentAgy, agyIdle+agyHUD) != nil {
		t.Error("idle agy screen read as a dialog")
	}
}

// With text in the box and a turn running, the hints below it are not a dialog.
func TestCodexShadedComposerIsNoDialog(t *testing.T) {
	const box = "\n› %\n\n  GPT-6.3 Astra low · ~/Dev/demo\n  "
	working := "• Working (3s • esc to interrupt)\n" + strings.Replace(box, "%", "fix the test", 1) + "tab to queue message · enter to send"
	if p := ParsePromptForAgent(core.AgentCodex, working); p != nil {
		t.Errorf("read a dialog in the input box: %+v", p)
	}
	if !ComposerReady(core.AgentCodex, working) {
		t.Error("the input box is not recognized while a turn runs")
	}
	if st := ParseStatusLine(working); st == nil || !st.Working || st.Elapsed != 3*time.Second {
		t.Errorf("status = %+v, want working for 3s", st)
	}
	approval := "  Would you like to run the following command?\n\n  $ rm -r build\n\n› 1. Yes, proceed (y)\n  2. No (esc)\n\n  Press enter to confirm or esc to cancel"
	if ParsePromptForAgent(core.AgentCodex, approval) == nil || ComposerReady(core.AgentCodex, approval) {
		t.Error("an approval must stay a dialog")
	}
}

// agy 1.6.4 turns a braille spinner while it works, without a clock.
func TestAgyWorking(t *testing.T) {
	const turn = "> hi\n⚠ Warning\n  ⎿  --effort is not supported for the current model. Ignoring the flag.\n"
	rule := strings.Repeat("─", 60) + "\n"
	box := rule + ">\n" + rule + agyHUD
	for _, tc := range []struct{ name, screen, want string }{
		{"generating", turn + "⣯ Generating...\n" + box, "Generating…"},
		{"with a tip", turn + "⣷ Working...\n└ Tip: View and review artifacts with /artifact.\n" + box, "Working…"},
		{"answered", turn + "  PONG\n\n" + box, ""},
		{"idle", agyIdle + agyHUD, ""},
	} {
		got := ""
		if st := ParseStatusLine(tc.screen); st != nil && st.Working {
			got = st.Text
		}
		if got != tc.want {
			t.Errorf("%s: working on %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := AgyMode(agyIdle + agyHUD); got != "auto" {
		t.Errorf("AgyMode = %q, want auto", got)
	}
	if got := AgyMode(turn + box); got != "" {
		t.Errorf("AgyMode = %q for a box without the hint", got)
	}
}

// Claude 2.1.355 shows no clock in a turn's first seconds and has moved the
// interrupt hint into the row under the input box.
func TestClaudeWorkingWithoutClock(t *testing.T) {
	box := "────────────────────\n❯ \n────────────────────\n  ⏵⏵ auto mode on (shift+tab to cycle)"
	for _, tc := range []struct {
		name, screen string
		working      bool
	}{
		{"first seconds", "❯ hi\n\n✻ Gesticulating…\n\n" + box + " · esc to interrupt · ← for agents", true},
		{"status row out of view", "some output\n\n" + box + " · esc to interrupt · ← for agents", true},
		{"turn over", "⏺ PONG\n\n✻ Baked for 12s\n\n" + box + " · ← for agents", false},
		{"idle", "⏺ PONG\n\n" + box, false},
	} {
		st := ParseStatusLine(tc.screen)
		if got := st != nil && st.Working; got != tc.working {
			t.Errorf("%s: working = %v (%+v), want %v", tc.name, got, st, tc.working)
		}
	}
}

// Claude 2.1.355 puts the command between dashed rules, without a bar before it.
func TestClaudeFencedCommand(t *testing.T) {
	dashes := strings.Repeat("╌", 60)
	screen := strings.Join([]string{
		strings.Repeat("─", 60),
		" Bash command",
		" Create test directory and touch file",
		"",
		dashes,
		" mkdir -p /tmp/x && touch /tmp/x/y",
		dashes,
		" Do you want to proceed?",
		" ❯ 1. Yes",
		"   2. No",
		"",
		" Esc to cancel · Tab to amend",
	}, "\n")
	p := ParsePromptForAgent(core.AgentClaude, screen)
	if p == nil || p.Context == nil || p.Context.Command == nil {
		t.Fatalf("no command read: %+v", p)
	}
	if got := *p.Context.Command; got != "mkdir -p /tmp/x && touch /tmp/x/y" {
		t.Errorf("command = %q", got)
	}
	if p.Context.Title != "Bash command" || len(p.Context.Detail) != 1 || p.Context.Detail[0] != "Create test directory and touch file" {
		t.Errorf("title %q, detail %q", p.Context.Title, p.Context.Detail)
	}

	// The same rules around a diff do not make it a command.
	diff := strings.NewReplacer("Bash command", "Edit file", "mkdir -p /tmp/x && touch /tmp/x/y", "1 -old").Replace(screen)
	if p := ParsePromptForAgent(core.AgentClaude, diff); p == nil || p.Context == nil || p.Context.Command != nil {
		t.Errorf("a diff was read as a command: %+v", p)
	}
}

// Windows 11 with herdr-core, read by Alma (Claude Code 2.1.281, Codex 0.161.0).
func TestWindowsScreens(t *testing.T) {
	for _, c := range []struct {
		file, first string
		options     int
	}{
		{"claude-ask", "Red", 4}, {"claude-bash", "Yes", 4}, {"codex-approve", "Yes, proceed (y)", 3},
	} {
		for _, kind := range []string{".ansi", ".text"} {
			b, err := os.ReadFile("testdata/windows-screens/" + c.file + kind)
			if err != nil {
				t.Fatal(err)
			}
			agent := core.AgentClaude
			if strings.HasPrefix(c.file, "codex") {
				agent = core.AgentCodex
			}
			p := ParsePromptForAgent(agent, string(b))
			if p == nil || len(p.Options) != c.options || p.Options[0].Label != c.first {
				t.Errorf("%s%s: read as %+v", c.file, kind, p)
			}
			if !ScreenDialog(string(b)) || ComposerReady(agent, string(b)) {
				t.Errorf("%s%s: not read as a dialog", c.file, kind)
			}
		}
	}
	for _, folder := range []string{`~\Dev\demo`, `D:\demo`, "~/Dev/demo"} {
		screen := strings.ReplaceAll(codexSparkles, "~/Dev/demo", folder)
		if !ComposerReady(core.AgentCodex, screen) {
			t.Errorf("no input box over the footer with %s", folder)
		}
	}
}

func TestComposerHolds(t *testing.T) {
	long := strings.Repeat("a long message that wraps ", 6)
	claude := func(held string) string { return strings.Replace(claudeIdle, "❯", "❯ "+held, 1) }
	codex := func(held string) string { return strings.Replace(codexSparkles, "Ask Codex to do anything", held, 1) }
	for _, c := range []struct {
		name, screen, message string
		holds, known          bool
	}{
		{"empty", claudeIdle, "hello", false, true},
		{"held", claude("hello"), "hello", true, true},
		{"wrapped", claude(long[:60] + "\n  " + long[60:]), long, true, true},
		{"folded", claude("[Pasted text #1 +12 lines]"), "a\nb", true, true},
		{"in the hint of an empty box", claude(`Try "fix the build"`), "fix", false, true},
		{"codex empty", codexSparkles, "hello", false, true},
		{"codex held", codex("have a look at the relay"), "have a look at the relay", true, true},
		{"dialog", claudeTrust, "hello", false, false},
	} {
		if holds, known := ComposerHolds(c.screen, c.message); holds != c.holds || known != c.known {
			t.Errorf("%s: holds %v known %v", c.name, holds, known)
		}
	}
}
