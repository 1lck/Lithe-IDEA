package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCallsSendsTheFiltersAndKeepsUnrecordedCountsApart(t *testing.T) {
	core := &fakeCore{answers: map[string]string{
		"agentSessions.calls": `{"calls":[{"agent":"dev.lithe.test.agent/sample","pluginID":"dev.lithe.test.agent","agentID":"sample","path":"/s/a.jsonl","call":{"key":"k1","sessionID":"s1","startedAtMs":10,"model":"m","tokens":{"input":100,"output":0,"cacheWrite1h":7},"durationMs":1200,"errorCategory":"rateLimited","range":{"start":0,"end":9}},"cacheHitRate":0.5}],"total":41}`,
	}}
	failed := true
	list, err := NewClient(core).Calls(context.Background(), CallsQuery{Agents: []string{"dev.lithe.test.agent/sample"}, SinceMs: 5, Failed: &failed, Offset: 100, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agents":["dev.lithe.test.agent/sample"],"sinceMs":5,"failed":true,"offset":100,"limit":100}`; core.payloads[0] != want {
		t.Fatalf("calls payload = %s", core.payloads[0])
	}
	if list.Total != 41 || len(list.Calls) != 1 {
		t.Fatalf("list = %+v", list)
	}
	row := list.Calls[0]
	if !row.Failed() || row.Cost != nil || row.Speed != nil || row.CacheHitRate == nil || *row.CacheHitRate != 0.5 {
		t.Fatalf("row = %+v", row)
	}
	tokens := row.Call.Tokens
	if tokens.Output == nil || *tokens.Output != 0 || tokens.CacheRead != nil || tokens.Reasoning != nil {
		t.Fatalf("an unrecorded count must stay nil and a recorded zero must not: %+v", tokens)
	}
	if written, ok := tokens.CacheWrite(); !ok || written != 7 {
		t.Fatalf("cache write = %d, %v", written, ok)
	}
	if _, ok := (CallTokens{}).CacheWrite(); ok {
		t.Fatal("no cache write was recorded")
	}

	empty := &fakeCore{answers: map[string]string{"agentSessions.calls": `{"calls":null,"total":0}`}}
	none, err := NewClient(empty).Calls(context.Background(), CallsQuery{Limit: 1})
	if err != nil || none.Calls == nil || len(none.Calls) != 0 {
		t.Fatalf("an empty page = %+v, %v", none, err)
	}
}

func TestLibraryCommandsCarryWhatCoreTakes(t *testing.T) {
	const view = `{"revision":"r1","library":{"mcpServers":[{"name":"docs","transport":"stdio","command":"docs-server","args":["--stdio"]}],"hooks":[{"id":"fmt","event":"PostToolUse","matcher":"Edit","command":"fmt"}],"instructions":{"sets":[{"id":"base","name":"Base","text":"Be brief."}],"active":"base","agents":{"dev.lithe.test.agent/sample":{"enabled":true,"extra":"More."}}}},"skills":[{"name":"review","agents":{"dev.lithe.test.agent/sample":"on"}}],"states":{"mcpServers":{"docs":{"dev.lithe.test.agent/sample":"conflict"}},"hooks":{"fmt":{"dev.lithe.test.agent/sample":"unsupported"}}},"agents":[{"agent":"dev.lithe.test.agent/sample","pluginID":"dev.lithe.test.agent","agentID":"sample","displayName":"Sample","mayConfigure":true,"editable":true,"instructions":{"path":"/h/.sample/RULES.md","state":"other"},"skills":{"path":"/h/.sample/skills","items":[{"name":"own","kind":"own"}]},"mcpServers":[{"name":"remote","transport":"http","url":"https://example.test/mcp","headerNames":["Authorization"],"origin":"user","inLibrary":false}],"hookEvents":["PostToolUse"],"targets":{"mcpServers":true,"hooks":false}}]}`
	core := &fakeCore{answers: map[string]string{
		"agentLibrary.read":        view,
		"agentLibrary.save":        `{"revision":"r2"}`,
		"agentLibrary.apply":       `{"changed":true}`,
		"agentLibrary.importSkill": `{"name":"own","files":3,"skipped":1}`,
		"agentLibrary.removeSkill": `{"unlinked":2}`,
	}}
	client := NewClient(core)
	ctx := context.Background()

	if err := client.ConfigureLibrary(ctx, LibraryConfig{Directory: "/data/agent-library", UserHome: "/h"}); err != nil {
		t.Fatal(err)
	}
	if want := `{"directory":"/data/agent-library","userHome":"/h"}`; core.payloads[0] != want {
		t.Fatalf("configure payload = %s", core.payloads[0])
	}

	read, err := client.ReadLibrary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if core.payloads[1] != `{}` {
		t.Fatalf("read payload = %s", core.payloads[1])
	}
	agent := read.Agents[0]
	if read.Revision != "r1" || read.States.MCPServers["docs"][agent.Agent] != ItemConflict || agent.Instructions.State != "other" ||
		agent.MCPServers[0].HeaderNames[0] != "Authorization" || agent.Targets.Hooks || read.Skills[0].Agents[agent.Agent] != ItemOn {
		t.Fatalf("view = %+v", read)
	}

	// Core refuses a field it does not know, so a save sends back exactly the library it read.
	revision, err := client.SaveLibrary(ctx, read.Revision, read.Library)
	if err != nil || revision != "r2" {
		t.Fatalf("save = %q, %v", revision, err)
	}
	var sent struct {
		Revision string          `json:"revision"`
		Library  json.RawMessage `json:"library"`
	}
	if err := json.Unmarshal([]byte(core.payloads[2]), &sent); err != nil {
		t.Fatal(err)
	}
	var original struct {
		Library json.RawMessage `json:"library"`
	}
	if err := json.Unmarshal([]byte(view), &original); err != nil {
		t.Fatal(err)
	}
	if sent.Revision != "r1" || !sameJSON(t, sent.Library, original.Library) {
		t.Fatalf("save payload = %s", core.payloads[2])
	}

	changed, err := client.ApplyLibrary(ctx, agent.Agent, LibraryChange{Category: "hooks", Op: "remove", Hook: &HookSpec{Event: "PostToolUse", Command: "fmt"}})
	if err != nil || !changed {
		t.Fatalf("apply = %v, %v", changed, err)
	}
	if want := `{"agent":"dev.lithe.test.agent/sample","change":{"category":"hooks","op":"remove","hook":{"event":"PostToolUse","command":"fmt"}}}`; core.payloads[3] != want {
		t.Fatalf("apply payload = %s", core.payloads[3])
	}

	imported, err := client.ImportSkill(ctx, SkillImport{Agent: agent.Agent, Name: "own"})
	if err != nil || imported.Files != 3 || imported.Skipped != 1 {
		t.Fatalf("import = %+v, %v", imported, err)
	}
	if want := `{"agent":"dev.lithe.test.agent/sample","name":"own"}`; core.payloads[4] != want {
		t.Fatalf("import payload = %s", core.payloads[4])
	}

	unlinked, err := client.RemoveSkill(ctx, "review")
	if err != nil || unlinked != 2 {
		t.Fatalf("remove = %d, %v", unlinked, err)
	}

	want := []string{"agentLibrary.configure", "agentLibrary.read", "agentLibrary.save", "agentLibrary.apply", "agentLibrary.importSkill", "agentLibrary.removeSkill"}
	if strings.Join(core.commands, ",") != strings.Join(want, ",") {
		t.Fatalf("commands = %v", core.commands)
	}
}

func sameJSON(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	var left, right any
	if err := json.Unmarshal(a, &left); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &right); err != nil {
		t.Fatal(err)
	}
	l, _ := json.Marshal(left)
	r, _ := json.Marshal(right)
	return string(l) == string(r)
}
