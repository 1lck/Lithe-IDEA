package aiwindow

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// The limits of a provider change, as agentProviders.apply checks them.
const (
	maxProviderIDBytes = 128
	maxProtocolBytes   = 64
	maxVariableBytes   = 128
	maxEndpointBytes   = 2048
	maxValueRunes      = 128
)

// providersModel is the state of the Providers page: what each agent's plugin read of the model,
// the providers, the profiles and the account its CLI uses; the requests of the last 30 days by
// provider and by model and provider, both split by agent; the providers whose models are open;
// the changes still running; and the open dialogs.
type providersModel struct {
	loadState
	view agents.ProvidersView
	// byProvider and byModel are Core's sums of the requests: by provider, and by model and
	// provider, each split by agent. The page puts them on the providers the agents configure.
	byProvider, byModel statsPage
	// open says, by usage key (see usageKey), that a provider's models are listed.
	open map[string]bool
	// pending counts the changes still running by the item they change.
	pending map[string]int
	// notice is the code of the latest change that failed.
	notice string
	// toasts are the toasts of changes that succeeded and wait for the next read, by agent.
	toasts map[string]string
	// wanted is what a change of a provider's switch still running asks for, by item (see
	// providerItem): the switch shows it until the change ends.
	wanted map[string]bool
	// query is the text of the search field. The page keeps the providers whose name, ID, address,
	// model or agent say every word of it; the snapshot it read stays as it is, and nothing is read
	// again.
	query string
	// offOpen says, by the agent's key, that the fold of its disabled providers is open.
	offOpen map[string]bool
	// ticked holds the providers the user ticked to remove together. A provider that is ticked but
	// is not on the page now (a fold closed over it, a search that left it out) is kept here and
	// never counts, see tickedProviders.
	ticked map[providerRef]bool
	// testing holds the connection tests still running that the user started from a provider's
	// row, by testItem.
	testing map[string]bool

	restoreReport restoreReport
	edit          providerDialog
	pick          valueDialog
}

// providerDialog adds a provider to an agent or edits one. The key the user types lives here and
// in the one change or probe that sends it, nowhere else: it is dropped once the dialog is saved
// or closed, and an edit never shows the key already set, only that there is one. The values of
// the request headers are kept the same way.
type providerDialog struct {
	open  bool
	agent string
	// editing is the ID of the provider edited, empty for a new one.
	editing                                  string
	id, name, baseURL, protocol, keyVariable string
	// keptByLithe says Lithe keeps the agent's list of providers: the dialog then asks for the
	// model kept with the provider, and a new one needs its endpoint.
	keptByLithe bool
	model       string
	// key is the key typed, empty to leave the key as it is; keySet says the provider edited has
	// one; clearKey removes it.
	key              string
	keySet, clearKey bool
	// enabled is the provider's switch as read, which an edit keeps; nil when it has none.
	enabled *bool
	// problem is the i18n key of what keeps the provider from being saved.
	problem string
	// choosing says the dialog of a new provider shows the presets the agent's plugin lists, to
	// start from; preset is the ID of the one the fields were filled from.
	choosing bool
	preset   string
	// editsHeaders says the agent's plugin saves a provider's request headers. headers are the
	// ones the dialog edits, a value only where the user typed one; held are those the provider
	// had when the dialog opened, by lower-case name, and optional the names a preset offered,
	// which are not saved without a value.
	editsHeaders bool
	headers      []variableDraft
	held         map[string]heldHeader
	optional     map[string]bool
	// probe is the latest list of models or connection test the user asked for.
	probe providerProbe
}

// valueDialog sets the model, its effort or speed, the provider or the profile an agent's CLI uses,
// by op.
type valueDialog struct {
	open      bool
	agent, op string
	// value is the model typed or chosen, or the effort's or speed's ID, the provider's ID or the
	// profile's name chosen.
	value   string
	problem string
}

