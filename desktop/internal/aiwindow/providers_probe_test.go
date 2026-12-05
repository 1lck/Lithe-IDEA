package aiwindow

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// lastProviderChange is the latest agentProviders.apply the window made.
func lastProviderChange(t *testing.T, source *fakeSource) appliedProviderChange {
	t.Helper()
	source.mu.Lock()
	defer source.mu.Unlock()
	if len(source.providerChanges) == 0 {
		t.Fatal("the window made no provider change")
	}
	return source.providerChanges[len(source.providerChanges)-1]
}

// A new provider starts from the presets the plugin lists. A preset fills the fields in, the user
// may change each, and what is saved is the provider with the key and the headers typed: a header
// the preset offered and the user left without a value is not saved.
func TestProviderDialogStartsFromAPreset(t *testing.T) {
	source := newFakeSource()
	probingProviders(source)
	m, log := startedModel(t, source, PageProviders)

	m.openProvider(alphaKey, "")
	d := &m.providers.edit
	if !d.choosing || !d.editsHeaders {
		t.Fatalf("a new provider of an agent with presets opened on %+v", *d)
	}
	m.saveProvider()
	wantProviderChanges(t, source)

	m.choosePreset("vendor")
	if d.choosing || d.preset != "vendor" || d.id != "vendor" || d.name != "Vendor" || d.baseURL != "https://api.vendor.example.test/v1" ||
		d.protocol != "responses" || d.keyVariable != "VENDOR_API_KEY" || d.model != "" ||
		len(d.headers) != 1 || d.headers[0].name != "X-Vendor-Project" || d.headers[0].value != "" {
		t.Fatalf("the preset filled %+v", *d)
	}

	// Back to the presets and on to another: nothing of the first one stays.
	m.choosePresets()
	if !d.choosing {
		t.Fatal("the way back did not show the presets")
	}
	m.choosePreset("on-device")
	if d.id != "on-device" || d.keyVariable != "" || len(d.headers) != 0 {
		t.Fatalf("a second preset left %+v", *d)
	}
	m.choosePresets()
	m.choosePreset("")
	if d.choosing || d.preset != "" || d.id != "" || d.baseURL != "" {
		t.Fatalf("a provider of the user's own started from %+v", *d)
	}

	m.choosePresets()
	m.choosePreset("vendor")
	d.id, d.key = "my-vendor", "typed-key"
	m.saveProvider()
	settle(t, m)
	if d.open || d.key != "" {
		t.Fatalf("saving left the dialog open %v, a key kept %v", d.open, d.key != "")
	}
	got := lastProviderChange(t, source)
	want := agents.ProviderChange{Op: agents.ProviderOpAdd, Key: "typed-key", Provider: &agents.ProviderInput{
		ID: "my-vendor", Name: "Vendor", BaseURL: "https://api.vendor.example.test/v1", Protocol: "responses", KeyVariable: "VENDOR_API_KEY",
	}}
	if got.agent != alphaKey || !reflect.DeepEqual(got.change, want) {
		t.Fatalf("saved %+v with headers %v, want %+v with none", got.change, got.change.Headers != nil, want)
	}
	wantActionsInclude(t, log, "aiWindow.providers.preset", "aiWindow.providers.addProvider")

	// With a value the preset's header is saved with the provider.
	m.openProvider(alphaKey, "")
	m.choosePreset("vendor")
	d.id, d.headers[0].value = "vendor-two", "typed-project"
	m.saveProvider()
	settle(t, m)
	got = lastProviderChange(t, source)
	if got.change.Headers == nil || !reflect.DeepEqual(*got.change.Headers, []agents.HeaderInput{{Name: "X-Vendor-Project", Value: "typed-project"}}) {
		t.Fatalf("the header typed was saved as %v", got.change.Headers)
	}
	if d.headers[0].value != "" {
		t.Fatal("the dialog kept a header value after saving")
	}

	// Lithe keeps Beta's list: the preset gives the model, no key variable, and no headers.
	m.openProvider(betaKey, "")
	if !d.choosing || d.editsHeaders {
		t.Fatalf("Beta's new provider opened on %+v", *d)
	}
	m.choosePreset("hub")
	if d.model != "hub-default" || d.keyVariable != "" || len(d.headers) != 0 {
		t.Fatalf("Beta's preset filled %+v", *d)
	}
}

