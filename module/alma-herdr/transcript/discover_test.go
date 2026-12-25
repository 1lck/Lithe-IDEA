package transcript

import (
	"os"
	"path/filepath"
	"testing"

	"alma-herdr/core"
)

func TestDirectoryEncodings(t *testing.T) {
	if got := ClaudeProjectDir("/Users/me/work/alma-herdr"); got != "-Users-me-work-alma-herdr" {
		t.Fatalf("ClaudeProjectDir = %q", got)
	}
	if got := PiSessionDirName("/Users/me/work/proj"); got != "--Users-me-work-proj--" {
		t.Fatalf("PiSessionDirName = %q", got)
	}
	if got := OmpSessionDirName("/Users/me/work/proj", "/Users/me", "/tmp"); got != "-work-proj" {
		t.Fatalf("OmpSessionDirName(home) = %q", got)
	}
	if got := OmpSessionDirName("/tmp/sandbox/a", "/Users/me", "/tmp"); got != "-tmp-sandbox-a" {
		t.Fatalf("OmpSessionDirName(tmp) = %q", got)
	}
	if got := OmpSessionDirName("/opt/other", "/Users/me", "/tmp"); got != "--opt-other--" {
		t.Fatalf("OmpSessionDirName(other) = %q", got)
	}
}