// busy says a change of item is still running.
func (p *providersModel) busy(item string) bool { return p.pending[item] > 0 }

// usageLoading says a read of the requests is still running.
func (p *providersModel) usageLoading() bool { return p.byProvider.loading || p.byModel.loading }

// forgetStats drops the requests the page read, and those a read still running would deliver:
// both are of records Core forgot.
func (p *providersModel) forgetStats() {
	p.byProvider.forgetStats()
	p.byModel.forgetStats()
}

// providersAgent is what the plugin of the agent of key reported, and whether it reported.
func (p *providersModel) providersAgent(key string) (agents.ProvidersAgent, bool) {
	for _, agent := range p.view.Agents {
		if agent.Agent == key {
			return agent, true
		}
	}
	return agents.ProvidersAgent{}, false
}

// loadProviders reads what the Providers page shows: the agents' providers and the requests that
// went to them. Each is read unless it is read already.
func (m *Model) loadProviders(again bool) {
	p := &m.providers
	if again || (!p.loaded && !p.loading) {
		m.readProviders()
	}
	if again || (!p.byProvider.loaded && !p.byProvider.loading) {
		m.loadStatsPage(&p.byProvider, "provider", "agent")
		m.loadStatsPage(&p.byModel, "modelProvider", "agent")
	}
}

// readProviders reads the agents' models, providers, profiles and accounts. The toasts of the
// changes that waited for it say whether Core now keeps a backup of the configuration before.
func (m *Model) readProviders() {
	p := &m.providers
	p.begin()
	load(m, &p.seq, "agentProviders.read", m.opts.Source.ReadProviders, func(view agents.ProvidersView, err error) {
		p.finish(err)
		if err == nil {
			p.view = view
			p.prunePicked()
		}
		for agent, title := range p.toasts {
			body := ""
			if owner, ok := p.providersAgent(agent); err == nil && ok && owner.Backup != nil {
				body = i18n.Shared(m.lang(), "desktop.aiWindow.providers.backedUp")
			}
			m.toaster.Show(title, body, ui.ToastSuccess)
		}
		p.toasts = nil
	})
}

// backupOf is the backup Core keeps of the files Lithe changed of the agent of key, nil when it
// keeps none. The library's read is the one to ask: its entry for an agent is there whether or not
// the agent declares providers. The providers' read answers for an agent the library did not list.
func (m *Model) backupOf(key string) *agents.ConfigBackup {
	if agent, ok := m.library.libraryAgent(key); ok {
		return agent.Backup
	}
	if agent, ok := m.providers.providersAgent(key); ok {
		return agent.Backup
	}
	return nil
}

// hasBackup says Core keeps a backup of the agent of key's files, as last read.
func (m *Model) hasBackup(key string) bool { return m.backupOf(key) != nil }

// switchOn is what the switch of item shows: on, what the plugin read, except while a change of
// item still runs, when it is what the change asks for.
func (p *providersModel) switchOn(item string, on bool) bool {
	if wanted, ok := p.wanted[item]; ok && p.busy(item) {
		return wanted
	}
	return on
}

// toggleProvider opens a provider's models or closes them.
func (p *providersModel) toggleProvider(key string) {
	if p.open == nil {
		p.open = map[string]bool{}
	}
	p.open[key] = !p.open[key]
}

// applyProvider makes one change to an agent's providers, model or profile in the background with
// item marked busy, then reads the providers again. Success says so in a toast; the first change
// of a configuration Core did not back up yet waits for the read, so that its toast can say the
// configuration before is kept. A failure shows its code over the page.
func (m *Model) applyProvider(agent, item string, change agents.ProviderChange) {
	p := &m.providers
	var applied agents.ProvidersApplied
	p.run(m, item, "agentProviders.apply", func(ctx context.Context, source Source) error {
		var err error
		applied, err = source.ApplyProviders(ctx, agent, change)
		return err
	}, func() {
		m.record("aiWindow.providers." + change.Op)
		m.showReplaced(agent, applied.Replaced)
		title := i18n.SharedFormat(m.lang(), "desktop.aiWindow.toast.written", map[string]string{"agents": m.agentName(agent)})
		if m.hasBackup(agent) {
			m.written(title)
			return
		}
		if p.toasts == nil {
			p.toasts = map[string]string{}
		}
		p.toasts[agent] = title
	})
}