// An agent whose plugin lists no presets, saves no headers and declares no probe shows none of it.
func TestProviderDialogWithoutPresetsHeadersOrProbes(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageProviders)
	m.openProvider(alphaKey, "")
	d := &m.providers.edit
	if d.choosing || d.editsHeaders {
		t.Fatalf("a plain agent's dialog opened on %+v", *d)
	}
	m.openProvider(alphaKey, "test-provider")
	if d.editsHeaders || len(d.headers) != 0 {
		t.Fatalf("the headers of a provider whose plugin does not save them are edited: %+v", d.headers)
	}
	d.name = "Renamed"
	m.saveProvider()
	settle(t, m)
	if got := lastProviderChange(t, source); got.change.Headers != nil {
		t.Fatalf("a change of a plain agent carries headers %v", got.change.Headers)
	}
	owner, _ := m.providers.providersAgent(alphaKey)
	if owner.CanProbe(agents.ProbeFetchModels) || owner.CanProbe(agents.ProbeTestConnection) {
		t.Fatal("a plugin that declares no probe can probe")
	}
}

// The headers of a provider are edited by name: untouched, a change carries none and the plugin
// keeps them; a value typed, a line removed or a header added sends them all, a value only where
// one was typed.
func TestProviderDialogEditsTheRequestHeaders(t *testing.T) {
	source := newFakeSource()
	probingProviders(source)
	m, _ := startedModel(t, source, PageProviders)
	d := &m.providers.edit

	m.openProvider(alphaKey, "test-provider")
	if len(d.headers) != 2 || d.headers[0].name != "X-Team" || d.headers[1].name != "X-Region" ||
		d.held["x-team"] != (heldHeader{valueSet: true}) || d.held["x-region"] != (heldHeader{variable: "TEST_PROVIDER_REGION"}) {
		t.Fatalf("the dialog read the headers as %+v, held %+v", d.headers, d.held)
	}
	d.name = "Test Provider 2"
	m.saveProvider()
	settle(t, m)
	if got := lastProviderChange(t, source); got.change.Headers != nil || got.change.Provider.Name != "Test Provider 2" {
		t.Fatalf("an edit that left the headers alone sent %+v with headers %v", got.change, got.change.Headers)
	}

	for _, test := range []struct {
		name   string
		change func()
		want   []agents.HeaderInput
	}{
		{"a value typed", func() { d.headers[0].value = "typed-team" },
			[]agents.HeaderInput{{Name: "X-Team", Value: "typed-team"}, {Name: "X-Region"}}},
		{"a line removed", func() { d.headers = d.headers[:1] }, []agents.HeaderInput{{Name: "X-Team"}}},
		{"every line removed", func() { d.headers = nil }, []agents.HeaderInput{}},
		{"a header added", func() {
			d.headers = append(d.headers, variableDraft{name: " X-New ", value: "typed-new"}, variableDraft{})
		},
			[]agents.HeaderInput{{Name: "X-Team"}, {Name: "X-Region"}, {Name: "X-New", Value: "typed-new"}}},
		// The name of a held header in another case still keeps its value.
		{"a name in another case", func() { d.headers[0].name = "x-team"; d.headers = d.headers[:1] }, []agents.HeaderInput{{Name: "x-team"}}},
		// Core's header names take dots, as its provider IDs do.
		{"a name with dots", func() { d.headers = append(d.headers[:0], variableDraft{name: "X-Org.Id", value: "typed-org"}) },
			[]agents.HeaderInput{{Name: "X-Org.Id", Value: "typed-org"}}},
	} {
		m.openProvider(alphaKey, "test-provider")
		test.change()
		m.saveProvider()
		settle(t, m)
		got := lastProviderChange(t, source)
		if d.problem != "" || got.change.Headers == nil || !reflect.DeepEqual(*got.change.Headers, test.want) {
			t.Fatalf("%s: problem %q, sent %v, want %v", test.name, d.problem, got.change.Headers, test.want)
		}
		// reflect.DeepEqual sees the values; the names alone would not tell a value was sent.
		for i, header := range *got.change.Headers {
			if header.Value != test.want[i].Value {
				t.Fatalf("%s: header %s carries the wrong value", test.name, header.Name)
			}
		}
	}

	changes := len(source.providerChanges)
	for _, test := range []struct {
		name, value, problem string
	}{
		{"bad name", "v", "desktop.aiWindow.providers.problem.headerName"},
		{"X:Colon", "v", "desktop.aiWindow.providers.problem.headerName"},
		{strings.Repeat("h", 129), "v", "desktop.aiWindow.providers.problem.headerName"},
		{"", "v", "desktop.aiWindow.providers.problem.headerName"},
		{"Host", "v", "desktop.aiWindow.providers.problem.headerName"},
		{"content-length", "v", "desktop.aiWindow.providers.problem.headerName"},
		{"x-TEAM", "v", "desktop.aiWindow.providers.problem.headerTaken"},
		{"X-New", "", "desktop.aiWindow.providers.problem.headerValueRequired"},
		{"X-New", "two\nlines", "desktop.aiWindow.providers.problem.headerValue"},
		{"X-New", strings.Repeat("v", maxProviderHeaderValue+1), "desktop.aiWindow.providers.problem.headerValue"},
	} {
		m.openProvider(alphaKey, "test-provider")
		d.headers = append(d.headers, variableDraft{name: test.name, value: test.value})
		m.saveProvider()
		if d.problem != test.problem || !d.open {
			t.Fatalf("header %q: problem %q, open %v, want %q", test.name, d.problem, d.open, test.problem)
		}
	}
	m.openProvider(alphaKey, "test-provider")
	for i := range maxProviderHeaders {
		d.headers = append(d.headers, variableDraft{name: fmt.Sprintf("X-More-%d", i), value: "v"})
	}
	m.saveProvider()
	if d.problem != "desktop.aiWindow.providers.problem.headers" {
		t.Fatalf("%d headers gave %q", len(d.headers), d.problem)
	}
	if len(source.providerChanges) != changes {
		t.Fatal("a header Core would refuse was sent")
	}
	if !headerValueOK(strings.Repeat("v", maxProviderHeaderValue)) {
		t.Fatal("a value of the largest size is refused")
	}
}

