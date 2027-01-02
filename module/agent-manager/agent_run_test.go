package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const (
	callerArgument = "sample-caller"
	callerFunction = "sample.relay"
)

// callerManifest is a plugin that asks for runs, as the one that reviews pull requests does.
func callerManifest(id string) map[string]any {
	var calls []any
	for _, name := range []string{"agents", "cancel", "show", "start", "wait"} {
		calls = append(calls, map[string]any{"id": runFunction + "." + name, "version": 1})
	}
	return map[string]any{
		"schemaVersion": 0, "id": id, "displayName": "Sample Caller", "version": "1.0.0", "pluginAPIVersion": 0,
		"requires":    map[string]any{"backend": 0, "pluginFunctions": 0},
		"vendor":      map[string]any{"id": "io.github.lithe-idea", "displayName": "Test", "signatureRequirement": "none"},
		"permissions": []string{"backend.launch"},
		"backend":     map[string]any{"launch": map[string]any{"kind": "packaged", "path": "backend.exe"}, "arguments": []string{callerArgument}},
		"pluginFunctions": map[string]any{
			"exports": []any{map[string]any{"id": callerFunction, "version": 1, "context": "workspace"}}, "calls": calls,
		},
	}
}

// runSampleCaller relays each call of its one function to the module, and answers a refusal as
// {"refused": code}.
func runSampleCaller() {
	backend := lithe.NewBackend("sample-caller")
	if err := backend.Function(callerFunction, func(params json.RawMessage, call *lithe.Context) (any, error) {
		value, err := call.Host().Functions().Invoke(*call.WorkspaceContext(), params)
		var refused *lithe.SdkError
		if errors.As(err, &refused) && refused.Details()["pluginErrorCode"] != nil {
			return map[string]any{"value": map[string]any{"refused": refused.Details()["pluginErrorCode"]}}, nil
		}
		return value, err
	}); err != nil {
		os.Exit(1)
	}
	os.Exit(backend.Serve(os.Stdin, os.Stdout))
}

type runReply struct {
	RunID                        string
	State, Text, Reason, Refused string
	Agents                       []struct{ ID, Name string }
	Shown, Cancelled             bool
}

// caller is a plugin that asks for runs in the workspace root.
type caller struct {
	*running
	id, root string
}

func (r *running) caller(id, root string) caller {
	r.t.Helper()
	install(r.t, r.service, callerManifest(id))
	entries, err := r.service.Manager.Installed()
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.service.SyncFunctionRelay(r.ctx, entries); err != nil {
		r.t.Fatal(err)
	}
	return caller{r, id, root}
}

func (c caller) call(name string, params map[string]any) (reply runReply) {
	c.t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	request, err := json.Marshal(map[string]any{"pluginID": c.module["id"], "functionID": runFunction + "." + name, "params": params})
	if err != nil {
		c.t.Fatal(err)
	}
	answer, err := c.service.CallWorkspaceExport(c.ctx, c.root, c.id, callerFunction, 1, request, testTimeout)
	if err != nil {
		c.t.Fatalf("agent.run.%s: %v", name, err)
	}
	var relayed struct{ Value runReply }
	if err := json.Unmarshal(answer, &relayed); err != nil {
		c.t.Fatal(err)
	}
	return relayed.Value
}

func (c caller) start(prompt string) string {
	c.t.Helper()
	reply := c.call("start", map[string]any{"title": "Review #7", "prompt": prompt, "language": "en"})
	if reply.RunID == "" {
		c.t.Fatalf("the run did not start: %+v", reply)
	}
	return reply.RunID
}

// until waits for the run to be in state.
func (c caller) until(run, state string) runReply {
	c.t.Helper()
	known := ""
	for c.ctx.Err() == nil {
		reply := c.call("wait", map[string]any{"runId": run, "state": known})
		if reply.State == state {
			return reply
		}
		if agentRunEnded(reply.State) || reply.Refused != "" {
			c.t.Fatalf("the run is %+v, want %s", reply, state)
		}
		known = reply.State
	}
	c.t.Fatalf("timed out waiting for the run to be %s, it is %s", state, known)
	return runReply{}
}

func agentRunEnded(state string) bool {
	return state == "completed" || state == "stopped" || state == "failed"
}

// A plugin's run is a conversation of its own, whose permission request the user answers in the
// Agents window, and the plugin gets what the agent said.
func TestAnotherPluginRunsAnAgent(t *testing.T) {
	lithe, root, _ := startChat(t)
	plugin := lithe.caller("io.github.lithe-idea.sample-caller", root)
	if reply := plugin.call("agents", nil); len(reply.Agents) != 1 || reply.Agents[0].ID != agentPluginID+"/sample" || reply.Agents[0].Name != "Sample Agent" {
		t.Fatalf("the agents are %+v", reply.Agents)
	}

	window := lithe.conversations(root)
	window.click("New Sample Agent conversation")
	window.prompt("wait")
	window.until("the user's own conversation", func() bool { return window.shows("You asked: wait") })
	run := plugin.start("is it correct")
	plugin.until(run, "waiting")
	if window.shows("is it correct") || !window.shows("You asked: wait") {
		t.Fatalf("the run took the place of the user's conversation: %q", window.labels())
	}
	if !plugin.call("show", map[string]any{"runId": run}).Shown {
		t.Fatal("the window does not show the run")
	}
	window.click("✓ Allow")
	if reply := plugin.until(run, "completed"); reply.Text != "You asked: is it correct. The tests pass." {
		t.Fatalf("the reply is %+v", reply)
	}
	window.until("the whole answer", func() bool { return window.shows("You asked: is it correct. The tests pass.") })

	// Another plugin neither reads the run nor stops it.
	other := lithe.caller("io.github.lithe-idea.other-caller", root)
	for _, name := range []string{"wait", "cancel", "show"} {
		if reply := other.call(name, map[string]any{"runId": run}); reply.Refused != "agent.runNotFound" {
			t.Errorf("another plugin's agent.run.%s answers %+v", name, reply)
		}
	}
}

