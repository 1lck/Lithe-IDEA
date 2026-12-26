package catalog

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDescribeCommand(t *testing.T) {
	for _, c := range []struct{ in, name, desc, hint string }{
		{"Review the diff\nmore", "", "Review the diff", ""},
		{"# Title\n\n<!-- c -->\n  first line  \n", "", "first line", ""},
		{"---\ndescription: \"Quoted\"\nargument-hint: <file>\nname: x\n---\nbody", "x", "Quoted", "<file>"},
		{"---\r\nDescription: 'one'\r\n---\r\nbody", "", "one", ""},
		{"---\ndescription: |\n  long\n---\nBody line", "", "Body line", ""},
		{"---\ndescription:\n---\nBody", "", "Body", ""},
		{"---\ndescription: ''\n---\nBody", "", "", ""},
		{"---\nno end\nBody", "", "---", ""},
		{"---\n---\nBody", "", "---", ""},
		{"---\ndescription: a\rb\n---\nBody", "", "Body", ""},
		{"\ufeff---\ndescription: d\n---\n", "", "---", ""},
	} {
		name, desc, hint := describeCommand(c.in)
		if name != c.name || desc != c.desc || hint != c.hint {
			t.Errorf("%q: %q %q %q", c.in, name, desc, hint)
		}
	}
	if _, d, _ := describeCommand(strings.Repeat("é", 250)); d != strings.Repeat("é", 200) {
		t.Fatalf("cut %d", len(d))
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commandNames(list []SlashCommand) []string {
	out := []string{}
	for _, c := range list {
		out = append(out, c.Source+" "+c.Name+": "+c.Description+c.Hint)
	}
	return out
}

func TestAgentCommands(t *testing.T) {
	home, proj := t.TempDir(), t.TempDir()
	write(t, filepath.Join(proj, ".claude/commands/review.md"), "Review it")
	write(t, filepath.Join(proj, ".claude/commands/fe/lint.MD"), "---\nargument-hint: <path>\n---\nLint")
	write(t, filepath.Join(proj, ".claude/commands/.hidden.md"), "x")
	write(t, filepath.Join(proj, ".claude/skills/web/SKILL.md"), "---\nname: web-search\ndescription: Search\n---\n")
	write(t, filepath.Join(proj, ".claude/skills/bad/SKILL.md"), "---\nname: bad name\n---\nBad")
	os.MkdirAll(filepath.Join(proj, ".claude/skills/empty"), 0o755)
	write(t, filepath.Join(home, ".claude/commands/review.md"), "User review")
	write(t, filepath.Join(home, ".claude/commands/user.md"), "User")
	write(t, filepath.Join(home, ".codex/prompts/p.md"), "Prompt")
	write(t, filepath.Join(home, ".codex/prompts/sub/q.md"), "nested is not read")
	write(t, filepath.Join(home, ".pi/agent/skills/s/SKILL.md"), "Pi skill")

	get := func(agent, cwd string) []string {
		return commandNames(listAgentCommands(agent, commandRoots{home: home, cwd: cwd}))
	}
	check := func(got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("got %q\nwant %q", got, want)
		}
	}
	check(get("claude", proj), []string{"command fe:lint: Lint<path>", "command review: Review it", "skill bad: Bad", "skill web-search: Search", "command user: User"})
	check(get("claude", ""), []string{"command review: User review", "command user: User"})
	check(get("codex", ""), []string{"prompt prompts:p: Prompt"})
	check(get("pi", ""), []string{"skill skill:s: Pi skill"})
	write(t, filepath.Join(proj, ".omp/commands/ship.md"), "Ship it")
	write(t, filepath.Join(home, ".omp/agent/prompts/fix.md"), "Fix the bug")
	write(t, filepath.Join(home, ".omp/agent/skills/s/SKILL.md"), "omp skill")
	write(t, filepath.Join(home, ".agents/skills/shared/SKILL.md"), "Shared skill")
	check(get("omp", proj), []string{
		"command ship: Ship it", "prompt fix: Fix the bug", "skill skill:s: omp skill", "skill skill:shared: Shared skill",
		"command fe:lint: Lint<path>", "command review: Review it", "skill skill:bad: Bad", "skill skill:web-search: Search", "command user: User",
	})
	check(get("x", proj), []string{})
}

// Claude Code's plugins: an installed one's skills and commands are typed
// under its name, one switched off is left out, a project's only in that
// project (Discord: edc).
func TestClaudePluginCommands(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	config := filepath.Join(home, ".claude")
	cache := filepath.Join(config, "plugins", "cache", "mkt")
	jsonPath := func(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }
	pack := filepath.Join(cache, "skills-pack", "1.0")
	write(t, filepath.Join(pack, ".claude-plugin", "plugin.json"), `{"name":"mattpocock-skills"}`)
	write(t, filepath.Join(pack, "skills", "grill-me", "SKILL.md"), "---\nname: grill-me\ndescription: Grill me\n---\n")
	write(t, filepath.Join(pack, "commands", "tidy.md"), "---\ndescription: Tidy\n---\n")
	off := filepath.Join(cache, "off", "1.0")
	write(t, filepath.Join(off, "skills", "nope", "SKILL.md"), "---\ndescription: Off\n---\n")
	mine := filepath.Join(cache, "mine", "1.0")
	write(t, filepath.Join(mine, "skills", "local", "SKILL.md"), "---\ndescription: Here only\n---\n")
	proj := filepath.Join(base, "proj")
	write(t, filepath.Join(config, "plugins", "installed_plugins.json"), `{"version":2,"plugins":{`+
		`"skills-pack@mkt":[{"scope":"user","installPath":"`+jsonPath(pack)+`"}],`+
		`"off@mkt":[{"scope":"user","installPath":"`+jsonPath(off)+`"}],`+
		`"mine@mkt":[{"scope":"project","projectPath":"`+jsonPath(proj)+`","installPath":"`+jsonPath(mine)+`"}]}}`)
	write(t, filepath.Join(config, "settings.json"), `{"enabledPlugins":{"skills-pack@mkt":true,"off@mkt":false}}`)
	names := func(cwd string) map[string]bool {
		list := listAgentCommands("claude", commandRoots{home: home, cwd: cwd})
		m := map[string]bool{}
		for _, c := range list {
			m[c.Name] = true
		}
		return m
	}
	got := names(filepath.Join(base, "elsewhere"))
	if !got["mattpocock-skills:grill-me"] || !got["mattpocock-skills:tidy"] {
		t.Fatalf("plugin's own missing: %v", got)
	}
	if got["off:nope"] || got["mine:local"] {
		t.Fatalf("a switched-off or other project's plugin listed: %v", got)
	}
	if !names(filepath.Join(proj, "src"))["mine:local"] {
		t.Fatal("the project's plugin is missing in the project")
	}
}

// An agy pane lists Antigravity's skills and workflows: the project's
// customization folders up to the repository's top, ~/.gemini/config and
// ~/.agents/skills; the project's wins a name (yetone/alma-releases#956).
func TestAgyListsSkills(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	repo := filepath.Join(base, "outside", "repo")
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(repo, ".agents", "skills", "deploy", "SKILL.md"), "---\nname: deploy\ndescription: The project's deploy\n---\n")
	write(t, filepath.Join(repo, "pkg", "_agents", "skills", "nested", "SKILL.md"), "---\ndescription: Nested\n---\n")
	write(t, filepath.Join(repo, ".agent", "workflows", "release.md"), "---\ndescription: Release steps\n---\n")
	write(t, filepath.Join(home, ".gemini", "config", "skills", "deploy", "SKILL.md"), "---\nname: deploy\ndescription: Global deploy\n---\n")
	write(t, filepath.Join(home, ".gemini", "config", "skills", "triage", "SKILL.md"), "---\ndescription: Triage\n---\n")
	write(t, filepath.Join(home, ".gemini", "config", "global_workflows", "standup.md"), "---\ndescription: Standup\n---\n")
	write(t, filepath.Join(home, ".agents", "skills", "shared", "SKILL.md"), "---\ndescription: Shared\n---\n")
	write(t, filepath.Join(base, "outside", ".agents", "skills", "beyond", "SKILL.md"), "---\ndescription: Beyond the repo\n---\n")

	list := listAgentCommands("agy", commandRoots{home: home, cwd: filepath.Join(repo, "pkg")})
	got := map[string]SlashCommand{}
	for _, c := range list {
		got[c.Name] = c
	}
	for n, want := range map[string]string{"deploy": "skill", "nested": "skill", "release": "command", "triage": "skill", "standup": "command", "shared": "skill"} {
		if got[n].Source != want {
			t.Fatalf("%s: %+v, want source %s; all %v", n, got[n], want, got)
		}
	}
	if d := got["deploy"].Description; d != "The project's deploy" {
		t.Fatalf("deploy from the global folder won over the project's: %q", d)
	}
	if _, ok := got["beyond"]; ok {
		t.Fatalf("a skill above the repository's top listed: %v", got)
	}
}

