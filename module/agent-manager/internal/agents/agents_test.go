package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeCore records each command and payload and answers with a canned JSON value.
type fakeCore struct {
	answers  map[string]string
	commands []string
	payloads []string
}

func (f *fakeCore) Execute(_ context.Context, command string, payload, result any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	f.commands = append(f.commands, command)
	f.payloads = append(f.payloads, string(data))
	if result == nil {
		return nil
	}
	answer := f.answers[command]
	if answer == "" {
		answer = "{}"
	}
	return json.Unmarshal([]byte(answer), result)
}

func TestClientSendsCommandsAndDecodesAnswers(t *testing.T) {
	core := &fakeCore{answers: map[string]string{
		"agents.configure":    `{"agents":[{"pluginID":"dev.lithe.test.agent","agentID":"sample","displayName":"Sample","tool":"sample-cli","modes":["native"],"forms":["conversation","terminal"],"readsSessions":true,"mayRun":true,"mayReadSessions":false,"terminalArguments":[],"update":{"arguments":["update"]}}],"rejected":[{"pluginID":"dev.lithe.test.bad","code":"agents.invalidManifest","message":"bad"}]}`,
		"agents.start":        `{"session":"agent-1","mode":"native"}`,
		"agents.prompt":       `{"turn":3}`,
		"agents.waitEvents":   `{"events":[{"sequence":7,"session":"agent-1","event":{"kind":"turnEnded","turn":3,"reason":"completed"}}],"next":7,"missed":false}`,
		"agentSessions.stats": `{"summaries":[{"key":{"kind":"model","model":"m"},"calls":2,"failedCalls":0,"compactionCalls":0,"tokens":{"input":10,"output":5,"cacheRead":0,"cacheWrite5m":0,"cacheWrite1h":0,"reasoning":0},"firstStartedAtMs":1,"lastStartedAtMs":2}],"rateLimits":[{"atMs":5,"windows":[{"id":"primary","usedPercent":40}],"pluginID":"dev.lithe.test.agent","agentID":"sample"}]}`,
	}}
	client := NewClient(core)
	ctx := context.Background()

	configured, err := client.Configure(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(configured.Agents) != 1 || configured.Agents[0].Key() != "dev.lithe.test.agent/sample" {
		t.Fatalf("agents = %+v", configured.Agents)
	}
	agent := configured.Agents[0]
	if !agent.HasMode("native") || !agent.HasForm("terminal") || agent.Update == nil || agent.Update.Arguments[0] != "update" {
		t.Fatalf("agent = %+v", agent)
	}
	if len(configured.Rejected) != 1 || configured.Rejected[0].Code != "agents.invalidManifest" {
		t.Fatalf("rejected = %+v", configured.Rejected)
	}
	if core.payloads[0] != `{"plugins":[]}` {
		t.Fatalf("configure payload = %s", core.payloads[0])
	}

	session, err := client.Start(ctx, StartRequest{PluginID: "dev.lithe.test.agent", AgentID: "sample", Cwd: "/w", ToolPath: "/bin/sample-cli", WorkspaceTrusted: true})
	if err != nil || session != "agent-1" {
		t.Fatalf("start = %q, %v", session, err)
	}
	if !strings.Contains(core.payloads[1], `"environment":{}`) || strings.Contains(core.payloads[1], "resume") {
		t.Fatalf("start payload = %s", core.payloads[1])
	}

	turn, err := client.Prompt(ctx, session, "hello", nil)
	if err != nil || turn != 3 {
		t.Fatalf("prompt = %d, %v", turn, err)
	}
	if core.payloads[2] != `{"session":"agent-1","text":"hello"}` {
		t.Fatalf("prompt payload = %s", core.payloads[2])
	}

	batch, err := client.WaitEvents(ctx, 6, time.Minute, 0, nil, []string{"agent-1"})
	if err != nil {
		t.Fatal(err)
	}
	if core.payloads[3] != `{"after":6,"timeoutMilliseconds":30000,"sessions":["agent-1"]}` {
		t.Fatalf("wait payload = %s", core.payloads[3])
	}
	if batch.Next != 7 || len(batch.Events) != 1 || batch.Events[0].Event.Turn != 3 || batch.Events[0].Event.Reason != "completed" || batch.Views == nil {
		t.Fatalf("batch = %+v", batch)
	}

	if err := client.Close(ctx, session); err != nil {
		t.Fatal(err)
	}

	stats, err := client.Stats(ctx, StatsQuery{GroupBy: "model"})
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Summaries) != 1 || stats.Summaries[0].Key.Model != "m" || stats.Summaries[0].Tokens.Total() != 15 {
		t.Fatalf("summaries = %+v", stats.Summaries)
	}
	if len(stats.RateLimits) != 1 || stats.RateLimits[0].Windows[0].UsedPercent != 40 {
		t.Fatalf("rate limits = %+v", stats.RateLimits)
	}

	want := []string{"agents.configure", "agents.start", "agents.prompt", "agents.waitEvents", "agents.close", "agentSessions.stats"}
	if strings.Join(core.commands, ",") != strings.Join(want, ",") {
		t.Fatalf("commands = %v", core.commands)
	}
}

