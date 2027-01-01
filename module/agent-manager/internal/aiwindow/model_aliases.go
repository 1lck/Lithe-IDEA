package aiwindow

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

const (
	// maxAutoDetectProviders bounds how many global providers auto-detection queries on one click.
	maxAutoDetectProviders = 4
	// maxCatalogPickerRows bounds how many catalog rows the mapping picker renders at once.
	maxCatalogPickerRows = 120
)

// Probe hooks replaced in unit tests for deterministic offline verification.
var (
	fetchProviderModelsFn = ai.FetchProviderModels
	probeServedModelFn    = ai.ProbeServedModel
)

// aliasEdit is one requested-to-official model mapping being edited in the dialog.
type aliasEdit struct {
	requested string
	target    string
	added     bool
}

func (e *aliasEdit) requestedValid() bool {
	s := strings.TrimSpace(e.requested)
	return s != "" && len(s) <= maxModelNameBytes
}

func (e *aliasEdit) targetValid() bool {
	from := strings.TrimSpace(e.requested)
	to := strings.TrimSpace(e.target)
	return to != "" && len(to) <= maxModelNameBytes && !strings.EqualFold(from, to)
}

func (e *aliasEdit) valid() bool {
	return e.requestedValid() && e.targetValid()
}

// rebuildCatalog indexes the official models.dev catalog kept on pricing settings.
func (p *pricingModel) rebuildCatalog() {
	if len(p.settings.Catalog) == 0 {
		p.catalog = nil
		return
	}
	p.catalog = sessions.NewModelCatalog(p.settings.Catalog)
}

// displayModel formats an actual/served model using either its official display name from
// models.dev or its canonical standard ID when the user switched to standard ID mode.
func (m *Model) displayModel(model string) string {
	if model == "" {
		return ""
	}
	if m.pricing.catalog != nil {
		return m.pricing.catalog.Format(model, m.usage.showModelID)
	}
	return model
}

// displayModel is the window shorthand for formatting an actual model name.
func (w *window) displayModel(model string) string {
	return w.model.displayModel(model)
}

// setShowModelID toggles between official display names and canonical standard IDs.
func (m *Model) setShowModelID(showID bool) {
	if m.usage.showModelID == showID {
		return
	}
	m.usage.showModelID = showID
	m.usage.overview.version++
}

// aliasTarget returns the configured target model ID for requested, if any.
func (p *pricingModel) aliasTarget(requested string) (string, bool) {
	for _, a := range p.settings.ModelAliases {
		if strings.EqualFold(a.Requested, requested) {
			return a.Model, true
		}
	}
	return "", false
}

// unmappedModels returns models observed in the dialog's agent usage that are neither recognized
// by models.dev nor already mapped by the user.
func (m *Model) unmappedModels() []string {
	d := &m.pricing.prices
	var out []string
	for _, s := range d.models {
		name := strings.TrimSpace(s.Key.Model)
		if name == "" || slices.Contains(out, name) {
			continue
		}
		if _, mapped := m.pricing.aliasTarget(name); mapped {
			continue
		}
		if m.pricing.catalog != nil {
			if _, ok := m.pricing.catalog.Resolve(name); ok {
				continue
			}
		}
		out = append(out, name)
	}
	return out
}

// editAlias opens the mapping form for requested (or an empty form when requested == "").
func (m *Model) editAlias(requested string) {
	d := &m.pricing.prices
	if d.saving {
		return
	}
	edit := &aliasEdit{requested: requested, added: requested == ""}
	if target, ok := m.pricing.aliasTarget(requested); ok {
		edit.target = target
	}
	d.tab = pricesTabAliases
	d.edit = nil
	d.aliasEdit = edit
	d.err = ""
}

// setPricesTab switches between the Prices and Model Mapping tabs in the dialog.
func (m *Model) setPricesTab(tab pricesTab) {
	d := &m.pricing.prices
	if d.saving {
		return
	}
	d.tab = tab
	d.edit = nil
	d.aliasEdit = nil
	d.err = ""
}

// saveAlias saves the active model mapping edit.
func (m *Model) saveAlias() {
	d := &m.pricing.prices
	if d.saving || d.aliasEdit == nil || !d.aliasEdit.valid() {
		return
	}
	from := strings.TrimSpace(d.aliasEdit.requested)
	to := strings.TrimSpace(d.aliasEdit.target)
	if m.pricing.catalog != nil {
		if info, ok := m.pricing.catalog.Resolve(to); ok {
			to = info.ID
		}
	}
	m.applyModelAlias(from, to, false)
}

