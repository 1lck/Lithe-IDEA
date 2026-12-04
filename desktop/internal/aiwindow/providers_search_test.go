package aiwindow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
)

// providersText is a word of the Providers page in English, by the end of its i18n key.
func providersText(key string) string {
	return i18n.Shared(i18n.English, "desktop.aiWindow.providers."+key)
}

// shownIDs are the IDs of the providers the lists show, per agent, with the folded ones after "|".
func shownIDs(m *Model) map[string]string {
	ids := map[string]string{}
	for _, list := range m.providerLists() {
		var shown, folded []string
		for _, provider := range list.shown {
			shown = append(shown, provider.ID)
		}
		for _, provider := range list.folded {
			folded = append(folded, provider.ID)
		}
		ids[list.agent.Agent] = strings.Join(shown, ",")
		if len(folded) > 0 {
			ids[list.agent.Agent] += "|" + strings.Join(folded, ",")
		}
	}
	return ids
}

// The search field narrows what the page already read: by a provider's name, ID, address, model, the
// models its requests used, or the name of the agent that configures it. Every word must be found,
// in any of those, whatever the case; an agent left without a provider leaves the page; and nothing
// is asked of Core.
func TestSearchNarrowsTheProvidersByEveryTextTheyShow(t *testing.T) {
	source := newFakeSource()
	moreProviders(source)
	m, _ := startedModel(t, source, PageProviders)
	source.mu.Lock()
	reads, queries := source.providerReads, len(source.statsQueries)
	source.mu.Unlock()

	for _, test := range []struct {
		query string
		want  map[string]string
	}{
		// No search: Alpha's disabled providers are folded, Beta lists its two.
		{"", map[string]string{alphaKey: "default-provider,test-provider,spare|relay,lab", betaKey: "test-provider,backup-gateway"}},
		{"   ", map[string]string{alphaKey: "default-provider,test-provider,spare|relay,lab", betaKey: "test-provider,backup-gateway"}},
		// By name, in any case; a search does not fold the disabled ones.
		{"RELAY", map[string]string{alphaKey: "relay"}},
		{"lab gateway", map[string]string{alphaKey: "lab"}},
		// By ID, by address and by protocol-free host.
		{"backup-gateway", map[string]string{betaKey: "backup-gateway"}},
		{"spare.example", map[string]string{alphaKey: "spare"}},
		// By the model Beta's provider keeps, and by the model the agent uses with its current provider.
		{"test-model-mini", map[string]string{betaKey: "backup-gateway"}},
		{"model-large", map[string]string{alphaKey: "test-provider"}},
		// By a word the page shows nowhere.
		{"owner", nil},
		// By the agent's name: all its providers; with a second word, those that say both.
		{"beta agent", map[string]string{betaKey: "test-provider,backup-gateway"}},
		{"beta backup", map[string]string{betaKey: "backup-gateway"}},
		// A word nothing says, or one of two that nothing says together, leaves nothing.
		{"no-such-provider", nil},
		{"relay beta", nil},
	} {
		m.providers.query = test.query
		got := shownIDs(m)
		if len(got) != len(test.want) {
			t.Fatalf("search %q lists %v, want %v", test.query, got, test.want)
		}
		for agent, ids := range test.want {
			if got[agent] != ids {
				t.Fatalf("search %q lists %v, want %v", test.query, got, test.want)
			}
		}
	}

	m.providers.query = ""
	source.mu.Lock()
	defer source.mu.Unlock()
	if source.providerReads != reads || len(source.statsQueries) != queries {
		t.Fatalf("searching read %d times more from Core and queried the stats %d times more", source.providerReads-reads, len(source.statsQueries)-queries)
	}
}

// The models the requests used are searched too, and so are the providers only the request records
// know: a search that finds one of them keeps that section and drops the rest.
func TestSearchReachesTheRequestRecordsToo(t *testing.T) {
	m, _ := startedModel(t, newFakeSource(), PageProviders)
	all := m.unmatchedMatching()
	if len(all) != 1 || all[0].summary.Key.Provider != "second-provider" {
		t.Fatalf("the requests no agent configures = %+v, want Alpha's second-provider", all)
	}
	for query, kept := range map[string]int{"second-provider": 1, "SECOND": 1, "alpha": 1, "beta": 0, "relay": 0} {
		m.providers.query = query
		if got := len(m.unmatchedMatching()); got != kept {
			t.Fatalf("search %q keeps %d unmatched providers, want %d", query, got, kept)
		}
	}

	// A model the requests of a configured provider used finds that provider.
	usage, ok := m.providers.usageOf(alphaKey, agents.ModelProvider{ID: "test-provider", Name: "Test Provider"})
	if !ok || len(usage.models) == 0 {
		t.Fatal("the fixture's requests have no model on Alpha's test-provider")
	}
	m.providers.query = usage.models[0].Key.Model
	found := false
	for _, list := range m.providerLists() {
		if list.agent.Agent == alphaKey && slices.ContainsFunc(list.shown, func(p agents.ModelProvider) bool { return p.ID == "test-provider" }) {
			found = true
		}
	}
	if !found {
		t.Fatalf("a search for the model %q, which requests used with test-provider, did not find it", m.providers.query)
	}
}

