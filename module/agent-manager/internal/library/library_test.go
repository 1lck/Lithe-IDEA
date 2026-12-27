package library

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	pluginID = "io.example.agents"
	alpha    = pluginID + "/alpha"
	beta     = pluginID + "/beta"
	// denied declares a configuration the user did not let the plugin change.
	denied = "io.example.denied/gamma"
)

type object = map[string]any

// fake is a library over a plugin whose agents keep everything in JSON files: config.json has the
// lists of a snapshot, and each document is a file of its own.
type fake struct {
	*testing.T
	library *Library
	client  *agents.Client
	home    string
	// edits runs before the plugin changes a staged file, and may do it itself.
	edits func(params object) (answer object, done bool)
	// failures are the operations that failed without a caller.
	failures []string
	// keys are those the fake CLIs keep, changes what they were asked to change about their providers.
	keys    map[string]string
	changes []object
}

// redactor stands for Core, which takes secrets out of texts.
type redactor struct{}

func (redactor) Execute(_ context.Context, _ string, payload, result any) error {
	text := payload.(map[string]string)["text"]
	return agents.ConvertJSON(map[string]string{"redacted": strings.ReplaceAll(text, "secret-", "")}, result)
}

type fakePlugin struct {
	id      string
	agents  []object
	granted []string
}

func declaration(id string) object {
	root := func(name string) object {
		return object{"roots": []string{"${env:EXAMPLE_HOME}/" + name, "${userHome}/." + id + "/" + name}}
	}
	documents := func(name string, fields ...string) object {
		return object{"roots": root(name)["roots"], "extension": "md", "fields": fields}
	}
	return object{
		"id": id,
		"configuration": object{
			"instructions": root("RULES.md"), "skills": root("skills"),
			"files": []object{{"id": "config", "roots": root("config.json")["roots"]}},
			"read":  "config.read", "edit": "config.edit",
			"mcpServers": object{"transports": []string{"stdio", "http"}, "fields": []string{"environment", "headers", "enabled"}},
			"hooks":      object{"events": object{"turn-end": object{"event": "Stop"}, "before-tool": object{"event": "Tool", "matchers": object{"shell": "Bash"}}}},
			"subagents":  documents("agents", "model", "tools"), "rules": documents("rules"),
		},
	}
}

func newFake(t *testing.T) *fake {
	t.Helper()
	return newFakeWith(t, fakePlugin{pluginID, []object{declaration("alpha"), declaration("beta")}, []string{agents.PermissionConfiguration}},
		fakePlugin{"io.example.denied", []object{declaration("gamma")}, nil})
}

func newFakeWith(t *testing.T, installed ...fakePlugin) *fake {
	t.Helper()
	f := &fake{T: t, home: t.TempDir(), keys: map[string]string{}}
	plugins := adapter.New(f.call)
	var configured []agents.ConfiguredPlugin
	var catalog []agents.CatalogAgent
	for _, plugin := range installed {
		for _, declared := range plugin.agents {
			id := declared["id"].(string)
			catalog = append(catalog, agents.CatalogAgent{PluginID: plugin.id, AgentID: id, DisplayName: strings.ToUpper(id)})
		}
		manifest, err := json.Marshal(object{"id": plugin.id, "version": "1.0.0", "agents": plugin.agents})
		f.must(err)
		configured = append(configured, agents.ConfiguredPlugin{Manifest: manifest, GrantedPermissions: plugin.granted})
	}
	f.must(plugins.Configure(configured, catalog))
	f.library = New(redactor{}, plugins, func(operation string, err error) { f.failures = append(f.failures, operation+": "+err.Error()) })
	f.client = agents.NewClient(f.library)
	f.must(f.client.ConfigureLibrary(f.Context(), agents.LibraryConfig{Directory: filepath.Join(f.home, "library"), UserHome: f.home}))
	t.Cleanup(func() {
		if len(f.failures) > 0 {
			t.Errorf("failed without a caller: %v", f.failures)
		}
	})
	return f
}

func (f *fake) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}

func (f *fake) refuses(err error, code string) {
	f.Helper()
	if err == nil || refusalCode(err) != code {
		f.Fatalf("got %v, want %s", err, code)
	}
}