// removeAlias deletes the mapping for requested.
func (m *Model) removeAlias(requested string) {
	if m.pricing.prices.saving {
		return
	}
	m.applyModelAlias(requested, "", false)
}

func (m *Model) applyModelAlias(requested, target string, detected bool) {
	d := &m.pricing.prices
	d.saving, d.err = true, ""
	parent, source := userAction(m.ctx, "agentUsage.setModelAlias"), m.opts.Source
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		err := source.SetModelAlias(ctx, requested, target)
		cancel()
		m.post(func() {
			d.saving = false
			if err != nil {
				m.failed("agentUsage.setModelAlias", err)
				if d.open {
					d.err = errorCode(err)
				} else {
					m.toaster.Show(i18n.Shared(m.lang(), "desktop.aiWindow.usage.aliasFailed"), failureTextIn(m.lang(), errorCode(err)), ui.ToastError)
				}
				return
			}
			m.updateLocalAliases(requested, target)
			d.aliasEdit, d.err = nil, ""
			m.usage.filter.models = nil
			m.recordsForgotten()
			m.loadOptions()
			if d.open && d.agent != "" {
				m.choosePricesAgent(d.agent)
			}
			shown := m.displayModel(target)
			switch {
			case target == "":
				m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.aliasRemoved", map[string]string{"requested": requested}), "", ui.ToastSuccess)
			case detected:
				m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.aliasDetected", map[string]string{"requested": requested, "model": shown}), "", ui.ToastSuccess)
			default:
				m.toaster.Show(i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.aliasSaved", map[string]string{"requested": requested, "model": shown}), "", ui.ToastSuccess)
			}
		})
	})
}

func (m *Model) updateLocalAliases(requested, target string) {
	aliases := slices.DeleteFunc(slices.Clone(m.pricing.settings.ModelAliases), func(a agents.ModelAlias) bool {
		return strings.EqualFold(a.Requested, requested)
	})
	if target != "" {
		aliases = append(aliases, agents.ModelAlias{Requested: requested, Model: target})
		slices.SortFunc(aliases, func(a, b agents.ModelAlias) int {
			return cmp.Compare(a.Requested, b.Requested)
		})
	}
	m.pricing.settings.ModelAliases = aliases
}

// detectCandidate is an immutable snapshot of one global provider to query in the background.
type detectCandidate struct {
	provider      agents.GlobalProvider
	protocol      string
	endpoint      string
	accountID     string
	listsModel    bool
	listedDisplay string
}

// autoDetectModelAlias resolves requested to an official standard model without running a gateway:
//  1. Matches configured providers' cached /v1/models metadata (ID / display name / canonical slug)
//     against models.dev.
//  2. Fetches /v1/models metadata from candidate global providers when needed.
//  3. Sends a single lightweight probe (ai.ProbeServedModel) to read the upstream response model
//     and aligns it with models.dev.
func (m *Model) autoDetectModelAlias(requested string) {
	requested = strings.TrimSpace(requested)
	d := &m.pricing.prices
	if requested == "" || d.saving || d.detecting[requested] {
		return
	}
	if d.detecting == nil {
		d.detecting = map[string]bool{}
	}
	d.detecting[requested] = true
	d.err = ""

	catalog := m.pricing.catalog
	candidates := m.detectCandidates(requested)
	keyStore := m.opts.ProviderKeys
	parent := m.ctx

	m.spawn(func() {
		detected, ok := detectServedModel(parent, requested, catalog, candidates, keyStore)
		m.post(func() {
			delete(d.detecting, requested)
			if !ok || detected == "" || strings.EqualFold(detected, requested) {
				m.toaster.Show(
					i18n.SharedFormat(m.lang(), "desktop.aiWindow.usage.aliasDetectNotFound", map[string]string{"requested": requested}),
					i18n.Shared(m.lang(), "desktop.aiWindow.usage.aliasDetectNotFoundBody"),
					ui.ToastInfo,
				)
				return
			}
			// If the user is editing this mapping in the form, fill the detected target directly;
			// otherwise save immediately so the table and pricing update in one click.
			if d.aliasEdit != nil && strings.EqualFold(strings.TrimSpace(d.aliasEdit.requested), requested) {
				d.aliasEdit.target = detected
				return
			}
			m.applyModelAlias(requested, detected, true)
		})
	})
}

