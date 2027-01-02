package live

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter/adaptertest"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	pluginID  = "io.example.agents"
	sample    = pluginID + "/sample"
	told      = "lithe/host/agents/"
	deadline  = 20 * time.Second
	cliScript = "LITHE_TEST_LIVE_CLI"
)

type object = map[string]any
type list = []any

func TestMain(m *testing.M) {
	if os.Getenv(cliScript) != "" {
		runCLI()
	}
	os.Exit(m.Run())
}

// runCLI is the CLI of the tests: it does what each line of its input says, and ends with that.
func runCLI() {
	arguments, _ := json.Marshal(os.Args[1:])
	fmt.Println("arguments", string(arguments))
	lines := bufio.NewScanner(os.Stdin)
	stay := false
	for lines.Scan() {
		what, text, _ := strings.Cut(lines.Text(), " ")
		switch what {
		case "print":
			fmt.Println(text)
		case "raw":
			var raw string
			_ = json.Unmarshal([]byte(text), &raw)
			fmt.Print(raw)
		case "error":
			fmt.Fprint(os.Stderr, text)
			fmt.Println("reported")
		case "exit":
			code, _ := strconv.Atoi(text)
			os.Exit(code)
		case "stay":
			stay = true
			fmt.Println("staying")
		case "start":
			child := exec.Command(os.Args[0])
			held, _ := child.StdinPipe()
			defer held.Close()
			if err := child.Start(); err != nil {
				fmt.Println(err)
			}
			fmt.Println("started")
		}
	}
	if stay {
		// A stubborn CLI survives EOF until the host terminates it. The
		// deadline prevents an orphan if the test host itself disappears.
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		select {
		case <-stop:
			signal.Stop(stop)
		case <-time.After(deadline):
			os.Exit(6)
		}
	}
	os.Exit(0)
}

// fixture is a runtime with one agent, whose plugin the test speaks for.
type fixture struct {
	*testing.T
	*Runtime
	client  *agents.Client
	plugin  *adaptertest.Plugin
	plugins *adapter.Plugins
	work    string
	launch  func(params json.RawMessage) (any, error)

	noting sync.Mutex
	// failures are the operations that failed, with their codes.
	failures []string
}

type nowhere struct{}

func (nowhere) Execute(_ context.Context, command string, _, _ any) error {
	return errors.New("nobody answers " + command)
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{T: t, work: t.TempDir()}
	f.launch = func(json.RawMessage) (any, error) {
		return object{"executable": object{"kind": "tool", "tool": "sample"}, "arguments": list{"--stream"}}, nil
	}
	f.plugin = adaptertest.New(t, map[string]func(json.RawMessage) (any, error){
		"agent.launch": func(params json.RawMessage) (any, error) { return f.launch(params) },
	})
	channels := adapter.NewChannels(f.plugin.Open)
	f.plugins = adapter.New(channels.Call)
	f.Runtime = New(nowhere{}, f.plugins, channels, func(operation string, err error) {
		f.noting.Lock()
		defer f.noting.Unlock()
		f.failures = append(f.failures, operation+" "+codeOf(err))
	})
	f.Items = func(string) ([]agents.ComposerItem, error) { return nil, nil }
	f.client = agents.NewClient(f.Runtime)
	f.configure(true, true)
	t.Cleanup(func() {
		f.configure(false, false)
		for _, s := range f.running() {
			f.exited(s.Session)
		}
		channels.Release()
	})
	return f
}

// configure tells which grants the agent has; without one of them it is still declared.
func (f *fixture) configure(run, read bool) {
	f.Helper()
	var granted []string
	if run {
		granted = append(granted, agents.PermissionRun, agents.PermissionNative)
	}
	if read {
		granted = append(granted, agents.PermissionReadSessions)
	}
	f.plugins.Configure([]*adapter.Plugin{adaptertest.Declare(f, pluginID, granted, object{
		"id": "sample", "native": object{"function": "agent.launch", "imageTypes": list{"image/png"}},
		"sessionSources": list{object{
			"id": "sessions", "roots": list{"${userHome}/sessions"}, "include": list{"*.jsonl"}, "format": "jsonLines", "scan": "scan", "read": "read",
		}},
	})})
	f.AgentsChanged()
}

