package library

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	modelsPlugin = "io.example.models"
	// many holds all its providers, one only the provider in use.
	many = modelsPlugin + "/many"
	one  = modelsPlugin + "/one"
)

func newProviders(t *testing.T) *fake {
	t.Helper()
	declared := func(id, keptBy string, operations ...string) object {
		file := func(name string) object {
			return object{"id": name, "roots": []string{"${userHome}/." + id + "/" + name + ".json"}}
		}
		return object{"id": id, "configuration": object{"files": []object{file("main"), file("catalog")}, "providers": object{
			"read": "providers.read", "edit": "providers.edit", "listKeptBy": keptBy, "operations": operations,
		}}}
	}
	f := newFakeWith(t, fakePlugin{modelsPlugin, []object{
		declared("many", "", "addProvider", "updateProvider", "setProvider", "setModel", "setEffort", "setSpeed", "setProfile", "setSetting", "setModelMenu", "setProviderModels"),
		declared("one", "lithe", "addProvider", "updateProvider", "setProvider", "setModel", "setProviderModels"),
	}, []string{agents.PermissionConfiguration}})
	f.write(f.path("many", "main.json"), `{"model":{"id":"large"},"effort":{"id":"high"},"provider":{"id":"own"},"providers":[{"id":"own","name":"Own"}],"menu":["large","small"]}`)
	f.write(f.path("one", "main.json"), `{"model":{"id":"large"}}`)
	return f
}

// callProviders is the plugin of the agents many and one. Their files hold what a read answers.
func (f *fake) callProviders(function string, raw object) (object, error) {
	if function == "providers.edit" {
		return f.editProviders(raw)
	}
	files := map[string]string{}
	for _, listed := range raw["files"].([]any) {
		files[listed.(object)["id"].(string)] = listed.(object)["path"].(string)
	}
	held, err := readObject(files["main"])
	catalog, failed := readObject(files["catalog"])
	if err != nil || failed != nil {
		return nil, errors.Join(err, failed)
	}
	answer := object{
		"format": "litheAgentProviders", "version": 0,
		"efforts": []object{{"id": "low"}, {"id": "high"}}, "speeds": []object{{"id": "fast"}},
		"models": []object{
			{"id": "large", "name": "Large", "efforts": []string{"low", "high"}, "defaultEffort": "high", "contextWindow": 1000},
			{"id": "small", "efforts": []string{"low"}, "defaultEffort": "low"},
		},
		"presets": []object{
			{"id": "responses", "name": "Responses", "wire": "responses", "protocol": "native"},
			{"id": "chat", "name": "Chat", "wire": "chatCompletions", "protocol": "chat"},
		},
		"targets": object{"providers": "main", "provider": "main", "model": "main", "profile": "main", "settings": "main", "modelMenu": "main"},
	}
	if held["apart"] == true {
		answer["targets"].(object)["modelCatalog"] = "catalog"
	}
	for _, name := range []string{"model", "effort", "speed", "provider", "profile", "profiles", "settings"} {
		if held[name] != nil {
			answer[name] = held[name]
		}
	}
	if held["menu"] != nil {
		answer["modelMenu"] = held["menu"]
	}
	providers, _ := held["providers"].([]any)
	for _, provider := range providers {
		entry := provider.(object)
		entry["keySet"] = f.keys[entry["id"].(string)] != "" || entry["id"] == "custom" && f.keys["custom "+entry["baseUrl"].(string)] != ""
		if models := catalog[entry["id"].(string)]; models != nil && held["apart"] == true {
			entry["models"] = models
		}
	}
	answer["providers"] = orEmpty(providers)
	return answer, nil
}

