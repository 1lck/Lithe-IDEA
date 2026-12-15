package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// probeFixture is the contract's fixture of presets, request headers and probes.
type probeFixture struct {
	View   json.RawMessage `json:"view"`
	Probes []struct {
		Command string `json:"command"`
		Request struct {
			Provider ProbeProvider `json:"provider"`
			Key      string        `json:"key"`
			Headers  *[]struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"headers"`
		} `json:"request"`
		View json.RawMessage `json:"view"`
	} `json:"probes"`
}

func readProbeFixture(t *testing.T) (probeFixture, []map[string]any) {
	t.Helper()
	data, err := os.ReadFile(contractfixture.Path("fixtures/agents/provider-probes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture probeFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Probes []struct {
			Request map[string]any `json:"request"`
		} `json:"probes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Probes) == 0 || len(raw.Probes) != len(fixture.Probes) {
		t.Fatal("the fixture has no probes")
	}
	requests := make([]map[string]any, len(raw.Probes))
	for i, probe := range raw.Probes {
		requests[i] = probe.Request
	}
	return fixture, requests
}

// The agent's entry of agentProviders.read decodes with what the plugin lists and declares: the
// presets with every field, the headers of a provider without a value, and the probes.
func TestProvidersViewDecodesPresetsHeadersAndProbes(t *testing.T) {
	fixture, _ := readProbeFixture(t)
	core := &fakeCore{answers: map[string]string{"agentProviders.read": `{"agents":[` + string(fixture.View) + `]}`}}
	view, err := NewClient(core).ReadProviders(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	agent := view.Agents[0]
	if !agent.EditsHeaders || !agent.CanProbe(ProbeFetchModels) || !agent.CanProbe(ProbeTestConnection) || agent.CanProbe("other") {
		t.Fatalf("the agent edits headers %v and probes %v", agent.EditsHeaders, agent.Probes)
	}
	wantPresets := []ProviderPreset{
		{ID: "vendor", Name: "Vendor", Description: "The models' own maker.", Kind: PresetVendor, BaseURL: "https://api.vendor.example.com/v1",
			Protocol: "responses", Wire: WireProtocolResponses, Model: "vendor-large", KeyVariable: "VENDOR_API_KEY", HeaderNames: []string{"X-Vendor-Project"},
			KeysURL: "https://vendor.example.com/keys"},
		{ID: "relay", Name: "Relay", Kind: PresetRelay, BaseURL: "https://relay.example.com/v1", Protocol: "chat", Wire: WireProtocolChatCompletions, KeyVariable: "RELAY_API_KEY"},
		{ID: "on-device", Name: "On-device server", Kind: PresetLocal, BaseURL: "http://127.0.0.1:11434/v1", Protocol: "chat", KeyOptional: true},
		{ID: "own", Name: "Your own endpoint", Protocol: "chat"},
	}
	if !reflect.DeepEqual(agent.Presets, wantPresets) {
		t.Fatalf("presets = %+v\nwant      %+v", agent.Presets, wantPresets)
	}
	var gateway ModelProvider
	for _, provider := range agent.Providers {
		if provider.ID == "gateway" {
			gateway = provider
		}
	}
	wantHeaders := []ProviderHeader{{Name: "X-Team", ValueSet: true}, {Name: "X-Region", Variable: "GATEWAY_REGION"}}
	if !reflect.DeepEqual(gateway.Headers, wantHeaders) || strings.Join(gateway.HeaderNames, ",") != "X-Team,X-Region" {
		t.Fatalf("gateway's headers = %+v, names %v", gateway.Headers, gateway.HeaderNames)
	}
}

// Each probe of the contract goes out as the contract writes its request, with the agent, and its
// answer decodes whole: a key and the headers only when the probe carries them.
func TestProbesSendTheContractsRequestsAndDecodeTheAnswers(t *testing.T) {
	const agent = "dev.lithe.test.agent/sample"
	fixture, requests := readProbeFixture(t)
	for i, probe := range fixture.Probes {
		answer := map[string]json.RawMessage{}
		if err := json.Unmarshal(probe.View, &answer); err != nil {
			t.Fatal(err)
		}
		answer["agent"] = json.RawMessage(`"` + agent + `"`)
		answered, _ := json.Marshal(answer)
		core := &fakeCore{answers: map[string]string{probe.Command: string(answered)}}
		client := NewClient(core)

		given := ProviderProbe{Provider: probe.Request.Provider, Key: probe.Request.Key}
		if probe.Request.Headers != nil {
			headers := []HeaderInput{}
			for _, header := range *probe.Request.Headers {
				headers = append(headers, HeaderInput{Name: header.Name, Value: header.Value})
			}
			given.Headers = &headers
		}
		call := client.TestProviderConnection
		if probe.Command == "agentProviders.fetchModels" {
			call = client.FetchProviderModels
		}
		got, err := call(context.Background(), agent, given)
		if err != nil {
			t.Fatal(err)
		}
		if len(core.commands) != 1 || core.commands[0] != probe.Command {
			t.Fatalf("probe %d ran %v, want %s", i, core.commands, probe.Command)
		}

		// The contract's request, with the agent the host adds. A header to keep is its name alone.
		want := requests[i]
		want["agent"] = agent
		if headers, ok := want["headers"].([]any); ok {
			for _, header := range headers {
				delete(header.(map[string]any), "valueSet")
			}
		}
		var sent map[string]any
		if err := json.Unmarshal([]byte(core.payloads[0]), &sent); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(sent, want) {
			t.Fatalf("probe %d sent a request that is not the contract's (fields %v, want %v)", i, keysOf(sent), keysOf(want))
		}

		var view ProbeAnswer
		if err := json.Unmarshal(probe.View, &view); err != nil {
			t.Fatal(err)
		}
		view.Agent = agent
		if !reflect.DeepEqual(got, view) || got.Result.Category == "" {
			t.Fatalf("probe %d answered %+v, want %+v", i, got, view)
		}
	}
}

func keysOf(m map[string]any) []string {
	keys := []string{}
	for key := range m {
		keys = append(keys, key)
	}
	return keys
}

// A key and a header value never reach a log through a formatting verb, whichever value carries
// them.
func TestProviderSecretsAreNotFormatted(t *testing.T) {
	headers := []HeaderInput{{Name: "X-Team", Value: "header-secret"}}
	probe := ProviderProbe{Provider: ProbeProvider{ID: "gateway"}, Key: "key-secret", Headers: &headers}
	change := ProviderChange{Op: ProviderOpUpdate, Provider: &ProviderInput{ID: "gateway"}, Key: "key-secret", Headers: &headers}
	for _, value := range []any{probe, &probe, change, &change, headers, headers[0], &headers[0]} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
			if text := fmt.Sprintf(verb, value); strings.Contains(text, "secret") {
				t.Errorf("%s of %T prints %q", verb, value, text)
			}
		}
	}
}