// path is a file of an agent.
func (f *fake) path(agent string, names ...string) string {
	return filepath.Join(append([]string{f.home, "." + agent}, names...)...)
}

func (f *fake) write(path, text string) {
	f.Helper()
	f.must(errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o644)))
}

func (f *fake) read(path string) string {
	f.Helper()
	data, err := os.ReadFile(path)
	f.must(err)
	return string(data)
}

func (f *fake) see(query agents.LibraryQuery) agents.LibraryView {
	f.Helper()
	view, err := f.client.ReadLibrary(f.Context(), query)
	f.must(err)
	return view
}

// save changes the library as a window does.
func (f *fake) save(edit func(*agents.Library)) agents.LibrarySaved {
	f.Helper()
	now := f.see(agents.LibraryQuery{})
	edit(&now.Library)
	saved, err := f.client.SaveLibrary(f.Context(), now.Revision, now.Library)
	f.must(err)
	return saved
}

func (f *fake) apply(agent string, change agents.LibraryChange, wantChanged bool) {
	f.Helper()
	did, err := f.client.ApplyLibrary(f.Context(), agent, change)
	f.must(err)
	if did != wantChanged {
		f.Fatalf("%s %s changed = %v", change.Op, change.Category, did)
	}
}

func (f *fake) refusesChange(agent string, change agents.LibraryChange, code string) {
	f.Helper()
	_, err := f.client.ApplyLibrary(f.Context(), agent, change)
	f.refuses(err, code)
}

func entryOf(view agents.LibraryView, agent string) agents.LibraryAgent {
	at := slices.IndexFunc(view.Agents, func(entry agents.LibraryAgent) bool { return entry.Agent == agent })
	return view.Agents[at]
}

func readObject(path string) (object, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(data) == 0 {
		return object{}, nil
	}
	held := object{}
	return held, cmp.Or(err, json.Unmarshal(data, &held))
}

func (f *fake) call(_, function string, asked, result any, _ time.Duration) error {
	var params struct {
		AgentID   string
		Files     []file
		Documents []documentFile
		Content   bool
	}
	var raw object
	if err := errors.Join(agents.ConvertJSON(asked, &params), agents.ConvertJSON(asked, &raw)); err != nil {
		return err
	}
	switch function {
	case "config.read":
		answer, err := readObject(params.Files[0].Path)
		if err != nil {
			return &adapter.Failure{Code: "example.broken", Message: "broken"}
		}
		answer["format"], answer["version"] = "litheAgentConfiguration", 0
		answer["targets"] = object{"mcpServers": "config", "hooks": "config", "environment": "config"}
		for _, listed := range params.Documents {
			document, err := readObject(listed.Path)
			if err != nil || document["name"] == nil {
				continue
			}
			document["file"], document["origin"] = listed.File, "user"
			if !params.Content {
				delete(document, "body")
				delete(document, "fields")
			}
			documents, _ := answer[listed.Category].([]object)
			answer[listed.Category] = append(documents, document)
		}
		return agents.ConvertJSON(answer, result)
	case "config.edit":
		if f.edits != nil {
			if answer, done := f.edits(raw); done {
				return agents.ConvertJSON(answer, result)
			}
		}
		changed, err := change(raw)
		return cmp.Or(err, agents.ConvertJSON(object{"format": "litheAgentConfigurationEdit", "version": 0, "changed": changed}, result))
	case "providers.read", "providers.edit":
		answer, err := f.callProviders(function, raw)
		if err != nil {
			return &adapter.Failure{Code: "example.broken", Message: "broken"}
		}
		return agents.ConvertJSON(answer, result)
	}
	return &adapter.Failure{Code: adapter.Unavailable, Message: "no such function"}
}

