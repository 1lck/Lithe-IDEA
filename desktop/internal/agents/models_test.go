package agents

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// catalogFixture is the contract's fixture of an agent whose plugin lists its models, read from the
// Core checkout this client links.
type catalogFixture struct {
	Operations []string        `json:"operations"`
	View       json.RawMessage `json:"view"`
	Refusals   []struct {
		Change json.RawMessage `json:"change"`
		Code   string          `json:"code"`
	} `json:"refusals"`
	Replacements []struct {
		Change json.RawMessage `json:"change"`
		Result json.RawMessage `json:"result"`
	} `json:"replacements"`
}

func readCatalogFixture(t *testing.T) catalogFixture {
	t.Helper()
	data, err := os.ReadFile(contractfixture.Path("fixtures/agents/model-catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture catalogFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func TestProvidersAgentDecodesTheContractsModelCatalog(t *testing.T) {
	fixture := readCatalogFixture(t)
	var agent ProvidersAgent
	if err := json.Unmarshal(fixture.View, &agent); err != nil {
		t.Fatal(err)
	}
	agent.Operations = fixture.Operations

	if len(agent.Models) != 3 || len(agent.Efforts) != 3 || len(agent.Speeds) != 2 {
		t.Fatalf("lists = %d models, %d efforts, %d speeds", len(agent.Models), len(agent.Efforts), len(agent.Speeds))
	}
	a, b, c := agent.Models[0], agent.Models[1], agent.Models[2]
	if a.ID != "model-a" || a.Name != "Model A" || a.Provider != "builtin" || strings.Join(a.Efforts, ",") != "low,medium,high" || a.DefaultEffort != "medium" ||
		strings.Join(a.Speeds, ",") != "standard,fast" || a.DefaultSpeed != "standard" || a.ContextWindow != 400000 || a.Description == "" || !a.Shown {
		t.Fatalf("model-a = %+v", a)
	}
	if b.DefaultSpeed != "" || strings.Join(b.Speeds, ",") != "standard" || !b.Shown {
		t.Fatalf("model-b = %+v", b)
	}
	if c.Name != "" || c.Provider != "gateway" || c.Shown {
		t.Fatalf("a hidden model must decode as not shown: %+v", c)
	}
	if agent.Effort == nil || agent.Effort.ID != "high" || agent.Effort.Source == nil || agent.Effort.Source.Layer != LayerUser {
		t.Fatalf("effort = %+v", agent.Effort)
	}
	if agent.Speed == nil || agent.Speed.ID != "standard" || agent.Speed.Source == nil || agent.Speed.Source.Layer != LayerDefault {
		t.Fatalf("speed = %+v", agent.Speed)
	}
	if !agent.Supports(ProviderOpSetEffort) || !agent.Supports(ProviderOpSetSpeed) || agent.Supports(ProviderOpSetModelMenu) {
		t.Fatalf("operations = %v", agent.Operations)
	}
}

func TestEveryRefusalOfTheContractsFixtureFitsAChange(t *testing.T) {
	// The fixture's changes are what the host sends; each must decode into a ProviderChange and
	// encode back to the same fields, so that no field of the contract is missing from the type.
	for _, refusal := range readCatalogFixture(t).Refusals {
		var want, got map[string]any
		if err := json.Unmarshal(refusal.Change, &want); err != nil {
			t.Fatal(err)
		}
		if want["op"] == ProviderOpSetModelMenu || want["op"] == "setProviderModels" {
			continue // only Core makes these changes; the host sends none, so the type has no field for them
		}
		var change ProviderChange
		if err := json.Unmarshal(refusal.Change, &change); err != nil {
			t.Fatal(err)
		}
		again, err := json.Marshal(change)
		if err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(again, &got)
		if len(want) != len(got) {
			t.Fatalf("%s did not survive: %s", refusal.Change, again)
		}
		for key, value := range want {
			if got[key] != value {
				t.Fatalf("%s did not survive: %s", refusal.Change, again)
			}
		}
	}
}

// The answers of the contract's changes of the model decode with what Core replaced along with it:
// the effort in use the new model does not take became its default, and a change that names an
// effort the new model takes replaced nothing.
func TestApplyProvidersDecodesWhatTheContractsChangeOfModelReplaced(t *testing.T) {
	fixture := readCatalogFixture(t)
	if len(fixture.Replacements) != 2 {
		t.Fatalf("%d replacements in the fixture", len(fixture.Replacements))
	}
	var answers []ProvidersApplied
	for _, replacement := range fixture.Replacements {
		core := &fakeCore{answers: map[string]string{"agentProviders.apply": string(replacement.Result)}}
		var change ProviderChange
		if err := json.Unmarshal(replacement.Change, &change); err != nil {
			t.Fatal(err)
		}
		applied, err := NewClient(core).ApplyProviders(context.Background(), "dev.lithe.test.agent/alpha", change)
		if err != nil {
			t.Fatal(err)
		}
		answers = append(answers, applied)
	}
	if first := answers[0]; !first.Changed || first.Replaced == nil || first.Replaced.Speed != nil ||
		first.Replaced.Effort == nil || *first.Replaced.Effort != (OptionReplaced{From: "high", To: "low"}) {
		t.Fatalf("the first change answered %+v", first)
	}
	if second := answers[1]; !second.Changed || second.Replaced != nil {
		t.Fatalf("the second change answered %+v", second)
	}
}

func TestModelChangesAndSwitchesCarryWhatCoreTakes(t *testing.T) {
	core := &fakeCore{answers: map[string]string{
		"agentProviders.apply":      `{"changed":true}`,
		"agentProviders.showModels": `{"changed":true}`,
	}}
	client := NewClient(core)
	ctx := context.Background()
	const agent = "dev.lithe.test.agent/alpha"

	changes := []struct {
		change ProviderChange
		want   string
	}{
		{ProviderChange{Op: ProviderOpSetEffort, Effort: "high"}, `{"op":"setEffort","effort":"high"}`},
		{ProviderChange{Op: ProviderOpSetSpeed, Speed: "fast"}, `{"op":"setSpeed","speed":"fast"}`},
		{ProviderChange{Op: ProviderOpSetModel, Model: "model-b", Effort: "low", Speed: "standard"}, `{"op":"setModel","model":"model-b","effort":"low","speed":"standard"}`},
		{ProviderChange{Op: ProviderOpSetModel, Model: "model-b"}, `{"op":"setModel","model":"model-b"}`},
		{ProviderChange{Op: ProviderOpSetModel, Model: "model-b", ProviderID: "builtin"}, `{"op":"setModel","model":"model-b","providerId":"builtin"}`},
	}
	for i, tc := range changes {
		if _, err := client.ApplyProviders(ctx, agent, tc.change); err != nil {
			t.Fatal(err)
		}
		if want := `{"agent":"` + agent + `","change":` + tc.want + `}`; core.payloads[i] != want {
			t.Fatalf("apply payload = %s, want %s", core.payloads[i], want)
		}
	}

	shows := []struct {
		show, hide []string
		want       string
	}{
		{[]string{"model-a", "model-c"}, nil, `{"agent":"` + agent + `","show":["model-a","model-c"]}`},
		{nil, []string{"model-b"}, `{"agent":"` + agent + `","hide":["model-b"]}`},
		{[]string{"model-a"}, []string{"model-b"}, `{"agent":"` + agent + `","hide":["model-b"],"show":["model-a"]}`},
	}
	for i, tc := range shows {
		changed, err := client.ShowModels(ctx, agent, tc.show, tc.hide)
		if err != nil || !changed {
			t.Fatalf("showModels = %v, %v", changed, err)
		}
		if core.commands[len(changes)+i] != "agentProviders.showModels" || core.payloads[len(changes)+i] != tc.want {
			t.Fatalf("showModels sent %s %s, want %s", core.commands[len(changes)+i], core.payloads[len(changes)+i], tc.want)
		}
	}
}

// A text setting the user emptied still sends its value, while the changes that set no text leave
// the field out: Core takes value as required for setSetting, so a missing field is refused rather
// than read as an empty string, and the other changes have no such field at all.
func TestSetSettingSendsItsValueWhenEmptied(t *testing.T) {
	empty := ""
	encoded, err := json.Marshal(ProviderChange{Op: ProviderOpSetSetting, ID: "notes", Value: &empty})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"value":""`) {
		t.Fatalf("an emptied setting encoded as %s, want it to carry \"value\":\"\"", encoded)
	}

	value := "kept"
	filled, err := json.Marshal(ProviderChange{Op: ProviderOpSetSetting, ID: "notes", Value: &value})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(filled), `"value":"kept"`) {
		t.Fatalf("a setting with text encoded as %s", filled)
	}

	other, err := json.Marshal(ProviderChange{Op: ProviderOpSetModel, Model: "gpt-5"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(other), `"value"`) {
		t.Fatalf("a change that sets no text encoded as %s, want no value field", other)
	}
}
