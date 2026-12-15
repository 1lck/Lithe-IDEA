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

// The limits of an agent provider value change, as agentProviders.apply checks them.
const (
	maxProviderIDBytes = 128
	maxEndpointBytes   = 2048
	maxValueRunes      = 128
)

// maskDots stand for the characters of an account the mask leaves out.
const maskDots = "•••"

// providersModel holds what each agent's plugin read of the model, providers, profiles and
// account its CLI uses, along with the 30-day usage sums, in-flight changes and backup restore
// state shared by the Agents page and the Global Providers page's subscription/import flows.
type providersModel struct {
	loadState
	view agents.ProvidersView
	// byProvider and byModel are Core's sums of the requests: by provider, and by model and
	// provider, each split by agent.
	byProvider, byModel statsPage
	// pending counts the changes still running by the item they change.
	pending map[string]int
	// notice is the code of the latest change that failed.
	notice string
	// toasts are the toasts of changes that succeeded and wait for the next read, by agent.
	toasts map[string]string
	// wanted is what a change of a switch still running asks for, by item: the switch shows it
	// until the change ends.
	wanted map[string]bool

	restoreReport restoreReport
	pick          valueDialog
}

// valueDialog holds an in-flight value change for an agent's model, effort, speed, provider or
// profile, submitted through saveValue.
type valueDialog struct {
	agent, op string
	value     string
	problem   string
}

// maskAccount is account with only its first and last characters kept, for a screenshot or a
// shared screen: a quarter of its length from each end, one to three characters. An account of
// three characters or fewer is shown as the dots alone, as keeping any would give most of it away.
func maskAccount(account string) string {
	runes := []rune(account)
	n := len(runes)
	if n <= 3 {
		return maskDots
	}
	keep := min(max(n/4, 1), 3)
	return string(runes[:keep]) + maskDots + string(runes[n-keep:])
}

// accountText is how the window shows an account: as the plugin reported it, or masked while the
// user's switch is on.
func (m *Model) accountText(account string) string {
	if m.maskAccounts {
		return maskAccount(account)
	}
	return account
}

// setMaskAccounts turns the mask of accounts on or off. The choice is the window's: it is kept
// in layoutFile when the window closes.
func (m *Model) setMaskAccounts(on bool) { m.maskAccounts = on }

// busy says a change of item is still running.
func (p *providersModel) busy(item string) bool { return p.pending[item] > 0 }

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

// loadProviders reads the agents' reported provider snapshots and 30-day usage sums unless already
// read.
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

// applyProvider makes one change to an agent's providers, model or profile in the background with
// item marked busy, then reads the providers again. Success says so in a toast; the first change
// of a configuration Core did not back up yet waits for the read, so that its toast can say the
// configuration before is kept. A failure shows its code over the page.
func (m *Model) applyProvider(agent, item string, change agents.ProviderChange) {
	m.applyProviderDone(agent, item, change, nil)
}

// applyProviderDone is applyProvider, running written once Core took the change and before the
// providers are read again, so that what the change made stale stays until Core took it.
func (m *Model) applyProviderDone(agent, item string, change agents.ProviderChange, written func()) {
	p := &m.providers
	var applied agents.ProvidersApplied
	p.run(m, item, "agentProviders.apply", func(ctx context.Context, source Source) error {
		var err error
		applied, err = source.ApplyProviders(ctx, agent, change)
		return err
	}, func() {
		m.providerWritten(agent, change.Op, applied)
		if written != nil {
			written()
		}
	})
}

// providerWritten says in a toast that Core took a change of the agent's providers, and which
// effort or speed changed with it.
func (m *Model) providerWritten(agent, op string, applied agents.ProvidersApplied) {
	m.record("aiWindow.providers." + op)
	m.providerToasted(agent, applied)
}

// providerToasted says in a toast that Core took a change of agent's providers, and which effort or
// speed changed with it.
func (m *Model) providerToasted(agent string, applied agents.ProvidersApplied) {
	p := &m.providers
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
}