// change does what the plugin is asked to with the staged file.
func change(params object) (bool, error) {
	asked := params["change"].(object)
	if document, ok := params["document"].(object); ok {
		item := cmp.Or(asked["subagent"], asked["rule"])
		data, err := json.Marshal(item)
		path := document["staging"].(string)
		before, _ := os.ReadFile(path)
		return string(before) != string(data), errors.Join(err, os.WriteFile(path, data, 0o600))
	}
	path := params["file"].(object)["staging"].(string)
	held, err := readObject(path)
	if err != nil {
		return false, err
	}
	category := asked["category"].(string)
	items, _ := held[category].([]any)
	item, _ := cmp.Or(asked["server"], asked["hook"], asked["variable"]).(object)
	same := func(other any) bool {
		if name := cmp.Or(asked["name"], item["name"]); name != nil {
			return other.(object)["name"] == name
		}
		return other.(object)["command"] == item["command"]
	}
	next := slices.DeleteFunc(slices.Clone(items), same)
	if asked["op"] == "put" {
		item["origin"] = "user"
		next = append(next, item)
	}
	held[category] = next
	data, err := json.Marshal(held)
	before, _ := os.ReadFile(path)
	return string(before) != string(data), errors.Join(err, os.WriteFile(path, data, 0o600))
}

func text(value string) *string { return &value }

func docs() agents.LibraryServer {
	return agents.LibraryServer{Name: "docs", Transport: "stdio", Command: "npx", Args: []string{"docs"},
		Environment: []agents.ServerVariable{{Name: "TOKEN", Value: text("secret-value")}}, Note: "Search"}
}

func TestAServerGoesIntoAnAgentAndOutAgain(t *testing.T) {
	f := newFake(t)
	f.write(f.path("alpha", "config.json"), `{"mcpServers":[{"name":"own","transport":"http","url":"https://example.com","origin":"user"}]}`)
	before := f.read(f.path("alpha", "config.json"))
	f.save(func(library *agents.Library) { library.MCPServers = append(library.MCPServers, docs()) })
	put := agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs"}

	view := f.see(agents.LibraryQuery{})
	if states := view.States.MCPServers["docs"]; states[alpha] != agents.ItemOff || states[beta] != agents.ItemOff || len(states) != 2 {
		t.Fatalf("states = %v", states)
	}
	if found := view.Found.MCPServers; len(found) != 1 || found[0].Name != "own" || !found[0].Importable || found[0].ImportFrom != alpha {
		t.Fatalf("found = %+v", found)
	}
	f.apply(alpha, put, true)
	f.apply(alpha, put, false)
	if written := f.read(f.path("alpha", "config.json")); !strings.Contains(written, "secret-value") || strings.Contains(written, "Search") {
		t.Fatalf("written = %s", written)
	}
	view = f.see(agents.LibraryQuery{})
	if state := view.States.MCPServers["docs"][alpha]; state != agents.ItemOn {
		t.Fatalf("state = %s", state)
	}
	answer, _ := json.Marshal(view)
	if strings.Contains(string(answer), "secret-value") || !view.Library.MCPServers[0].Environment[0].ValueSet {
		t.Fatalf("a read tells values: %s", answer)
	}

	// A save that names a variable without its value keeps the value, also under a new name.
	f.save(func(library *agents.Library) {
		edited := library.MCPServers[0]
		edited.Name, edited.Args = "manual", []string{"other"}
		library.MCPServers[0] = library.MCPServers[0].Edit(edited)
	})
	f.apply(alpha, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "manual"}, true)
	if written := f.read(f.path("alpha", "config.json")); strings.Count(written, "secret-value") != 2 {
		t.Fatalf("written = %s", written)
	}

	f.apply(alpha, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "docs"}, true)
	f.refusesChange(alpha, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "docs"}, "agentLibrary.notInAgent")
	f.refusesChange(alpha, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "none"}, "agentLibrary.unknownItem")
	f.refusesChange(denied, put, "agentLibrary.notGranted")
	f.refusesChange("io.example/none", put, "agentLibrary.unknownAgent")

	if backup := entryOf(f.see(agents.LibraryQuery{}), alpha).Backup; backup == nil || backup.ModifiedSince {
		t.Fatalf("backup = %+v", backup)
	}
	restored, err := f.client.RestoreConfiguration(t.Context(), alpha, agents.RestoreOptions{})
	f.must(err)
	if !restored.Restored || f.read(f.path("alpha", "config.json")) != before {
		t.Fatalf("restored = %+v", restored)
	}
	if entryOf(f.see(agents.LibraryQuery{}), alpha).Backup != nil {
		t.Fatal("a restored agent still has a backup")
	}
	_, err = f.client.RestoreConfiguration(t.Context(), alpha, agents.RestoreOptions{})
	f.refuses(err, "agentProviders.noBackup")
}

