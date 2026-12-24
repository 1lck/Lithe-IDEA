package settingswindow

import (
	"slices"
	"sync"
	"testing"

	"github.com/vivaui/viva/gfx"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// fakeAgentSessions is the workbench side of the Agents page: it records each choice and
// shows it in the next State, as the workbench does once it saved the choice.
type fakeAgentSessions struct {
	mu         sync.Mutex
	state      AgentSessionsState
	allowed    []string
	search     []bool
	alerts     []string
	checks     []bool
	keyStorage []string
	idle       []string
}

func (f *fakeAgentSessions) State() AgentSessionsState {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.state
	state.Plugins = slices.Clone(f.state.Plugins)
	return state
}

func (f *fakeAgentSessions) SetAllowed(pluginID string, allowed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	word := "off"
	if allowed {
		word = "on"
	}
	f.allowed = append(f.allowed, pluginID+"="+word)
	for i := range f.state.Plugins {
		if f.state.Plugins[i].PluginID == pluginID {
			f.state.Plugins[i].Allowed = allowed
		}
	}
}

func (f *fakeAgentSessions) SetMCPSearch(allowed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.search = append(f.search, allowed)
	f.state.MCPSearch = allowed
}

func (f *fakeAgentSessions) SetAlertsMode(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alerts = append(f.alerts, mode)
	f.state.AlertsMode = mode
}

func (f *fakeAgentSessions) SetIdleMinutes(minutes string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.idle = append(f.idle, minutes)
	f.state.IdleMinutes = minutes
}

func (f *fakeAgentSessions) idleChoices() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.idle)
}

func (f *fakeAgentSessions) SetVersionCheck(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks = append(f.checks, on)
	f.state.VersionCheck = on
}

func (f *fakeAgentSessions) SetProviderKeyStorage(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	normalized := NormalizeProviderKeyStorage(mode)
	f.keyStorage = append(f.keyStorage, normalized)
	f.state.ProviderKeyStorage = normalized
}

func (f *fakeAgentSessions) versionChoices() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.checks)
}

func (f *fakeAgentSessions) choices() ([]string, []bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.allowed), slices.Clone(f.search)
}

func (f *fakeAgentSessions) alertChoices() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.alerts)
}

func (f *fakeAgentSessions) keyStorageChoices() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.keyStorage)
}

// TestAgentsSwitchesApplyWhenFlipped covers the Agents page's switches: opening the page
// writes nothing, and each click on a plugin's switch or the MCP search switch reaches the
// workbench once with the flipped value, which the switch then shows.
func TestAgentsSwitchesApplyWhenFlipped(t *testing.T) {
	loader := &fakeAgentSessions{state: AgentSessionsState{Loaded: true, Plugins: []AgentSessionPlugin{
		{PluginID: "dev.lithe.test.agent", Name: "Test Agent Plugin", Agents: []string{"Test Agent"}},
	}}}
	w := newWindow(NewController(Options{Agents: loader}), Values{})
	w.sess.page = pageAgents
	d := openWindow(t, w)
	search := i18n.Shared(w.marketLanguage(), "desktop.agents.settings.mcpSearchSwitch")

	for _, label := range []string{"Test Agent Plugin", search} {
		if hit := d.hit(label); hit.Role != gfx.RoleSwitch || hit.Checked {
			t.Fatalf("%q shows %+v, want an unchecked switch", label, hit)
		}
	}
	if allowed, searches := loader.choices(); len(allowed) != 0 || len(searches) != 0 {
		t.Fatalf("opening the page wrote %v and %v", allowed, searches)
	}

	d.click("Test Agent Plugin")
	d.until("the plugin's switch on", func() bool { return d.hit("Test Agent Plugin").Checked })
	d.click(search)
	d.until("the search switch on", func() bool { return d.hit(search).Checked })
	d.click("Test Agent Plugin")
	d.until("the plugin's switch off", func() bool { return !d.hit("Test Agent Plugin").Checked })

	allowed, searches := loader.choices()
	if want := []string{"dev.lithe.test.agent=on", "dev.lithe.test.agent=off"}; !slices.Equal(allowed, want) {
		t.Fatalf("the plugin's switch wrote %v, want %v", allowed, want)
	}
	if want := []bool{true}; !slices.Equal(searches, want) {
		t.Fatalf("the search switch wrote %v, want %v", searches, want)
	}
	if alerts := loader.alertChoices(); len(alerts) != 0 {
		t.Fatalf("toggling switches unexpectedly changed alerts mode: %v", alerts)
	}
}