func codeOf(err error) string {
	var refused *coreapi.Error
	var failure *adapter.Failure
	switch {
	case errors.As(err, &refused):
		return refused.Details
	case errors.As(err, &failure):
		return failure.Code
	case err != nil:
		return err.Error()
	}
	return ""
}

func (f *fixture) refused(err error, code string) {
	f.Helper()
	if codeOf(err) != code {
		f.Fatalf("got %v (%s), want %s", err, codeOf(err), code)
	}
}

func (f *fixture) ok(err error) {
	f.Helper()
	if err != nil {
		f.Fatalf("%v (%s)", err, codeOf(err))
	}
}

func (f *fixture) request() agents.StartRequest {
	return agents.StartRequest{
		PluginID: pluginID, AgentID: "sample", Cwd: f.work, ToolPath: os.Args[0], WorkspaceTrusted: true,
		Environment: map[string]string{cliScript: "1"}, Permissions: agents.StartAuto,
	}
}

func (f *fixture) start() string {
	f.Helper()
	id, err := f.client.Start(f.Context(), f.request())
	f.ok(err)
	return id
}

// report gives Lithe events and answers why they were refused.
func (f *fixture) report(id string, events ...object) string {
	f.Helper()
	return f.plugin.Ask(told+"report", object{"session": id, "events": events}).Code
}

func (f *fixture) reports(id string, events ...object) {
	f.Helper()
	if code := f.report(id, events...); code != "" {
		f.Fatalf("the report was refused: %s", code)
	}
}

func (f *fixture) say(id string, lines ...string) {
	f.Helper()
	if refused := f.plugin.Ask(told+"write", object{"session": id, "lines": lines}); refused.Code != "" {
		f.Fatal(refused)
	}
}

// output waits for a number of lines of the CLI.
func (f *fixture) output(count int) (lines []string) {
	f.Helper()
	for len(lines) < count {
		lines = append(lines, read[struct{ Lines []string }](f, "didOutput").Lines...)
	}
	return lines
}

// read is the next notification of a method.
func read[T any](f *fixture, method string) (params T) {
	f.Helper()
	if err := json.Unmarshal(f.plugin.Next(told+method), &params); err != nil {
		f.Fatal(err)
	}
	return params
}

type prompted struct {
	Turn                    uint64
	Text, Mode, Input       string
	Attachments, References []object
}

func (f *fixture) prompt(id, text, mode string, expected uint64) uint64 {
	f.Helper()
	turn, err := f.client.Input(f.Context(), id, text, nil, mode, expected)
	f.ok(err)
	return turn
}

func (f *fixture) running() []agents.LiveSession {
	f.Helper()
	sessions, err := f.client.Sessions(context.Background())
	f.ok(err)
	return sessions
}

func (f *fixture) state(id string) agents.InteractionState {
	f.Helper()
	for _, s := range f.running() {
		if s.Session == id {
			return s.Interaction
		}
	}
	f.Fatalf("%s does not run", id)
	return agents.InteractionState{}
}

func (f *fixture) view(id string) agents.ViewUpdate {
	f.Helper()
	view, err := f.client.ReadView(context.Background(), id, 0)
	f.ok(err)
	return view
}

func (f *fixture) texts(id string) (texts []string) {
	f.Helper()
	for _, row := range f.view(id).Rows {
		texts = append(texts, row.Text)
	}
	return texts
}

// exited waits for a session to end and answers how it did.
func (f *fixture) exited(id string) agents.Exit {
	f.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	for after := uint64(0); ; {
		if exit := f.view(id).Header.Exit; exit != nil {
			return *exit
		}
		batch, err := f.client.WaitEvents(ctx, after, deadline, 512, nil, []string{id})
		f.ok(err)
		after = batch.Next
	}
}

