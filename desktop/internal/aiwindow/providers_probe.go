package aiwindow

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// The provider dialog starts a new provider from a preset the agent's plugin lists, edits the
// request headers of a provider whose plugin saves them, and, when the user asks, has the plugin
// reach the provider to list its models or test the connection. Core keeps no preset, address or
// model of its own, and neither does the window: an agent whose plugin lists no presets or
// declares no probe shows none of this.

// The limits of a provider's request headers, as agentProviders.apply checks them.
const (
	maxProviderHeaders     = 64
	maxProviderHeaderValue = 8192
)

// probeTimeout bounds a probe: Core waits 30 seconds for the plugin, and the call has its own way
// to Core and back.
const probeTimeout = 40 * time.Second

// clientHeaders are the headers an HTTP client sets itself, which Core refuses as a provider's.
// Any other name of the provider ID rule (ASCII letters, digits, "-", "_" and ".", at most 128
// bytes) is a header name Core takes.
var clientHeaders = []string{
	"host", "connection", "content-length", "transfer-encoding", "proxy-authorization",
	"proxy-connection", "upgrade", "trailer", "te",
}

// The codes of a probe Core refused for a reason the dialog says in place, not over the page.
var probeCodes = []string{
	"agentProviders.unsupportedProbe", "agentProviders.invalidProbe", "agentProviders.invalidEndpoint",
	"agentProviders.invalidKey", "agentProviders.invalidHeaders", "agentProviders.unknownProvider",
	"agentProviders.noEndpoint", "agentProviders.unknownHeader", "agentProviders.probeFailed",
	"agentProviders.invalidProbeAnswer", "timeout",
}

// heldHeader is a request header the provider had when the dialog opened: whether the
// configuration holds a value for it, when the plugin says, and the environment variable the CLI
// reads the value from.
type heldHeader struct {
	valueSet bool
	variable string
}

// providerProbe is the latest probe of the provider dialog. The models it lists stay in the dialog
// and nowhere else: Core keeps none, and they are not the agent's listed models.
type providerProbe struct {
	seq int
	// running is the probe still running, empty when none is; kind is the probe the result or
	// the refusal is of.
	running, kind string
	result        *agents.ProbeResult
	models        []agents.ProbedModel
	// err is the code Core refused the probe with.
	err string
}

// presetOf is the preset of id among those the plugin of the dialog's agent lists.
func (m *Model) presetOf(agent, id string) (agents.ProviderPreset, bool) {
	owner, _ := m.providers.providersAgent(agent)
	for _, preset := range owner.Presets {
		if preset.ID == id {
			return preset, true
		}
	}
	return agents.ProviderPreset{}, false
}

// choosePreset starts the new provider of the dialog from the preset of id, or from nothing when
// id is empty. The preset fills the fields in; the user may change each before saving, and Core
// records no link between the provider and the preset. Its request headers are optional: one left
// without a value is not saved.
func (m *Model) choosePreset(id string) {
	d := &m.providers.edit
	if !d.open || d.editing != "" {
		return
	}
	d.choosing, d.preset, d.problem = false, "", ""
	d.id, d.name, d.baseURL, d.protocol, d.keyVariable, d.model = "", "", "", "", "", ""
	d.headers, d.optional = nil, nil
	preset, ok := m.presetOf(d.agent, id)
	if !ok {
		return
	}
	m.record("aiWindow.providers.preset")
	d.preset = preset.ID
	d.id, d.name, d.baseURL, d.protocol = preset.ID, preset.Name, preset.BaseURL, preset.Protocol
	if d.keptByLithe {
		// Lithe keeps the model with the provider, and the provider names no key variable.
		d.model = preset.Model
	} else {
		d.keyVariable = preset.KeyVariable
	}
	if d.editsHeaders {
		d.optional = map[string]bool{}
		for _, name := range preset.HeaderNames {
			d.headers = append(d.headers, variableDraft{name: name})
			d.optional[strings.ToLower(name)] = true
		}
	}
}

// choosePresets shows the presets again in place of the fields of a new provider.
func (m *Model) choosePresets() {
	d := &m.providers.edit
	if d.open && d.editing == "" {
		d.choosing, d.problem = true, ""
		d.probe = providerProbe{seq: d.probe.seq + 1}
	}
}

// readHeaders fills the dialog with the request headers of the provider it edits, names only: a
// value is never read.
func (d *providerDialog) readHeaders(provider agents.ModelProvider) {
	d.held = map[string]heldHeader{}
	if len(provider.Headers) > 0 {
		for _, header := range provider.Headers {
			d.headers = append(d.headers, variableDraft{name: header.Name})
			d.held[strings.ToLower(header.Name)] = heldHeader{valueSet: header.ValueSet, variable: header.Variable}
		}
		return
	}
	// A plugin that reports names only does not say which hold a value; the provider has them all.
	for _, name := range provider.HeaderNames {
		d.headers = append(d.headers, variableDraft{name: name})
		d.held[strings.ToLower(name)] = heldHeader{valueSet: true}
	}
}

