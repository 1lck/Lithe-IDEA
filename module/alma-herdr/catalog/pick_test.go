package catalog

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"alma-herdr/core"
)

// A host that lists what Claude Code's own /model has names an alias by the
// version it runs: it is checked for that version only, and a configured
// model it is isn't listed twice (X: @liukaybee).
func TestCheckedModelByVersion(t *testing.T) {
	l := AgentLaunch{Models: []AgentModel{{ID: "opus", Label: "Opus 5.6"}, {ID: "sonnet", Label: "Sonnet 5.6"}, {ID: "claude-sonnet-5-5", Label: "Sonnet 5.5"},
		{ID: "haiku", Label: "Haiku 4.5"}, {ID: "opusplan", Label: "Opus Plan Mode"}, {ID: "opus[1m]", Label: "Opus (1M context)"}}}
	st := core.AgentSettings{Configured: []string{"claude-opus-5-6", "claude-opus-5-5", "kiro/claude-opus-5-6"}}
	cl := claudeRunning(l, st)
	var ids []string
	for _, m := range cl.Models {
		ids = append(ids, m.ID)
	}
	if want := []string{"opus", "sonnet", "claude-sonnet-5-5", "haiku", "opusplan", "opus[1m]", "claude-opus-5-5", "kiro/claude-opus-5-6"}; !slices.Equal(ids, want) {
		t.Errorf("list %q, want %q", ids, want)
	}
	l = claudeRunning(l, core.AgentSettings{})
	for _, c := range []struct{ cur, want string }{
		{"claude-sonnet-5-6", "sonnet"},
		{"claude-sonnet-5-5", "claude-sonnet-5-5"},
		{"Sonnet 5.6", "sonnet"},
		{"claude-sonnet-5-6-20260901", "sonnet"},
		{"claude-haiku-4-5@20251001", "haiku"},
		{"us.anthropic.claude-haiku-4-5-20251001-v1:0", "haiku"},
		{"sonnet", "sonnet"},
		// A version the host doesn't list is itself, never another.
		{"claude-opus-5-5", "claude-opus-5-5"},
		{"claude-sonnet-4-5-20250929", "claude-sonnet-4-5-20250929"},
		{"claude-haiku-5-5", "claude-haiku-5-5"},
	} {
		if got := checkedModel(l, core.AgentSettings{}, c.cur, true); got != c.want {
			t.Errorf("checked(%q) = %q, want %q", c.cur, got, c.want)
		}
	}
	// An alias pointed at a version is still the one checked.
	to := core.AgentSettings{Aliases: map[string]string{"opus": "claude-sonnet-4-5"}}
	if got := checkedModel(claudeRunning(l, to), to, "claude-sonnet-4-5", true); got != "opus" {
		t.Errorf("pointed alias: %q", got)
	}
}

// The running list checks the entry the model is: by its id, else the
// alias a transcript names in full, else the model itself as Custom; a
// remapped alias says where it goes.
func TestCheckedModel(t *testing.T) {
	l := AgentLaunch{Models: []AgentModel{{ID: "opus", Label: "Opus"}, {ID: "sonnet", Label: "Sonnet"}, {ID: "opus[1m]", Label: "Opus (1M context)"}}}
	st := core.AgentSettings{Aliases: map[string]string{"sonnet": "glm-4.6"}, Configured: []string{"kimi-k3", "glm-4.6"}}
	cl := claudeRunning(l, st)
	if m := cl.Model("sonnet"); m == nil || m.Label != "Sonnet → glm-4.6" {
		t.Errorf("remapped alias: %+v", m)
	}
	if cl.Model("kimi-k3") == nil || cl.Model("glm-4.6") != nil {
		t.Errorf("configured: %+v", cl.Models)
	}
	for _, c := range []struct{ cur, want string }{
		{"", ""},
		{"opus[1m]", "opus[1m]"},
		{"claude-opus-5-5", "opus"},
		{"glm-4.6", "sonnet"},
		{"kimi-k3", "kimi-k3"},
		{"claude-custom-thing", "claude-custom-thing"},
	} {
		if got := checkedModel(cl, st, c.cur, true); got != c.want {
			t.Errorf("checked(%q) = %q, want %q", c.cur, got, c.want)
		}
	}
	if got := checkedModel(l, core.AgentSettings{}, "OPUS", false); got != "opus" {
		t.Errorf("codex case: %q", got)
	}
	// A host that names the alias itself isn't named over.
	named := AgentLaunch{Models: []AgentModel{{ID: "sonnet", Label: "Sonnet · glm-4.6"}}}
	if m := claudeRunning(named, st).Model("sonnet"); m == nil || m.Label != "Sonnet · glm-4.6" {
		t.Errorf("alias named twice: %+v", m)
	}
	// A `modelPicker` that replaces the built-in rows is the whole list; the
	// model in use is still checked, as Custom.
	only := AgentLaunch{Models: []AgentModel{{ID: "glm-5.2", Label: "GLM 5.2"}, {ID: "qwen-4"}}}
	if cl := claudeRunning(only, st); len(cl.Models) != 2 || cl.Models[0].Label != "GLM 5.2" {
		t.Errorf("replaced list: %+v", cl.Models)
	}
	if got := checkedModel(claudeRunning(only, st), st, "kimi-k3", true); got != "kimi-k3" {
		t.Errorf("checked in a replaced list: %q", got)
	}
	// With no list from the host, Claude Code's own aliases.
	if cl := claudeRunning(AgentLaunch{}, core.AgentSettings{}); cl.Model("opus") == nil || cl.Model("haiku") == nil {
		t.Errorf("fallback: %+v", cl.Models)
	}
}

