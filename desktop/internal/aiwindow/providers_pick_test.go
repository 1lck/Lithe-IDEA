package aiwindow

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// refsOf are the refs of a list of agent and provider ID pairs.
func refsOf(pairs ...string) []providerRef {
	var refs []providerRef
	for i := 0; i+1 < len(pairs); i += 2 {
		refs = append(refs, providerRef{pairs[i], pairs[i+1]})
	}
	return refs
}

// A provider can be ticked only when its removal would go through: its plugin declares removing
// providers, the CLI does not have it built in, and the agent does not use it, which Core refuses to
// remove. The page says why one cannot be ticked, and one whose change still runs cannot either.
func TestOnlyProvidersThatCanBeRemovedCanBeTicked(t *testing.T) {
	source := newFakeSource()
	moreProviders(source)
	m, _ := startedModel(t, source, PageProviders)
	p := &m.providers
	alpha, _ := p.providersAgent(alphaKey)
	beta, _ := p.providersAgent(betaKey)
	byID := func(agent agents.ProvidersAgent, id string) agents.ModelProvider {
		for _, provider := range agent.Providers {
			if provider.ID == id {
				return provider
			}
		}
		t.Fatalf("%s lists no %s", agent.Agent, id)
		return agents.ModelProvider{}
	}
	for _, test := range []struct {
		agent  agents.ProvidersAgent
		id     string
		reason removeBlock
	}{
		{alpha, "default-provider", blockBuiltIn},
		{alpha, "test-provider", blockActive},
		{alpha, "relay", noBlock},
		{alpha, "spare", noBlock},
		{alpha, "lab", noBlock},
		{beta, "test-provider", blockActive},
		{beta, "backup-gateway", noBlock},
	} {
		if got := unremovable(test.agent, byID(test.agent, test.id)); got != test.reason {
			t.Fatalf("%s's %s: reason %v, want %v", test.agent.Agent, test.id, got, test.reason)
		}
	}

	// Without the removal in what the plugin declares, or without the right to change the files,
	// no provider of the agent can be ticked, whatever else it is.
	withoutRemoval(m)
	beta, _ = p.providersAgent(betaKey)
	if got := unremovable(beta, byID(beta, "backup-gateway")); got != blockUnsupported {
		t.Fatalf("a provider of a plugin that declares no removal: reason %v", got)
	}
	beta.MayConfigure = false
	if got := unremovable(beta, byID(beta, "backup-gateway")); got != blockUnsupported {
		t.Fatalf("a provider of an agent that is not granted: reason %v", got)
	}

	// A change that still runs on a provider keeps it from being ticked.
	spare := providerItem(alphaKey, "spare")
	alpha, _ = p.providersAgent(alphaKey)
	if !p.pickable(alpha, byID(alpha, "spare")) {
		t.Fatal("a provider that can be removed cannot be ticked")
	}
	p.pending = map[string]int{spare: 1}
	if p.pickable(alpha, byID(alpha, "spare")) {
		t.Fatal("a provider whose change still runs can be ticked")
	}
}