// headerValueOK says a new header with value passes the dialog's check.
func headerValueOK(value string) bool {
	d := providerDialog{editsHeaders: true, headers: []variableDraft{{name: "X-New", value: value}}}
	_, _, problem := d.headerInputs()
	return problem == ""
}

// A probe sends the provider as the dialog has it, the key typed and the headers when they
// changed; the result and the models stay in the dialog. Lithe keeps Beta's list, so a model of
// the list fills in the model field.
func TestProviderDialogProbesTheProvider(t *testing.T) {
	source := newFakeSource()
	probingProviders(source)
	m, log := startedModel(t, source, PageProviders)
	d := &m.providers.edit

	// A field Core would refuse is said in the dialog and nothing is sent.
	m.openProvider(alphaKey, "")
	m.choosePreset("vendor")
	d.baseURL = "ftp://example.test"
	m.probeProvider(agents.ProbeTestConnection)
	if d.problem != "desktop.aiWindow.providers.problem.baseUrl" || len(source.probeCalls()) != 0 {
		t.Fatalf("a bad address gave %q and %d probes", d.problem, len(source.probeCalls()))
	}

	d.baseURL, d.key, d.headers[0].value = "https://api.vendor.example.test/v1", " typed-key ", "typed-project"
	m.probeProvider(agents.ProbeFetchModels)
	if d.probe.running != agents.ProbeFetchModels {
		t.Fatalf("a probe started left running %q", d.probe.running)
	}
	settle(t, m)
	calls := source.probeCalls()
	want := agents.ProviderProbe{
		Provider: agents.ProbeProvider{ID: "vendor", BaseURL: "https://api.vendor.example.test/v1", Protocol: "responses", KeyVariable: "VENDOR_API_KEY"},
		Key:      "typed-key", Headers: &[]agents.HeaderInput{{Name: "X-Vendor-Project", Value: "typed-project"}},
	}
	if len(calls) != 1 || calls[0].kind != agents.ProbeFetchModels || calls[0].agent != alphaKey || !reflect.DeepEqual(calls[0].probe, want) {
		t.Fatalf("probes = %d, the first of kind %q for %q", len(calls), calls[0].kind, calls[0].agent)
	}
	if d.probe.running != "" || d.probe.result == nil || d.probe.result.Category != agents.ProbeOK || len(d.probe.models) != 3 || d.problem != "" {
		t.Fatalf("the probe left %+v", d.probe)
	}
	if d.key != " typed-key " || !d.open {
		t.Fatal("a probe dropped the key typed or closed the dialog")
	}
	wantProviderChanges(t, source)
	wantActionsInclude(t, log, "aiWindow.providers.fetchModels")

	// A connection test answers no models, and a failed connection is a result.
	source.answerProbes(agents.ProbeAnswer{Result: agents.ProbeResult{Category: agents.ProbeUnauthorized, Status: 401, Code: "invalid_api_key", DurationMs: 95}})
	m.probeProvider(agents.ProbeTestConnection)
	settle(t, m)
	if d.probe.result == nil || d.probe.result.Category != agents.ProbeUnauthorized || len(d.probe.models) != 0 || d.probe.kind != agents.ProbeTestConnection {
		t.Fatalf("the test left %+v", d.probe)
	}
	if text := probeResultText(i18n.English, *d.probe.result); text != "The key was refused or has no access · HTTP 401 · invalid_api_key · 95 ms" {
		t.Fatalf("the result reads %q", text)
	}

	// A provider the agent has is probed by its ID with the dialog's fields; untouched headers are
	// left to the plugin.
	m.openProvider(alphaKey, "test-provider")
	if d.probe.result != nil || d.probe.running != "" {
		t.Fatalf("another dialog opened on the probe of the one before: %+v", d.probe)
	}
	m.probeProvider(agents.ProbeTestConnection)
	settle(t, m)
	calls = source.probeCalls()
	last := calls[len(calls)-1].probe
	if last.Provider.ID != "test-provider" || last.Provider.BaseURL != "https://gateway.example.test/v1" || last.Key != "" || last.Headers != nil {
		t.Fatalf("the probe of a provider the agent has names %v with a key %v and headers %v", last, last.Key != "", last.Headers != nil)
	}

	// Beta: the model goes with the probe, and a model listed is one click from the field.
	source.answerProbes(agents.ProbeAnswer{Result: agents.ProbeResult{Category: agents.ProbeOK, Status: 200},
		Models: []agents.ProbedModel{{ID: "test-model-large"}}})
	m.openProvider(betaKey, "")
	m.choosePreset("hub")
	m.probeProvider(agents.ProbeFetchModels)
	settle(t, m)
	calls = source.probeCalls()
	last = calls[len(calls)-1].probe
	if last.Provider.Model != "hub-default" || last.Provider.KeyVariable != "" || last.Headers != nil || len(d.probe.models) != 1 {
		t.Fatalf("Beta's probe carried the model %q, and found %d models", last.Provider.Model, len(d.probe.models))
	}
}

