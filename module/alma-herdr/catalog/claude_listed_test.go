package catalog

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// What `claude` 2.1.332 answers the handshake with; one row is a version
// the account is offered besides the aliases'.
const claudeAnswer = `{"type":"system","subtype":"ui_invalidate","kinds":["models"]}
{"type":"control_response","response":{"subtype":"success","request_id":"alma-models","response":{"commands":[],"models":[` +
	`{"value":"default","resolvedModel":"claude-opus-5-6","displayName":"Default (recommended)","description":"Use the default model (currently Opus 5.6) · $4/$20 per Mtok"},` +
	`{"value":"opus","resolvedModel":"claude-opus-5-6","displayName":"Opus","description":"Opus 5.6 · For complex work and everyday tasks","supportsEffort":true,"supportedEffortLevels":["low","medium","high","xhigh","max"]},` +
	`{"value":"fable","resolvedModel":"claude-fable-5-2","displayName":"Fable","description":"Fable 5.2 · For your toughest challenges"},` +
	`{"value":"sonnet","resolvedModel":"claude-sonnet-5-6","displayName":"Sonnet","description":"Sonnet 5.6 · Most efficient for simpler tasks"},` +
	`{"value":"haiku","resolvedModel":"claude-haiku-5-5","displayName":"Haiku","description":"Haiku 5.5 · Fastest for quick answers"},` +
	`{"value":"claude-sonnet-5-5","resolvedModel":"claude-sonnet-5-5","displayName":"Sonnet 5.5","description":"older"},` +
	`{"value":"claude-opus-4-1","displayName":"Opus 4.1","disabled":true}],"account":{}}}}
`

func rowsOf(l []AgentModel) []string {
	out := []string{}
	for _, m := range l {
		out = append(out, m.ID+"="+m.Label)
	}
	return out
}

