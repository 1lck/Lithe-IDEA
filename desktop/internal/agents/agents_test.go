package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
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
		"agents.waitEvents":   `{"events":[{"sequence":7,"session":"agent-1","event":{"kind":"message","turn":3,"role":"assistant","messageID":"m1","text":"hi","delta":true}}],"next":7,"missed":false}`,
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

	batch, err := client.WaitEvents(ctx, 6, time.Minute, 0)
	if err != nil {
		t.Fatal(err)
	}
	if core.payloads[3] != `{"after":6,"timeoutMilliseconds":30000}` {
		t.Fatalf("wait payload = %s", core.payloads[3])
	}
	if batch.Next != 7 || len(batch.Events) != 1 || batch.Events[0].Event.Text != "hi" || !batch.Events[0].Event.Delta {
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
	if want := `{"attachments":[{"path":"/cache/b.png"},{"path":"/home/notes"},{"path":"/home/a.md"}],"session":"agent-1","text":""}`; core.payloads[0] != want {
		t.Fatalf("prompt payload = %s", core.payloads[0])
	}

	transcript := NewTranscript("agent-1", "dev.lithe.test.agent", "sample")
	transcript.AddPrompt("", "/cache/b.png", "/home/notes")
	if text, attachments := transcript.PromptRefused(); text != "" || len(attachments) != 2 || attachments[1] != "/home/notes" {
		t.Fatalf("refused prompt = %q, %v", text, attachments)
	}
}

func TestTranscriptFoldsEvents(t *testing.T) {
	transcript := NewTranscript("agent-1", "dev.lithe.test.agent", "sample")
	transcript.Apply(Event{Kind: "session", AgentSessionID: "s-1", Model: "m"})
	transcript.AddPrompt("question")
	transcript.Apply(Event{Kind: "turnStarted", Turn: 1})
	transcript.Apply(Event{Kind: "message", Turn: 1, Role: "thought", MessageID: "t1", Text: "thinking"})
	transcript.Apply(Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "a1", Text: "Hel", Delta: true})
	transcript.Apply(Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "a1", Text: "lo", Delta: true})
	transcript.Apply(Event{Kind: "toolCall", Turn: 1, ToolCallID: "c1", Status: "pending", ToolKind: "execute", Title: "ls", Command: "ls\n-la"})
	// Core's answer to the prompt can be applied after the turn's first replies.
	transcript.PromptAccepted(1)
	if transcript.Entries[0].Kind != EntryUser || transcript.Entries[0].Turn != 1 {
		t.Fatalf("prompt = %+v", transcript.Entries[0])
	}
	transcript.Apply(Event{Kind: "permissionRequested", Turn: 1, Permission: "p1", Title: "Run ls?", ToolCallID: "c1", Options: []PermissionOption{{ID: "allow", Label: "Allow", OptionKind: "allowOnce"}}})
	if len(transcript.Pending) != 1 {
		t.Fatalf("pending = %+v", transcript.Pending)
	}
	transcript.Apply(Event{Kind: "permissionDecided", Turn: 1, Permission: "p1", Option: "allow"})
	transcript.Apply(Event{Kind: "toolCall", Turn: 1, ToolCallID: "c1", Status: "completed", Output: "a\nb"})
	transcript.Apply(Event{Kind: "usage", Turn: 1, Tokens: Tokens{Input: 4, Output: 2}, ContextUsed: 6, ContextWindow: 100})
	transcript.Apply(Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})

	if transcript.AgentSessionID != "s-1" || transcript.ActiveTurn != 0 || len(transcript.Pending) != 0 {
		t.Fatalf("state = %+v", transcript)
	}
	kinds := []EntryKind{EntryUser, EntryThought, EntryAssistant, EntryTool}
	if len(transcript.Entries) != len(kinds) {
		t.Fatalf("entries = %+v", transcript.Entries)
	}
	for at, kind := range kinds {
		if transcript.Entries[at].Kind != kind {
			t.Fatalf("entry %d = %+v", at, transcript.Entries[at])
		}
	}
	if transcript.Entries[2].Text != "Hello" {
		t.Fatalf("assistant = %q", transcript.Entries[2].Text)
	}
	tool := transcript.Entries[3]
	// An update without the command keeps the one the call started with.
	if tool.Status != "completed" || tool.Title != "ls" || tool.Command != "ls\n-la" || tool.Output != "a\nb" || tool.ToolKind != "execute" {
		t.Fatalf("tool = %+v", tool)
	}
	if transcript.Usage == nil || transcript.Usage.Model != "m" || transcript.Usage.ContextWindow != 100 {
		t.Fatalf("usage = %+v", transcript.Usage)
	}

	transcript.Apply(Event{Kind: "turnEnded", Turn: 2, Reason: "cancelled"})
	last := transcript.Entries[len(transcript.Entries)-1]
	if last.Kind != EntryNotice || last.Code != "cancelled" {
		t.Fatalf("notice = %+v", last)
	}
	entries := len(transcript.Entries)
	transcript.AddPrompt("refused")
	if text, attachments := transcript.PromptRefused(); text != "refused" || attachments != nil || len(transcript.Entries) != entries {
		t.Fatalf("refused prompt = %q, entries = %d", text, len(transcript.Entries))
	}
	code := 0
	transcript.Apply(Event{Kind: "exited", Reason: "closed", ExitCode: &code})
	if transcript.Live() || transcript.Exit.Reason != "closed" {
		t.Fatalf("exit = %+v", transcript.Exit)
	}
}