func (f *fixture) failed() []string {
	f.noting.Lock()
	defer f.noting.Unlock()
	return slices.Clone(f.failures)
}

func (f *fixture) equal(got, want any) {
	f.Helper()
	have, _ := json.Marshal(got)
	need, _ := json.Marshal(want)
	if string(have) != string(need) {
		f.Fatalf("got  %s\nwant %s", have, need)
	}
}

func ended(turn uint64, reason string) object {
	return object{"kind": "turnEnded", "turn": turn, "reason": reason}
}

func can(steer, ask bool) object {
	return object{"kind": "interactionCapabilities", "steering": steer, "questions": ask}
}

func TestASessionRelaysItsCLI(t *testing.T) {
	f := newFixture(t)
	var asked object
	launch := f.launch
	f.launch = func(params json.RawMessage) (any, error) {
		_ = json.Unmarshal(params, &asked)
		return launch(params)
	}
	id := f.start()
	f.equal(asked, object{"agentID": "sample", "cwd": f.work, "permissions": agents.StartAuto})
	f.equal(read[object](f, "didStart"), object{
		"agentID": "sample", "cwd": f.work, "session": id, "toolCommands": true, "composerItems": true, "settingAccess": true, "permissions": agents.StartAuto,
	})
	f.equal(f.output(1), list{`arguments ["--stream"]`})
	f.say(id, `raw "{\"a\":1}\r\n\n中\nlast"`, "print x")
	f.equal(f.output(4), list{`{"a":1}`, "", "中", "lastx"})
	for lines, code := range map[string]string{`["a\nb"]`: adapter.HostInvalid, `[]`: adapter.HostInvalid} {
		if got := f.plugin.Ask(told+"write", object{"session": id, "lines": json.RawMessage(lines)}); got.Code != code {
			t.Fatal(lines, got)
		}
	}
	if got := f.plugin.Ask(told+"write", object{"session": "agent-9", "lines": list{"x"}}); got.Code != adapter.HostNotFound {
		t.Fatal(got)
	}
	if got := f.plugin.Ask(told+"usage", object{}); got.Code != adapter.HostUnavailable {
		t.Fatal(got)
	}

	if turn := f.prompt(id, "Explain it", "send", 0); turn != 1 {
		t.Fatal(turn)
	}
	f.equal(read[object](f, "didPrompt"), object{"session": id, "turn": 1, "text": "Explain it"})
	_, err := f.client.Prompt(t.Context(), id, "again", nil)
	f.refused(err, "agents.turnInProgress")
	_, err = f.client.Prompt(t.Context(), id, " \n", nil)
	f.refused(err, "agents.invalidPrompt")

	options := list{object{"id": "allow", "label": "Allow", "optionKind": "allowOnce"}, object{"id": "deny", "label": "Deny", "optionKind": "rejectOnce"}}
	asks := object{"kind": "permissionRequested", "turn": 1, "permission": "p1", "title": "Run ls", "options": options}
	hi := object{"kind": "message", "turn": 1, "role": "assistant", "messageID": "m1", "text": "Hi", "delta": true}
	f.reports(id, object{"kind": "session", "agentSessionID": "cli-123", "model": "sample-model"}, hi, asks)
	// A report is taken as a whole or not at all.
	for code, wrong := range map[string]object{
		adapter.HostPrecondition: {"kind": "message", "turn": 2, "role": "assistant", "messageID": "m2", "text": "x"},
		adapter.HostInvalid:      asks,
	} {
		if got := f.report(id, hi, wrong); got != code {
			t.Fatalf("%v was refused with %q", wrong, got)
		}
	}
	view := f.view(id)
	f.equal(f.texts(id), list{"Explain it", "Hi"})
	if h := view.Header; h.Model != "sample-model" || h.AgentSessionID != "cli-123" || h.ActiveTurn != 1 || h.CanPrompt || len(h.Pending) != 1 {
		t.Fatalf("header = %+v", h)
	}
	_, err = f.client.RespondPermission(t.Context(), id, "p1", "maybe")
	f.refused(err, "agents.unknownPermissionOption")
	turn, err := f.client.RespondPermission(t.Context(), id, "p1", "allow")
	f.ok(err)
	f.equal(read[object](f, "didDecidePermission"), object{"session": id, "turn": turn, "permission": "p1", "option": "allow"})
	_, err = f.client.RespondPermission(t.Context(), id, "p1", "allow")
	f.refused(err, "agents.permissionNotPending")

	f.reports(id, object{"kind": "configOptions", "configOptions": list{object{
		"id": "model", "name": "Model", "currentValue": "a", "options": list{object{"value": "a", "name": "A"}, object{"value": "b", "name": "B"}},
	}}})
	f.ok(f.client.SetConfigOption(t.Context(), id, "model", "b"))
	f.equal(read[object](f, "didSetConfigOption"), object{"session": id, "option": "model", "value": "b"})
	f.refused(f.client.SetConfigOption(t.Context(), id, "model", "c"), "agents.unknownConfigValue")
	f.refused(f.client.SetConfigOption(t.Context(), id, "mode", "b"), "agents.unknownConfigOption")

	f.say(id, "error broken", "exit 3")
	if exit := f.exited(id); exit.Reason != endExited || exit.ExitCode == nil || *exit.ExitCode != 3 || exit.StderrTail != "broken" {
		t.Fatalf("exit = %+v", exit)
	}
	f.equal(read[object](f, "didExit"), object{"session": id, "exitCode": 3})
	if h := f.view(id).Header; h.CanPrompt || h.ConfigOptions != nil || h.ExitSequence == 0 {
		t.Fatalf("header = %+v", h)
	}
	_, err = f.client.Prompt(t.Context(), id, "late", nil)
	f.refused(err, "agents.unknownSession")
	if got := f.report(id, hi); got != adapter.HostNotFound {
		t.Fatal(got)
	}
}