// showReplaced says in a toast the effort or the speed, or both in one, that Core changed along with
// a change of the agent's model, because the new model does not take the ones in use: from the one
// in use to the new model's default, by the names the agent gives them.
func (m *Model) showReplaced(agent string, replaced *agents.ProvidersReplaced) {
	if replaced == nil {
		return
	}
	owner, _ := m.providers.providersAgent(agent)
	lang, name := m.lang(), m.agentName(agent)
	if effort, speed := replaced.Effort, replaced.Speed; effort != nil && speed != nil {
		m.toaster.Show(i18n.SharedFormat(lang, "desktop.aiWindow.providers.replaced.both", map[string]string{
			"agent": name, "effortFrom": optionName(owner.Efforts, effort.From), "effortTo": optionName(owner.Efforts, effort.To),
			"speedFrom": optionName(owner.Speeds, speed.From), "speedTo": optionName(owner.Speeds, speed.To),
		}), "", ui.ToastInfo)
		return
	}
	if value := replaced.Effort; value != nil {
		m.toaster.Show(i18n.SharedFormat(lang, "desktop.aiWindow.providers.replaced.effort", map[string]string{
			"agent": name, "from": optionName(owner.Efforts, value.From), "to": optionName(owner.Efforts, value.To),
		}), "", ui.ToastInfo)
	}
	if value := replaced.Speed; value != nil {
		m.toaster.Show(i18n.SharedFormat(lang, "desktop.aiWindow.providers.replaced.speed", map[string]string{
			"agent": name, "from": optionName(owner.Speeds, value.From), "to": optionName(owner.Speeds, value.To),
		}), "", ui.ToastInfo)
	}
}

// askRestoreConfiguration asks before it puts back the files Core backed up before Lithe changed
// the agent's: the configuration of its providers, its instruction file, its MCP servers and its
// hooks. When a file changed again since, the question says those changes go, and the restore lets
// Core replace them; Core keeps them in another backup.
func (m *Model) askRestoreConfiguration(agent string) {
	backup := m.backupOf(agent)
	if backup == nil {
		return
	}
	lang := m.lang()
	text := i18n.Shared(lang, "desktop.aiWindow.providers.restoreText")
	discard := backup.ModifiedSince
	if discard {
		text = i18n.Shared(lang, "desktop.aiWindow.providers.restoreTextModified")
	}
	m.ask(i18n.SharedFormat(lang, "desktop.aiWindow.providers.restoreTitle", map[string]string{"agent": m.agentName(agent)}), text,
		i18n.Shared(lang, "desktop.aiWindow.providers.restore"), func() { m.restoreConfiguration(agent, discard) })
}

// restoreConfiguration puts back the agent's files from Core's backup, then reads the providers
// and the library again: the restore changes the instruction file's state and the MCP servers and
// hooks the agent holds as much as its providers, and the agent has no backup any more.
//
// A restore that put the instruction file back also turned off the agent's following of the
// library, so that the next save does not write the block into the restored file again. The toast
// says so, and the library read after the restore shows the agent's switch off, also while other
// instructions wait to be saved.
func (m *Model) restoreConfiguration(agent string, discardLaterChanges bool) {
	p := &m.providers
	options := agents.RestoreOptions{DiscardLaterChanges: discardLaterChanges}
	if backup := m.backupOf(agent); backup != nil {
		options.SkipUnresolved = backup.CanSkipUnresolved
	}
	var restored agents.ConfigRestored
	p.run(m, restoreItem(agent), "agentProviders.restore", func(ctx context.Context, source Source) error {
		var err error
		restored, err = source.RestoreConfiguration(ctx, agent, options)
		return err
	}, func() {
		m.record("aiWindow.providers.restore")
		if len(restored.SkippedBackupIDs) > 0 {
			p.restoreReport = restoreReport{open: true, agent: m.agentName(agent), result: restored}
			return
		}
		lang := m.lang()
		title := i18n.SharedFormat(lang, "desktop.aiWindow.providers.restored", map[string]string{"agent": m.agentName(agent)})
		if !restored.Unfollowed {
			m.written(title)
			return
		}
		m.toaster.Show(title, i18n.Shared(lang, "desktop.aiWindow.providers.restoredUnfollowed"), ui.ToastSuccess)
	})
}