func TestTranscriptKeepsTheLatestSettings(t *testing.T) {
	transcript := NewTranscript("agent-1", "dev.lithe.test.agent", "sample")
	var event Event
	if err := json.Unmarshal([]byte(`{"kind":"configOptions","configOptions":[
		{"id":"model","name":"Model","category":"model","currentValue":"b","options":[{"value":"a","name":"A"},{"value":"b","name":"B"}]},
		{"id":"effort","name":"Effort","category":"thoughtLevel","currentValue":"high","options":[{"value":"low","name":"Low"},{"value":"high","name":"High"}]}]}`), &event); err != nil {
		t.Fatal(err)
	}
	transcript.Apply(event)
	model := transcript.Setting("model")
	if model == nil || model.Current() != 1 || model.Options[1].Name != "B" {
		t.Fatalf("model = %+v", model)
	}
	if effort := transcript.Setting("thoughtLevel"); effort == nil || effort.ID != "effort" || effort.Current() != 1 {
		t.Fatalf("effort = %+v", effort)
	}
	if transcript.Setting("mode") != nil {
		t.Fatal("no mode was reported")
	}
	// Each report replaces the last; an empty one withdraws them.
	transcript.Apply(Event{Kind: "configOptions"})
	if transcript.Setting("model") != nil || len(transcript.ConfigOptions) != 0 {
		t.Fatalf("settings = %+v", transcript.ConfigOptions)
	}
	transcript.Apply(event)
	transcript.Apply(Event{Kind: "exited", Reason: "exited"})
	if len(transcript.ConfigOptions) != 0 {
		t.Fatal("an ended session has no settings to change")
	}
	if (ConfigOption{CurrentValue: "x", Options: []ConfigValue{{Value: "y"}}}).Current() != -1 {
		t.Fatal("a current value not listed is no index")
	}

	core := &fakeCore{}
	if err := NewClient(core).SetConfigOption(context.Background(), "agent-1", "effort", "low"); err != nil {
		t.Fatal(err)
	}
	if core.commands[0] != "agents.setConfigOption" || core.payloads[0] != `{"option":"effort","session":"agent-1","value":"low"}` {
		t.Fatalf("sent %v %v", core.commands, core.payloads)
	}
}

func TestTranscriptStaysBounded(t *testing.T) {
	transcript := NewTranscript("agent-1", "p", "a")
	for turn := uint64(1); turn <= MaxEntries+100; turn++ {
		transcript.AddPrompt("q")
		transcript.PromptAccepted(turn)
	}
	if len(transcript.Entries) > MaxEntries || transcript.Dropped == 0 {
		t.Fatalf("entries = %d, dropped = %d", len(transcript.Entries), transcript.Dropped)
	}

	big := strings.Repeat("é", MaxEntryBytes)
	transcript.Apply(Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "big", Text: big})
	transcript.Apply(Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "big", Text: big, Delta: true})
	last := transcript.Entries[len(transcript.Entries)-1]
	if len(last.Text) > MaxEntryBytes || !strings.HasPrefix(last.Text, "é") || strings.ContainsRune(last.Text, '�') {
		t.Fatalf("text = %d bytes", len(last.Text))
	}
	for range 40 {
		transcript.Apply(Event{Kind: "toolCall", Turn: 1, ToolCallID: "c", Status: "inProgress", Output: big})
	}
	if transcript.bytes > MaxTotalBytes {
		t.Fatalf("bytes = %d", transcript.bytes)
	}
	tool := transcript.Entries[len(transcript.Entries)-1]
	if tool.Kind != EntryTool || len(tool.Output) > MaxOutputBytes {
		t.Fatalf("tool = %d bytes", len(tool.Output))
	}
}