// headerInputs are the dialog's request headers as a change or a probe gives them, whether they
// differ from the ones the provider had, and the i18n key of the first Core would refuse. A value
// typed replaces the header's; a header without one keeps the value the provider has for its
// name. A row left blank is dropped, and so is a preset's header left without a value.
func (d *providerDialog) headerInputs() (headers []agents.HeaderInput, changed bool, problem string) {
	headers = []agents.HeaderInput{}
	seen := map[string]bool{}
	for _, draft := range d.headers {
		name := strings.TrimSpace(draft.name)
		if name == "" && draft.value == "" {
			continue
		}
		key := strings.ToLower(name)
		if !isProviderID(name) || slices.Contains(clientHeaders, key) {
			return nil, false, "desktop.aiWindow.providers.problem.headerName"
		}
		if seen[key] {
			return nil, false, "desktop.aiWindow.providers.problem.headerTaken"
		}
		_, held := d.held[key]
		if draft.value == "" && !held {
			if d.optional[key] {
				continue
			}
			return nil, false, "desktop.aiWindow.providers.problem.headerValueRequired"
		}
		if len(draft.value) > maxProviderHeaderValue || strings.IndexFunc(draft.value, unicode.IsControl) >= 0 {
			return nil, false, "desktop.aiWindow.providers.problem.headerValue"
		}
		seen[key] = true
		headers = append(headers, agents.HeaderInput{Name: name, Value: draft.value})
		changed = changed || draft.value != ""
	}
	if len(headers) > maxProviderHeaders {
		return nil, false, "desktop.aiWindow.providers.problem.headers"
	}
	if len(seen) != len(d.held) {
		changed = true
	}
	return headers, changed, ""
}

// forget drops what the user typed of secrets in the dialog, the key and the headers' values, and
// a probe's answer with them.
func (d *providerDialog) forget() {
	d.forgetKey()
	for i := range d.headers {
		d.headers[i].value = ""
	}
	if d.probe.running != "" || d.probe.result != nil || d.probe.err != "" {
		d.probe = providerProbe{seq: d.probe.seq + 1}
	}
}

// probed is the provider the dialog holds as a probe reaches it: the one it edits by its ID with
// the fields as the dialog has them, or the new one by its fields; the key typed, and the headers
// when the dialog changed them. It also gives the i18n key of the first field Core would refuse.
func (d *providerDialog) probed() (agents.ProviderProbe, string) {
	provider := agents.ProbeProvider{
		ID: strings.TrimSpace(d.id), BaseURL: strings.TrimSpace(d.baseURL), Protocol: strings.TrimSpace(d.protocol),
	}
	if d.editing != "" {
		provider.ID = d.editing
	}
	if d.keptByLithe {
		provider.Model = strings.TrimSpace(d.model)
	} else {
		provider.KeyVariable = strings.TrimSpace(d.keyVariable)
	}
	probe := agents.ProviderProbe{Provider: provider, Key: strings.TrimSpace(d.key)}
	switch {
	case provider.ID != "" && !isProviderID(provider.ID):
		return probe, "desktop.aiWindow.providers.problem.id"
	case provider.BaseURL == "" && d.editing == "":
		return probe, "desktop.aiWindow.providers.problem.baseUrlRequired"
	case provider.BaseURL != "" && !isEndpoint(provider.BaseURL):
		return probe, "desktop.aiWindow.providers.problem.baseUrl"
	case provider.Protocol != "" && !isProtocol(provider.Protocol):
		return probe, "desktop.aiWindow.providers.problem.protocol"
	case provider.Model != "" && !isValueName(provider.Model):
		return probe, "desktop.aiWindow.providers.problem.model"
	case !isKey(probe.Key):
		return probe, "desktop.aiWindow.providers.problem.key"
	case provider.KeyVariable != "" && !isVariableName(provider.KeyVariable):
		return probe, "desktop.aiWindow.providers.problem.keyVariable"
	}
	if d.editsHeaders {
		headers, changed, problem := d.headerInputs()
		if problem != "" {
			return probe, problem
		}
		if changed {
			probe.Headers = &headers
		}
	}
	return probe, ""
}