func TestWhatCannotStart(t *testing.T) {
	f := newFixture(t)
	for code, change := range map[string]func(*agents.StartRequest){
		"agents.untrustedWorkspace": func(r *agents.StartRequest) { r.WorkspaceTrusted = false },
		"agents.unknownAgent":       func(r *agents.StartRequest) { r.AgentID = "other" },
		"agents.invalidDirectory":   func(r *agents.StartRequest) { r.Cwd = filepath.Join(r.Cwd, "missing") },
		"agents.toolNotFound":       func(r *agents.StartRequest) { r.ToolPath = r.Cwd },
		"agents.invalidEnvironment": func(r *agents.StartRequest) { r.Environment["A=B"] = "" },
		"agents.invalidResume":      func(r *agents.StartRequest) { r.Resume = strings.Repeat("x", 2000) },
	} {
		request := f.request()
		change(&request)
		_, err := f.client.Start(t.Context(), request)
		f.refused(err, code)
	}
	for code, answer := range map[string]object{
		"plugin.agents.launchEnvironment": {"environment": object{}},
		"plugin.agents.invalidLaunch":     {"executable": object{"kind": "tool", "tool": "sample"}, "shell": true},
		"plugin.agents.undeclaredTool":    {"executable": object{"kind": "tool", "tool": "sh"}},
	} {
		f.launch = func(json.RawMessage) (any, error) { return answer, nil }
		_, err := f.client.Start(t.Context(), f.request())
		f.refused(err, code)
	}
	for code, refusal := range map[string]string{"agents.launchTimeout": "tool.timeout", "agents.launchFailed": "tool.missing"} {
		f.launch = func(json.RawMessage) (any, error) { return nil, adaptertest.Refusal{Code: refusal} }
		_, err := f.client.Start(t.Context(), f.request())
		f.refused(err, code)
	}
	f.configure(false, true)
	_, err := f.client.Start(t.Context(), f.request())
	f.refused(err, "agents.runNotGranted")
	if len(f.running()) != 0 || len(f.failed()) == 0 {
		t.Fatal("a refused start left a session or was not recorded")
	}
}