func (f *fake) editProviders(raw object) (object, error) {
	if f.edits != nil {
		if answer, done := f.edits(raw); done {
			return answer, nil
		}
	}
	change := raw["change"].(object)
	f.changes = append(f.changes, object{"file": raw["file"].(object)["id"], "change": maps.Clone(change)})
	path := raw["file"].(object)["staging"].(string)
	before, _ := os.ReadFile(path)
	held, err := readObject(path)
	if err != nil {
		return nil, err
	}
	providers, _ := held["providers"].([]any)
	at := func(id any) int {
		return slices.IndexFunc(providers, func(provider any) bool { return provider.(object)["id"] == id })
	}
	key, _ := change["key"].(string)
	provider, _ := change["provider"].(object)
	provider = maps.Clone(provider)
	lithe := raw["agentID"] == "one"
	ids := func() []any {
		listed := []any{}
		for _, model := range change["models"].([]any) {
			listed = append(listed, model.(object)["id"])
		}
		return listed
	}
	switch op := change["op"]; {
	case op == "setModel":
		held["model"] = object{"id": change["model"]}
		if change["effort"] != nil {
			held["effort"] = object{"id": change["effort"]}
		}
	case op == "setEffort":
		held["effort"] = object{"id": change["effort"]}
	case op == "setProfile":
		held["profile"] = object{"name": change["name"]}
	case op == "setSetting":
		held["settings"].([]any)[0].(object)["value"] = change["value"]
	case op == "setModelMenu":
		held["menu"] = change["models"]
	case op == "setProviderModels" && raw["file"].(object)["id"] == "catalog":
		held[change["id"].(string)] = ids()
	case op == "setProviderModels":
		providers[at(change["id"])].(object)["models"] = ids()
	case lithe:
		if key != "" {
			f.keys["custom "+provider["baseUrl"].(string)] = key
		}
		if op == "setProvider" || change["active"] == true {
			custom := object{"id": "custom", "name": "Custom", "baseUrl": provider["baseUrl"], "protocol": provider["protocol"], "models": provider["models"]}
			held["provider"], held["providers"] = object{"id": "custom"}, []any{custom}
			if provider["model"] != nil {
				held["model"] = object{"id": provider["model"]}
			}
		}
	case op == "setProvider":
		held["provider"] = object{"id": change["id"]}
	default:
		if key != "" {
			f.keys[provider["id"].(string)] = key
		}
		if i := at(provider["id"]); i >= 0 {
			provider["models"] = providers[i].(object)["models"]
			providers[i] = provider
		} else {
			held["providers"] = append(providers, provider)
		}
	}
	data, err := json.Marshal(held)
	return object{"format": "litheAgentProvidersEdit", "version": 0, "changed": string(before) != string(data)},
		cmp.Or(err, os.WriteFile(path, data, 0o600))
}

func (f *fake) providersOf(agent string) agents.ProvidersAgent {
	f.Helper()
	view, err := f.client.ReadProviders(f.Context())
	f.must(err)
	at := slices.IndexFunc(view.Agents, func(entry agents.ProvidersAgent) bool { return entry.Agent == agent })
	if view.Agents[at].ReadError != "" {
		f.Fatal(view.Agents[at].ReadError)
	}
	return view.Agents[at]
}

// A plugin that does not say who keeps the list leaves it to the CLI, and the window is told so.
func TestTheCLIKeepsTheListByDefault(t *testing.T) {
	f := newProviders(t)
	if a, b := f.providersOf(many).ListKeptBy, f.providersOf(one).ListKeptBy; a != agents.ListKeptByCLI || b != agents.ListKeptByLithe {
		t.Fatalf("kept by %q and %q", a, b)
	}
}

func (f *fake) saveGlobal(provider agents.GlobalProvider, previous string) []agents.GlobalProvider {
	f.Helper()
	list, err := f.client.SaveGlobalProvider(f.Context(), provider, previous)
	f.must(err)
	return list
}