// run makes a change in the background with item marked busy, then reads the providers again, and
// the library when it was read: its agents carry the same backup, and a restore changes what they
// hold. A failure shows its code over the page; done runs on success, on the window thread.
func (p *providersModel) run(m *Model, item, operation string, change func(context.Context, Source) error, done func()) {
	p.runMany(m, []string{item}, operation, change, done)
}

// runMany is run for one change made of several, which mark each of items busy until it ends. change
// makes them one after the other and stops at the first that fails, so the read that follows shows
// where it stopped.
func (p *providersModel) runMany(m *Model, items []string, operation string, change func(context.Context, Source) error, done func()) {
	if p.pending == nil {
		p.pending = map[string]int{}
	}
	for _, item := range items {
		p.pending[item]++
	}
	p.notice = ""
	parent, source := userAction(m.ctx, operation), m.opts.Source
	// Each change of the batch has the time one call has.
	timeout := callTimeout * time.Duration(max(len(items), 1))
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, timeout)
		err := change(ctx, source)
		cancel()
		m.post(func() {
			for _, item := range items {
				if p.pending[item]--; p.pending[item] <= 0 {
					delete(p.pending, item)
					delete(p.wanted, item)
				}
			}
			if err != nil {
				m.failed(operation, err)
				p.notice = errorCode(err)
			} else {
				done()
			}
			m.readProviders()
			m.rereadLibrary()
			m.rereadPlans()
		})
	})
}

// rereadLibrary reads the library again when it was read before; one not read yet is read when
// its page first shows.
func (m *Model) rereadLibrary() {
	if l := &m.library; l.loaded || l.loading {
		m.loadLibrary()
	}
}

// rereadProviders reads the providers again when they were read before; the library's changes
// write files the providers' plugins read too, and give the agent its backup.
func (m *Model) rereadProviders() {
	if p := &m.providers; p.loaded || p.loading {
		m.readProviders()
	}
}

// restoreItem names the restore of agent's configuration among the changes still running.
func restoreItem(agent string) string { return agent + "\x00restore" }

// openProvider opens the provider dialog on the provider of agent whose ID is id, or on a new one
// when id is empty.
func (m *Model) openProvider(agent, id string) {
	d := providerDialog{open: true, agent: agent}
	// An answer of a probe of the dialog before this one finds a later number and is dropped.
	d.probe.seq = m.providers.edit.probe.seq + 1
	owner, ok := m.providers.providersAgent(agent)
	d.keptByLithe = ok && owner.KeptByLithe()
	// Lithe keeps no header values for a provider it saves.
	d.editsHeaders = ok && owner.EditsHeaders && !d.keptByLithe
	if ok && id != "" {
		for _, provider := range owner.Providers {
			if provider.ID == id {
				d.editing, d.id, d.name = id, provider.ID, provider.Name
				d.baseURL, d.protocol, d.keyVariable, d.enabled = provider.BaseURL, provider.Protocol, provider.KeyVariable, provider.Enabled
				d.model, d.keySet = provider.Model, provider.KeySet
				if d.editsHeaders {
					d.readHeaders(provider)
				}
			}
		}
	}
	// A new provider starts from the presets when the plugin lists any.
	d.choosing = d.editing == "" && len(owner.Presets) > 0
	m.providers.edit = d
}