func TestPromptCarriesAttachmentsInTheUsersOrder(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agents.prompt": `{"turn":4}`}}
	turn, err := NewClient(core).Prompt(context.Background(), "agent-1", "", []string{"/cache/b.png", "/home/notes", "/home/a.md"})
	if err != nil || turn != 4 {
		t.Fatalf("prompt = %d, %v", turn, err)
	}
	if want := `{"session":"agent-1","text":"","attachments":[{"path":"/cache/b.png"},{"path":"/home/notes"},{"path":"/home/a.md"}]}`; core.payloads[0] != want {
		t.Fatalf("prompt payload = %s", core.payloads[0])
	}

	transcript := NewTranscript("agent-1", "test", "agent")
	transcript.ShowPending("", []string{"/cache/b.png", "/home/notes"})
	if got := transcript.Entries[0].Attachments; len(got) != 2 || got[1] != "/home/notes" {
		t.Fatal(got)
	}
	transcript.FinishPending(0)
	if len(transcript.Entries) != 0 {
		t.Fatal("refused preview remained visible")
	}
}

func TestGrantedPermissionsAreTheManifestsOnce(t *testing.T) {
	manifest := []string{PermissionRun, PermissionNative, PermissionReadSessions, "ui.contribute", PermissionRun}
	if got := GrantedPermissions(manifest); strings.Join(got, ",") != "agents.run,agents.native,agents.sessions.read,ui.contribute" {
		t.Fatalf("granted = %v", got)
	}
}

func TestLaunchEnvironmentKeepsWhatCoreTakes(t *testing.T) {
	base := []string{"PATH=/usr/bin", "HOME=/h", "BROKEN", "=empty", "NUL=a\x00b", "BIG=" + strings.Repeat("x", 33<<10), "HOME=/later"}
	env, dropped := LaunchEnvironment(base, map[string]string{"TERM_PROGRAM": "Lithe", "PATH": "/tool/bin:/usr/bin"})
	if env["PATH"] != "/tool/bin:/usr/bin" || env["HOME"] != "/later" || env["TERM_PROGRAM"] != "Lithe" || len(env) != 3 {
		t.Fatalf("env = %v", env)
	}
	// BROKEN, =empty, NUL, BIG and the first HOME.
	if dropped != 5 {
		t.Fatalf("dropped = %d", dropped)
	}

	many := make([]string, 0, MaxEnvironment+10)
	for i := range MaxEnvironment + 10 {
		many = append(many, fmt.Sprintf("V%03d=x", i))
	}
	env, dropped = LaunchEnvironment(many, map[string]string{"KEEP": "1"})
	if len(env) != MaxEnvironment || env["KEEP"] != "1" || dropped != 11 || env["V000"] != "x" {
		t.Fatalf("len = %d, dropped = %d", len(env), dropped)
	}
}

func TestWaitEventsAcknowledgesOnlyExplicitRecoverySequences(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agents.waitEvents": `{"events":[],"next":20,"recoveries":[{"sequence":10,"session":"agent-1","event":{"kind":"inputResolved","input":"input-1","accepted":false,"content":{"text":"restore"}}}]}`}}
	batch, err := NewClient(core).WaitEvents(context.Background(), 20, 0, 256, []uint64{10}, nil)
	if err != nil || len(batch.Recoveries) != 1 || batch.Recoveries[0].Event.Content.Text != "restore" {
		t.Fatalf("recoveries = %+v, %v", batch.Recoveries, err)
	}
	if core.payloads[0] != `{"after":20,"timeoutMilliseconds":0,"limit":256,"acknowledge":[10]}` {
		t.Fatalf("wait payload = %s", core.payloads[0])
	}
}

