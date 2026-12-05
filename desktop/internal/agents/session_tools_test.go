package agents

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// The resume command names the agent, the session and the CLI the host resolved, and answers what
// Core gives back.
func TestResumeCommandSendsTheToolAndAnswersTheCommand(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentSessions.resume": `{"pluginID":"dev.lithe.test.agent","agentID":"sample",
		"sessionID":"s-1","executable":"/usr/local/bin/sample","arguments":["--resume","s-1"],"cwd":"/work/a b","shell":"posix",
		"commandLine":"cd '/work/a b' && /usr/local/bin/sample --resume s-1"}`}}
	got, err := NewClient(core).ResumeCommand(context.Background(), "dev.lithe.test.agent/sample", "s-1", "/usr/local/bin/sample")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agent":"dev.lithe.test.agent/sample","sessionID":"s-1","toolPath":"/usr/local/bin/sample"}`; core.payloads[0] != want {
		t.Fatalf("payload = %s\nwant      %s", core.payloads[0], want)
	}
	if got.CommandLine != "cd '/work/a b' && /usr/local/bin/sample --resume s-1" || !reflect.DeepEqual(got.Arguments, []string{"--resume", "s-1"}) {
		t.Fatalf("command = %+v", got)
	}
}

// An export sends all thirteen labels by Core's names, and answers the Markdown.
func TestExportSendsEveryLabel(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentSessions.export": `{"changed":false,"markdown":"# t\n","messages":3,"truncated":true}`}}
	query := ExportQuery{Agent: "dev.lithe.test.agent/sample", SessionID: "s-1", MaxBytes: 4 << 20, UTCOffsetSeconds: 28800, Labels: ExportLabels{
		Untitled: "u", Agent: "a", Session: "s", Directory: "d", Started: "st", LastActive: "la", TimeZone: "tz", User: "us",
		Assistant: "as", Tool: "to", Failed: "f", EarlierOmitted: "eo", LaterOmitted: "lo",
	}}
	got, err := NewClient(core).Export(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Labels map[string]string `json:"labels"`
		Keep   *string           `json:"keep"`
	}
	if err := json.Unmarshal([]byte(core.payloads[0]), &sent); err != nil {
		t.Fatal(err)
	}
	names := []string{"untitled", "agent", "session", "directory", "started", "lastActive", "timeZone", "user", "assistant", "tool", "failed", "earlierOmitted", "laterOmitted"}
	if len(sent.Labels) != len(names) || sent.Keep != nil {
		t.Fatalf("payload = %s", core.payloads[0])
	}
	for _, name := range names {
		if sent.Labels[name] == "" {
			t.Fatalf("label %s missing from %s", name, core.payloads[0])
		}
	}
	if !strings.Contains(core.payloads[0], `"maxBytes":4194304`) || got.Markdown != "# t\n" || got.Messages != 3 || !got.Truncated {
		t.Fatalf("payload %s, answer %+v", core.payloads[0], got)
	}
}

// Subagents names the session and reads each subagent with its usage and calls.
func TestSubagentsReadsTheThreads(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agentSessions.subagents": `{"subagents":[{"threadID":"t1","kind":"reviewer",
		"title":"Check","startedAtMs":5,"usage":{"key":{"kind":"all"},"calls":2,"failedCalls":0,"compactionCalls":0,"cancelledCalls":0,
		"toolUses":0,"tokens":{"input":150,"output":20,"cacheRead":0,"cacheWrite5m":0,"cacheWrite1h":0,"reasoning":0},
		"firstStartedAtMs":1,"lastStartedAtMs":2},"callsTruncated":false,"calls":[{"agent":"a/b","pluginID":"a","agentID":"b",
		"path":"/x.jsonl","readBytes":4096,"generation":7,"call":{"key":"c1","sessionID":"s1","threadID":"t1","startedAtMs":1,
		"tokens":{"input":100},"range":{"start":120,"end":380}}}]}],"subagentsTruncated":true}`}}
	got, err := NewClient(core).Subagents(context.Background(), "a/b", "s1")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agent":"a/b","sessionID":"s1"}`; core.payloads[0] != want {
		t.Fatalf("payload = %s", core.payloads[0])
	}
	if !got.Truncated || len(got.Subagents) != 1 || got.Subagents[0].Usage == nil || got.Subagents[0].Usage.Calls != 2 ||
		len(got.Subagents[0].Calls) != 1 || got.Subagents[0].Calls[0].Call.Range.End != 380 || got.Subagents[0].Calls[0].Generation != 7 {
		t.Fatalf("subagents = %+v", got)
	}
}
