package aiwindow

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// textCount is how many texts of the driver's last frame are exactly value.
func textCount(driver *app.Driver, value string) int {
	n := 0
	for _, painted := range driver.Snapshot().Texts {
		if painted.Value == value {
			n++
		}
	}
	return n
}

// offText is the fold's label for n disabled providers, in English.
func offText(n string) string {
	return i18n.SharedFormat(i18n.English, "desktop.aiWindow.providers.offCount", map[string]string{"count": n})
}

// Providers an agent has turned off go under a fold of their own, closed at first, with their
// number; the one the agent uses stays in the list whatever its state, and an agent with nothing
// turned off has no fold.
func TestDisabledProvidersAreFoldedPerAgent(t *testing.T) {
	source := newFakeSource()
	moreProviders(source)
	m, _ := startedModel(t, source, PageProviders)
	p := &m.providers

	lists := m.providerLists()
	if len(lists) != 2 || len(lists[0].folded) != 2 || len(lists[1].folded) != 0 || lists[0].open {
		t.Fatalf("lists = %+v, want Alpha's two disabled providers folded and closed, Beta's none", lists)
	}
	if got := len(lists[0].visible()); got != 3 {
		t.Fatalf("a closed fold shows %d providers, want the 3 under no fold", got)
	}
	p.toggleOff(alphaKey)
	lists = m.providerLists()
	if !lists[0].open || len(lists[0].visible()) != 5 || lists[1].open {
		t.Fatalf("after opening Alpha's fold: %+v", lists)
	}
	p.toggleOff(alphaKey)
	if m.providerLists()[0].open {
		t.Fatal("the fold did not close again")
	}

	// A provider that is off but in use stays out of the fold.
	source.mu.Lock()
	source.providers.Agents[0].Provider = &agents.CurrentProvider{ID: "relay", Name: "Relay"}
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	lists = m.providerLists()
	if len(lists[0].folded) != 1 || lists[0].folded[0].ID != "lab" {
		t.Fatalf("folded %v, want only Lab Gateway while Relay is in use", lists[0].folded)
	}
	found := false
	for _, provider := range lists[0].shown {
		found = found || provider.ID == "relay"
	}
	if !found {
		t.Fatal("the provider in use is not in Alpha's list")
	}

	// An agent that reports no provider as off has no fold, and one that is not granted lists none.
	source.mu.Lock()
	source.providers.Agents[0].Providers = source.providers.Agents[0].Providers[:2]
	source.providers.Agents[1].MayConfigure = false
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	for _, list := range m.providerLists() {
		if len(list.folded) != 0 {
			t.Fatalf("%s has a fold of %v", list.agent.Agent, list.folded)
		}
	}
}

// The fold's button names the number, opens the disabled providers under it and closes them again,
// and the rows stay out of the page while it is closed.
func TestTheFoldButtonOpensAndClosesTheDisabledProviders(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageProviders)
	if err := driver.Resize(windowWidth, 1600); err != nil {
		t.Fatal(err)
	}
	moreProviders(w.model.opts.Source.(*fakeSource))
	w.model.refresh()
	settle(t, w.model)
	paint(t, driver)

	if !hasHit(driver, offText("2")) || textCount(driver, "Relay") != 0 || textCount(driver, "Lab Gateway") != 0 {
		t.Fatalf("a closed fold shows its providers, or has no button: %v", driver.Snapshot().Texts)
	}
	clickNamed(t, driver, offText("2"))
	if !w.model.providers.offOpen[alphaKey] || textCount(driver, "Relay") != 1 || textCount(driver, "Lab Gateway") != 1 {
		t.Fatalf("an open fold does not show Relay and Lab Gateway once: open %v", w.model.providers.offOpen)
	}
	clickNamed(t, driver, offText("2"))
	if w.model.providers.offOpen[alphaKey] || textCount(driver, "Relay") != 0 {
		t.Fatal("the fold did not close")
	}

	// A search shows the disabled providers it finds without the fold, and has no fold button.
	w.model.providers.query = "relay"
	paint(t, driver)
	if hasHit(driver, offText("2")) || hasHit(driver, offText("1")) || textCount(driver, "Relay") != 1 {
		t.Fatal("a search left the fold in place, or did not show Relay")
	}
}