func TestDiscoverAllFiveAgents(t *testing.T) {
	home := t.TempDir()
	tmpDir := filepath.Join(home, "tmp")
	cwd := filepath.Join(home, "work", "demo")

	// Simulate polluted host env vars pointing to a separate directory with
	// sessions that must NOT leak when opts.HomeDir is explicitly provided.
	leak := t.TempDir()
	mustWrite(t, filepath.Join(leak, "agy-data", "brain", "leaked-agy", ".system_generated", "logs", "transcript.jsonl"), `{"step_index":0,"type":"USER_INPUT","content":"leak"}`+"\n")
	mustWrite(t, filepath.Join(leak, "claude-cfg", "projects", "-leak", "leaked-claude.jsonl"), `{"type":"user","uuid":"u1","message":{"role":"user","content":"leak"}}`+"\n")
	mustWrite(t, filepath.Join(leak, "codex-home", "sessions", "2026", "12", "20", "rollout-leaked.jsonl"), `{"type":"session_meta","payload":{"id":"leaked-codex"}}`+"\n")
	mustWrite(t, filepath.Join(leak, "pi-cfg", "sessions", "--leak--", "2026-12-20T00-00-00-000Z_leaked-pi.jsonl"), `{"type":"session","id":"leaked-pi"}`+"\n")
	t.Setenv("ANTIGRAVITY_APP_DATA_DIR", filepath.Join(leak, "agy-data"))
	t.Setenv("JETSKI_APP_DATA_DIR", filepath.Join(leak, "agy-data"))
	t.Setenv("ANTIGRAVITY_GEMINI_DIR", leak)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(leak, "claude-cfg"))
	t.Setenv("CODEX_HOME", filepath.Join(leak, "codex-home"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(leak, "pi-cfg"))

	// 1. Claude: ~/.claude/projects/<encoded-cwd>/<id>.jsonl
	claudePath := filepath.Join(home, ".claude", "projects", ClaudeProjectDir(cwd), "claude-01.jsonl")
	mustWrite(t, claudePath, `{"type":"user","uuid":"u1","cwd":"`+cwd+`","timestamp":"2026-12-20T10:00:00Z","message":{"role":"user","content":"hi"}}`+"\n")

	// 2. Codex: ~/.codex/sessions/2026/12/20/rollout-...-codex-01.jsonl
	codexPath := filepath.Join(home, ".codex", "sessions", "2026", "12", "20", "rollout-2026-12-20T11-00-00-codex-01.jsonl")
	mustWrite(t, codexPath, `{"type":"session_meta","timestamp":"2026-12-20T11:00:00Z","payload":{"id":"codex-01","cwd":"`+cwd+`"}}`+"\n")

	// 3. Agy: ~/.gemini/antigravity-cli/brain/agy-01/.system_generated/logs/transcript.jsonl
	agyPath := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "agy-01", ".system_generated", "logs", "transcript.jsonl")
	mustWrite(t, agyPath, `{"step_index":0,"type":"USER_INPUT","created_at":"2026-12-20T12:00:00Z","content":"<USER_REQUEST>hi</USER_REQUEST>"}`+"\n")

	// 4. Pi: ~/.pi/agent/sessions/--<encoded>--/<ts>_pi-01.jsonl
	piPath := filepath.Join(home, ".pi", "agent", "sessions", PiSessionDirName(cwd), "2026-12-20T13-00-00-000Z_pi-01.jsonl")
	mustWrite(t, piPath, `{"type":"session","version":3,"id":"pi-01","cwd":"`+cwd+`"}`+"\n")

	// 5. Omp: ~/.omp/agent/sessions/<omp-dir>/<ts>_omp-01.jsonl
	ompPath := filepath.Join(home, ".omp", "agent", "sessions", OmpSessionDirName(cwd, home, tmpDir), "2026-12-20T14-00-00-000Z_omp-01.jsonl")
	mustWrite(t, ompPath, `{"type":"title","title":"Demo OMP Task"}`+"\n"+`{"type":"session","version":3,"id":"omp-01","cwd":"`+cwd+`"}`+"\n")

	// A subagent of agy logs beside the conversations but is not one.
	mustWrite(t, filepath.Join(home, ".gemini", "antigravity-cli", "brain", "agy-sub", ".system_generated", "logs", "transcript.jsonl"),
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","created_at":"2026-12-20T12:00:00Z","content":"do this"}`+"\n")

	reg := DefaultRegistry()
	opts := DiscoverOptions{
		HomeDir: home,
		TmpDir:  tmpDir,
	}

	all, err := reg.DiscoverAll(opts)
	if err != nil {
		t.Fatalf("DiscoverAll: %v", err)
	}
	if len(all) != 5 {
		t.Fatalf("DiscoverAll found %d sessions, want 5: %+v", len(all), all)
	}

	foundByAgent := map[core.AgentKind]DiscoveredSession{}
	for _, s := range all {
		foundByAgent[s.Agent] = s
	}
	for _, k := range core.AllAgents() {
		if _, ok := foundByAgent[k]; !ok {
			t.Fatalf("missing discovered session for agent %q", k)
		}
	}
	if foundByAgent[core.AgentOmp].Title != "Demo OMP Task" {
		t.Fatalf("omp title = %q, want %q", foundByAgent[core.AgentOmp].Title, "Demo OMP Task")
	}

	// Verify FindTranscript for all 5 agents.
	cases := []struct {
		agent core.AgentKind
		id    string
		want  string
	}{
		{core.AgentClaude, "claude-01", claudePath},
		{core.AgentCodex, "codex-01", codexPath},
		{core.AgentAgy, "agy-01", agyPath},
		{core.AgentPi, "pi-01", piPath},
		{core.AgentOmp, "omp-01", ompPath},
	}
	for _, tc := range cases {
		got := reg.FindTranscript(tc.agent, tc.id, cwd, opts)
		if got != tc.want {
			t.Errorf("FindTranscript(%s, %s) = %q, want %q", tc.agent, tc.id, got, tc.want)
		}
	}
}

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCodexThreadsStartedByCodexAreNotListed(t *testing.T) {
	home := t.TempDir()
	day := filepath.Join(home, ".codex", "sessions", "2026", "12", "20")
	for id, source := range map[string]string{
		"mine":     `"cli"`,
		"review":   `{"subagent":{"other":"guardian"}}`,
		"subagent": `{"subagent":{"thread_spawn":{"parent_thread_id":"mine"}}}`,
	} {
		mustWrite(t, filepath.Join(day, "rollout-2026-12-20T11-00-00-"+id+".jsonl"),
			`{"type":"session_meta","payload":{"id":"`+id+`","cwd":"/work","source":`+source+`}}`+"\n")
	}
	got, err := DefaultRegistry().Discover(core.AgentCodex, DiscoverOptions{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SessionID != "mine" {
		t.Fatalf("listed %+v, want only the conversation started by hand", got)
	}
}