func TestWhatAnAgentCannotKeepIsToldBeforeItIsPut(t *testing.T) {
	f := newFake(t)
	off := false
	f.save(func(library *agents.Library) {
		library.MCPServers = []agents.LibraryServer{
			{Name: "stream", Transport: "sse", URL: "https://example.com"},
			{Name: "empty", Transport: "stdio", Command: "run", Environment: []agents.ServerVariable{{Name: "TOKEN"}}},
			{Name: "slow", Transport: "stdio", Command: "run", CallTimeoutSeconds: 9, Enabled: &off},
		}
		library.Hooks = []agents.LibraryHook{{ID: "start", Event: "session-start", Command: "date"}, {ID: "tool", Event: "before-tool", Matcher: "edit", Command: "date"}}
		library.Environment = []agents.LibraryVariable{{Name: "PORT"}}
	})
	details := f.see(agents.LibraryQuery{}).StateDetails
	for name, detail := range map[string]agents.ItemDetail{
		reasonTransport: details.MCPServers["stream"][alpha], reasonValueMissing: details.MCPServers["empty"][alpha], reasonEvent: details.Hooks["start"][alpha],
		reasonMatcher: details.Hooks["tool"][alpha],
	} {
		if detail.Reason != name {
			t.Errorf("reason = %q, want %q", detail.Reason, name)
		}
	}
	if slow := details.MCPServers["slow"][alpha]; slow.Reason != "" || !slices.Equal(slow.UnsupportedFields, []string{"callTimeout"}) {
		t.Errorf("slow = %+v", slow)
	}
	f.refusesChange(alpha, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "stream"}, reasonTransport)
	f.refusesChange(alpha, agents.LibraryChange{Category: "hooks", Op: "put", ID: "start"}, reasonEvent)
	f.refusesChange(alpha, agents.LibraryChange{Category: "environment", Op: "put", Name: "PORT"}, reasonValueMissing)
	f.refusesChange(alpha, agents.LibraryChange{Category: "hooks", Op: "remove", ID: "start", Hook: &agents.HookSpec{Event: "Stop", Command: "date"}}, "agentLibrary.invalidChange")
}

func TestAnEditIsOnlyWrittenWhenItIsRight(t *testing.T) {
	f := newFake(t)
	config := f.path("alpha", "config.json")
	f.write(config, `{}`)
	f.save(func(library *agents.Library) { library.MCPServers = append(library.MCPServers, docs()) })
	put := agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs"}
	answer := object{"format": "litheAgentConfigurationEdit", "version": 0, "changed": true}

	f.edits = func(object) (object, bool) { return answer, true }
	f.refusesChange(alpha, put, "agentLibrary.editNotApplied")
	f.edits = func(object) (object, bool) { return object{"format": "other"}, true }
	f.refusesChange(alpha, put, "agentLibrary.invalidEdit")
	f.edits = func(object) (object, bool) {
		f.write(config, `{"hooks":[]}`) // the user saves the file meanwhile
		return nil, false
	}
	f.refusesChange(alpha, put, "agentLibrary.fileChanged")
	if f.read(config) != `{"hooks":[]}` {
		t.Fatal("the user's file was changed")
	}
	if left, err := os.ReadDir(filepath.Join(f.home, "library", stagingDirectory)); err != nil || len(left) > 0 {
		t.Fatalf("left in staging: %v %v", left, err)
	}
	f.edits = nil
	f.write(config, `not JSON`)
	f.refusesChange(alpha, put, "agentLibrary.readFailed")
	if code := entryOf(f.see(agents.LibraryQuery{}), alpha).ReadError; code != "agentLibrary.readFailed" {
		t.Fatalf("read error = %q", code)
	}
}