// TestAgentsVersionCheckSwitchFollowsTheSetting covers the switch for the AI management window's
// newest-version check: it shows what the workbench holds, opening the page writes nothing, and a
// click reaches the workbench once with the flipped value.
func TestAgentsVersionCheckSwitchFollowsTheSetting(t *testing.T) {
	loader := &fakeAgentSessions{state: AgentSessionsState{Loaded: true, VersionCheck: true}}
	w := newWindow(NewController(Options{Agents: loader}), Values{})
	w.sess.page = pageAgents
	d := openWindow(t, w)
	label := i18n.Shared(w.marketLanguage(), "desktop.agents.settings.versionsSwitch")

	if hit := d.hit(label); hit.Role != gfx.RoleSwitch || !hit.Checked {
		t.Fatalf("%q shows %+v, want a checked switch", label, hit)
	}
	if got := loader.versionChoices(); len(got) != 0 {
		t.Fatalf("opening the page wrote %v", got)
	}
	d.click(label)
	d.until("the check switched off", func() bool { return !d.hit(label).Checked })
	d.click(label)
	d.until("the check switched on", func() bool { return d.hit(label).Checked })
	if got, want := loader.versionChoices(), []bool{false, true}; !slices.Equal(got, want) {
		t.Fatalf("the switch wrote %v, want %v", got, want)
	}
}

func TestAgentsAlertsModeSelectorUpdatesChoice(t *testing.T) {
	loader := &fakeAgentSessions{state: AgentSessionsState{Loaded: true}}
	w := newWindow(NewController(Options{Agents: loader}), Values{})
	w.sess.page = pageAgents
	d := openWindow(t, w)
	lang := w.marketLanguage()
	label := i18n.Shared(lang, "desktop.agents.settings.alertsLabel")
	indicators := i18n.Shared(lang, "desktop.agents.settings.alertsIndicators")
	toast := i18n.Shared(lang, "desktop.agents.settings.alertsToast")
	panel := i18n.Shared(lang, "desktop.agents.settings.alertsPanel")

	if !d.text(indicators) {
		t.Fatalf("default alerts mode %q not shown", indicators)
	}
	if alerts := loader.alertChoices(); len(alerts) != 0 {
		t.Fatalf("opening the page wrote alerts mode %v", alerts)
	}

	d.click(label)
	d.click(toast)
	d.until("toast alerts mode shown", func() bool { return d.text(toast) })

	d.click(label)
	d.click(panel)
	d.until("panel-only alerts mode shown", func() bool { return d.text(panel) })

	if got, want := loader.alertChoices(), []string{AgentAlertsToast, AgentAlertsPanelOnly}; !slices.Equal(got, want) {
		t.Fatalf("alerts mode writes = %v, want %v", got, want)
	}
	d.click(w.text.Settings.RestoreDefaults)
	d.until("reset alerts mode shown", func() bool { return d.text(indicators) })
	defaultMode := defaultWorkbenchPreferences(t).AgentAlertsMode.Default
	if got := loader.alertChoices(); len(got) != 3 || got[2] != defaultMode {
		t.Fatalf("alerts mode writes after reset = %v", got)
	}
	// Restore Defaults must still notify the owner when loader.State() already reports the
	// default, so an in-flight edit or unknown persisted value cannot survive the reset.
	d.click(w.text.Settings.RestoreDefaults)
	d.pump()
	if got := loader.alertChoices(); len(got) != 4 || got[3] != defaultMode {
		t.Fatalf("explicit Restore Defaults did not notify owner while state matched default: %v", got)
	}
}

// The page shows Core's default as one, saves another choice, and Restore Defaults puts it back.
func TestAgentsIdleMinutesSelectorUpdatesChoice(t *testing.T) {
	loader := &fakeAgentSessions{state: AgentSessionsState{Loaded: true}}
	w := newWindow(NewController(Options{Agents: loader}), Values{})
	w.sess.page = pageAgents
	d := openWindow(t, w)
	lang := w.marketLanguage()
	byDefault := defaultWorkbenchPreferences(t).AgentIdleMinutes.Default
	shownDefault := i18n.SharedFormat(lang, "desktop.agents.settings.idleMinutesDefault", map[string]string{"minutes": byDefault})
	never := i18n.Shared(lang, "desktop.agents.settings.idleNever")
	if !slices.Contains(agentIdleChoices, byDefault) || !d.text(shownDefault) {
		t.Fatalf("the default %q is not offered and shown", byDefault)
	}
	d.click(i18n.Shared(lang, "desktop.agents.settings.idleLabel"))
	d.click(never)
	d.until("the choice shown", func() bool { return d.text(never) && !d.text(shownDefault) })
	d.click(w.text.Settings.RestoreDefaults)
	d.until("the default shown", func() bool { return d.text(shownDefault) })
	if got, want := loader.idleChoices(), []string{AgentIdleNever, byDefault}; !slices.Equal(got, want) {
		t.Fatalf("choices = %v, want %v", got, want)
	}
}