// Typed in the field, the text narrows the page as it is typed; a search with no result says so, and
// the button beside the field clears it.
func TestTypingInTheSearchFieldNarrowsThePage(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageProviders)
	m := w.model
	if !hasHit(driver, providersText("search")) || hasHit(driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.clearSearch")) {
		t.Fatal("the page has no search field, or a clear button over an empty one")
	}
	if !paints(driver, "Alpha Agent") || !paints(driver, "Beta Agent") {
		t.Fatal("the page does not list both agents")
	}

	clickNamed(t, driver, providersText("search"))
	if err := driver.Type("backup"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if m.providers.query != "backup" {
		t.Fatalf("the field holds %q after typing", m.providers.query)
	}
	if !paints(driver, "Backup Gateway") || paints(driver, "Alpha Agent") || paints(driver, "Spare") {
		t.Fatal("a search for backup does not leave only Beta's Backup Gateway")
	}

	clickNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.clearSearch"))
	paint(t, driver)
	if m.providers.query != "" || !paints(driver, "Alpha Agent") || !paints(driver, "Spare") {
		t.Fatalf("the clear button left %q and the page without Alpha", m.providers.query)
	}

	m.providers.query = "no-such-provider"
	paint(t, driver)
	if !paints(driver, providersText("noMatch")) || !paints(driver, "no-such-provider") || paints(driver, "Alpha Agent") {
		t.Fatal("a search with no result shows no empty state, or still shows an agent")
	}
}

// An account is shown by its first and last characters only, a quarter of its length from each end
// and at most three, counting characters and not bytes; one of three characters or fewer is all dots.
func TestMaskAccountKeepsTheEnds(t *testing.T) {
	for account, want := range map[string]string{
		"yao.demo@example.test": "yao•••est",
		"Team plan":             "Te•••an",
		"abcd":                  "a•••d",
		"abcdefgh":              "ab•••gh",
		"abc":                   "•••",
		"":                      "•••",
		"用户名称很长的账号":             "用户•••账号",
	} {
		if got := maskAccount(account); got != want {
			t.Fatalf("maskAccount(%q) = %q, want %q", account, got, want)
		}
	}
}

// The switch at the head masks the accounts the page shows; turned off, they show as the plugin
// reported. A key is never among what the switch hides, as it is never shown.
func TestMaskSwitchMasksTheAccountsOfTheProvidersPage(t *testing.T) {
	w, driver, _ := paintedWindow(t, PageProviders)
	m := w.model
	withMoreProviders(m)
	paint(t, driver)
	const email, masked = "yao.demo@example.test", "yao•••est"
	if !paints(driver, email) || paints(driver, masked) {
		t.Fatal("an account is masked before the switch is on")
	}
	clickNamed(t, driver, providersText("maskAccounts"))
	if !m.maskAccounts {
		t.Fatal("the switch did not turn the mask on")
	}
	paint(t, driver)
	if paints(driver, email) || !paints(driver, masked) {
		t.Fatalf("with the mask on the account shows as %v: want only %q", driver.Snapshot().Texts, masked)
	}
	if got := m.accountText("Team plan"); got != "Te•••an" {
		t.Fatalf("accountText = %q", got)
	}
	clickNamed(t, driver, providersText("maskAccounts"))
	paint(t, driver)
	if m.maskAccounts || !paints(driver, email) {
		t.Fatal("the switch did not turn the mask off again")
	}
}

// The switch is the window's choice, kept in its layout file when the window closes and restored by
// the next one; off is the default and is not written.
func TestMaskSwitchIsKeptInTheLayout(t *testing.T) {
	dir := t.TempDir()
	first := openRemembering(t, dir, PageProviders)
	if first.model.maskAccounts {
		t.Fatal("a first window has the mask on")
	}
	layout := first.model.keptLayout(windowplace.Placement{})
	if layout.MaskAccounts {
		t.Fatal("a window with the mask off keeps it on")
	}
	first.closed()
	first.model.running.Wait()
	data, err := os.ReadFile(filepath.Join(dir, layoutFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "maskAccounts") {
		t.Fatalf("the default was written: %s", data)
	}

	second := openRemembering(t, dir, PageLast)
	second.model.setMaskAccounts(true)
	second.closed()
	second.model.running.Wait()
	data, err = os.ReadFile(filepath.Join(dir, layoutFile))
	if err != nil {
		t.Fatal(err)
	}
	var kept windowLayout
	if err := json.Unmarshal(data, &kept); err != nil || !kept.MaskAccounts {
		t.Fatalf("the mask was not written (%v): %s", err, data)
	}

	third := openRemembering(t, dir, PageLast)
	t.Cleanup(func() {
		third.model.close()
		third.model.running.Wait()
	})
	if !third.model.maskAccounts {
		t.Fatal("the next window did not restore the mask")
	}
}
