package agents

import (
	"context"
	"encoding/json"
	"fmt"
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
	const view = `{"revision":"r1","library":{"mcpServers":[{"name":"docs","transport":"stdio","command":"docs-server","args":["--stdio"]}],"hooks":[{"id":"fmt","event":"PostToolUse","matcher":"Edit","command":"fmt"}],"instructions":{"sets":[{"id":"base","name":"Base","text":"Be brief."}],"active":"base","agents":{"dev.lithe.test.agent/sample":{"enabled":true,"extra":"More."}}}},"skills":[{"name":"review","agents":{"dev.lithe.test.agent/sample":"on"}}],"states":{"mcpServers":{"docs":{"dev.lithe.test.agent/sample":"conflict"}},"hooks":{"fmt":{"dev.lithe.test.agent/sample":"unsupported"}}},"agents":[{"agent":"dev.lithe.test.agent/sample","pluginID":"dev.lithe.test.agent","agentID":"sample","displayName":"Sample","mayConfigure":true,"editable":true,"backup":{"savedAtMs":1764633600000,"modifiedSince":true},"instructions":{"path":"/h/.sample/RULES.md","state":"other"},"skills":{"path":"/h/.sample/skills","items":[{"name":"own","kind":"own"}]},"mcpServers":[{"name":"remote","transport":"http","url":"https://example.test/mcp","headerNames":["Authorization"],"origin":"user","inLibrary":false}],"hookEvents":["PostToolUse"],"targets":{"mcpServers":true,"hooks":false}},{"agent":"dev.lithe.test.agent/plain","pluginID":"dev.lithe.test.agent","agentID":"plain","displayName":"Plain","mayConfigure":true,"editable":true,"instructions":{"path":"/h/.plain/RULES.md","state":"absent"}}]}`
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

	read, err := client.ReadLibrary(ctx, LibraryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if core.payloads[1] != `{}` {
		t.Fatalf("read payload = %s", core.payloads[1])
	}
	if read.Matches != nil {
		t.Fatalf("a read without filters has matches: %+v", read.Matches)
	}
	agent := read.Agents[0]
	if read.Revision != "r1" || read.States.MCPServers["docs"][agent.Agent] != ItemConflict || agent.Instructions.State != "other" ||
		agent.MCPServers[0].HeaderNames[0] != "Authorization" || agent.Targets.Hooks || read.Skills[0].Agents[agent.Agent] != ItemOn {
		t.Fatalf("view = %+v", read)
	}
	// An agent's backup is what Core keeps of the files the library and the providers changed; an
	// agent whose files Lithe did not change has none.
	if agent.Backup == nil || agent.Backup.SavedAtMs != 1764633600000 || !agent.Backup.ModifiedSince {
		t.Fatalf("sample's backup = %+v", agent.Backup)
	}
	if plain := read.Agents[1]; plain.Backup != nil {
		t.Fatalf("plain's backup = %+v", plain.Backup)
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

func TestLibraryFilteredReadSendsTheQueryAndKeepsTheMatches(t *testing.T) {
	core := &fakeCore{answers: map[string]string{
		"agentLibrary.read": `{"revision":"r1","library":{"mcpServers":[],"hooks":[],"instructions":{"sets":[],"agents":{}}},"skills":[],"states":{"mcpServers":{},"hooks":{}},"agents":[],"matches":{"mcpServers":["b","a"],"hooks":[],"skills":["review"]}}`,
	}}
	view, err := NewClient(core).ReadLibrary(context.Background(), LibraryQuery{
		Query: "doc", Agent: "dev.lithe.test.agent/alpha", Presence: PresenceMissing, Sort: SortByAgents,
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"query":"doc","agent":"dev.lithe.test.agent/alpha","presence":"missing","sort":"agentCount"}`; core.payloads[0] != want {
		t.Fatalf("read payload = %s", core.payloads[0])
	}
	if view.Matches == nil || strings.Join(view.Matches.MCPServers, ",") != "b,a" || view.Matches.Skills[0] != "review" || len(view.Matches.Hooks) != 0 {
		t.Fatalf("matches = %+v", view.Matches)
	}
}

func TestProviderCommandsCarryWhatCoreTakes(t *testing.T) {
	const view = `{"agents":[{"agent":"dev.lithe.test.agent/alpha","pluginID":"dev.lithe.test.agent","agentID":"alpha","displayName":"Alpha","mayConfigure":true,"operations":["addProvider","setModel"],"listKeptBy":"lithe","files":[{"id":"main","path":"/h/.alpha/config.toml","exists":true}],"cliVersion":"1.4.0","model":{"id":"test-model","source":{"layer":"environment","variable":"ALPHA_MODEL"}},"provider":{"id":"gateway","name":"Gateway","source":{"layer":"user","file":"main","path":"/h/.alpha/config.toml"}},"providers":[{"id":"builtin","name":"Built-in","builtIn":true,"keySet":false,"saved":false,"origin":"configuration"},{"id":"gateway","name":"Gateway","baseUrl":"https://gateway.example.test/v1","protocol":"responses","keyVariable":"GATEWAY_KEY","headerNames":["X-Team"],"enabled":false,"builtIn":false,"keySet":true,"saved":true,"origin":"lithe","model":"test-model-small"}],"profiles":[{"name":"fast","model":"test-model-small"}],"profile":{"name":"fast"},"account":{"label":"Team plan"},"targets":{"providers":"main","model":"main"},"backup":{"savedAtMs":1764633600000,"modifiedSince":true}},{"agent":"dev.lithe.test.agent/beta","pluginID":"dev.lithe.test.agent","agentID":"beta","displayName":"Beta","mayConfigure":false,"operations":[]}]}`
	core := &fakeCore{answers: map[string]string{
		"agentProviders.read":    view,
		"agentProviders.apply":   `{"changed":true}`,
		"agentProviders.restore": `{"restored":true}`,
	}}
	client := NewClient(core)
	ctx := context.Background()
	read, err := client.ReadProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if core.payloads[0] != `{}` {
		t.Fatalf("read payload = %s", core.payloads[0])
	}
	alpha := read.Agents[0]
	if alpha.CLIVersion != "1.4.0" || alpha.Model.Source.Variable != "ALPHA_MODEL" || alpha.Provider.Source.Path != "/h/.alpha/config.toml" ||
		!alpha.Providers[0].BuiltIn || alpha.Providers[1].Enabled == nil || *alpha.Providers[1].Enabled || alpha.Providers[1].KeyVariable != "GATEWAY_KEY" ||
		alpha.Account.Label != "Team plan" || alpha.Targets.Model != "main" || !alpha.Supports(ProviderOpSetModel) || alpha.Supports(ProviderOpRemove) {
		t.Fatalf("alpha = %+v", alpha)
	}
	if gateway := alpha.Providers[1]; !alpha.KeptByLithe() || !gateway.KeySet || !gateway.Saved || gateway.Origin != OriginLithe ||
		gateway.Model != "test-model-small" || alpha.Providers[0].KeySet || alpha.Providers[0].Origin != OriginConfiguration {
		t.Fatalf("alpha's list and keys = %+v", alpha)
	}
	if alpha.Backup == nil || alpha.Backup.SavedAtMs != 1764633600000 || !alpha.Backup.ModifiedSince {
		t.Fatalf("alpha's backup = %+v", alpha.Backup)
	}
	if beta := read.Agents[1]; beta.MayConfigure || len(beta.Providers) != 0 || beta.Backup != nil || beta.KeptByLithe() {
		t.Fatalf("beta = %+v", beta)
	}

	off := false
	changes := []struct {
		change ProviderChange
		want   string
	}{
		{ProviderChange{Op: ProviderOpAdd, Provider: &ProviderInput{ID: "relay", Name: "Relay", BaseURL: "https://relay.example.test", KeyVariable: "RELAY_KEY"}},
			`{"op":"addProvider","provider":{"id":"relay","name":"Relay","baseUrl":"https://relay.example.test","keyVariable":"RELAY_KEY"}}`},
		{ProviderChange{Op: ProviderOpAdd, Provider: &ProviderInput{ID: "mirror", Name: "Mirror", BaseURL: "https://mirror.example.test", Model: "test-model-small"}, Key: "test-key-not-real"},
			`{"op":"addProvider","provider":{"id":"mirror","name":"Mirror","baseUrl":"https://mirror.example.test","model":"test-model-small"},"key":"test-key-not-real"}`},
		{ProviderChange{Op: ProviderOpUpdate, Provider: &ProviderInput{ID: "mirror", Name: "Mirror"}, ClearKey: true},
			`{"op":"updateProvider","provider":{"id":"mirror","name":"Mirror"},"clearKey":true}`},
		{ProviderChange{Op: ProviderOpSetEnabled, ID: "gateway", Enabled: &off}, `{"op":"setProviderEnabled","id":"gateway","enabled":false}`},
		{ProviderChange{Op: ProviderOpRemove, ID: "gateway"}, `{"op":"removeProvider","id":"gateway"}`},
		{ProviderChange{Op: ProviderOpSetModel, Model: "test-model-small"}, `{"op":"setModel","model":"test-model-small"}`},
		{ProviderChange{Op: ProviderOpSetCurrent, ID: "gateway"}, `{"op":"setProvider","id":"gateway"}`},
		{ProviderChange{Op: ProviderOpSetProfile, Name: "fast"}, `{"op":"setProfile","name":"fast"}`},
	}
	for i, tc := range changes {
		changed, err := client.ApplyProviders(ctx, alpha.Agent, tc.change)
		if err != nil || !changed {
			t.Fatalf("apply %s = %v, %v", tc.change.Op, changed, err)
		}
		if want := `{"agent":"dev.lithe.test.agent/alpha","change":` + tc.want + `}`; core.payloads[i+1] != want {
			t.Fatalf("apply payload = %s, want %s", core.payloads[i+1], want)
		}
	}
	// A change never formats with its key.
	if text := fmt.Sprintf("%v %+v %#v", changes[1].change, changes[1].change, changes[1].change); strings.Contains(text, "test-key-not-real") {
		t.Fatalf("a change formats as %s", text)
	}

	// A restore sends discardLaterChanges only when the later changes may go, so that a Core
	// refuses one over changes the user did not see.
	for _, discard := range []bool{false, true} {
		if err := client.RestoreConfiguration(ctx, alpha.Agent, discard); err != nil {
			t.Fatal(err)
		}
	}
	n := len(core.payloads)
	if want := `{"agent":"dev.lithe.test.agent/alpha"}`; core.payloads[n-2] != want {
		t.Fatalf("restore payload = %s, want %s", core.payloads[n-2], want)
	}
	if want := `{"agent":"dev.lithe.test.agent/alpha","discardLaterChanges":true}`; core.payloads[n-1] != want {
		t.Fatalf("restore payload = %s, want %s", core.payloads[n-1], want)
	}

	// An agent that declares no providers is restored by the same command: the payload names only
	// the agent.
	if err := client.RestoreConfiguration(ctx, "dev.lithe.test.agent/plain", false); err != nil {
		t.Fatal(err)
	}
	if want := `{"agent":"dev.lithe.test.agent/plain"}`; core.payloads[len(core.payloads)-1] != want {
		t.Fatalf("restore payload = %s, want %s", core.payloads[len(core.payloads)-1], want)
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