// pi reads the shared .agents skills too: the project's and its parents' up
// to the repository's top, and ~/.agents/skills (Discord: earthchen).
func TestPiListsAgentsSkills(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	repo := filepath.Join(base, "outside", "repo")
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(home, ".pi", "agent", "skills", "own", "SKILL.md"), "---\ndescription: pi's own\n---\n")
	write(t, filepath.Join(home, ".agents", "skills", "shared", "SKILL.md"), "---\ndescription: Shared\n---\n")
	write(t, filepath.Join(repo, ".agents", "skills", "repo-top", "SKILL.md"), "---\ndescription: Repo\n---\n")
	write(t, filepath.Join(repo, "pkg", ".agents", "skills", "nested", "SKILL.md"), "---\ndescription: Nested\n---\n")
	write(t, filepath.Join(base, "outside", ".agents", "skills", "beyond", "SKILL.md"), "---\ndescription: Beyond the repo\n---\n")

	list := listAgentCommands("pi", commandRoots{home: home, cwd: filepath.Join(repo, "pkg")})
	got := map[string]string{}
	for _, c := range list {
		got[c.Name] = c.Description
	}
	for _, n := range []string{"skill:own", "skill:shared", "skill:repo-top", "skill:nested"} {
		if got[n] == "" {
			t.Fatalf("%s missing: %v", n, got)
		}
	}
	if _, ok := got["skill:beyond"]; ok {
		t.Fatalf("a skill above the repository's top listed: %v", got)
	}
}