// saveProvider checks the provider dialog as Core would and, when it passes, adds or updates the
// provider.
func (m *Model) saveProvider() {
	p := &m.providers
	d := &p.edit
	change, problem := d.change()
	if problem == "" && d.editing == "" {
		if owner, ok := p.providersAgent(d.agent); ok {
			for _, provider := range owner.Providers {
				if provider.ID == change.Provider.ID {
					problem = "desktop.aiWindow.providers.problem.idTaken"
				}
			}
		}
	}
	if d.problem = problem; problem != "" {
		return
	}
	d.open = false
	d.forget()
	m.applyProvider(d.agent, providerItem(d.agent, change.Provider.ID), change)
}

// forgetKey drops the key typed in the dialog.
func (d *providerDialog) forgetKey() { d.key, d.clearKey = "", false }

// maxKeyBytes is the longest key Core takes.
const maxKeyBytes = 1024

// change is the addition or the update the dialog holds, with the key typed, and the i18n key of
// the first field Core would refuse.
func (d *providerDialog) change() (agents.ProviderChange, string) {
	input := agents.ProviderInput{
		ID: strings.TrimSpace(d.id), Name: strings.TrimSpace(d.name), BaseURL: strings.TrimSpace(d.baseURL),
		Protocol: strings.TrimSpace(d.protocol), KeyVariable: strings.TrimSpace(d.keyVariable), Enabled: d.enabled,
	}
	if d.keptByLithe {
		input.Model = strings.TrimSpace(d.model)
	}
	change := agents.ProviderChange{Op: agents.ProviderOpAdd, Provider: &input, Key: strings.TrimSpace(d.key)}
	if d.editing != "" {
		input.ID = d.editing
		change.Op = agents.ProviderOpUpdate
		change.ClearKey = d.clearKey && change.Key == ""
	}
	switch {
	case !isProviderID(input.ID):
		return change, "desktop.aiWindow.providers.problem.id"
	case !isValueName(input.Name):
		return change, "desktop.aiWindow.providers.problem.name"
	case input.BaseURL == "" && d.keptByLithe && d.editing == "":
		return change, "desktop.aiWindow.providers.problem.baseUrlRequired"
	case input.BaseURL != "" && !isEndpoint(input.BaseURL):
		return change, "desktop.aiWindow.providers.problem.baseUrl"
	case input.Protocol != "" && !isProtocol(input.Protocol):
		return change, "desktop.aiWindow.providers.problem.protocol"
	case input.Model != "" && !isValueName(input.Model):
		return change, "desktop.aiWindow.providers.problem.model"
	case !isKey(change.Key):
		return change, "desktop.aiWindow.providers.problem.key"
	case input.KeyVariable != "" && !isVariableName(input.KeyVariable):
		return change, "desktop.aiWindow.providers.problem.keyVariable"
	}
	if d.editsHeaders {
		headers, changed, problem := d.headerInputs()
		if problem != "" {
			return change, problem
		}
		// A change without headers keeps them all, so an edit that left them alone sends none, and
		// a new provider without any has none to send.
		if changed && (d.editing != "" || len(headers) > 0) {
			change.Headers = &headers
		}
	}
	return change, ""
}

// isKey says Core takes key: empty to leave the key as it is, else at most maxKeyBytes without
// control characters or line breaks.
func isKey(key string) bool {
	return len(key) <= maxKeyBytes && strings.IndexFunc(key, unicode.IsControl) < 0
}

// askRemoveProvider asks before it removes a provider from an agent's file.
func (m *Model) askRemoveProvider(agent, id, name string) {
	lang := m.lang()
	m.ask(i18n.SharedFormat(lang, "desktop.aiWindow.providers.removeTitle", map[string]string{"name": name}),
		i18n.SharedFormat(lang, "desktop.aiWindow.providers.removeText", map[string]string{"agent": m.agentName(agent)}),
		i18n.Shared(lang, "desktop.aiWindow.library.remove"), func() {
			m.applyProvider(agent, providerItem(agent, id), agents.ProviderChange{Op: agents.ProviderOpRemove, ID: id})
		})
}