// The select-all box and the removal take the providers the page draws now: those under a closed fold,
// or left out by the search, stay as the user ticked them but are neither counted nor removed. A read
// that no longer lists a ticked provider, or lists it as in use, drops its tick.
func TestTicksFollowWhatThePageDraws(t *testing.T) {
	source := newFakeSource()
	moreProviders(source)
	m, _ := startedModel(t, source, PageProviders)
	p := &m.providers

	// Alpha's disabled providers are folded: the page draws spare, and Beta's backup-gateway.
	if got, want := m.pickableProviders(), refsOf(alphaKey, "spare", betaKey, "backup-gateway"); !slices.Equal(got, want) {
		t.Fatalf("pickable = %v, want %v", got, want)
	}
	m.tickAllProviders(true)
	if got, want := m.tickedProviders(), refsOf(alphaKey, "spare", betaKey, "backup-gateway"); !slices.Equal(got, want) {
		t.Fatalf("select all ticked %v, want %v", got, want)
	}
	if p.isTicked(alphaKey, "relay") {
		t.Fatal("select all ticked a provider under a closed fold")
	}

	// Opened, the fold's providers are drawn and are ticked by select all; closed again, they stay
	// ticked but are not counted.
	p.toggleOff(alphaKey)
	if got, want := m.pickableProviders(), refsOf(alphaKey, "spare", alphaKey, "relay", alphaKey, "lab", betaKey, "backup-gateway"); !slices.Equal(got, want) {
		t.Fatalf("pickable with the fold open = %v, want %v", got, want)
	}
	m.tickAllProviders(true)
	if len(m.tickedProviders()) != 4 {
		t.Fatalf("select all with the fold open ticked %v", m.tickedProviders())
	}
	p.toggleOff(alphaKey)
	if got, want := m.tickedProviders(), refsOf(alphaKey, "spare", betaKey, "backup-gateway"); !slices.Equal(got, want) || !p.isTicked(alphaKey, "relay") {
		t.Fatalf("ticked with the fold closed = %v, relay ticked %v", got, p.isTicked(alphaKey, "relay"))
	}

	// A search leaves out what it does not match; nothing is folded while it runs.
	p.query = "relay"
	if got, want := m.tickedProviders(), refsOf(alphaKey, "relay"); !slices.Equal(got, want) {
		t.Fatalf("ticked while searching for relay = %v, want %v", got, want)
	}
	p.query = ""

	// Select all off clears every tick, the hidden ones too.
	m.tickAllProviders(false)
	if len(p.ticked) != 0 {
		t.Fatalf("select all off left %v", p.ticked)
	}

	// A read that lists a ticked provider as the one in use drops its tick, and so does one that no
	// longer lists it.
	p.tick(alphaKey, "spare", true)
	p.tick(betaKey, "backup-gateway", true)
	source.mu.Lock()
	source.providers.Agents[0].Provider = &agents.CurrentProvider{ID: "spare", Name: "Spare"}
	source.providers.Agents[1].Providers = source.providers.Agents[1].Providers[:1]
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	if len(p.ticked) != 0 {
		t.Fatalf("ticks after a read that took both away: %v", p.ticked)
	}
}