func TestAgentsSelectsCommitViaKeyboard(t *testing.T) {
	loader := &fakeAgentSessions{state: AgentSessionsState{Loaded: true}}
	w := newWindow(NewController(Options{Agents: loader}), Values{})
	w.sess.page = pageAgents
	d := openWindow(t, w)
	lang := w.marketLanguage()

	alertsLabel := i18n.Shared(lang, "desktop.agents.settings.alertsLabel")
	toast := i18n.Shared(lang, "desktop.agents.settings.alertsToast")
	indicators := i18n.Shared(lang, "desktop.agents.settings.alertsIndicators")
	alertsHit, ok := findRoleHit(d, alertsLabel, gfx.RoleCombobox)
	if !ok || alertsHit.Disabled {
		t.Fatalf("alerts mode select hit = %+v (ok=%v)", alertsHit, ok)
	}
	focusHitByTab(t, d, alertsHit.ID, "alerts mode")
	d.key(gfx.KeyEnter)
	d.pump()
	d.key(gfx.KeyDown)
	d.key(gfx.KeyEnter)
	d.pump()
	waitSettingsEffect(t, d, "alerts mode keyboard switch to toast", func() bool {
		return slices.Equal(loader.alertChoices(), []string{AgentAlertsToast}) && d.text(toast)
	})
	alertsHit, ok = findRoleHit(d, alertsLabel, gfx.RoleCombobox)
	if !ok || alertsHit.Disabled {
		t.Fatalf("alerts mode select hit after switch = %+v (ok=%v)", alertsHit, ok)
	}
	focusHitByTab(t, d, alertsHit.ID, "alerts mode")
	d.key(gfx.KeyEnter)
	d.pump()
	d.key(gfx.KeyUp)
	d.key(gfx.KeyEnter)
	d.pump()
	waitSettingsEffect(t, d, "alerts mode keyboard switch back to indicators", func() bool {
		return slices.Equal(loader.alertChoices(), []string{AgentAlertsToast, AgentAlertsIndicators}) && d.text(indicators)
	})

	storageLabel := i18n.Shared(lang, "desktop.agents.settings.providerKeyStorageLabel")
	keychain := i18n.Shared(lang, "desktop.agents.settings.providerKeyStorageKeychain")
	file := i18n.Shared(lang, "desktop.agents.settings.providerKeyStorageFile")
	storageHit, ok := findRoleHit(d, storageLabel, gfx.RoleCombobox)
	if !ok || storageHit.Disabled {
		t.Fatalf("provider key storage select hit = %+v (ok=%v)", storageHit, ok)
	}
	focusHitByTab(t, d, storageHit.ID, "provider key storage")
	d.key(gfx.KeyEnter)
	d.pump()
	d.key(gfx.KeyDown)
	d.key(gfx.KeyEnter)
	d.pump()
	waitSettingsEffect(t, d, "provider key storage keyboard switch to keychain", func() bool {
		return slices.Equal(loader.keyStorageChoices(), []string{ProviderKeyStorageKeychain}) && d.text(keychain)
	})
	storageHit, ok = findRoleHit(d, storageLabel, gfx.RoleCombobox)
	if !ok || storageHit.Disabled {
		t.Fatalf("provider key storage select hit after switch = %+v (ok=%v)", storageHit, ok)
	}
	focusHitByTab(t, d, storageHit.ID, "provider key storage")
	d.key(gfx.KeyEnter)
	d.pump()
	d.key(gfx.KeyUp)
	d.key(gfx.KeyEnter)
	d.pump()
	waitSettingsEffect(t, d, "provider key storage keyboard switch back to file", func() bool {
		return slices.Equal(loader.keyStorageChoices(), []string{ProviderKeyStorageKeychain, ProviderKeyStorageFile}) && d.text(file)
	})
}