// The answer of a probe belongs to the dialog that asked: closed, or opened again, it is dropped.
// A refusal of Core is said in the dialog by its code, and closing forgets what was typed.
func TestProviderProbeAnswersOnlyTheDialogThatAsked(t *testing.T) {
	source := newFakeSource()
	probingProviders(source)
	m, _ := startedModel(t, source, PageProviders)
	d := &m.providers.edit

	gate := make(chan struct{})
	source.mu.Lock()
	source.hold["FetchProviderModels"] = gate
	source.mu.Unlock()
	m.openProvider(alphaKey, "test-provider")
	m.probeProvider(agents.ProbeFetchModels)
	// A second click while one runs asks nothing.
	m.probeProvider(agents.ProbeTestConnection)
	d.open = false
	d.forget()
	m.openProvider(alphaKey, "test-provider")
	close(gate)
	settle(t, m)
	if calls := source.probeCalls(); len(calls) != 1 {
		t.Fatalf("%d probes, want the one", len(calls))
	}
	if d.probe.running != "" || d.probe.result != nil || d.probe.models != nil || d.probe.err != "" {
		t.Fatalf("the answer of a dialog closed reached the next one: %+v", d.probe)
	}

	source.fail["TestProviderConnection"] = refusal("agentProviders.noEndpoint")
	d.key, d.headers[0].value = "typed-key", "typed-team"
	m.probeProvider(agents.ProbeTestConnection)
	settle(t, m)
	if d.probe.err != "agentProviders.noEndpoint" || d.probe.result != nil || m.providers.notice != "" {
		t.Fatalf("a refusal left %+v, notice %q", d.probe, m.providers.notice)
	}
	if text := failureTextIn(i18n.English, d.probe.err); text != "This provider has no endpoint to reach." {
		t.Fatalf("the refusal reads %q", text)
	}
	d.open = false
	d.forget()
	if d.key != "" || d.headers[0].value != "" || d.probe.err != "" {
		t.Fatal("a dialog closed kept the key, a header value or the probe")
	}
}