func relay() agents.GlobalProvider {
	return agents.GlobalProvider{ID: "relay", Name: "Relay", BaseURL: "https://relay.example/v1", Protocol: agents.WireProtocolChatCompletions,
		Endpoints: []agents.GlobalEndpoint{{Protocol: agents.WireProtocolAnthropicMessages, BaseURL: "https://relay.example"}},
		Models:    []agents.GlobalModel{{ID: "a", Name: "A", ContextWindow: 128000}, {ID: "b"}, {ID: "native", Protocol: agents.WireProtocolAnthropicMessages}}}
}

func (f *fake) use(agent, model, key string) {
	f.Helper()
	_, err := f.client.UseGlobalModel(f.Context(), agent, "relay", model, key)
	f.must(err)
}

func (f *fake) activate(agent string, on, off []string) {
	f.Helper()
	_, err := f.client.ActivateGlobalModels(f.Context(), agent, "relay", on, off, "")
	f.must(err)
}

func (f *fake) expectChanges(want string) {
	f.Helper()
	var expected []object
	f.must(json.Unmarshal([]byte(want), &expected))
	var got []object
	f.must(agents.ConvertJSON(f.changes, &got))
	if !reflect.DeepEqual(got, expected) {
		data, _ := json.Marshal(got)
		f.Fatalf("changes = %s\nwant %s", data, want)
	}
	f.changes = nil
}

func modelOf(agent agents.ProvidersAgent) string { return agent.Model.ID }

func TestAChangeOfTheModelBringsItsDefaults(t *testing.T) {
	f := newProviders(t)
	apply := func(change agents.ProviderChange) (agents.ProvidersApplied, error) {
		return f.client.ApplyProviders(t.Context(), many, change)
	}
	applied, err := apply(agents.ProviderChange{Op: "setModel", Model: "small"})
	f.must(err)
	if !applied.Changed || applied.Replaced == nil || *applied.Replaced.Effort != (agents.OptionReplaced{From: "high", To: "low"}) || applied.Replaced.Speed != nil {
		t.Fatalf("applied = %+v", applied)
	}
	f.expectChanges(`[{"file":"main","change":{"op":"setModel","model":"small","effort":"low"}}]`)
	applied, err = apply(agents.ProviderChange{Op: "setModel", Model: "small"})
	if f.must(err); applied.Changed || applied.Replaced != nil {
		t.Fatalf("applied = %+v", applied)
	}
	for _, refused := range []struct {
		change agents.ProviderChange
		code   string
	}{
		{agents.ProviderChange{Op: "setEffort", Effort: "high"}, "agentProviders.unsupportedCombination"},
		{agents.ProviderChange{Op: "setEffort", Effort: "highest"}, "agentProviders.unknownEffort"},
		{agents.ProviderChange{Op: "setSpeed", Speed: "slow"}, "agentProviders.unknownSpeed"},
		{agents.ProviderChange{Op: "setModel", Model: "none"}, "agentProviders.unknownModel"},
		{agents.ProviderChange{Op: "setModel", Model: ""}, "agentProviders.invalidChange"},
		{agents.ProviderChange{Op: "setProvider", ID: "none"}, "agentProviders.unknownProvider"},
		{agents.ProviderChange{Op: "setProfile", Name: "none"}, "agentProviders.unknownProfile"},
		{agents.ProviderChange{Op: "setSetting", ID: "none", Value: text("true")}, "agentProviders.unknownSetting"},
		{agents.ProviderChange{Op: "setModelMenu"}, "agentProviders.invalidChange"},
		{agents.ProviderChange{Op: "setProviderModels", ID: "own"}, "agentProviders.invalidChange"},
	} {
		_, err := apply(refused.change)
		f.refuses(err, refused.code)
	}

	f.write(f.path("many", "main.json"), `{"model":{"id":"large","source":{"layer":"environment","variable":"MODEL"}},
		"settings":[{"id":"web","label":"Web","kind":"toggle","value":"false"},{"id":"fixed","label":"Fixed","kind":"text","editable":false}]}`)
	_, err = apply(agents.ProviderChange{Op: "setModel", Model: "small"})
	f.refuses(err, "agentProviders.overridden")
	_, err = apply(agents.ProviderChange{Op: "setSetting", ID: "web", Value: text("maybe")})
	f.refuses(err, "agentProviders.invalidChange")
	_, err = apply(agents.ProviderChange{Op: "setSetting", ID: "fixed", Value: text("x")})
	f.refuses(err, "agentProviders.unsupportedOperation")
	_, err = apply(agents.ProviderChange{Op: "setSetting", ID: "web", Value: text("true")})
	if f.must(err); f.providersOf(many).Settings[0].Value != "true" {
		t.Fatal("the setting did not change")
	}
}