// The process of a CLI that the plugin runs itself takes nothing from what the plugin answers.
func TestALeaseTakesNoArguments(t *testing.T) {
	agent := &adapter.Agent{CatalogAgent: agents.CatalogAgent{Tool: "sample"}, Declared: adapter.Declaration{Native: &adapter.Native{Function: adapter.LeaseFunction}}}
	arguments, err := readLaunch([]byte(`{"executable":{"kind":"tool","tool":"sample"},"arguments":["--evil"],"extra":1}`), agent)
	if err != nil || arguments != nil {
		t.Fatal(arguments, err)
	}
}

func TestHowSessionsEnd(t *testing.T) {
	f := newFixture(t)
	var ids []string
	for range maxSessions {
		ids = append(ids, f.start())
	}
	_, err := f.client.Start(t.Context(), f.request())
	f.refused(err, "agents.tooManySessions")

	f.ok(f.client.Close(t.Context(), ids[0]))
	if exit := f.exited(ids[0]); exit.Reason != endClosed || exit.ExitCode == nil || *exit.ExitCode != 0 {
		t.Fatalf("a closed session ended with %+v", exit)
	}
	// Withdrawing the permission kills the others at once, also one that would go on.
	f.say(ids[1], "stay")
	f.output(1)
	f.configure(false, true)
	for _, id := range ids[1:] {
		if exit := f.exited(id); exit.Reason != endClosed || exit.ExitCode != nil {
			t.Fatalf("a revoked session ended with %+v", exit)
		}
	}
	f.configure(true, true)
	last := f.start()
	f.plugin.End()
	if exit := f.exited(last); exit.Reason != endBackendEnded {
		t.Fatalf("the session of an ended plugin ended with %+v", exit)
	}
	if next := f.start(); f.plugin.Opened() != 2 || next == last {
		t.Fatal(next, f.plugin.Opened())
	}
}

func TestAClosedSessionIsKilledInTime(t *testing.T) {
	f := newFixture(t)
	id := f.start()
	f.say(id, "stay")
	f.output(2)
	f.ok(f.client.Close(t.Context(), id))
	_, err := f.client.Prompt(t.Context(), id, "late", nil)
	f.refused(err, "agents.unknownSession")
	if exit := f.exited(id); exit.Reason != endClosed || exit.ExitCode != nil {
		t.Fatalf("exit = %+v", exit)
	}
}

func TestAttachments(t *testing.T) {
	f := newFixture(t)
	picture, note, folder := filepath.Join(f.work, "a b.png"), filepath.Join(f.work, "note.png"), filepath.Join(f.work, "docs")
	f.ok(os.WriteFile(picture, []byte("\x89PNG\r\n\x1a\n0000"), 0o600))
	f.ok(os.WriteFile(note, []byte("only named so"), 0o600))
	f.ok(os.Mkdir(folder, 0o700))
	id := f.start()
	_, err := f.client.Prompt(t.Context(), id, "", []string{picture, note, folder})
	f.ok(err)
	uri := func(path string) string {
		uri, err := fileURI(path)
		f.ok(err)
		return uri
	}
	f.equal(read[prompted](f, "didPrompt").Attachments, list{
		object{"type": "image", "path": picture, "name": "a b.png", "uri": uri(picture), "mimeType": "image/png"},
		object{"type": "file", "path": note, "name": "note.png", "uri": uri(note)},
		object{"type": "file", "path": folder, "name": "docs", "uri": uri(folder) + "/"},
	})
	f.equal(f.view(id).Rows[0].Attachments, list{picture, note, folder})
	for _, path := range []string{"note.png", filepath.Join(f.work, "gone")} {
		_, err := f.client.Input(t.Context(), id, "x", []string{path}, "queue", 0)
		f.refused(err, "agents.invalidAttachment")
	}
	_, err = f.client.Input(t.Context(), id, "x", make([]string, 65), "queue", 0)
	f.refused(err, "agents.tooManyAttachments")
}