func TestAChangeThroughALinkKeepsTheLink(t *testing.T) {
	f := newFake(t)
	real := filepath.Join(f.home, "dotfiles", "config.json")
	f.write(real, `{}`)
	f.must(errors.Join(os.MkdirAll(f.path("alpha"), 0o755), os.Symlink(real, f.path("alpha", "config.json"))))
	f.save(func(library *agents.Library) { library.MCPServers = append(library.MCPServers, docs()) })
	f.apply(alpha, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs"}, true)
	if !isLink(f.path("alpha", "config.json")) || !strings.Contains(f.read(real), "docs") {
		t.Fatal("the link was replaced")
	}
}

func TestHooksGoInInTheWordsOfTheCLI(t *testing.T) {
	f := newFake(t)
	f.save(func(library *agents.Library) {
		library.Hooks = []agents.LibraryHook{{ID: "guard", Name: "Guard", Event: "before-tool", Matcher: "shell", Command: "check", TimeoutSeconds: 5}}
	})
	f.apply(alpha, agents.LibraryChange{Category: "hooks", Op: "put", ID: "guard"}, true)
	view := f.see(agents.LibraryQuery{})
	hook := entryOf(view, alpha).Hooks[0]
	if hook.Event != "Tool" || hook.Matcher != "Bash" || !hook.InLibrary || hook.Portable == nil || *hook.Portable != (agents.PortableHook{Event: "before-tool", Matcher: "shell"}) {
		t.Fatalf("hook = %+v", hook)
	}
	f.save(func(library *agents.Library) { library.Hooks = nil })
	if found := f.see(agents.LibraryQuery{}).Found.Hooks; len(found) != 1 || found[0].Event != "before-tool" || !found[0].Importable {
		t.Fatalf("found = %+v", found)
	}
	f.apply(alpha, agents.LibraryChange{Category: "hooks", Op: "remove", Hook: &agents.HookSpec{Event: "Tool", Matcher: "Bash", Command: "check"}}, true)
}

func TestImportsTakeTheFittestCopy(t *testing.T) {
	f := newFake(t)
	f.write(f.path("alpha", "config.json"), `{"mcpServers":[{"name":"own","transport":"stdio","command":"run","environmentNames":["TOKEN"],"origin":"user"}],
		"environment":[{"name":"PORT","origin":"user"}]}`)
	f.write(f.path("beta", "config.json"), `{"mcpServers":[{"name":"own","transport":"stdio","command":"run","environment":[{"name":"TOKEN","value":"known"}],"origin":"user"}],
		"environment":[{"name":"PORT","value":"80","origin":"user"}]}`)
	view := f.see(agents.LibraryQuery{})
	own, port := view.Found.MCPServers[0], view.Found.Environment[0]
	if own.Variants != 2 || own.ImportFrom != beta || own.ValuesMissing || port.ImportFrom != beta || port.Variants != 2 {
		t.Fatalf("found = %+v %+v", own, port)
	}
	imported, err := f.client.ImportItem(t.Context(), beta, "mcpServers", "own", view.Revision)
	f.must(err)
	_, err = f.client.ImportItem(t.Context(), beta, "environment", "PORT", view.Revision)
	f.refuses(err, "agentLibrary.revisionChanged")
	imported, err = f.client.ImportItem(t.Context(), beta, "environment", "PORT", imported.Revision)
	f.must(err)
	_, err = f.client.ImportItem(t.Context(), beta, "environment", "PORT", imported.Revision)
	f.refuses(err, "agentLibrary.itemExists")
	view = f.see(agents.LibraryQuery{})
	if server := view.Library.MCPServers[0]; server.Enabled != nil {
		t.Fatalf("a server that is on was imported with a switch: %+v", server)
	}
	if view.States.MCPServers["own"][beta] != agents.ItemOn || view.States.MCPServers["own"][alpha] != agents.ItemConflict ||
		view.States.Environment["PORT"][beta] != agents.ItemOn || view.Revision != imported.Revision {
		t.Fatalf("states = %+v", view.States)
	}
}

func TestDocumentsAreFilesOfTheirOwn(t *testing.T) {
	f := newFake(t)
	reviewer := agents.LibraryDocument{Name: "reviewer", Description: "Reviews", Body: "Look closely.", Fields: agents.DocumentFields{Tools: []string{"Read"}, Effort: "high"}}
	f.save(func(library *agents.Library) {
		library.Subagents = []agents.LibraryDocument{reviewer}
		library.Rules = []agents.LibraryDocument{{Name: "go", Body: "Use gofmt.", Fields: agents.DocumentFields{Paths: []string{"*.go"}}}}
	})
	put := agents.LibraryChange{Category: agents.CategorySubagents, Op: "put", Name: "reviewer"}
	path := f.path("alpha", "agents", "reviewer.md")
	f.apply(alpha, put, true)
	f.apply(alpha, put, false)
	if written := f.read(path); strings.Contains(written, "effort") || !strings.Contains(written, "Look closely.") {
		t.Fatalf("written = %s", written)
	}
	view := f.see(agents.LibraryQuery{})
	if state, detail := view.States.Subagents["reviewer"], view.StateDetails.Subagents["reviewer"][alpha]; state[alpha] != agents.ItemOn || state[beta] != agents.ItemOff ||
		!slices.Equal(detail.UnsupportedFields, []string{"effort"}) {
		t.Fatalf("state = %v %+v", state, detail)
	}
	if detail := view.StateDetails.Rules["go"][alpha]; detail.Reason != reasonField {
		t.Fatalf("a rule would apply everywhere: %+v", detail)
	}

	// The user edits the file: it is no longer the library's.
	f.write(path, `{"name":"reviewer","description":"Mine","body":"Other"}`)
	view = f.see(agents.LibraryQuery{})
	if view.States.Subagents["reviewer"][alpha] != agents.ItemConflict || len(view.Found.Subagents) != 1 || view.Found.Subagents[0].Reason != reasonItemExists {
		t.Fatalf("states = %+v, found = %+v", view.States.Subagents, view.Found.Subagents)
	}
	f.apply(alpha, agents.LibraryChange{Category: agents.CategorySubagents, Op: "remove", Name: "reviewer"}, true)
	if exists(path) {
		t.Fatal("the file is still there")
	}
	f.write(path, `{}`)
	f.refusesChange(alpha, put, reasonFileTaken)
	f.must(os.Remove(path))

	f.write(f.path("beta", "agents", "writer.md"), `{"name":"writer","description":"Writes","body":"Write.","fields":{"model":"large"}}`)
	view = f.see(agents.LibraryQuery{})
	_, err := f.client.ImportItem(t.Context(), beta, agents.CategorySubagents, "writer", view.Revision)
	f.must(err)
	view = f.see(agents.LibraryQuery{})
	if imported := view.Library.Subagents[1]; imported.Fields.Model != "large" || view.States.Subagents["writer"][beta] != agents.ItemOn {
		t.Fatalf("imported = %+v, states = %v", imported, view.States.Subagents)
	}
}

func TestARestoreRemovesWhatWasNotThere(t *testing.T) {
	f := newFake(t)
	f.save(func(library *agents.Library) {
		library.Subagents = []agents.LibraryDocument{{Name: "reviewer", Description: "Reviews", Body: "Look."}}
		library.MCPServers = append(library.MCPServers, docs())
	})
	f.apply(alpha, agents.LibraryChange{Category: agents.CategorySubagents, Op: "put", Name: "reviewer"}, true)
	f.apply(alpha, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs"}, true)
	f.write(f.path("alpha", "config.json"), `{"hooks":[]}`)
	if backup := entryOf(f.see(agents.LibraryQuery{}), alpha).Backup; backup == nil || !backup.ModifiedSince {
		t.Fatalf("backup = %+v", backup)
	}
	_, err := f.client.RestoreConfiguration(t.Context(), alpha, agents.RestoreOptions{})
	f.refuses(err, "agentProviders.changedSinceApply")
	restored, err := f.client.RestoreConfiguration(t.Context(), alpha, agents.RestoreOptions{DiscardLaterChanges: true})
	f.must(err)
	if restored.RestoredCount != 2 || exists(f.path("alpha")) {
		t.Fatalf("restored = %+v", restored)
	}
}

func TestARestoreCanSkipWhatHasNoPlaceAnyMore(t *testing.T) {
	f := newFake(t)
	f.write(f.path("alpha", "config.json"), `{}`)
	f.save(func(library *agents.Library) { library.MCPServers = append(library.MCPServers, docs()) })
	f.apply(alpha, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs"}, true)
	at := f.library.at.Load()
	_, err := f.library.backUp(at, alpha, "former", []byte("old"), []byte("new"))
	f.must(err)
	_, err = f.client.RestoreConfiguration(t.Context(), alpha, agents.RestoreOptions{})
	f.refuses(err, "agentProviders.restoreFailed")
	restored, err := f.client.RestoreConfiguration(t.Context(), alpha, agents.RestoreOptions{SkipUnresolved: true})
	f.must(err)
	if restored.RestoredCount != 1 || !slices.Equal(restored.SkippedBackupIDs, []string{"former"}) {
		t.Fatalf("restored = %+v", restored)
	}
	kept, err := filepath.Glob(filepath.Join(at.backupsOf(alpha), "history", "*skipped-*"))
	f.must(err)
	if len(kept) != 1 || f.read(kept[0]) != "old" {
		t.Fatalf("the skipped file is lost: %v", kept)
	}
}

func TestAReadCanBeFiltered(t *testing.T) {
	f := newFake(t)
	f.save(func(library *agents.Library) {
		library.MCPServers = []agents.LibraryServer{{Name: "zeta", Transport: "stdio", Command: "z"}, {Name: "Alpha", Transport: "stdio", Command: "a", Note: "Zebra"}, {Name: "mid", Transport: "stdio", Command: "m"}}
	})
	f.apply(beta, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "mid"}, true)
	for _, each := range []struct {
		query agents.LibraryQuery
		want  []string
	}{
		{agents.LibraryQuery{Query: "Z"}, []string{"zeta", "Alpha"}},
		{agents.LibraryQuery{Sort: agents.SortByName}, []string{"Alpha", "mid", "zeta"}},
		{agents.LibraryQuery{Sort: agents.SortByAgents}, []string{"mid", "Alpha", "zeta"}},
		{agents.LibraryQuery{Agent: beta, Presence: agents.PresencePresent}, []string{"mid"}},
		{agents.LibraryQuery{Agent: beta, Presence: agents.PresenceMissing}, []string{"zeta", "Alpha"}},
	} {
		if got := f.see(each.query).Matches.MCPServers; !slices.Equal(got, each.want) {
			t.Errorf("%+v = %v, want %v", each.query, got, each.want)
		}
	}
	if f.see(agents.LibraryQuery{}).Matches != nil {
		t.Error("a read without a filter has matches")
	}
	_, err := f.client.ReadLibrary(t.Context(), agents.LibraryQuery{Agent: beta})
	f.refuses(err, "agentLibrary.invalidFilter")
}

func TestALibraryFileThatIsNoneIsNotReplacedUnseen(t *testing.T) {
	f := newFake(t)
	path := filepath.Join(f.home, "library", libraryFile)
	f.save(func(library *agents.Library) { library.MCPServers = append(library.MCPServers, docs()) })
	_, err := f.client.SaveLibrary(t.Context(), emptyRevision, agents.Library{})
	f.refuses(err, "agentLibrary.revisionChanged")
	view := f.see(agents.LibraryQuery{})
	view.Library.MCPServers[0].Command = ""
	_, err = f.client.SaveLibrary(t.Context(), view.Revision, view.Library)
	f.refuses(err, "agentLibrary.invalidLibrary")
	// Windows reports the read-only attribute in Mode, not a POSIX
	// permission mask. Compare with an independent 0600 file on the same
	// filesystem. This does not make any claims about the Windows ACL.
	private := filepath.Join(f.home, "private-mode")
	f.must(os.WriteFile(private, nil, 0o600))
	reference, err := os.Stat(private)
	f.must(err)
	info, err := os.Lstat(path)
	f.must(err)
	if !info.Mode().IsRegular() || info.Mode().Perm() != reference.Mode().Perm() {
		t.Fatalf("library mode = %v, want private file mode %v", info.Mode(), reference.Mode())
	}
	f.write(path, `{"version":1}`)
	_, err = f.client.ReadLibrary(t.Context(), agents.LibraryQuery{})
	f.refuses(err, "agentLibrary.invalidLibraryFile")
}

func TestNothingIsAnsweredBeforeThereIsAPlace(t *testing.T) {
	client := agents.NewClient(New(nil, adapter.New(nil), nil))
	if _, err := client.ReadLibrary(context.Background(), agents.LibraryQuery{}); refusalCode(err) != "agentLibrary.notConfigured" {
		t.Fatal(err)
	}
}
