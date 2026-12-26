package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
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
	const view = `{"directory":"/data/agent-library","revision":"r1","library":{"mcpServers":[{"name":"docs","transport":"stdio","command":"docs-server","args":["--stdio"]}],"hooks":[{"id":"fmt","event":"PostToolUse","matcher":"Edit","command":"fmt"}],"instructions":{"sets":[{"id":"base","name":"Base","text":"Be brief.","on":true,"agents":["dev.lithe.test.agent/sample"]},{"id":"review","name":"Review","text":"Name the line."}],"agents":{"dev.lithe.test.agent/sample":{"enabled":true,"extra":"More."}}}},"skills":[{"name":"review","agents":{"dev.lithe.test.agent/sample":"on"}}],"states":{"mcpServers":{"docs":{"dev.lithe.test.agent/sample":"conflict"}},"hooks":{"fmt":{"dev.lithe.test.agent/sample":"unsupported"}}},"agents":[{"agent":"dev.lithe.test.agent/sample","pluginID":"dev.lithe.test.agent","agentID":"sample","displayName":"Sample","mayConfigure":true,"editable":true,"backup":{"savedAtMs":1764633600000,"modifiedSince":true},"instructions":{"path":"/h/.sample/RULES.md","state":"edited","ownLines":3},"skills":{"path":"/h/.sample/skills","items":[{"name":"own","kind":"own"}]},"mcpServers":[{"name":"remote","transport":"http","url":"https://example.test/mcp","headerNames":["Authorization"],"origin":"user","inLibrary":false}],"hookEvents":["PostToolUse"],"targets":{"mcpServers":true,"hooks":false}},{"agent":"dev.lithe.test.agent/plain","pluginID":"dev.lithe.test.agent","agentID":"plain","displayName":"Plain","mayConfigure":true,"editable":true,"instructions":{"path":"/h/.plain/RULES.md","state":"absent"}}]}`
	core := &fakeCore{answers: map[string]string{
		"agentLibrary.read":        view,
		"agentLibrary.save":        `{"revision":"r2","instructions":[{"agent":"dev.lithe.test.agent/sample","result":"written"},{"agent":"dev.lithe.test.agent/plain","result":"skipped","reason":"agentLibrary.otherInstructions"},{"agent":"dev.lithe.test.agent/third","result":"failed","reason":"agentLibrary.unreadable"}]}`,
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
	if read.Directory != "/data/agent-library" || read.Revision != "r1" || read.States.MCPServers["docs"][agent.Agent] != ItemConflict || agent.Instructions.State != InstructionsEdited || agent.Instructions.OwnLines != 3 ||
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

	// Every set keeps its own switch and the agents it gives its text to; the first set names one
	// agent and the second none, which is every agent.
	sets := read.Library.Instructions.Sets
	if len(sets) != 2 || !sets[0].On || len(sets[0].Agents) != 1 || sets[0].Agents[0] != agent.Agent || sets[1].On || len(sets[1].Agents) != 0 {
		t.Fatalf("sets = %+v", sets)
	}

	// Core refuses a field it does not know, so a save sends back exactly the library it read, and
	// answers what it did to the instruction block of each agent that follows the library.
	saved, err := client.SaveLibrary(ctx, read.Revision, read.Library)
	if err != nil || saved.Revision != "r2" {
		t.Fatalf("save = %+v, %v", saved, err)
	}
	wantSaved := []InstructionSync{
		{Agent: "dev.lithe.test.agent/sample", Result: SyncWritten},
		{Agent: "dev.lithe.test.agent/plain", Result: SyncSkipped, Reason: "agentLibrary.otherInstructions"},
		{Agent: "dev.lithe.test.agent/third", Result: SyncFailed, Reason: "agentLibrary.unreadable"},
	}
	if len(saved.Instructions) != len(wantSaved) {
		t.Fatalf("save answered %+v", saved.Instructions)
	}
	for i, want := range wantSaved {
		if saved.Instructions[i] != want {
			t.Fatalf("save answered %+v, want %+v", saved.Instructions[i], want)
		}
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

func TestImportInstructionsSendsTheChangeAndKeepsTheAnswer(t *testing.T) {
	core := &fakeCore{answers: map[string]string{
		"agentLibrary.apply": `{"changed":true,"revision":"r3","instructions":[{"agent":"dev.lithe.test.agent/sample","result":"written"},{"agent":"dev.lithe.test.agent/plain","result":"unchanged"}]}`,
	}}
	client := NewClient(core)
	ctx := context.Background()

	// With a name the text becomes a new set; the revision is the one the host read.
	imported, err := client.ImportInstructions(ctx, "dev.lithe.test.agent/sample", InstructionsImport{ID: "set-3", Name: "My rules", Revision: "r2"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agent":"dev.lithe.test.agent/sample","change":{"category":"instructions","op":"import","id":"set-3","name":"My rules","revision":"r2"}}`; core.payloads[0] != want {
		t.Fatalf("import payload = %s", core.payloads[0])
	}
	if !imported.Changed || imported.Revision != "r3" || len(imported.Instructions) != 2 ||
		imported.Instructions[0].Result != SyncWritten || imported.Instructions[1].Result != SyncUnchanged {
		t.Fatalf("import answered %+v", imported)
	}

	// Without a name the text goes at the end of the set the library holds, and replace goes over a
	// block that was edited outside Lithe.
	if _, err := client.ImportInstructions(ctx, "dev.lithe.test.agent/sample", InstructionsImport{ID: "set-1", Revision: "r3", Replace: true}); err != nil {
		t.Fatal(err)
	}
	if want := `{"agent":"dev.lithe.test.agent/sample","change":{"category":"instructions","op":"import","id":"set-1","revision":"r3","replace":true}}`; core.payloads[1] != want {
		t.Fatalf("import payload = %s", core.payloads[1])
	}
}

func TestSavedSetKeepsItsSwitchOffAndItsAgentsOnTheWire(t *testing.T) {
	// A set that is off and gives its text to every agent sends neither field: the library Core
	// reads writes the same.
	data, err := json.Marshal(InstructionSet{ID: "base", Name: "Base", Text: "Be brief."})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"id":"base","name":"Base","text":"Be brief."}`; string(data) != want {
		t.Fatalf("an off set = %s", data)
	}
	data, err = json.Marshal(LibraryInstructions{Sets: []InstructionSet{{ID: "base", Name: "Base", On: true, Agents: []string{"dev.lithe.test.agent/sample"}}}, Agents: map[string]AgentInstructions{}})
	if err != nil {
		t.Fatal(err)
	}
	// There is no "active": Core refuses a library that still names one.
	if want := `{"sets":[{"id":"base","name":"Base","text":"","on":true,"agents":["dev.lithe.test.agent/sample"]}],"agents":{}}`; string(data) != want {
		t.Fatalf("instructions = %s", data)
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
		"agentProviders.restore": `{"restored":true,"unfollowed":true,"restoredCount":2,"skippedBackupIds":["former"]}`,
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
		applied, err := client.ApplyProviders(ctx, alpha.Agent, tc.change)
		if err != nil || !applied.Changed || applied.Replaced != nil {
			t.Fatalf("apply %s = %+v, %v", tc.change.Op, applied, err)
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
		restored, err := client.RestoreConfiguration(ctx, alpha.Agent, RestoreOptions{DiscardLaterChanges: discard, SkipUnresolved: true})
		if err != nil {
			t.Fatal(err)
		}
		// The answer says the restore put the instruction file back and the agent stopped following
		// the library.
		if !restored.Restored || !restored.Unfollowed || restored.RestoredCount != 2 || !slices.Equal(restored.SkippedBackupIDs, []string{"former"}) {
			t.Fatalf("restore answered %+v", restored)
		}
	}
	n := len(core.payloads)
	if want := `{"agent":"dev.lithe.test.agent/alpha","skipUnresolved":true}`; core.payloads[n-2] != want {
		t.Fatalf("restore payload = %s, want %s", core.payloads[n-2], want)
	}
	if want := `{"agent":"dev.lithe.test.agent/alpha","discardLaterChanges":true,"skipUnresolved":true}`; core.payloads[n-1] != want {
		t.Fatalf("restore payload = %s, want %s", core.payloads[n-1], want)
	}

	// An agent that declares no providers is restored by the same command: the payload names only
	// the agent.
	if _, err := client.RestoreConfiguration(ctx, "dev.lithe.test.agent/plain", RestoreOptions{}); err != nil {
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

// valueOf decodes data as Core reads it.
func valueOf(t *testing.T, data string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(data), &value); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return value
}

// encoded is what value sends.
func encoded(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return valueOf(t, string(data))
}

// A library read and saved again gives back every field, the ones the host does not edit too: a
// save replaces the whole library, so a field left out would be removed.
func TestLibraryKeepsWhatTheHostDoesNotEdit(t *testing.T) {
	const read = `{"mcpServers":[{"name":"docs","transport":"stdio","command":"docs","environment":[{"name":"DOCS_TOKEN","valueSet":true}],"note":"Searches the docs","enabled":false,"pausedAgents":["dev.lithe.test.agent/sample"],"disabledTools":["write"],"startupTimeoutSeconds":20},{"name":"remote","transport":"http","url":"https://example.test/mcp","headers":[{"name":"Authorization","valueSet":true}]}],"hooks":[{"id":"fmt","name":"Format","description":"Formats each edit","event":"PostToolUse","matcher":"Edit","command":"fmt","tags":["format"]}],"instructions":{"sets":[],"agents":{}},"subagents":[{"name":"reviewer","description":"Reviews a diff","body":"Review.","fields":{"model":"fast","tools":["Read","Grep"],"color":"blue"},"pinned":true}],"commands":[{"name":"ship","body":"Ship."}],"rules":[{"name":"go-style","body":"Use gofmt.","fields":{"paths":["**/*.go"]}}],"environment":[{"name":"SHARED","valueSet":true,"note":"For every agent","scope":"user"},{"name":"EMPTY"}]}`
	var library Library
	if err := json.Unmarshal([]byte(read), &library); err != nil {
		t.Fatal(err)
	}
	if got := encoded(t, library); !reflect.DeepEqual(got, valueOf(t, read)) {
		t.Fatalf("saved again = %v", got)
	}

	// The host edits every field of a server but its switch, its paused agents and what it does not
	// know of: an edit gives them all, so a field it leaves out is cleared, and the switch and the
	// paused agents stay. A renamed server names the name it had, so Core keeps its values.
	docs := library.MCPServers[0]
	renamed := docs.Edit(LibraryServer{Name: "search", Transport: "stdio", Command: "docs", Args: []string{"--fast"},
		Environment: []ServerVariable{{Name: "DOCS_TOKEN", ValueSet: true}}, Note: "Searches the docs"})
	want := `{"name":"search","renamedFrom":"docs","transport":"stdio","command":"docs","args":["--fast"],"environment":[{"name":"DOCS_TOKEN","valueSet":true}],"note":"Searches the docs","enabled":false,"pausedAgents":["dev.lithe.test.agent/sample"]}`
	if got := encoded(t, renamed); !reflect.DeepEqual(got, valueOf(t, want)) {
		t.Fatalf("renamed = %v", got)
	}
	// A new value goes as the value, without valueSet.
	value := "secret"
	moved := library.MCPServers[1].Edit(LibraryServer{Name: "remote", Transport: "http", URL: "https://example.test/mcp",
		Headers: []ServerVariable{{Name: "Authorization", Value: &value}}, CallTimeoutSeconds: 30})
	want = `{"name":"remote","transport":"http","url":"https://example.test/mcp","headers":[{"name":"Authorization","value":"secret"}],"callTimeoutSeconds":30}`
	if got := encoded(t, moved); !reflect.DeepEqual(got, valueOf(t, want)) {
		t.Fatalf("new header value = %v", got)
	}
	if !docs.Off() || library.MCPServers[1].Off() || docs.ValuesMissing() {
		t.Fatalf("off = %v, %v; values missing = %v", docs.Off(), library.MCPServers[1].Off(), docs.ValuesMissing())
	}
	if !(LibraryServer{Transport: "http", Headers: []ServerVariable{{Name: "Authorization"}}}).ValuesMissing() {
		t.Fatal("a header without a value is not missing its value")
	}
	// The edits change copies: the library still holds what it read.
	if got := encoded(t, library); !reflect.DeepEqual(got, valueOf(t, read)) {
		t.Fatalf("an edit changed the library: %v", got)
	}

	// A hook's name and description are the window's to edit, so a cleared description stays
	// cleared; what the window does not know of stays.
	hook := library.Hooks[0].Edit(LibraryHook{ID: "fmt", Name: "Format all", Event: "PostToolUse", Command: "fmt --all"})
	if got := encoded(t, hook); !reflect.DeepEqual(got, valueOf(t, `{"id":"fmt","name":"Format all","event":"PostToolUse","command":"fmt --all","tags":["format"]}`)) {
		t.Fatalf("edited hook = %v", got)
	}

	// A document's name, description, body and fields are the window's to edit; a field or key it
	// does not know of stays, and a document left without fields gives none.
	reviewer := library.Subagents[0].Edit(LibraryDocument{Name: "reviewer", Description: "Reviews diffs", Body: "Review it.", Fields: DocumentFields{Model: "fast"}})
	if got := encoded(t, reviewer); !reflect.DeepEqual(got, valueOf(t, `{"name":"reviewer","description":"Reviews diffs","body":"Review it.","fields":{"model":"fast","color":"blue"},"pinned":true}`)) {
		t.Fatalf("edited subagent = %v", got)
	}
	rule := library.Rules[0].Edit(LibraryDocument{Name: "go-style", Body: "Use gofmt and vet."})
	if got := encoded(t, rule); !reflect.DeepEqual(got, valueOf(t, `{"name":"go-style","body":"Use gofmt and vet."}`)) {
		t.Fatalf("edited rule = %v", got)
	}
	if got := library.Documents(CategoryRules); len(got) != 1 || !slices.Equal(got[0].Fields.Paths, []string{"**/*.go"}) {
		t.Fatalf("rules = %+v", got)
	}

	// A variable's name, value and note are the window's to edit: a renamed one names the name it
	// had, so Core keeps its value when the edit gives none, and a key the window does not know of
	// stays. A new value goes as the value, without valueSet.
	shared := library.Environment[0].Edit(LibraryVariable{Name: "SHARED_TOKEN", ValueSet: true, Note: "For every agent"})
	if got := encoded(t, shared); !reflect.DeepEqual(got, valueOf(t, `{"name":"SHARED_TOKEN","renamedFrom":"SHARED","valueSet":true,"note":"For every agent","scope":"user"}`)) {
		t.Fatalf("renamed variable = %v", got)
	}
	filled := library.Environment[1].Edit(LibraryVariable{Name: "EMPTY", Value: &value})
	if got := encoded(t, filled); !reflect.DeepEqual(got, valueOf(t, `{"name":"EMPTY","value":"secret"}`)) {
		t.Fatalf("variable given a value = %v", got)
	}
	if library.Environment[1].ValueSet || !library.Environment[0].ValueSet {
		t.Fatalf("environment = %+v", library.Environment)
	}
}

// An import of an agent's server names it and the revision the host read, and keeps the revision
// Core answers; a read keeps the found servers as Core groups them.
func TestImportItemSendsTheChangeAndTheReadKeepsTheFoundServers(t *testing.T) {
	core := &fakeCore{answers: map[string]string{
		"agentLibrary.apply": `{"changed":true,"revision":"r4"}`,
		"agentLibrary.read": `{"revision":"r4","library":{"mcpServers":[],"hooks":[],"instructions":{"sets":[],"agents":{}}},"skills":[],"states":{},"agents":[],` +
			`"found":{"mcpServers":[{"name":"docs","copies":[{"agent":"dev.lithe.test.agent/sample","index":2,"variant":0},` +
			`{"agent":"dev.lithe.test.agent/plain","index":0,"variant":1,"differsFromLibrary":true}],"variants":2,"inLibrary":false,` +
			`"importable":true,"importFrom":"dev.lithe.test.agent/sample","valuesMissing":true}],"hooks":[],` +
			`"commands":[{"name":"ship","copies":[{"agent":"dev.lithe.test.agent/sample","index":0,"variant":0}],"variants":1,"inLibrary":true,"importable":false,"reason":"agentLibrary.itemExists"}],` +
			`"environment":[{"name":"API_TOKEN","copies":[{"agent":"dev.lithe.test.agent/plain","index":1,"variant":0}],"variants":1,"inLibrary":false,` +
			`"importable":true,"importFrom":"dev.lithe.test.agent/plain","valuesMissing":true}]}}`,
	}}
	client := NewClient(core)
	ctx := context.Background()

	imported, err := client.ImportItem(ctx, "dev.lithe.test.agent/sample", "mcpServers", "docs", "r3")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"agent":"dev.lithe.test.agent/sample","change":{"category":"mcpServers","op":"import","name":"docs","revision":"r3"}}`; core.payloads[0] != want {
		t.Fatalf("import payload = %s", core.payloads[0])
	}
	if imported != (ItemImported{Changed: true, Revision: "r4"}) {
		t.Fatalf("import answered %+v", imported)
	}

	view, err := client.ReadLibrary(ctx, LibraryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	want := []FoundServer{{
		Name: "docs", Variants: 2, Importable: true, ImportFrom: "dev.lithe.test.agent/sample", ValuesMissing: true,
		Copies: []FoundServerCopy{{Agent: "dev.lithe.test.agent/sample", Index: 2}, {Agent: "dev.lithe.test.agent/plain", Variant: 1, DiffersFromLibrary: true}},
	}}
	if !reflect.DeepEqual(view.Found.MCPServers, want) {
		t.Fatalf("found servers = %+v", view.Found.MCPServers)
	}
	commands := []FoundDocument{{Name: "ship", Variants: 1, InLibrary: true, Reason: "agentLibrary.itemExists",
		Copies: []FoundDocumentCopy{{Agent: "dev.lithe.test.agent/sample"}}}}
	if got := view.Found.Documents(CategoryCommands); !reflect.DeepEqual(got, commands) {
		t.Fatalf("found commands = %+v", got)
	}
	variables := []FoundVariable{{Name: "API_TOKEN", Variants: 1, Importable: true, ImportFrom: "dev.lithe.test.agent/plain", ValuesMissing: true,
		Copies: []FoundServerCopy{{Agent: "dev.lithe.test.agent/plain", Index: 1}}}}
	if !reflect.DeepEqual(view.Found.Environment, variables) {
		t.Fatalf("found environment = %+v", view.Found.Environment)
	}
}