func TestClaudeListedModels(t *testing.T) {
	answer := func(rows string) string {
		return `{"type":"control_response","response":{"subtype":"success","response":{"models":[` + rows + `]}}}` + "\n"
	}
	for _, c := range []struct {
		name, out string
		want      []string
	}{
		{"an account's list", claudeAnswer, []string{"opus=Opus 5.6", "fable=Fable 5.2", "sonnet=Sonnet 5.6", "haiku=Haiku 5.5", "claude-sonnet-5-5=Sonnet 5.5"}},
		// On Bedrock the alias sonnet runs 4.5: the row called "Sonnet" isn't it.
		{"Bedrock", answer(`{"value":"us.anthropic.claude-sonnet-5-5","resolvedModel":"us.anthropic.claude-sonnet-5-5","displayName":"Sonnet"},` +
			`{"value":"us.anthropic.claude-sonnet-4-6[1m]","resolvedModel":"us.anthropic.claude-sonnet-4-6[1m]","displayName":"Sonnet 4.6 (1M context)"},` +
			`{"value":"us.anthropic.claude-opus-4-6-v1","resolvedModel":"us.anthropic.claude-opus-4-6-v1","displayName":"Opus 4.6"},` +
			`{"value":"haiku","resolvedModel":"us.anthropic.claude-haiku-4-5-20251001-v1:0","displayName":"Haiku"}`),
			[]string{"us.anthropic.claude-sonnet-5-5=Sonnet 5.5", "us.anthropic.claude-sonnet-4-6[1m]=Sonnet 4.6 (1M context)", "us.anthropic.claude-opus-4-6-v1=Opus 4.6", "haiku=Haiku 4.5"}},
		{"an alias pointed elsewhere", answer(`{"value":"sonnet","resolvedModel":"glm-4.6","displayName":"glm-4.6"},{"value":"opus","resolvedModel":"claude-sonnet-5-5","displayName":"Sonnet 5.5"}`),
			[]string{"sonnet=Sonnet · glm-4.6", "opus=Opus · Sonnet 5.5"}},
		{"names as a later one may write them", answer(`{"value":"sonnet","resolvedModel":"claude-sonnet-5-6","displayName":"Sonnet 5.6"},{"value":"opus[1m]","resolvedModel":"claude-opus-5-6[1m]","displayName":"Opus (1M context)"},{"value":"claude-opus-5-5","displayName":""}`),
			[]string{"sonnet=Sonnet 5.6", "opus[1m]=Opus 5.6 (1M context)", "claude-opus-5-5=Opus 5.5"}},
		{"no version said", answer(`{"value":"opus","displayName":"Opus"},{"value":"my-model","displayName":"my-model"},{"value":"two words","displayName":"x"}`), []string{"opus=Opus", "my-model="}},
		{"an error", `{"type":"control_response","response":{"subtype":"error","error":"Unsupported control request subtype: initialize"}}`, []string{}},
		{"an old one", "error: unknown option '--strict-mcp-config'\n", []string{}},
		{"nothing", "", []string{}},
	} {
		if got := rowsOf(ClaudeListedModels(c.out)); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// Claude Code's list comes first, what it doesn't list stays, and the user's
// own settings are added as they were (X: @liukaybee).
func TestClaudeModelsWithListed(t *testing.T) {
	listed := ClaudeListedModels(claudeAnswer)
	aliases := []string{"opus=Opus 5.6", "fable=Fable 5.2", "sonnet=Sonnet 5.6", "haiku=Haiku 5.5", "claude-sonnet-5-5=Sonnet 5.5", "opusplan=Opus Plan Mode", "opus[1m]=Opus (1M context)", "sonnet[1m]=Sonnet (1M context)"}
	for _, c := range []struct {
		name, settings string
		want           []string
	}{
		{"nothing set", "", aliases},
		{"a model one of them is", `{"model":"claude-opus-5-6"}`, aliases},
		{"a version not listed", `{"model":"claude-opus-5-5"}`, append(slices.Clone(aliases), "claude-opus-5-5=")},
		{"a gateway's own", `{"model":"kiro/claude-opus-5-6"}`, append(slices.Clone(aliases), "kiro/claude-opus-5-6=")},
		{"an alias pointed elsewhere", `{"env":{"ANTHROPIC_DEFAULT_SONNET_MODEL":"glm-4.6"}}`,
			[]string{"opus=Opus 5.6", "fable=Fable 5.2", "sonnet=Sonnet · glm-4.6", "haiku=Haiku 5.5", "claude-sonnet-5-5=Sonnet 5.5", "opusplan=Opus Plan Mode", "opus[1m]=Opus (1M context)", "sonnet[1m]=Sonnet (1M context) · glm-4.6"}},
	} {
		home, none := t.TempDir(), ""
		os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
		if c.settings != "" {
			os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(c.settings), 0o644)
		}
		got := rowsOf(ClaudeModels(AgentConfigRoots{Env: map[string]string{}, Home: home, Managed: &none}, listed))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	if claudeModels[0].Label != "Opus" || len(claudeModels) != 7 {
		t.Errorf("the aliases were written to: %+v", claudeModels)
	}
}

// A Claude Code that can't answer isn't asked again for a while; its list is
// kept, and asked for again only once it is old.
func TestClaudeListedKept(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	var runs atomic.Int32
	var out atomic.Value
	out.Store("")
	c := testCatalog(t.TempDir(), &now, func(name string, args ...string) (string, error) {
		if name != "claude" || !slices.Equal(args, claudeListArgs) {
			t.Errorf("asked %s %q", name, args)
		}
		runs.Add(1)
		if a := out.Load().(string); a != "" {
			return a, nil
		}
		return "", errors.New("no claude")
	})
	c.DataDir = "" // in memory
	ask := func(first string, wantRuns int32) {
		t.Helper()
		if got := c.readLaunch("claude", "", false).Models[2]; got.ID+"="+got.Label != first || runs.Load() != wantRuns {
			t.Fatalf("%+v after %d runs, want %s after %d", got, runs.Load(), first, wantRuns)
		}
		settle(t, c)
	}
	ask("haiku=Haiku", 1)
	ask("haiku=Haiku", 1)
	now = now.Add(piModelsTTL + time.Second)
	out.Store(claudeAnswer)
	ask("sonnet=Sonnet 5.6", 2)
	now = now.Add(claudeListTTL - time.Minute)
	ask("sonnet=Sonnet 5.6", 2)
}

// The user's hooks and key scripts stay out of it, and the handshake is all
// that is sent.
func TestClaudeListCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for claude")
	}
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	os.MkdirAll(bin, 0o755)
	script := "#!/bin/sh\npwd -P > \"$HOME/cwd\"\nprintf '%s\\n' \"$@\" > \"$HOME/args\"\necho \"$DISABLE_AUTOUPDATER\" > \"$HOME/env\"\ncat > \"$HOME/stdin\"\ncat \"$HOME/answer\"\n"
	os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755)
	os.WriteFile(filepath.Join(home, "answer"), []byte(claudeAnswer), 0o644)
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := runListCommand("claude", claudeListArgs...)
	if err != nil || len(ClaudeListedModels(out)) != 5 {
		t.Fatalf("%v %q", err, out)
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(home, name))
		return strings.TrimSpace(string(b))
	}
	real, _ := filepath.EvalSymlinks(home)
	if read("cwd") != real || read("env") != "1" || read("stdin") != strings.TrimSpace(claudeListRequest) {
		t.Errorf("ran in %q with %q, given %q", read("cwd"), read("env"), read("stdin"))
	}
	args := read("args")
	for _, off := range []string{`"disableAllHooks":true`, `"apiKeyHelper":""`, `"awsAuthRefresh":""`, `"awsCredentialExport":""`, `"gcpAuthRefresh":""`, `"otelHeadersHelper":""`, "--no-session-persistence", "--strict-mcp-config"} {
		if !strings.Contains(args, off) {
			t.Errorf("no %s in %s", off, args)
		}
	}

	// The limits are asked for the same way, with no other traffic.
	if err := ClaudeUsage(); err != nil || read("stdin") != strings.TrimSpace(claudeUsageRequest) {
		t.Errorf("%v, given %q", err, read("stdin"))
	}
	settings := struct{ Env map[string]string }{}
	args = read("args")
	if err := json.Unmarshal([]byte(args[strings.LastIndex(args, "\n")+1:]), &settings); err != nil {
		t.Fatalf("%v in %s", err, args)
	}
	for _, off := range []string{"DISABLE_TELEMETRY", "DISABLE_ERROR_REPORTING", "DISABLE_AUTOUPDATER"} {
		if settings.Env[off] != "1" {
			t.Errorf("%s is not set: %v", off, settings.Env)
		}
	}
	if !strings.Contains(args, `"disableAllHooks":true`) || !strings.Contains(args, "--no-session-persistence") {
		t.Errorf("args %s", args)
	}
}