// Claude Code's "@" list: its subagents (X: @Michael25651150).
func TestAgentMentions(t *testing.T) {
	eq := func(got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}
	eq([]string{MentionSigil("claude"), MentionSigil("codex"), MentionSigil("pi")}, []string{"@", "$", ""})
	mq, at, ok := MentionQueryOf("@", "ask @code")
	eq([]any{mq, at, ok}, []any{"code", 4, true})
	mq, at, ok = MentionQueryOf("@", "@")
	eq([]any{mq, at, ok}, []any{"", 0, true})
	mq, _, ok = MentionQueryOf("@", "@agent-tools:te")
	eq([]any{mq, ok}, []any{"agent-tools:te", true})
	_, _, ok = MentionQueryOf("@", "mail me@example")
	eq(ok, false)
	_, _, ok = MentionQueryOf("@", "@code-reviewer look")
	eq(ok, false)
	_, _, ok = MentionQueryOf("$", "@x")
	eq(ok, false)
	_, _, ok = MentionQueryOf("/", "/x")
	eq(ok, false)
	list := []SlashCommand{
		{Name: "code-reviewer", Description: "Reviews code", Source: "agent"},
		{Name: "tools:tester", Description: "Writes tests for the code", Source: "agent"},
		{Name: "Explore", Description: "Explores a codebase", Source: "agent"},
	}
	names := func(l []SlashCommand) []string {
		out := []string{}
		for _, c := range l {
			out = append(out, c.Name)
		}
		return out
	}
	eq(names(MatchMentions("@", list, "")), []string{"code-reviewer", "tools:tester", "Explore"})
	eq(names(MatchMentions("@", list, "te")), []string{"tools:tester"})
	eq(names(MatchMentions("@", list, "agent-exp")), []string{"Explore"})
	eq(names(MatchMentions("@", list, "AGENT-")), []string{"code-reviewer", "tools:tester", "Explore"})
	// A description is no match for "@": "@code" lists the reviewer only.
	eq(names(MatchMentions("@", list, "code")), []string{"code-reviewer"})
	// codex's "$" list matches descriptions too, as before.
	eq(names(MatchMentions("$", list, "code")), []string{"code-reviewer", "tools:tester", "Explore"})
	eq(MentionText("@", "tools:tester"), "@agent-tools:tester")
	eq(MentionText("$", "deploy"), "$deploy")
}

func TestSlashQueryAndMatch(t *testing.T) {
	for text, want := range map[string]string{"/": "", "/skill:br": "skill:br", "/Users/me/shot.png": "no", "a /b": "no", "/x y": "no"} {
		if q, ok := SlashQuery(text); ok != (want != "no") || ok && q != want {
			t.Errorf("%q: %q %v", text, q, ok)
		}
	}
	list := MergeSlashCommands(BuiltinSlashCommands("claude"), []SlashCommand{
		{Name: "review", Description: "My own", Source: "command"}, {Name: "docs:compose", Source: "skill"},
	})
	var names []string
	for _, c := range MatchSlashCommands(list, "com") {
		names = append(names, c.Name)
	}
	// A name or a part of it first, then a name with it inside, then what says it.
	if want := []string{"compact", "docs:compose", "pr-comments"}; !slices.Equal(names, want) {
		t.Errorf("com: %q, want %q", names, want)
	}
	if m := MatchSlashCommands(list, "review"); m[0].Name != "review" && m[1].Name != "review" || slices.ContainsFunc(m, func(c SlashCommand) bool { return c.Name == "review" && c.Source == "builtin" }) {
		t.Errorf("the user's review isn't over the built-in one: %+v", m)
	}
}

func rowNames(r Running, q string, recent ...string) string {
	rows, more := r.Rows(q, recent)
	var out []string
	for _, row := range rows {
		if row.Header != "" {
			out = append(out, "["+row.Header+"]")
		} else {
			out = append(out, r.Name(row))
		}
	}
	return fmt.Sprint(strings.Join(out, ","), " ", more)
}