// The host starts and shows a run without a calling plugin, and no plugin reaches it.
func TestTheHostRunsAnAgent(t *testing.T) {
	lithe, root, _ := startChat(t)
	window := lithe.conversations(root)
	call := func(name, params string) json.RawMessage {
		t.Helper()
		answer, err := lithe.service.CallWorkspaceExport(lithe.ctx, root, lithe.module["id"].(string), runFunction+"."+name, 1, json.RawMessage(params), testTimeout)
		if err != nil {
			t.Fatalf("agent.run.%s: %v", name, err)
		}
		return answer
	}
	started := call("start", `{"title":"Tune the server","prompt":"is it correct","language":"en"}`)
	// The conversation exists once the agent started.
	for state := "starting"; state == "starting"; {
		var reply runReply
		if err := json.Unmarshal(call("wait", `{"runId":`+strings.TrimPrefix(strings.TrimSuffix(string(started), "}"), `{"runId":`)+`,"state":"starting"}`), &reply); err != nil {
			t.Fatal(err)
		}
		state = reply.State
	}
	if answer := call("show", string(started)); !strings.Contains(string(answer), "true") {
		t.Fatalf("show answered %s", answer)
	}
	window.until("the host's run", func() bool { return window.shows("✓ Allow") })
	var run runReply
	if err := json.Unmarshal(started, &run); err != nil || run.RunID == "" {
		t.Fatalf("start answered %s, %v", started, err)
	}
	plugin := lithe.caller("io.github.lithe-idea.sample-caller", root)
	if reply := plugin.call("cancel", map[string]any{"runId": run.RunID}); reply.Refused != "agent.runNotFound" {
		t.Fatalf("a plugin reached the host's run: %+v", reply)
	}
}

// An unattended run ends without asking.
func TestAnUnattendedRunDoesNotAsk(t *testing.T) {
	lithe, root, _ := startChat(t)
	plugin := lithe.caller("io.github.lithe-idea.sample-caller", root)
	reply := plugin.call("start", map[string]any{"title": "Review #7", "prompt": "is it correct", "language": "en", "unattended": true})
	if reply.RunID == "" {
		t.Fatalf("the run did not start: %+v", reply)
	}
	known := ""
	for !agentRunEnded(known) {
		next := plugin.call("wait", map[string]any{"runId": reply.RunID, "state": known})
		if known = next.State; known == "waiting" || next.Refused != "" {
			t.Fatalf("the run is %+v", next)
		}
		if known == "completed" && next.Text != "You asked: is it correct. The tests pass." {
			t.Fatalf("the reply is %+v", next)
		}
	}
	if known != "completed" {
		t.Fatalf("the run ended %s", known)
	}
}

// A run without any window of the module goes on until the plugin stops it.
func TestAPluginStopsItsRun(t *testing.T) {
	lithe, root, _ := startChat(t)
	plugin := lithe.caller("io.github.lithe-idea.sample-caller", root)
	run := plugin.start("wait")
	plugin.until(run, "running")
	if !plugin.call("show", map[string]any{"runId": run}).Shown {
		t.Fatal("the run has no conversation to show")
	}
	select {
	case shown := <-lithe.window.shown:
		if shown != conversationsWindow {
			t.Fatalf("Lithe shows %q", shown)
		}
	case <-lithe.ctx.Done():
		t.Fatal("timed out waiting for Lithe to show the Agents window")
	}
	plugin.call("cancel", map[string]any{"runId": run})
	plugin.until(run, "stopped")
	if reply := plugin.call("show", map[string]any{"runId": "unknown"}); reply.Refused != "agent.runNotFound" {
		t.Fatalf("an unknown run answers %+v", reply)
	}
}

func TestARunIsRefused(t *testing.T) {
	lithe, root, _ := startChat(t)
	plugin := lithe.caller("io.github.lithe-idea.sample-caller", root)
	for _, test := range []struct {
		code   string
		params map[string]any
	}{
		{"agent.invalidRequest", map[string]any{"title": "Review #7"}},
		{"agent.invalidRequest", map[string]any{"title": "Review #7", "prompt": strings.Repeat("x", maxRunPromptBytes+1)}},
		{"agent.noAgent", map[string]any{"title": "Review #7", "prompt": "p", "agent": "no/such"}},
	} {
		if reply := plugin.call("start", test.params); reply.Refused != test.code {
			t.Errorf("the run answers %+v, want %s", reply, test.code)
		}
	}
	lithe.service.Contexts.SetTrusted(root, false)
	if reply := plugin.call("start", map[string]any{"title": "Review #7", "prompt": "p"}); reply.Refused != "agent.untrustedWorkspace" {
		t.Errorf("in an untrusted workspace the run answers %+v", reply)
	}
}

// The user closes the workspace's trust while an agent works: the run ends, and no one waits for it.
func TestARunEndsWithTheTrustOfItsWorkspace(t *testing.T) {
	lithe, root, _ := startChat(t)
	plugin := lithe.caller("io.github.lithe-idea.sample-caller", root)
	run := plugin.start("wait")
	plugin.until(run, "running")
	lithe.service.Contexts.SetTrusted(root, false)
	plugin.until(run, "stopped")
}