// setProviderEnabled turns a provider of an agent on or off.
func (m *Model) setProviderEnabled(agent, id string, enabled bool) {
	if m.providers.wanted == nil {
		m.providers.wanted = map[string]bool{}
	}
	m.providers.wanted[providerItem(agent, id)] = enabled
	m.applyProvider(agent, providerItem(agent, id), agents.ProviderChange{Op: agents.ProviderOpSetEnabled, ID: id, Enabled: &enabled})
}

// openValue opens the dialog that sets what op sets for agent, on the value its CLI uses now.
func (m *Model) openValue(agent, op string) {
	d := valueDialog{open: true, agent: agent, op: op}
	if owner, ok := m.providers.providersAgent(agent); ok {
		switch {
		case op == agents.ProviderOpSetModel && owner.Model != nil:
			d.value = owner.Model.ID
		case op == agents.ProviderOpSetCurrent && owner.Provider != nil:
			d.value = owner.Provider.ID
		case op == agents.ProviderOpSetProfile && owner.Profile != nil:
			d.value = owner.Profile.Name
		}
	}
	m.providers.pick = d
}

// saveValue sets the model, the effort, the speed, the provider or the profile the value dialog holds.
// A new model goes alone: Core gives it the default effort and speed it takes where the ones in use
// are not among them, and the toasts of showReplaced say so.
func (m *Model) saveValue() {
	d := &m.providers.pick
	value := strings.TrimSpace(d.value)
	change := agents.ProviderChange{Op: d.op}
	switch d.op {
	case agents.ProviderOpSetModel:
		if !isValueName(value) {
			d.problem = "desktop.aiWindow.providers.problem.model"
			return
		}
		change.Model = value
	case agents.ProviderOpSetEffort, agents.ProviderOpSetSpeed:
		if !isValueName(value) {
			d.problem = "desktop.aiWindow.providers.problem.choose"
			return
		}
		if d.op == agents.ProviderOpSetEffort {
			change.Effort = value
		} else {
			change.Speed = value
		}
	case agents.ProviderOpSetCurrent:
		if !isProviderID(value) {
			d.problem = "desktop.aiWindow.providers.problem.choose"
			return
		}
		change.ID = value
	case agents.ProviderOpSetProfile:
		if !isValueName(value) {
			d.problem = "desktop.aiWindow.providers.problem.choose"
			return
		}
		change.Name = value
	default:
		return
	}
	d.problem, d.open = "", false
	m.applyProvider(d.agent, d.agent+"\x00"+d.op, change)
}

// providerItem names the provider of agent whose ID is id among the changes still running.
func providerItem(agent, id string) string { return agent + "\x00provider\x00" + id }

// isProviderID says id is a provider ID Core takes: ASCII letters, digits, "-", "_" and ".", 1 to
// 128 bytes.
func isProviderID(id string) bool {
	return id != "" && len(id) <= maxProviderIDBytes && strings.IndexFunc(id, func(r rune) bool {
		return !isASCIIAlnum(r) && r != '-' && r != '_' && r != '.'
	}) < 0
}

// isProtocol says protocol is a protocol name Core takes: ASCII letters, digits, "-", "_", "." and
// "+", 1 to 64 bytes.
func isProtocol(protocol string) bool {
	return protocol != "" && len(protocol) <= maxProtocolBytes && strings.IndexFunc(protocol, func(r rune) bool {
		return !isASCIIAlnum(r) && r != '-' && r != '_' && r != '.' && r != '+'
	}) < 0
}