// Asked to remove the ticked providers, the window first asks, naming each agent with the providers
// that go and saying the configuration is backed up; it changes nothing until the user confirms.
// Confirmed, it removes them from their agents one after the other, records one action, and shows
// one toast. The ticks end with the removal.
func TestRemovingTickedProvidersAsksThenRemovesThemOneByOne(t *testing.T) {
	source := &removingSource{fakeSource: newFakeSource()}
	moreProviders(source.fakeSource)
	m, log := startedModel(t, source, PageProviders)
	p := &m.providers

	// Nothing ticked: nothing to ask.
	m.askRemoveTicked()
	if m.library.confirm.open {
		t.Fatal("a removal of nothing asked")
	}

	p.toggleOff(alphaKey)
	for _, ref := range refsOf(alphaKey, "spare", alphaKey, "lab", betaKey, "backup-gateway") {
		p.tick(ref.agent, ref.id, true)
	}
	m.askRemoveTicked()
	dialog := m.library.confirm
	lang := m.lang()
	wantText := i18n.SharedFormat(lang, "desktop.aiWindow.providers.batch.removeLine", map[string]string{"agent": "Alpha Agent", "providers": "Spare, Lab Gateway"}) + "\n" +
		i18n.SharedFormat(lang, "desktop.aiWindow.providers.batch.removeLine", map[string]string{"agent": "Beta Agent", "providers": "Backup Gateway"}) +
		"\n\n" + i18n.Shared(lang, "desktop.aiWindow.providers.batch.removeNote")
	if !dialog.open || dialog.title != i18n.SharedFormat(lang, "desktop.aiWindow.providers.batch.removeTitle", map[string]string{"count": "3"}) ||
		dialog.text != wantText || dialog.action != i18n.Shared(lang, "desktop.aiWindow.library.remove") {
		t.Fatalf("the question is %+v, want the text %q", dialog, wantText)
	}
	settle(t, m)
	wantProviderChanges(t, source.fakeSource)

	dialog.run()
	if !p.busy(providerItem(alphaKey, "spare")) || !p.busy(providerItem(betaKey, "backup-gateway")) {
		t.Fatalf("the providers are not marked busy while they go: %v", p.pending)
	}
	settle(t, m)
	wantProviderChanges(t, source.fakeSource,
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: "spare"}},
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: "lab"}},
		appliedProviderChange{betaKey, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: "backup-gateway"}},
	)
	wantActions(t, log, "aiWindow.providers.removeProviders")
	if len(p.ticked) != 0 || p.notice != "" || len(log.failures) != 0 {
		t.Fatalf("after the removal: ticks %v, notice %q, failures %v", p.ticked, p.notice, log.failures)
	}
	if p.busy(providerItem(alphaKey, "spare")) || len(p.pending) != 0 {
		t.Fatalf("the providers are still busy: %v", p.pending)
	}
	if m.toaster.Len() != 1 {
		t.Fatalf("the removal showed %d toasts, want 1", m.toaster.Len())
	}
	shown := shownIDs(m)
	if shown[alphaKey] != "default-provider,test-provider|relay" || shown[betaKey] != "test-provider" {
		t.Fatalf("the page lists %v after the removal", shown)
	}

	// One provider asks with the singular title.
	p.tick(alphaKey, "relay", true)
	m.askRemoveTicked()
	if got := m.library.confirm.title; got != i18n.Shared(lang, "desktop.aiWindow.providers.batch.removeTitleOne") {
		t.Fatalf("a removal of one asked %q", got)
	}
}

// The removal stops at the first provider that Core refuses: those before it are gone, those after it
// are not asked about, the refusal's code shows, the failure is reported with it, and the ticks of the
// providers that are left stay, so the user can try again.
func TestRemovingTickedProvidersStopsAtTheFirstFailure(t *testing.T) {
	source := &removingSource{
		fakeSource: newFakeSource(), failOn: 2,
		err: &core.Error{Command: "agentProviders.apply", Code: core.CodeInvalidRequest, Details: "agentProviders.activeProvider", Message: "private detail"},
	}
	moreProviders(source.fakeSource)
	m, log := startedModel(t, source, PageProviders)
	p := &m.providers

	p.toggleOff(alphaKey)
	for _, ref := range refsOf(alphaKey, "spare", alphaKey, "lab", betaKey, "backup-gateway") {
		p.tick(ref.agent, ref.id, true)
	}
	m.askRemoveTicked()
	m.library.confirm.run()
	settle(t, m)

	wantProviderChanges(t, source.fakeSource,
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: "spare"}},
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: "lab"}},
	)
	if p.notice != "agentProviders.activeProvider" {
		t.Fatalf("the refusal left notice %q", p.notice)
	}
	if len(log.failures) != 1 || log.failures[0] != [2]string{"agentProviders.apply", "agentProviders.activeProvider"} {
		t.Fatalf("failures = %v", log.failures)
	}
	wantActions(t, log)
	if m.toaster.Len() != 0 {
		t.Fatalf("a removal that failed showed %d success toasts", m.toaster.Len())
	}
	if len(p.pending) != 0 {
		t.Fatalf("the providers are still busy: %v", p.pending)
	}
	if p.isTicked(alphaKey, "spare") || !p.isTicked(alphaKey, "lab") || !p.isTicked(betaKey, "backup-gateway") {
		t.Fatalf("ticks after the failure: %v, want lab and backup-gateway", p.ticked)
	}
	// The read after the call shows what is left.
	if shown := shownIDs(m); shown[alphaKey] != "default-provider,test-provider|relay,lab" || shown[betaKey] != "test-provider,backup-gateway" {
		t.Fatalf("the page lists %v after the failure", shown)
	}
}