// An agent's allowance shows under its head, window by window as the Usage page draws it, from the
// answer the Agents page's requests already carry: one read of the requests serves both. An agent
// that reported none, or none with a window, shows nothing.
func TestEachAgentsAllowanceShowsUnderItsHead(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageProviders)
	if err := driver.Resize(windowWidth, 1600); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	p := &m.providers
	source.mu.Lock()
	queries := len(source.statsQueries)
	source.mu.Unlock()

	snapshot, ok := p.allowanceOf(alphaKey)
	if !ok || len(snapshot.Windows) != 2 || snapshot.Plan != "Team" {
		t.Fatalf("Alpha's allowance = %+v, %v", snapshot, ok)
	}
	if _, ok := p.allowanceOf(betaKey); ok {
		t.Fatal("Beta reported no allowance but has one")
	}
	if textCount(driver, "5-hour window") != 1 || textCount(driver, "7-day window") != 1 || !paints(driver, "42% used") || !paints(driver, "18% used") {
		t.Fatalf("Alpha's windows are not under its head: %v", driver.Snapshot().Texts)
	}
	if textCount(driver, "Team") != 1 {
		t.Fatal("Alpha's plan is not in its head")
	}

	// Beta's snapshot arrives with the next read: its windows show too, each of them once more.
	moreProviders(source)
	m.refresh()
	settle(t, m)
	paint(t, driver)
	if _, ok := p.allowanceOf(betaKey); !ok || textCount(driver, "5-hour window") != 2 || textCount(driver, "7-day window") != 2 ||
		!paints(driver, "76% used") || !paints(driver, "31% used") || textCount(driver, "Pro") != 1 {
		t.Fatalf("Beta's windows are not under its head: %v", driver.Snapshot().Texts)
	}

	// A snapshot with no window shows nothing, and so does one that is not an agent's of this page.
	source.mu.Lock()
	source.limits[1].Windows = nil
	source.limits = append(source.limits, agents.RateSnapshot{AtMs: 1, Plan: "Other", PluginID: testPlugin, AgentID: "unknown",
		Windows: []agents.RateWindow{{ID: "primary", UsedPercent: 5, WindowMinutes: 60}}})
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	paint(t, driver)
	if _, ok := p.allowanceOf(betaKey); ok || textCount(driver, "5-hour window") != 1 || textCount(driver, "Pro") != 0 || paints(driver, "5% used") {
		t.Fatalf("a snapshot without a window shows: %v", driver.Snapshot().Texts)
	}

	// The allowance asked for nothing of its own: the reads since are the page's own, by provider and
	// by model and provider, two for each of the two refreshes.
	source.mu.Lock()
	defer source.mu.Unlock()
	if got := len(source.statsQueries) - queries; got != 4 {
		t.Fatalf("the allowance cost %d reads of the requests, want the page's 4 for two refreshes", got)
	}
	for _, query := range source.statsQueries[queries:] {
		if query.GroupBy != "provider" && query.GroupBy != "modelProvider" {
			t.Fatalf("the allowance asked for %+v", query)
		}
	}
}

// A read of the requests that fails leaves no allowance on the page: the page does not show what it
// did not read.
func TestNoAllowanceShowsWithoutTheRequestsRead(t *testing.T) {
	source := newFakeSource()
	source.fail["Stats"] = &core.Error{Command: "agentSessions.stats", Code: core.CodeProcessFailed, Message: "private detail"}
	m, _ := startedModel(t, source, PageProviders)
	if _, ok := m.providers.allowanceOf(alphaKey); ok {
		t.Fatal("an allowance shows after a failed read")
	}
}