func (m *Model) detectCandidates(requested string) []detectCandidate {
	var matching, others []detectCandidate
	for _, prov := range m.globalProviders.providers {
		if !prov.IsEnabled() || strings.TrimSpace(prov.BaseURL) == "" {
			continue
		}
		cand := detectCandidate{
			provider: prov,
			protocol: prov.Protocol,
			endpoint: prov.EndpointFor(prov.Protocol),
		}
		for _, mod := range prov.Models {
			if strings.EqualFold(mod.ID, requested) {
				cand.listsModel = true
				cand.listedDisplay = mod.Name
				if mod.Protocol != "" {
					cand.protocol = mod.Protocol
					cand.endpoint = prov.EndpointFor(mod.Protocol)
				}
				break
			}
		}
		cand.accountID = prov.AccountForWire(cand.protocol)
		if cand.listsModel {
			matching = append(matching, cand)
		} else {
			others = append(others, cand)
		}
	}
	if len(matching) > 0 {
		return matching[:min(len(matching), maxAutoDetectProviders)]
	}
	return others[:min(len(others), maxAutoDetectProviders)]
}

func detectServedModel(
	parent context.Context,
	requested string,
	catalog *sessions.ModelCatalog,
	candidates []detectCandidate,
	keyStore *credentials.ProviderKeyStore,
) (string, bool) {
	// Step 1: check cached provider model metadata against models.dev.
	if catalog != nil {
		for _, c := range candidates {
			if c.listsModel && c.listedDisplay != "" {
				if info, ok := catalog.MatchProviderModel(requested, c.listedDisplay, ""); ok && !strings.EqualFold(info.ID, requested) {
					return info.ID, true
				}
			}
		}
	}
	if keyStore == nil || len(candidates) == 0 {
		return "", false
	}
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	defer cancel()

	// Step 2: fetch /v1/models metadata from candidate providers (zero inference cost).
	type keyedCandidate struct {
		detectCandidate
		key string
	}
	var keyed []keyedCandidate
	for _, c := range candidates {
		if c.accountID == "" || c.endpoint == "" || c.protocol == "" {
			continue
		}
		secret, ok, err := keyStore.Get(ctx, c.provider.ID, c.accountID)
		if err != nil || !ok || strings.TrimSpace(secret) == "" {
			continue
		}
		kc := keyedCandidate{detectCandidate: c, key: secret}
		keyed = append(keyed, kc)
		if catalog != nil && c.provider.ShouldFetchModels() {
			if listed, err := fetchProviderModelsFn(ctx, c.protocol, c.endpoint, secret, c.provider.SkipTLSVerify); err == nil && listed.Result.Category == "ok" {
				for _, mod := range listed.Models {
					if !strings.EqualFold(mod.ID, requested) {
						continue
					}
					if info, ok := catalog.MatchProviderModel(mod.ID, mod.Name, mod.CanonicalID); ok && !strings.EqualFold(info.ID, requested) {
						return info.ID, true
					}
					if mod.CanonicalID != "" && !strings.EqualFold(mod.CanonicalID, requested) {
						return mod.CanonicalID, true
					}
				}
			}
		}
	}

	// Step 3: send a single lightweight probe to read upstream response.model directly.
	for _, kc := range keyed {
		outcome, err := probeServedModelFn(ctx, kc.protocol, kc.endpoint, requested, kc.key, kc.provider.SkipTLSVerify)
		if err != nil || outcome.Category != "ok" || outcome.ServedModel == "" {
			continue
		}
		served := strings.TrimSpace(outcome.ServedModel)
		if catalog != nil {
			if info, ok := catalog.Resolve(served); ok && !strings.EqualFold(info.ID, requested) {
				return info.ID, true
			}
		}
		if !strings.EqualFold(served, requested) {
			return served, true
		}
	}
	return "", false
}

// filterCatalogModels filters the official models.dev list by query words (matching both official
// display name and standard ID).
func filterCatalogModels(models []agents.CatalogModel, query string) []agents.CatalogModel {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	if len(words) == 0 {
		if len(models) > maxCatalogPickerRows {
			return models[:maxCatalogPickerRows]
		}
		return models
	}
	out := make([]agents.CatalogModel, 0, min(len(models), maxCatalogPickerRows))
	for _, item := range models {
		hay := strings.ToLower(item.Name + "\x00" + item.ID)
		matched := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, item)
			if len(out) == maxCatalogPickerRows {
				break
			}
		}
	}
	return out
}