// The test of a provider's row probes it by its ID alone and says the result in a toast; nothing
// is changed, and a second click while it runs asks nothing.
func TestProviderRowTestsTheConnection(t *testing.T) {
	source := newFakeSource()
	probingProviders(source)
	m, log := startedModel(t, source, PageProviders)
	reads := source.providerReads

	gate := make(chan struct{})
	source.mu.Lock()
	source.hold["TestProviderConnection"] = gate
	source.mu.Unlock()
	m.testProvider(alphaKey, "relay", "Relay")
	m.testProvider(alphaKey, "relay", "Relay")
	if !m.providers.testing[testItem(alphaKey, "relay")] {
		t.Fatal("a test started is not marked running")
	}
	close(gate)
	settle(t, m)
	calls := source.probeCalls()
	if len(calls) != 1 || calls[0].kind != agents.ProbeTestConnection || calls[0].agent != alphaKey ||
		!reflect.DeepEqual(calls[0].probe, agents.ProviderProbe{Provider: agents.ProbeProvider{ID: "relay"}}) {
		t.Fatalf("%d probes from the row", len(calls))
	}
	if m.providers.testing[testItem(alphaKey, "relay")] || m.toaster.Len() != 1 || source.providerReads != reads {
		t.Fatalf("after the test: running %v, %d toasts, %d reads", m.providers.testing[testItem(alphaKey, "relay")], m.toaster.Len(), source.providerReads-reads)
	}
	wantProviderChanges(t, source)
	wantActions(t, log, "aiWindow.providers.testConnection")

	source.fail["TestProviderConnection"] = refusal("agentProviders.probeFailed")
	m.testProvider(alphaKey, "relay", "Relay")
	settle(t, m)
	if m.toaster.Len() != 2 || m.providers.notice != "" || len(m.providers.testing) != 0 {
		t.Fatalf("a refused test left %d toasts, notice %q", m.toaster.Len(), m.providers.notice)
	}
}

// Every category of a result has words of the host's own in both languages, and an unknown one is
// named as it is; no text of the provider's is part of them.
func TestProbeResultTextCoversEveryCategory(t *testing.T) {
	categories := []string{
		agents.ProbeOK, agents.ProbeUnauthorized, agents.ProbeNotFound, agents.ProbeRateLimited, agents.ProbeRequestRejected,
		agents.ProbeServerError, agents.ProbeRedirected, agents.ProbeInvalidResponse, agents.ProbeResponseTooLarge, agents.ProbeTimeout,
		agents.ProbeDNSFailed, agents.ProbeConnectFailed, agents.ProbeTLSFailed, agents.ProbeNoKey, agents.ProbeUnsupported,
	}
	for _, lang := range []i18n.Language{i18n.English, i18n.Chinese} {
		seen := map[string]string{}
		for _, category := range categories {
			text := probeCategoryText(lang, category)
			if text == "" || strings.Contains(text, category) && category != agents.ProbeOK || seen[text] != "" {
				t.Errorf("%s reads %q, as %s does or as no message", category, text, seen[text])
			}
			seen[text] = category
		}
		if text := probeCategoryText(lang, "somethingNew"); !strings.Contains(text, "somethingNew") {
			t.Errorf("an unknown category reads %q", text)
		}
	}
	if text := probeResultText(i18n.English, agents.ProbeResult{Category: agents.ProbeNoKey}); strings.Contains(text, "·") {
		t.Errorf("a result with nothing sent reads %q", text)
	}
	for _, code := range probeCodes {
		if code == "timeout" {
			continue
		}
		if text := failureTextIn(i18n.English, code); text == "" || strings.Contains(text, code) {
			t.Errorf("the refusal %s has no message of its own: %q", code, text)
		}
	}
}

// The preset list files presets under headings only when one of them is of a kind the window
// knows; presets of no kind, such as one for each protocol, are one list without a lone "Other".
func TestPresetHeadings(t *testing.T) {
	if presetHeadings(protocolPresets) {
		t.Fatal("protocol presets got headings")
	}
	if presetHeadings(nil) {
		t.Fatal("no presets got headings")
	}
	mixed := append(slices.Clone(protocolPresets), agents.ProviderPreset{ID: "server", Name: "Server", Kind: agents.PresetLocal})
	if !presetHeadings(mixed) {
		t.Fatal("a preset of a known kind got no heading")
	}
	if presetHeadings([]agents.ProviderPreset{{ID: "odd", Name: "Odd", Kind: "elsewhere"}}) {
		t.Fatal("a kind the window does not know got a heading")
	}
}