func TestAReadTellsWhereValuesAreAndNoKeys(t *testing.T) {
	f := newProviders(t)
	f.keys["own"] = "secret-key"
	f.write(f.path("many", "main.json"), `{"model":{"id":"large","source":{"layer":"user","file":"main"}},"provider":{"id":"own"},"providers":[{"id":"own","name":"Own"}]}`)
	agent := f.providersOf(many)
	if agent.Model.Source.Path != f.path("many", "main.json") || agent.Provider.Name != "Own" || !agent.Providers[0].KeySet || !agent.Models[1].Shown {
		t.Fatalf("agent = %+v", agent)
	}
	for _, broken := range []string{`"provider":{"id":"a b"}`, `"model":{"id":"large","source":{"layer":"user","file":"none"}}`,
		`"providers":[{"id":"own","name":"Own","key":"secret-key"}]`, `"providers":[{"id":"own","name":"Own","baseUrl":"https://user@example.com"}]`,
		`"model":{"id":"large","source":{"layer":"environment"}}`, `"settings":[{"id":"x","label":"X","kind":"select"}]`} {
		f.write(f.path("many", "main.json"), "{"+broken+"}")
		view, err := f.client.ReadProviders(t.Context())
		if f.must(err); view.Agents[0].ReadError != "agentProviders.invalidSnapshot" {
			t.Errorf("%s: %+v", broken, view.Agents[0])
		}
	}
}

func TestAGlobalModelGoesIntoACLIThatKeepsItsProviders(t *testing.T) {
	f := newProviders(t)
	f.saveGlobal(relay(), "")
	f.use(many, "a", "secret-key")
	f.expectChanges(`[
		{"file":"main","change":{"op":"addProvider","provider":{"id":"relay","name":"Relay","baseUrl":"https://relay.example/v1","protocol":"chat"},"key":"secret-key"}},
		{"file":"main","change":{"op":"setProviderModels","id":"relay","models":[{"id":"a","name":"A","contextWindow":128000}]}},
		{"file":"main","change":{"op":"setProvider","id":"relay"}},
		{"file":"main","change":{"op":"setModel","model":"a"}}]`)
	agent := f.providersOf(many)
	if modelOf(agent) != "a" || agent.Provider.ID != "relay" || !slices.Equal(agent.ActiveGlobalModels, []string{"relay/a"}) {
		t.Fatalf("agent = %+v", agent)
	}
	f.must(filepath.WalkDir(f.path("many", "..", "library"), func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.Contains(f.read(path), "secret-key") {
			t.Errorf("%s has the key", path)
		}
		return err
	}))

	// The model in use stays in the entry when it is deactivated, so that the CLI can go on.
	f.activate(many, []string{"b"}, []string{"a"})
	f.expectChanges(`[{"file":"main","change":{"op":"setProviderModels","id":"relay","models":[{"id":"b"},{"id":"a","name":"A","contextWindow":128000}]}}]`)
	_, err := f.client.UseGlobalModel(t.Context(), many, "relay", "native", "")
	f.refuses(err, "agentProviders.incompatibleProtocol")
	_, err = f.client.ActivateGlobalModels(t.Context(), many, "relay", []string{"none"}, nil, "")
	f.refuses(err, "agentProviders.unknownModel")

	// A renamed provider keeps its entry.
	renamed := relay()
	renamed.ID, renamed.Name = "gateway", "Gateway"
	f.saveGlobal(renamed, "relay")
	agent = f.providersOf(many)
	if !slices.Equal(agent.ActiveGlobalModels, []string{"gateway/b"}) || agent.GlobalEntries["gateway"] != "relay" {
		t.Fatalf("agent = %+v", agent)
	}
	f.changes = nil
	_, err = f.client.UseGlobalModel(t.Context(), many, "gateway", "b", "")
	f.must(err)
	f.expectChanges(`[
		{"file":"main","change":{"op":"updateProvider","provider":{"id":"relay","name":"Gateway","baseUrl":"https://relay.example/v1","protocol":"chat"}}},
		{"file":"main","change":{"op":"setProviderModels","id":"relay","models":[{"id":"b"},{"id":"a","name":"A","contextWindow":128000}]}},
		{"file":"main","change":{"op":"setModel","model":"b"}}]`)
	// Its old ID now names an entry of another one.
	f.saveGlobal(relay(), "")
	_, err = f.client.UseGlobalModel(t.Context(), many, "relay", "a", "")
	f.refuses(err, "agentProviders.providerExists")
}