// applyProviderChain sends several changes of one choice to Core in one background change, one
// after the other and stopping at the first Core refuses, with item marked busy until the last
// ends: a choice that sets the provider and the model at once would otherwise leave the model set
// on the provider the agent is leaving.
func (m *Model) applyProviderChain(agent, item string, changes []agents.ProviderChange, written func()) {
	p := &m.providers
	var applied agents.ProvidersApplied
	p.runMany(m, []string{item}, "agentProviders.apply", func(ctx context.Context, source Source) error {
		for _, change := range changes {
			var err error
			applied, err = source.ApplyProviders(ctx, agent, change)
			if err != nil {
				return err
			}
		}
		return nil
	}, func() {
		for _, change := range changes {
			m.record("aiWindow.providers." + change.Op)
		}
		m.providerToasted(agent, applied)
		if written != nil {
			written()
		}
	})
}

// setAgentProviderModel makes agent use the model picker's row of providerID and modelID: the
// provider goes first and the model after, in the one change Core takes as one action, so that the
// model is set on the provider it belongs to. It makes the same checks of both values the value
// dialog makes and returns the i18n key of why one was refused, empty when the change went out.
func (m *Model) setAgentProviderModel(agent, providerID, modelID string) string {
	if !isProviderID(providerID) {
		return "desktop.aiWindow.providers.problem.choose"
	}
	model := strings.TrimSpace(modelID)
	if !isValueName(model) {
		return "desktop.aiWindow.providers.problem.model"
	}
	m.applyProviderChain(agent, fieldKey(agent, agents.ProviderOpSetModel), []agents.ProviderChange{
		{Op: agents.ProviderOpSetCurrent, ID: providerID},
		{Op: agents.ProviderOpSetModel, Model: model},
	}, nil)
	return ""
}

// chooseBuiltinModel takes the model of agent's own catalog that the user picked in the model
// picker, chosen being the model the agent uses now. The row in use is the row of the provider and
// the model the agent uses together: a built-in model of a provider the agent is not on is another
// choice even when it has the id of the model in use, and taking it leaves the provider the agent
// was on (a global relay, for one). It returns the i18n key of why a value was refused, empty when
// the change went out or was not needed.
func (m *Model) chooseBuiltinModel(agent string, row agents.ListedModel, chosen string) string {
	from := ""
	if owner, ok := m.providers.providersAgent(agent); ok && owner.Provider != nil {
		from = owner.Provider.ID
	}
	// A provider of Lithe's global list is one Lithe wrote into the CLI's configuration: taking a
	// model of the agent's own catalog leaves it for the row's provider, even when the model keeps
	// the id of the one in use. The CLI's own providers are the plugin's to map, so there the model
	// is what changes.
	if row.Provider != "" && from != "" && row.Provider != from && m.isGlobalProvider(from) {
		return m.setAgentProviderModel(agent, row.Provider, row.ID)
	}
	if row.ID != chosen {
		return m.setAgentValue(agent, agents.ProviderOpSetModel, row.ID)
	}
	return ""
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
	d.problem = ""
	m.applyProvider(d.agent, d.agent+"\x00"+d.op, change)
}

// isProviderID says id is a provider ID Core takes: ASCII letters, digits, "-", "_" and ".", 1 to
// 128 bytes.
func isProviderID(id string) bool {
	return id != "" && len(id) <= maxProviderIDBytes && strings.IndexFunc(id, func(r rune) bool {
		return !isASCIIAlnum(r) && r != '-' && r != '_' && r != '.'
	}) < 0
}

// isValueName says name is a display name, a model or a profile Core takes: 1 to 128 characters
// without a control character and without spaces at either end.
func isValueName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > maxValueRunes || strings.TrimSpace(name) != name {
		return false
	}
	return strings.IndexFunc(name, unicode.IsControl) < 0
}

func isASCIIAlnum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// providerName is the human-readable name of an agent's currently selected provider.
func providerName(provider agents.CurrentProvider) string {
	if provider.Name != "" {
		return provider.Name
	}
	return provider.ID
}