// The boxes of the page tick the providers that can be removed, the box in the list's head selects all of
// them or none and is a dash while some are ticked, and the bar that floats up with the ticks removes them
// after asking. A provider that cannot be removed has a box that is disabled, with its reason.
func TestTheBoxesAndTheBarRemoveTickedProviders(t *testing.T) {
	w, driver, log := paintedWindow(t, PageProviders)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	p := &m.providers
	all := i18n.Shared(i18n.English, "desktop.aiWindow.library.pick.all")
	row := func(name string) string {
		return i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.pick.row", map[string]string{"name": name})
	}

	if hit := hitNamed(t, driver, all); hit.Checked || hit.Mixed {
		t.Fatalf("the select-all box of an empty selection is %+v", hit)
	}
	if hasHit(driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.pick.clear")) {
		t.Fatal("the bar shows with nothing ticked")
	}
	// A provider in use cannot be ticked: its box is disabled with the reason as its tooltip.
	if !hitNamed(t, driver, row("Test Provider")).Disabled || !hitNamed(t, driver, row("Default Provider")).Disabled {
		t.Fatal("the box of a provider that cannot be removed is enabled")
	}
	if !hasHit(driver, blockText(i18n.English, blockActive)) || !hasHit(driver, blockText(i18n.English, blockBuiltIn)) {
		t.Fatal("a box that is disabled does not say why")
	}

	clickNamed(t, driver, row("Spare"))
	if !p.isTicked(alphaKey, "spare") || p.isTicked(betaKey, "backup-gateway") {
		t.Fatalf("ticks after one click: %v", p.ticked)
	}
	if hit := hitNamed(t, driver, all); hit.Checked || !hit.Mixed {
		t.Fatalf("the select-all box with some ticked is %+v, want a dash", hit)
	}
	one := i18n.Shared(i18n.English, "desktop.aiWindow.library.pick.countOne")
	if !paints(driver, one) {
		t.Fatalf("the bar does not count one: %v", driver.Snapshot().Texts)
	}

	// Select all ticks the two that can go and none that cannot.
	clickTopmost(t, driver, all)
	if got := len(m.tickedProviders()); got != 2 {
		t.Fatalf("select all ticked %d providers, want 2 (%v)", got, p.ticked)
	}
	if !paints(driver, i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.pick.count", map[string]string{"count": "2"})) {
		t.Fatalf("the bar does not count two: %v", driver.Snapshot().Texts)
	}
	if hit := hitNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.remove")); hit.Disabled {
		t.Fatal("the bar's remove button is disabled with providers ticked")
	}

	// The bar's button asks; it removes nothing yet.
	clickNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.remove"))
	if !m.library.confirm.open {
		t.Fatal("the remove button did not ask")
	}
	wantProviderChanges(t, source)
	// The dialog's button is drawn over the bar's and has the same name: it is the topmost.
	clickNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.remove"))
	if m.library.confirm.open {
		t.Fatal("the dialog is still open after the user confirmed")
	}
	settle(t, m)
	paint(t, driver)
	wantProviderChanges(t, source,
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: "spare"}},
		appliedProviderChange{betaKey, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: "backup-gateway"}},
	)
	wantActions(t, log, "aiWindow.providers.removeProviders")

	// The clear button of the bar unticks. The fake Core keeps the providers, so the ticks stay on
	// them after the removal; the fold's relay is ticked too.
	p.toggleOff(alphaKey)
	p.tick(alphaKey, "relay", true)
	paint(t, driver)
	clickNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.pick.clear"))
	if len(p.ticked) != 0 {
		t.Fatalf("the clear button left %v", p.ticked)
	}
}