// isVariableName says name is an environment variable name: an ASCII letter or "_", then ASCII
// letters, digits and "_", at most 128 bytes.
func isVariableName(name string) bool {
	if name == "" || len(name) > maxVariableBytes || (name[0] >= '0' && name[0] <= '9') {
		return false
	}
	return strings.IndexFunc(name, func(r rune) bool { return !isASCIIAlnum(r) && r != '_' }) < 0
}

// isValueName says name is a display name, a model or a profile Core takes: 1 to 128 characters
// without a control character and without spaces at either end.
func isValueName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > maxValueRunes || strings.TrimSpace(name) != name {
		return false
	}
	return strings.IndexFunc(name, unicode.IsControl) < 0
}

// isEndpoint says url is an endpoint Core takes: http or https with a host, without a user, a
// password, a query, a fragment or a space, at most 2048 bytes.
func isEndpoint(url string) bool {
	if len(url) > maxEndpointBytes || strings.IndexFunc(url, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r) || r == '?' || r == '#'
	}) >= 0 {
		return false
	}
	rest, ok := strings.CutPrefix(url, "https://")
	if !ok {
		if rest, ok = strings.CutPrefix(url, "http://"); !ok {
			return false
		}
	}
	authority, _, _ := strings.Cut(rest, "/")
	host := authority
	if v6, ok := strings.CutPrefix(authority, "["); ok {
		host, _, _ = strings.Cut(v6, "]")
	} else {
		host, _, _ = strings.Cut(authority, ":")
	}
	return !strings.Contains(authority, "@") && host != ""
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// providerUsage is what the recorded requests of the last 30 days used through one provider of
// one agent, as Core summed them, with the provider's models.
type providerUsage struct {
	summary agents.Summary
	models  []agents.Summary
}

// usageKey names the requests of one agent through one provider, as the recorded requests name it.
func usageKey(agent, provider string) string { return agent + "\x00" + provider }

// usageOf is the requests of agent through provider, matched by the provider's ID or name, as Core
// split them by agent; ok is false when none went there.
func (p *providersModel) usageOf(agent string, provider agents.ModelProvider) (providerUsage, bool) {
	for _, name := range []string{provider.ID, provider.Name} {
		if name == "" {
			continue
		}
		if usage, ok := p.usageNamed(agent, name); ok {
			return usage, true
		}
	}
	return providerUsage{}, false
}

// usageNamed is the requests of agent through the provider the records name name.
func (p *providersModel) usageNamed(agent, name string) (providerUsage, bool) {
	for _, summary := range p.byProvider.summaries {
		if summary.Key.Provider != name || summary.Split == nil || summary.Split.Agent != agent {
			continue
		}
		usage := providerUsage{summary: summary}
		for _, model := range p.byModel.summaries {
			if model.Key.Provider == name && model.Split != nil && model.Split.Agent == agent {
				usage.models = append(usage.models, model)
			}
		}
		return usage, true
	}
	return providerUsage{}, false
}

// unmatchedUsage is the requests of the last 30 days that went to a provider no agent reports, or
// that an agent whose plugin reports no providers made, in the order Core answered them.
func (p *providersModel) unmatchedUsage() []providerUsage {
	var unmatched []providerUsage
	for _, summary := range p.byProvider.summaries {
		agent := ""
		if summary.Split != nil {
			agent = summary.Split.Agent
		}
		if p.configures(agent, summary.Key.Provider) {
			continue
		}
		usage, _ := p.usageNamed(agent, summary.Key.Provider)
		if usage.summary.Key.Kind == "" {
			usage.summary = summary
		}
		unmatched = append(unmatched, usage)
	}
	return unmatched
}

// configures says the plugin of agent reports a provider the records name name, by its ID or name.
func (p *providersModel) configures(agent, name string) bool {
	owner, ok := p.providersAgent(agent)
	if !ok || name == "" {
		return false
	}
	for _, provider := range owner.Providers {
		if provider.ID == name || provider.Name == name {
			return true
		}
	}
	return false
}