func TestRespondQuestionFreeTextOmitsUnselectedOptions(t *testing.T) {
	core := &fakeCore{}
	err := NewClient(core).RespondQuestion(context.Background(), "agent-1", "q1", []QuestionAnswer{{Question: "directory", Text: "src/"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Answers []map[string]json.RawMessage `json:"answers"`
	}
	if err := json.Unmarshal([]byte(core.payloads[0]), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Answers) != 1 || string(payload.Answers[0]["text"]) != `"src/"` {
		t.Fatalf("free-text answer = %s", core.payloads[0])
	}
	if options, present := payload.Answers[0]["options"]; present && string(options) != "[]" {
		t.Fatalf("Core requires omitted or array options, got %s", options)
	}
}

// Core answers truncatedSources with the IDs of the sources it listed only in part, and the
// failed files beside the counts; a sync that decodes the answer as counts alone fails on every
// call.
func TestSyncDecodesCoresAnswer(t *testing.T) {
	core := &fakeCore{answers: map[string]string{
		"agentSessions.sync": `{"filesListed":3,"filesUnchanged":1,"filesRead":2,"filesRestarted":0,"filesRemoved":0,"filesFailed":1,"failures":[{"path":"/sessions/a.jsonl","code":"parse_failed"}],"bytesRead":120,"skippedLines":0,"sessions":2,"calls":4,"spans":6,"truncatedSources":["sessions"],"unreadableEntries":1}`,
	}}
	report, err := NewClient(core).Sync(context.Background(), "dev.lithe.test.agent", "sample")
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if report.FilesRead != 2 || report.FilesFailed != 1 || report.UnreadableEntries != 1 || fmt.Sprint(report.TruncatedSources) != "[sessions]" {
		t.Fatalf("Sync decoded %+v", report)
	}
}

// A new CLI may use the same IDs as earlier calls. Permission previews must only
// show a change reported for the requested turn, even before its tool row arrives.
func TestToolCallMatchesTheRequestedTurn(t *testing.T) {
	view := NewTranscript("live", "p", "a")
	view.Entries = []Entry{
		{Kind: EntryTool, Turn: recordTurnFloor + 1, ID: "edit", Recorded: true},
		{Kind: EntryTool, Turn: recordTurnFloor + 2, ID: "edit"},
		{Kind: EntryTool, Turn: 1, ID: "edit"},
	}
	if view.ToolCall(1, "edit") != &view.Entries[2] || view.ToolCall(2, "edit") != nil {
		t.Fatal("permission used an earlier tool call")
	}
	view.HideHistory(1)
	if len(view.Entries) != 2 || view.Entries[0].Turn != recordTurnFloor+2 {
		t.Fatalf("revocation removed a retained live turn: %+v", view.Entries)
	}
}

func TestFolderCategoriesDecodeFromTheListAndTheStats(t *testing.T) {
	var list SessionList
	if err := json.Unmarshal([]byte(`{"sessions":[],"total":2,"groups":[{"cwd":"/tmp/run","count":1,"category":"temporary"},{"cwd":"/work/atlas","count":1}]}`), &list); err != nil {
		t.Fatal(err)
	}
	if list.Groups[0].Category != FolderTemporary || list.Groups[1].Category != "" {
		t.Fatalf("groups = %+v", list.Groups)
	}
	var stats Stats
	if err := json.Unmarshal([]byte(`{"summaries":[{"key":{"kind":"cwd","cwd":"/home/someone/.codex/worktrees/x","category":"hidden"},"calls":1,"failedCalls":0,"compactionCalls":0,"cancelledCalls":0,"toolUses":0,"tokens":{},"firstStartedAtMs":0,"lastStartedAtMs":0}],"rateLimits":[]}`), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.Summaries[0].Key.Category != FolderHidden {
		t.Fatalf("key = %+v", stats.Summaries[0].Key)
	}
}