func TestGrantedPermissionsWithholdSessionsUntilConsent(t *testing.T) {
	manifest := []string{PermissionRun, PermissionNative, PermissionReadSessions, "ui.contribute", PermissionRun}
	if got := GrantedPermissions(manifest, false); strings.Join(got, ",") != "agents.run,agents.native,ui.contribute" {
		t.Fatalf("without consent = %v", got)
	}
	if got := GrantedPermissions(manifest, true); strings.Join(got, ",") != "agents.run,agents.native,agents.sessions.read,ui.contribute" {
		t.Fatalf("with consent = %v", got)
	}
	consent := Consent{"dev.lithe.test.agent": true, "dev.lithe.test.other": false}
	if !consent.Plugin("dev.lithe.test.agent") || consent.Plugin("dev.lithe.test.other") || consent.Plugin("dev.lithe.test") {
		t.Fatalf("consent = %v", consent)
	}
	if clone := consent.Clone(); len(clone) != 1 || !clone["dev.lithe.test.agent"] {
		t.Fatalf("clone = %v", clone)
	}
	if !UsesAgents(false, []string{PermissionReadUsage}) || UsesAgents(false, []string{"ui.contribute"}) || !UsesAgents(true, nil) {
		t.Fatal("UsesAgents")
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
	batch, err := NewClient(core).WaitEvents(context.Background(), 20, 0, 256, 10)
	if err != nil || len(batch.Recoveries) != 1 || batch.Recoveries[0].Event.Content.Text != "restore" {
		t.Fatalf("recoveries = %+v, %v", batch.Recoveries, err)
	}
	if core.payloads[0] != `{"acknowledge":[10],"after":20,"limit":256,"timeoutMilliseconds":0}` {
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

// A tool call's diff stays on its entry so the window can show the change before and after the
// user approves it; the transcript keeps its own clipped copy and counts it against the bounds.
func TestTranscriptPreservesAndBoundsToolDiff(t *testing.T) {
	transcript := NewTranscript("agent-1", "p", "a")
	transcript.Apply(Event{Kind: "toolCall", Turn: 1, ToolCallID: "new", Status: "pending", ToolKind: "edit",
		Diff: &ToolDiff{Path: "/work/new.txt", NewText: "hello\n"}})
	created := transcript.ToolCall("new")
	if created == nil || created.Diff == nil || created.Diff.Path != "/work/new.txt" || created.Diff.OldText != nil || created.Diff.NewText != "hello\n" {
		t.Fatalf("new file diff = %+v", created)
	}

	old := "a\nb\n"
	event := Event{Kind: "toolCall", Turn: 1, ToolCallID: "edit", Status: "pending", ToolKind: "edit",
		Diff: &ToolDiff{Path: "/work/a.txt", OldText: &old, NewText: "a\nc\n"}}
	transcript.Apply(event)
	old = "changed after the event"
	edited := transcript.ToolCall("edit")
	if edited.Diff == nil || edited.Diff.OldText == nil || *edited.Diff.OldText != "a\nb\n" || edited.Diff == event.Diff {
		t.Fatalf("edit diff shares or lost the event's text: %+v", edited.Diff)
	}

	// A later update without a diff keeps the earlier one; one with a diff replaces it.
	transcript.Apply(Event{Kind: "toolCall", Turn: 1, ToolCallID: "edit", Status: "inProgress"})
	if edited := transcript.ToolCall("edit"); edited.Diff == nil || edited.Diff.NewText != "a\nc\n" {
		t.Fatalf("update without diff dropped it: %+v", edited.Diff)
	}
	replaced := "x\n"
	transcript.Apply(Event{Kind: "toolCall", Turn: 1, ToolCallID: "edit", Status: "completed",
		Diff: &ToolDiff{Path: "/work/a.txt", OldText: &replaced, NewText: "y\n"}})
	if edited := transcript.ToolCall("edit"); edited.Diff.NewText != "y\n" || *edited.Diff.OldText != "x\n" || edited.Status != "completed" {
		t.Fatalf("update with diff = %+v", edited.Diff)
	}

	// Oversized text is clipped on a character boundary.
	big := strings.Repeat("é", MaxEntryBytes)
	bigOld := strings.Repeat("ü", MaxEntryBytes)
	transcript.Apply(Event{Kind: "toolCall", Turn: 1, ToolCallID: "big", Status: "pending",
		Diff: &ToolDiff{Path: strings.Repeat("路", 1024), OldText: &bigOld, NewText: big}})
	clipped := transcript.ToolCall("big").Diff
	if len(clipped.NewText) > MaxEntryBytes || len(*clipped.OldText) > MaxEntryBytes || len(clipped.Path) > 1024 {
		t.Fatalf("diff not clipped: path %d, old %d, new %d", len(clipped.Path), len(*clipped.OldText), len(clipped.NewText))
	}
	for _, text := range []string{clipped.Path, *clipped.OldText, clipped.NewText} {
		if text == "" || !utf8.ValidString(text) {
			t.Fatalf("diff clipped inside a character: %d bytes", len(text))
		}
	}

	// The diff text counts against MaxTotalBytes, so many big edits trim the oldest entries.
	want := 0
	for _, entry := range transcript.Entries {
		want += entrySize(entry)
	}
	if transcript.bytes != want || entrySize(transcript.Entries[len(transcript.Entries)-1]) < 2*(MaxEntryBytes-2) {
		t.Fatalf("bytes = %d, entries add up to %d", transcript.bytes, want)
	}
	for i := range 40 {
		transcript.Apply(Event{Kind: "toolCall", Turn: 1, ToolCallID: fmt.Sprintf("edit-%d", i), Status: "pending",
			Diff: &ToolDiff{Path: "/work/big.txt", OldText: &bigOld, NewText: big}})
	}
	if transcript.bytes > MaxTotalBytes || transcript.Dropped == 0 {
		t.Fatalf("bytes = %d, dropped = %d", transcript.bytes, transcript.Dropped)
	}
}

// TestWaitEventsDecodesEventsThatReuseInteractionFieldNames reads a batch whose
// interactionCapabilities and questionRequested events carry "steering" and "questions" in
// shapes other than interactionState's, then folds it. One undecodable event fails the whole
// wait, and the window reads the same events again on every retry: no session shows another
// reply, and a resumed session never receives the settings its model and mode pills name.
func TestWaitEventsDecodesEventsThatReuseInteractionFieldNames(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agents.waitEvents": `{"events":[
		{"sequence":1,"session":"agent-1","event":{"kind":"interactionCapabilities","steering":true,"questions":true}},
		{"sequence":2,"session":"agent-1","event":{"kind":"configOptions","configOptions":[{"id":"model","name":"Model","category":"model","currentValue":"model-a","options":[{"value":"model-a","name":"Model A"}]}]}},
		{"sequence":3,"session":"agent-1","event":{"kind":"questionRequested","turn":1,"request":"r1","questions":[{"id":"q1","title":"Scope","text":"Which?","allowText":true}]}},
		{"sequence":4,"session":"agent-1","event":{"kind":"interactionState","activeTurn":1,"canPrompt":false,"canSteer":true,"canQueue":true,"canStop":true,"stopping":false,"paused":false,"queue":[],"questions":[{"turn":1,"request":"r1","questions":[{"id":"q1","title":"Scope","text":"Which?","allowText":true}]}],"steering":{"id":"s1","text":"only this file","attachments":[]},"answering":[]}},
		{"sequence":5,"session":"agent-1","event":{"kind":"message","turn":1,"role":"assistant","messageID":"m1","text":"ok"}}
	],"next":5,"missed":false}`}}
	batch, err := NewClient(core).WaitEvents(context.Background(), 0, 0, 0)
	if err != nil {
		t.Fatalf("WaitEvents: %v", err)
	}
	if len(batch.Events) != 5 || batch.Next != 5 {
		t.Fatalf("batch = %d events, next %d", len(batch.Events), batch.Next)
	}
	for _, at := range []int{0, 2} {
		event := batch.Events[at].Event
		if event.Steering != nil || len(event.Questions) != 0 {
			t.Fatalf("%s carries interaction state: steering %v, questions %v", event.Kind, event.Steering, event.Questions)
		}
	}
	if event := batch.Events[2].Event; event.Turn != 1 || event.Request != "r1" {
		t.Fatalf("questionRequested = turn %d, request %q", event.Turn, event.Request)
	}
	state := batch.Events[3].Event
	if state.Steering == nil || state.Steering.Text != "only this file" || !state.CanSteer || state.ActiveTurn != 1 {
		t.Fatalf("interactionState = %+v", state.InteractionState)
	}
	if len(state.Questions) != 1 || state.Questions[0].Request != "r1" || len(state.Questions[0].Questions) != 1 || !state.Questions[0].Questions[0].AllowText {
		t.Fatalf("interactionState questions = %+v", state.Questions)
	}

	transcript := NewTranscript("agent-1", "dev.lithe.test.agent", "agent")
	for _, event := range batch.Events {
		transcript.Apply(event.Event)
	}
	if model := transcript.Setting("model"); model == nil || model.CurrentValue != "model-a" {
		t.Fatalf("model setting = %+v", model)
	}
	if transcript.Interaction == nil || transcript.Interaction.Steering == nil || len(transcript.Interaction.Questions) != 1 {
		t.Fatalf("interaction = %+v", transcript.Interaction)
	}
	if len(transcript.Entries) == 0 || transcript.Entries[len(transcript.Entries)-1].Text != "ok" {
		t.Fatalf("entries = %+v", transcript.Entries)
	}
}

// An event whose body this build cannot decode does not fail the batch it came in: the events
// around it are decoded, and it keeps its sequence, session and kind with the reason.
func TestWaitEventsKeepsABatchWithAnEventItCannotDecode(t *testing.T) {
	core := &fakeCore{answers: map[string]string{"agents.waitEvents": `{"events":[
		{"sequence":1,"session":"agent-1","event":{"kind":"message","turn":1,"role":"assistant","messageID":"m1","text":"before"}},
		{"sequence":2,"session":"agent-1","event":{"kind":"futureKind","turn":"not a number"}},
		{"sequence":3,"session":"agent-1","event":"not an object"},
		{"sequence":4,"session":"agent-1","event":{"kind":"message","turn":1,"role":"assistant","messageID":"m2","text":"after"}}
	],"recoveries":[
		{"sequence":5,"session":"agent-1","event":{"kind":"inputResolved","content":"not an object"}}
	],"next":4,"missed":false}`}}
	batch, err := NewClient(core).WaitEvents(context.Background(), 0, 0, 0)
	if err != nil {
		t.Fatalf("WaitEvents: %v", err)
	}
	if len(batch.Events) != 4 || batch.Next != 4 || len(batch.Recoveries) != 1 {
		t.Fatalf("batch = %d events, %d recoveries, next %d", len(batch.Events), len(batch.Recoveries), batch.Next)
	}
	for _, at := range []int{0, 3} {
		if event := batch.Events[at]; event.Undecoded != nil || event.Event.Kind != "message" || event.Event.Text == "" {
			t.Fatalf("event %d = %+v, undecoded %v", at, event.Event, event.Undecoded)
		}
	}
	if event := batch.Events[1]; event.Undecoded == nil || event.Event.Kind != "futureKind" || event.Sequence != 2 || event.Session != "agent-1" || event.Event.Turn != 0 {
		t.Fatalf("the event of an unreadable body = %+v, undecoded %v", event, event.Undecoded)
	}
	if event := batch.Events[2]; event.Undecoded == nil || event.Event.Kind != "" || event.Sequence != 3 {
		t.Fatalf("the event that is not an object = %+v, undecoded %v", event, event.Undecoded)
	}
	if event := batch.Recoveries[0]; event.Undecoded == nil || event.Event.Kind != "inputResolved" || event.Event.Content != nil {
		t.Fatalf("the recovery of an unreadable body = %+v, undecoded %v", event, event.Undecoded)
	}
}