func TestModelRows(t *testing.T) {
	few := Running{Launch: AgentLaunch{Models: []AgentModel{{ID: "gpt-6.2-sol", Label: "GPT-6.2-Sol"}, {ID: "gpt-6-luna"}}}, Checked: "gpt-6-luna"}
	many := Running{Checked: "b/m149"}
	for i := range 150 {
		group := "a"
		if i >= 75 {
			group = "b"
		}
		many.Launch.Models = append(many.Launch.Models, AgentModel{ID: fmt.Sprintf("%s/m%d", group, i), Label: fmt.Sprint("m", i), Group: group})
	}
	for _, c := range []struct{ got, want string }{
		{rowNames(few, "", "gpt-6-luna"), "GPT-6.2-Sol,gpt-6-luna 0"}, // a short list needs no recent picks
		{rowNames(few, "62sol"), "GPT-6.2-Sol,[Custom],Use “62sol” 0"},
		{rowNames(few, "GPT-6-Luna"), "gpt-6-luna 0"},
		{rowNames(few, "Vendor/New-1"), "[Custom],Use “Vendor/New-1” 0"}, // as typed: an id's case counts
		{rowNames(few, "two words"), " 0"},
		{rowNames(Running{Launch: few.Launch, Checked: "kimi-k3"}, ""), "GPT-6.2-Sol,gpt-6-luna,[Custom],kimi-k3 0"},
	} {
		if c.got != c.want {
			t.Errorf("got %s\nwant %s", c.got, c.want)
		}
	}
	rows, more := many.Rows("", []string{"a/m1", "gone"})
	if rows[0].Header != "Recent" || rows[1].ID != "a/m1" || rows[2].Header != "a" || more != 29 || rows[len(rows)-1].ID != "b/m149" {
		t.Errorf("a long list: %+v … %+v, %d more", rows[:3], rows[len(rows)-1], more)
	}
}

func TestRunningOn(t *testing.T) {
	codex := AgentLaunch{CurrentModel: "gpt-6-luna", CurrentEffort: "high", Models: []AgentModel{
		{ID: "gpt-6-luna", Label: "GPT-6-Luna", HasEfforts: true, Efforts: []string{"low", "high", "ultra"}, DefaultEffort: "low"},
	}}
	for _, c := range []struct {
		name, agent         string
		l                   AgentLaunch
		st                  core.AgentSettings
		model, effort, want string
	}{
		{"what its config starts it on", "codex", codex, core.AgentSettings{}, "", "", "gpt-6-luna GPT-6-Luna high low,high,ultra"},
		{"what its transcript says", "codex", codex, core.AgentSettings{Model: "gpt-9", Effort: "Low"}, "", "", "gpt-9 gpt-9 low low,medium,high,xhigh"},
		{"what was just picked", "codex", codex, core.AgentSettings{Model: "gpt-9", Effort: "low"}, "gpt-6-luna", "ultra", "gpt-6-luna GPT-6-Luna ultra low,high,ultra"},
		{"an alias by its version", "claude", AgentLaunch{Models: []AgentModel{{ID: "opus", Label: "Opus 5.6"}}}, core.AgentSettings{Model: "claude-opus-5-6"}, "", "max", "opus Opus 5.6 max low,medium,high,xhigh,max,auto"},
		{"agy once per model", "agy", AgentLaunch{Models: []AgentModel{{ID: "g-low", Label: "G (Low)"}, {ID: "g-high", Label: "G (High)"}}}, core.AgentSettings{Model: "G", Effort: "high"}, "", "", "g-high G high low,high"},
		{"nothing known", "pi", AgentLaunch{}, core.AgentSettings{}, "", "", "   off,minimal,low,medium,high,xhigh,max"},
	} {
		r, ok := RunningOn(c.agent, c.l, c.st, c.model, c.effort)
		if got := strings.Join([]string{r.Checked, r.Launch.ModelName(r.Model), r.Effort, strings.Join(r.Levels, ",")}, " "); !ok || got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if _, ok := RunningOn("other", codex, core.AgentSettings{}, "", ""); ok {
		t.Error("an agent that can't switch has pickers")
	}
}

func TestEffortBars(t *testing.T) {
	for _, c := range []struct {
		level string
		of    []string
		want  int
	}{{"", PiEfforts, 0}, {"off", PiEfforts, 0}, {"minimal", PiEfforts, 1}, {"max", PiEfforts, 4}, {"low", CodexEfforts, 1}, {"xhigh", CodexEfforts, 4}, {"odd", CodexEfforts, 2}, {"high", []string{"high"}, 4}} {
		if got := EffortBars(c.of, c.level); got != c.want {
			t.Errorf("%q of %q: %d bars, want %d", c.level, c.of, got, c.want)
		}
	}
}