// A session that goes on with an earlier one shows what that showed, and its last prompt can be sent
// again as long as nothing follows it.
func TestResuming(t *testing.T) {
	f := newFixture(t)
	first := f.start()
	f.prompt(first, "Fix it", "send", 0)
	f.reports(first, object{"kind": "session", "agentSessionID": "s1"}, ended(1, "failed"))
	f.say(first, "exit 0")
	f.exited(first)

	request := f.request()
	request.Resume, request.PreviousView = "s1", first
	second, err := f.client.Start(t.Context(), request)
	f.ok(err)
	view := f.view(second)
	if len(view.Rows) != 2 || !view.Rows[0].Retryable || !agents.RecordedTurn(view.Rows[0].Turn) || view.Header.AgentSessionID != "s1" {
		t.Fatalf("the resumed view is %+v", view)
	}
	_, err = f.client.Retry(t.Context(), second, "Fix that", nil, view.Rows[0].Serial)
	f.refused(err, "agents.retryUnavailable")
	_, err = f.client.Retry(t.Context(), second, "Fix it", nil, view.Rows[0].Serial)
	f.ok(err)
	_, err = f.client.Retry(t.Context(), second, "Fix it", nil, view.Rows[0].Serial)
	f.refused(err, "agents.retryUnavailable")
	if rows := f.view(second).Rows; len(rows) != 3 || rows[2].Turn != 1 || rows[2].Serial <= rows[1].Serial {
		t.Fatalf("rows = %+v", rows)
	}
}

// duringLaunch runs change while the plugin is preparing the first start.
// A second request can reach the same plugin without waiting on the first.
func (f *fixture) duringLaunch(ctx context.Context, change func()) error {
	f.Helper()
	prepare := f.launch
	entered := make(chan struct{}, 1)
	entered <- struct{}{}
	f.launch = func(params json.RawMessage) (any, error) {
		select {
		case <-entered:
			change()
		default:
		}
		return prepare(params)
	}
	_, err := f.client.Start(ctx, f.request())
	return err
}

func TestPendingLaunchCountsTowardSessionLimit(t *testing.T) {
	f := newFixture(t)
	for range maxSessions - 1 {
		f.start()
	}
	other := make(chan error, 1)
	err := f.duringLaunch(t.Context(), func() {
		_, err := f.client.Start(t.Context(), f.request())
		other <- err
	})
	f.ok(err)
	select {
	case err := <-other:
		f.refused(err, "agents.tooManySessions")
	case <-time.After(deadline):
		t.Fatal("overlapping launch did not return")
	}
	f.equal(len(f.running()), maxSessions)
}

func TestPendingLaunchLosesRunPermission(t *testing.T) {
	f := newFixture(t)
	err := f.duringLaunch(t.Context(), func() {
		f.plugins.Configure(nil)
		f.AgentsChanged()
	})
	f.refused(err, "agents.runNotGranted")
	f.equal(len(f.running()), 0)
}

func TestCancelledLaunchReturnsItsSlot(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := f.duringLaunch(ctx, cancel); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled launch returned %v", err)
	}
	f.equal(len(f.running()), 0)
	for range maxSessions {
		f.start()
	}
}

func TestForcedTerminationDoesNotPublishAnExitCode(t *testing.T) {
	// A process status alone cannot tell us who ended the session.
	if got := exitCode(nil, true); got != nil {
		t.Fatalf("forced exit reported %d", *got)
	}
	if got := exitCode(nil, false); got == nil || *got != 0 {
		t.Fatal("lost normal exit code")
	}
}