// probeProvider has the agent's plugin reach the provider of the dialog: kind lists the models it
// serves or tests the connection. It is one request, made because the user asked; nothing is
// saved, and the answer stays in the dialog. A dialog closed or a probe started after it drops the
// answer.
func (m *Model) probeProvider(kind string) {
	d := &m.providers.edit
	if !d.open || d.probe.running != "" {
		return
	}
	probe, problem := d.probed()
	if d.problem = problem; problem != "" {
		return
	}
	d.probe.seq++
	mine, agent := d.probe.seq, d.agent
	d.probe = providerProbe{seq: mine, running: kind, kind: kind}
	operation := "agentProviders." + kind
	parent, source := userAction(m.ctx, operation), m.opts.Source
	m.record("aiWindow.providers." + kind)
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, probeTimeout)
		answer, err := runProbe(ctx, source, kind, agent, probe)
		cancel()
		m.post(func() {
			if !d.open || d.probe.seq != mine {
				return
			}
			d.probe.running = ""
			if err != nil {
				if !slices.Contains(probeCodes, errorCode(err)) {
					m.failed(operation, err)
				}
				d.probe.err = errorCode(err)
				return
			}
			result := answer.Result
			d.probe.result, d.probe.models = &result, answer.Models
		})
	})
}

// runProbe makes the probe of kind.
func runProbe(ctx context.Context, source Source, kind, agent string, probe agents.ProviderProbe) (agents.ProbeAnswer, error) {
	if kind == agents.ProbeFetchModels {
		return source.FetchProviderModels(ctx, agent, probe)
	}
	return source.TestProviderConnection(ctx, agent, probe)
}

// testItem names the connection test of the provider of agent whose ID is id among those running.
func testItem(agent, id string) string { return providerItem(agent, id) + "\x00test" }

// testProvider tests the connection of a provider the agent has, as its configuration holds it,
// and says how it went in a toast. Nothing is changed and nothing is read again.
func (m *Model) testProvider(agent, id, name string) {
	p := &m.providers
	item := testItem(agent, id)
	if p.testing[item] {
		return
	}
	if p.testing == nil {
		p.testing = map[string]bool{}
	}
	p.testing[item] = true
	const operation = "agentProviders.testConnection"
	parent, source := userAction(m.ctx, operation), m.opts.Source
	m.record("aiWindow.providers.testConnection")
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, probeTimeout)
		answer, err := source.TestProviderConnection(ctx, agent, agents.ProviderProbe{Provider: agents.ProbeProvider{ID: id}})
		cancel()
		m.post(func() {
			delete(p.testing, item)
			lang := m.lang()
			title := i18n.SharedFormat(lang, "desktop.aiWindow.providers.probe.tested", map[string]string{"name": name})
			if err != nil {
				if !slices.Contains(probeCodes, errorCode(err)) {
					m.failed(operation, err)
				}
				m.toaster.Show(title, failureTextIn(lang, errorCode(err)), ui.ToastError)
				return
			}
			kind := ui.ToastError
			if answer.Result.Category == agents.ProbeOK {
				kind = ui.ToastSuccess
			}
			m.toaster.Show(title, probeResultText(lang, answer.Result), kind)
		})
	})
}

// probeResultText says how a probe went: the host's own message for the result's category, then
// the HTTP status, the provider's error code and the time it took, those the result has. No text
// of the provider's is shown: a server's message may quote a key.
func probeResultText(lang i18n.Language, result agents.ProbeResult) string {
	parts := []string{probeCategoryText(lang, result.Category)}
	if result.Status != 0 {
		parts = append(parts, i18n.SharedFormat(lang, "desktop.aiWindow.providers.probe.status", map[string]string{"status": strconv.Itoa(result.Status)}))
	}
	if result.Code != "" {
		parts = append(parts, result.Code)
	}
	if result.DurationMs > 0 {
		parts = append(parts, i18n.SharedFormat(lang, "desktop.aiWindow.providers.probe.duration", map[string]string{"ms": strconv.FormatInt(result.DurationMs, 10)}))
	}
	return strings.Join(parts, " · ")
}

// probeCategoryText is the host's message for a category of a probe's result.
func probeCategoryText(lang i18n.Language, category string) string {
	switch category {
	case agents.ProbeOK:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.ok")
	case agents.ProbeUnauthorized:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.unauthorized")
	case agents.ProbeNotFound:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.notFound")
	case agents.ProbeRateLimited:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.rateLimited")
	case agents.ProbeRequestRejected:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.requestRejected")
	case agents.ProbeServerError:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.serverError")
	case agents.ProbeRedirected:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.redirected")
	case agents.ProbeInvalidResponse:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.invalidResponse")
	case agents.ProbeResponseTooLarge:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.responseTooLarge")
	case agents.ProbeTimeout:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.timeout")
	case agents.ProbeDNSFailed:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.dnsFailed")
	case agents.ProbeConnectFailed:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.connectFailed")
	case agents.ProbeTLSFailed:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.tlsFailed")
	case agents.ProbeNoKey:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.noKey")
	case agents.ProbeUnsupported:
		return i18n.Shared(lang, "desktop.aiWindow.providers.probe.result.unsupported")
	}
	return i18n.SharedFormat(lang, "desktop.aiWindow.providers.probe.result.other", map[string]string{"category": category})
}