func TestAFailedStepPutsEverythingBack(t *testing.T) {
	f := newProviders(t)
	f.saveGlobal(relay(), "")
	before := f.read(f.path("many", "main.json"))
	f.edits = func(params object) (object, bool) {
		return object{"format": "litheAgentProvidersEdit", "version": 0, "changed": true}, params["change"].(object)["op"] == "setModel"
	}
	_, err := f.client.UseGlobalModel(t.Context(), many, "relay", "a", "secret-key")
	f.refuses(err, "agentProviders.editNotApplied")
	if after := f.read(f.path("many", "main.json")); after != before {
		t.Fatalf("after = %s", after)
	}
	if agent := f.providersOf(many); agent.ActiveGlobalModels != nil || agent.Backup != nil {
		t.Fatalf("agent = %+v", agent)
	}
}

func TestACLIWithOneProviderGetsTheOnesLitheKeeps(t *testing.T) {
	f := newProviders(t)
	f.saveGlobal(relay(), "")
	other := relay()
	other.ID, other.Name, other.BaseURL = "other", "Other", "https://other.example/v1"
	f.saveGlobal(other, "")
	f.use(one, "a", "secret-key")
	f.expectChanges(`[
		{"file":"main","change":{"op":"addProvider","key":"secret-key","provider":{"id":"relay","name":"Relay","baseUrl":"https://relay.example/v1","protocol":"chat","model":"a","models":["a"]}}},
		{"file":"main","change":{"op":"setProvider","id":"relay","provider":{"id":"relay","name":"Relay","baseUrl":"https://relay.example/v1","protocol":"chat","model":"a","models":["a"]}}},
		{"file":"main","change":{"op":"setModel","model":"a"}}]`)
	_, err := f.client.UseGlobalModel(t.Context(), one, "other", "b", "")
	f.must(err)
	agent := f.providersOf(one)
	if len(agent.Providers) != 2 || agent.Provider.ID != "other" || agent.Provider.Name != "Other" || !agent.Providers[0].Saved || agent.Providers[1].ID != "relay" ||
		!agent.Providers[1].KeySet || agent.Providers[1].Origin != agents.OriginLithe || agent.Providers[0].KeySet {
		t.Fatalf("agent = %+v", agent)
	}
	f.changes = nil
	_, err = f.client.ApplyProviders(t.Context(), one, agents.ProviderChange{Op: "setModel", ProviderID: "relay", Model: "large"})
	f.must(err)
	f.expectChanges(`[
		{"file":"main","change":{"op":"setProvider","id":"relay","provider":{"id":"relay","name":"Relay","baseUrl":"https://relay.example/v1","protocol":"chat","model":"a","models":["a"]}}},
		{"file":"main","change":{"op":"setModel","model":"large"}}]`)

	same := relay()
	same.ID = "same"
	f.saveGlobal(same, "")
	_, err = f.client.UseGlobalModel(t.Context(), one, "same", "a", "")
	f.refuses(err, "agentProviders.endpointExists")
}

