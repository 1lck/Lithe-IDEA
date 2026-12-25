package catalog

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAgentCurrent(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "proj")
	write := func(f, s string) {
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	none := ""
	roots := AgentConfigRoots{Env: map[string]string{}, Home: home, Managed: &none}
	with := func(cwd string, env map[string]string) AgentConfigRoots {
		r := roots
		r.Cwd = cwd
		if env != nil {
			r.Env = env
		}
		return r
	}
	check := func(agent string, r AgentConfigRoots, want AgentCurrent) {
		t.Helper()
		if got := AgentCurrentWithModels(agent, r, nil); got != want {
			t.Errorf("%s: %+v, want %+v", agent, got, want)
		}
	}
	// Nothing set: nothing named.
	check("claude", roots, AgentCurrent{})
	check("codex", roots, AgentCurrent{})

	write(filepath.Join(home, ".claude", "settings.json"), `{"model":"opus","effortLevel":"High"}`)
	check("claude", roots, AgentCurrent{"opus", "high"})
	// The folder's settings over the user's; the environment over both; an alias mapped elsewhere is that model.
	write(filepath.Join(project, ".claude", "settings.local.json"), `{"model":"sonnet"}`)
	check("claude", with(project, nil), AgentCurrent{"sonnet", "high"})
	check("claude", with(project, map[string]string{"ANTHROPIC_DEFAULT_SONNET_MODEL": "glm-4.6", "CLAUDE_CODE_EFFORT_LEVEL": "low"}), AgentCurrent{"glm-4.6", "low"})
	check("claude", with("", map[string]string{"ANTHROPIC_MODEL": "default", "CLAUDE_CODE_EFFORT_LEVEL": "unset"}), AgentCurrent{"", "high"})

	write(filepath.Join(home, ".codex", "config.toml"), strings.Join([]string{"# Codex", `model = "gpt-5.5-codex"`, `model_reasoning_effort = 'High'`, "", "[profiles.fast]", `model = "gpt-5.5-mini"`, "[mcp_servers.x]", `model = "nope"`}, "\n"))
	check("codex", roots, AgentCurrent{"gpt-5.5-codex", "high"})
	// A profile picks its own; the folder's file over the user's; CODEX_HOME moves it.
	write(filepath.Join(project, ".codex", "config.toml"), "profile = \"fast\"\n")
	check("codex", with(project, nil), AgentCurrent{"gpt-5.5-mini", "high"})
	check("codex", with("", map[string]string{"CODEX_HOME": filepath.Join(home, "none")}), AgentCurrent{})

	// pi: ~/.pi/agent/settings.json, then <cwd>/.pi/settings.json; modelThinkingLevels["provider/model"] over defaultThinkingLevel; PI_CODING_AGENT_DIR moves global settings.
	check("pi", roots, AgentCurrent{})
	write(filepath.Join(home, ".pi", "agent", "settings.json"), "\uFEFF"+`{"defaultProvider":"magpie","defaultModel":"auto/gemini-4-neon","defaultThinkingLevel":"XHigh"}`)
	check("pi", roots, AgentCurrent{"magpie/auto/gemini-4-neon", "xhigh"})
	write(filepath.Join(project, ".pi", "settings.json"), `{"defaultModel":"auto/claude-opus-5-5","modelThinkingLevels":{"magpie/auto/claude-opus-5-5":"Low"}}`)
	check("pi", with(project, nil), AgentCurrent{"magpie/auto/claude-opus-5-5", "low"})
	write(filepath.Join(home, ".pi", "agent", "settings.json"), `{"defaultProvider":"magpie","defaultModel":"auto/gemini-4-neon","defaultThinkingLevel":"medium","modelThinkingLevels":{"magpie/auto/gemini-4-neon":"high","magpie/auto/claude-opus-5-5":"max"}}`)
	write(filepath.Join(project, ".pi", "settings.json"), `{"defaultModel":"auto/claude-opus-5-5","modelThinkingLevels":{"magpie/auto/gemini-4-neon":"off"}}`)
	check("pi", with(project, nil), AgentCurrent{"magpie/auto/claude-opus-5-5", "max"})
	write(filepath.Join(project, ".pi", "settings.json"), `{not json`)
	check("pi", with(project, nil), AgentCurrent{"magpie/auto/gemini-4-neon", "high"})
	write(filepath.Join(home, "custom-pi", "settings.json"), `{"defaultModel":"auto/gemini-4-neon","defaultThinkingLevel":"off"}`)
	check("pi", with("", map[string]string{"PI_CODING_AGENT_DIR": "~/custom-pi"}), AgentCurrent{"", "off"})
	write(filepath.Join(home, "pi-default-think", "settings.json"), `{"defaultProvider":"magpie","defaultModel":"auto/gemini-4-neon"}`)
	check("pi", with("", map[string]string{"PI_CODING_AGENT_DIR": "~/pi-default-think"}), AgentCurrent{"magpie/auto/gemini-4-neon", "medium"})
	check("pi", with("", map[string]string{"PI_CODING_AGENT_DIR": filepath.Join(home, "none")}), AgentCurrent{})

	// Claude fallback: ANTHROPIC_DEFAULT_MODEL, ~/.claude.json account default & orgModelDefaultCache, and modelSettings[model].effortLevel.
	claudeHome := filepath.Join(home, "claude-sub")
	write(filepath.Join(claudeHome, ".claude", "settings.json"), `{"effortLevel":"high"}`)
	write(filepath.Join(claudeHome, ".claude.json"), `{"oauthAccount":{"organizationType":"claude_max","billingType":"stripe_subscription"}}`)
	claudeRoots := AgentConfigRoots{Env: map[string]string{}, Home: claudeHome, Managed: &none}
	check("claude", claudeRoots, AgentCurrent{"opus", "high"})
	check("claude", AgentConfigRoots{Env: map[string]string{"ANTHROPIC_DEFAULT_OPUS_MODEL": "claude-opus-5-5"}, Home: claudeHome, Managed: &none}, AgentCurrent{"claude-opus-5-5", "high"})
	check("claude", AgentConfigRoots{Env: map[string]string{"ANTHROPIC_DEFAULT_MODEL": "sonnet"}, Home: claudeHome, Managed: &none}, AgentCurrent{"sonnet", "high"})
	write(filepath.Join(claudeHome, ".claude", "settings.json"), `{"modelSettings":{"claude-opus-5-5":{"effortLevel":"xhigh"}}}`)
	write(filepath.Join(claudeHome, ".claude.json"), `{"orgModelDefaultCache":"claude-opus-5-5"}`)
	check("claude", claudeRoots, AgentCurrent{"claude-opus-5-5", "xhigh"})

	// Codex fallback: when config.toml omits model, picks the lowest-priority visible model from models_cache.json.
	codexHome := filepath.Join(home, "codex-cache")
	write(filepath.Join(codexHome, "config.toml"), "model_reasoning_effort = \"high\"\n")
	write(filepath.Join(codexHome, "models_cache.json"), `{"models":[{"slug":"gpt-hidden","visibility":"hide","priority":0},{"slug":"gpt-6.2-sol","visibility":"list","priority":2},{"slug":"gpt-6.3-astra","visibility":"list","priority":1}]}`)
	check("codex", with("", map[string]string{"CODEX_HOME": codexHome}), AgentCurrent{"gpt-6.3-astra", "high"})

	// omp: ~/.omp/agent/config.yml + <cwd>/.omp/config.yml; modelRoles.default[:thinking] + defaultThinkingLevel (schema default: high).
	check("omp", roots, AgentCurrent{})
	write(filepath.Join(home, ".omp", "agent", "config.yml"), "setupVersion: 3\nmodelRoles:\n  default: magpie/auto/gemini-4-neon\n")
	check("omp", roots, AgentCurrent{"magpie/auto/gemini-4-neon", "high"})
	write(filepath.Join(project, ".omp", "config.yml"), "defaultThinkingLevel: xhigh\n")
	check("omp", with(project, nil), AgentCurrent{"magpie/auto/gemini-4-neon", "xhigh"})
	write(filepath.Join(project, ".omp", "config.yml"), "modelRoles:\n  default: \"magpie/auto/claude-opus-5-5:low\"\n")
	check("omp", with(project, nil), AgentCurrent{"magpie/auto/claude-opus-5-5", "low"})
	write(filepath.Join(home, ".omp", "profiles", "work", "agent", "config.yaml"), "modelRoles: { default: \"anthropic/opus\" }\ndefaultThinkingLevel: medium\n")
	check("omp", with("", map[string]string{"OMP_PROFILE": "work"}), AgentCurrent{"anthropic/opus", "medium"})

	// agy: ~/.gemini/antigravity-cli/settings.json matched against `agy models`.
	check("agy", roots, AgentCurrent{})
	agyCatalog := []AgentModel{
		{ID: "gemini-4-neon-high", Label: "Gemini 4 Neon (High)"},
		{ID: "gemini-4-neon-xhigh", Label: "Gemini 4 Neon (XHigh)"},
		{ID: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)"},
	}
	write(filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), `{"model":"Gemini 4 Neon (XHigh)"}`)
	if got := AgentCurrentWithModels("agy", roots, agyCatalog); got != (AgentCurrent{"gemini-4-neon-xhigh", "xhigh"}) {
		t.Errorf("agy catalog: %+v", got)
	}
	check("agy", roots, AgentCurrent{"Gemini 4 Neon", "xhigh"})
	write(filepath.Join(home, "custom-agy", "settings.json"), `{"model":"Orchestrator (Neon)"}`)
	if got := AgentCurrentWithModels("agy", with("", map[string]string{"ANTIGRAVITY_APP_DATA_DIR": "~/custom-agy"}), agyCatalog); got != (AgentCurrent{"gemini-pro-orchestrator-neon", ""}) {
		t.Errorf("agy custom dir: %+v", got)
	}

	check("devin", roots, AgentCurrent{})
}

func TestTomlStrings(t *testing.T) {
	got := TomlStrings("a = \"x\" # c\n[t]\nb = 'y'\n[[arr]]\nc = \"z\"\n[\"q\"]\nd = \"w\\\"v\"")
	want := map[string]map[string]string{"": {"a": "x"}, "t": {"b": "y"}, "q": {"d": `w"v`}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}