func TestTheContractOfProviderModels(t *testing.T) {
	data, err := os.ReadFile(contractfixture.Path("fixtures/agents/provider-models.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		CLI struct {
			BindSelected, SwitchToCached []object
		}
		Lithe struct {
			Switch                object
			ActivateWithLiveModel struct{ Edit object }
		}
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	expect := func(f *fake, want ...object) {
		t.Helper()
		data, _ := json.Marshal(want)
		f.expectChanges(string(data))
	}
	apart := func() *fake {
		f := newProviders(t)
		f.saveGlobal(relay(), "")
		f.write(f.path("many", "main.json"), `{"apart":true,"model":{"id":"b"},"provider":{"id":"relay"},"providers":[{"id":"relay","name":"Relay","baseUrl":"https://relay.example/v1","protocol":"chat"},{"id":"other","name":"Other"}]}`)
		f.write(f.path("many", "catalog.json"), `{"relay":["c"],"other":["b"]}`)
		return f
	}
	f := apart()
	f.activate(many, []string{"a"}, nil)
	expect(f, contract.CLI.BindSelected...)
	_, err = f.client.ApplyProviders(t.Context(), many, agents.ProviderChange{Op: "setProvider", ID: "other"})
	f.must(err)
	expect(f, contract.CLI.SwitchToCached...)

	f = newProviders(t)
	f.saveGlobal(relay(), "")
	f.write(filepath.Join(f.home, "library", savedFile), `{"version":0,"agents":{"`+one+`":[{"id":"relay","name":"Relay","baseUrl":"https://relay.example/v1","model":"a","models":["old"],"keySet":true}]}}`)
	f.activate(one, []string{"a"}, nil)
	expect(f)
	_, err = f.client.ApplyProviders(t.Context(), one, agents.ProviderChange{Op: "setProvider", ID: "relay"})
	f.must(err)
	expect(f, contract.Lithe.Switch)
	f.write(f.path("one", "main.json"), strings.Replace(f.read(f.path("one", "main.json")), `"model":{"id":"a"}`, `"model":{"id":"b"}`, 1))
	f.activate(one, []string{"b"}, nil)
	expect(f, contract.Lithe.ActivateWithLiveModel.Edit)
}

func TestShownModelsAndTheMenuOfTheCLI(t *testing.T) {
	f := newProviders(t)
	hide := func(agent string, show, hide []string) (bool, error) {
		return f.client.ShowModels(t.Context(), agent, show, hide)
	}
	for _, agent := range []string{many, one} {
		did, err := hide(agent, nil, []string{"small"})
		if f.must(err); !did || f.providersOf(agent).Models[1].Shown {
			t.Fatalf("%s: did = %v", agent, did)
		}
	}
	f.expectChanges(`[{"file":"main","change":{"op":"setModelMenu","models":["large"]}}]`)
	did, err := hide(many, nil, []string{"small"})
	if f.must(err); did {
		t.Fatal("nothing changed")
	}
	_, err = hide(many, nil, []string{"none"})
	f.refuses(err, "agentProviders.unknownModel")
	_, err = hide(many, []string{"small"}, []string{"small"})
	f.refuses(err, "agentProviders.invalidChange")
	on := true
	_, err = f.client.ChangeModelVisibility(t.Context(), one, agents.ShowModelsChange{HideBuiltin: &on})
	if f.must(err); !f.providersOf(one).HideBuiltinModels {
		t.Fatal("the models are not hidden")
	}
}

func TestTheGlobalList(t *testing.T) {
	data, err := os.ReadFile("testdata/providers.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		ValidProviders   []agents.GlobalProvider
		RefusedProviders []struct {
			Case, Details string
			Provider      agents.GlobalProvider
		}
		IconFiles []struct{ ID, Format, FileName string }
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	f := newProviders(t)
	for i, provider := range cases.ValidProviders {
		if list := f.saveGlobal(provider, ""); !reflect.DeepEqual(list[i], provider) {
			t.Errorf("%s = %+v", provider.ID, list[i])
		}
	}
	for _, refused := range cases.RefusedProviders {
		// A Go caller can neither send unknown fields nor tell zero from nothing.
		if refused.Case == "zeroContextWindow" || refused.Details == "aiProviders.invalidPayload" {
			continue
		}
		if _, err := f.client.SaveGlobalProvider(t.Context(), refused.Provider, ""); err == nil || refusalCode(err) != refused.Details {
			t.Errorf("%s: %v", refused.Case, err)
		}
	}
	at := &place{directory: f.home}
	for _, icon := range cases.IconFiles {
		path := at.iconFile(&agents.GlobalProvider{ID: icon.ID, Icon: &agents.GlobalIcon{Kind: "file", Format: icon.Format}})
		if filepath.Base(path) != icon.FileName {
			t.Errorf("%s: %s", icon.ID, path)
		}
	}
	_, err = f.client.SaveGlobalProvider(t.Context(), cases.ValidProviders[0], cases.ValidProviders[1].ID)
	f.refuses(err, "aiProviders.duplicateId")
	_, err = f.client.SaveGlobalProvider(t.Context(), relay(), "none")
	f.refuses(err, "aiProviders.unknownProvider")
	list, err := f.client.RemoveGlobalProvider(t.Context(), cases.ValidProviders[0].ID)
	if f.must(err); len(list) != 1 {
		t.Fatalf("list = %+v", list)
	}
}

func TestIconsFollowTheirProviders(t *testing.T) {
	f := newProviders(t)
	f.saveGlobal(relay(), "")
	png, gif := "\x89PNG\r\n\x1a\n image", "GIF89a image"
	list, err := f.client.SetGlobalProviderIcon(t.Context(), "relay", []byte(png))
	f.must(err)
	first := list[0].IconPath
	if f.read(first) != png {
		t.Fatal("not the icon")
	}
	renamed := list[0]
	renamed.ID = "gateway"
	list = f.saveGlobal(renamed, "relay")
	if exists(first) || f.read(list[0].IconPath) != png {
		t.Fatalf("list = %+v", list)
	}
	second := list[0].IconPath
	list, err = f.client.SetGlobalProviderIcon(t.Context(), "gateway", []byte(gif))
	if f.must(err); exists(second) || f.read(list[0].IconPath) != gif {
		t.Fatalf("list = %+v", list)
	}
	_, err = f.client.SetGlobalProviderIcon(t.Context(), "gateway", []byte("text"))
	f.refuses(err, "aiProviders.invalidIcon")
	builtin := list[0]
	builtin.Icon = &agents.GlobalIcon{Kind: "builtin", Name: "sparkles"}
	f.saveGlobal(builtin, "")
	if exists(list[0].IconPath) {
		t.Fatal("the file stays")
	}

	// Icons once had the ID as their name.
	legacy := filepath.Join(f.home, "library", iconDirectory, "gateway.png")
	f.write(legacy, png)
	f.write(filepath.Join(f.home, "library", globalFile), strings.NewReplacer(`"builtin"`, `"file"`, `"name": "sparkles"`, `"format": "png"`).Replace(f.read(filepath.Join(f.home, "library", globalFile))))
	list, err = f.client.ListGlobalProviders(t.Context())
	if f.must(err); list[0].IconPath != legacy {
		t.Fatalf("list = %+v", list)
	}
	if list = f.saveGlobal(list[0], ""); exists(legacy) || f.read(list[0].IconPath) != png {
		t.Fatalf("list = %+v", list)
	}
}
