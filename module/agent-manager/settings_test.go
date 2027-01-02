package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// settingsPage is the module's page as Lithe asks for it and Core checks it.
type settingsPage struct {
	*running
	manifest, view json.RawMessage
}

func (p *settingsPage) send(event map[string]any) {
	p.t.Helper()
	event["instance"] = "settings"
	if event["language"] == nil {
		event["language"] = "en"
	}
	data, err := json.Marshal(event)
	if err != nil {
		p.t.Fatal(err)
	}
	view, _, err := p.service.CallView(p.ctx, pluginservice.ViewCall{
		PluginID: p.module["id"].(string), Manifest: p.manifest, Function: settingsFunction,
		Surface: core.PluginViewSurface{SettingRegionID: "general"}, Event: data, View: p.view,
	})
	if err != nil {
		p.t.Fatal(err)
	}
	p.view = view
}

func (p *settingsPage) change(name string, value any) {
	p.t.Helper()
	p.send(map[string]any{"event": "change", "node": p.node(name).ID, "value": value})
}

func (p *settingsPage) find(name string) *pluginview.Node {
	p.t.Helper()
	nodes, err := pluginview.Decode(p.view)
	if err != nil {
		p.t.Fatal(err)
	}
	for _, node := range nodes {
		if id, _, _ := strings.Cut(node.ID, "."); id == name {
			return &node
		}
	}
	return nil
}

func (p *settingsPage) node(name string) *pluginview.Node {
	p.t.Helper()
	node := p.find(name)
	if node == nil {
		p.t.Fatalf("no control %q in %s", name, p.view)
	}
	return node
}

func (p *settingsPage) wants(name, value string) {
	p.t.Helper()
	if got := string(p.node(name).Value); got != value {
		p.t.Fatalf("%s = %s, want %s", name, got, value)
	}
}

func (p *settingsPage) saved() map[string]any {
	p.t.Helper()
	data, err := os.ReadFile(filepath.Join(p.stateDir(), managerSettings))
	if err != nil {
		p.t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		p.t.Fatal(err)
	}
	return fields
}

func TestTheSettingsPageShowsAndKeepsTheSettings(t *testing.T) {
	r := startLithe(t)
	manifest, err := json.Marshal(r.module)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(r.stateDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	writeImportFixture(t, r.stateDir(), managerSettings, `{"agentAlertsMode":"toast","agentVersionCheckOff":true,"aiGeneration":{"provider":"global:mock","model":"m"},"custom":42}`)
	page := &settingsPage{running: r, manifest: manifest}
	page.send(map[string]any{"event": "open"})
	page.wants(settingPlace, `"editor"`)
	page.wants(settingPermission, `"auto"`)
	page.wants(settingAlerts, `"toast"`)
	page.wants(settingIdle, `"15"`)
	page.wants(settingVersions, `false`)
	page.wants(settingMCP, `false`)
	page.wants(settingKeys, `"file"`)
	if page.find(settingMCPCommand) != nil {
		t.Fatal("the command shows while the search is off")
	}

	page.change(settingPlace, placeSidebar)
	page.change(settingPermission, "full")
	page.wants(settingPlace, `"sidebar"`)
	page.wants(settingPermission, `"full"`)
	page.change(settingAlerts, "panel")
	page.change(settingIdle, "off")
	page.change(settingVersions, true)
	page.wants(settingAlerts, `"panel"`)
	page.wants(settingIdle, `"off"`)
	page.wants(settingVersions, `true`)
	saved := page.saved()
	if saved["agentAlertsMode"] != "panel" || saved["agentIdleMinutes"] != "off" || saved["agentVersionCheckOff"] != nil || saved["custom"] != 42.0 ||
		saved["agentConversationPlace"] != "sidebar" || saved["agentStartPermissions"] != "full" {
		t.Fatalf("saved %v", saved)
	}
	if generation, _ := saved["aiGeneration"].(map[string]any); generation["provider"] != "global:mock" || generation["model"] != "m" {
		t.Fatalf("the generation choice became %v", saved["aiGeneration"])
	}

	// The switch serves MCP clients at once.
	page.change(settingMCP, true)
	page.wants(settingMCP, `true`)
	if _, err := os.Stat(mcpDescriptorPath(r.stateDir())); err != nil {
		t.Fatal(err)
	}
	command := page.node(settingMCPCommand)
	if !strings.Contains(string(command.Value), "-mcp -state") {
		t.Fatalf("command = %s", command.Value)
	}
	page.change(settingMCP, false)
	if _, err := os.Stat(mcpDescriptorPath(r.stateDir())); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the search still serves: %v", err)
	}
	page.send(map[string]any{"event": "open", "language": "zh-Hans"})
}

// testKeychain keeps the keys in memory. It answers a Set once release is closed, when there is one.
type testKeychain struct {
	keys    map[string]string
	err     error
	release chan struct{}
}

func (k *testKeychain) Get(_, key string) (string, error) {
	if secret, ok := k.keys[key]; ok {
		return secret, nil
	}
	return "", credentials.ErrNotFound
}

func (k *testKeychain) Set(_, key, secret string) error {
	if k.release != nil {
		<-k.release
	}
	if k.err == nil {
		k.keys[key] = secret
	}
	return k.err
}

func (k *testKeychain) Delete(_, key string) error {
	delete(k.keys, key)
	return nil
}

// moduleWithKey is a module that keeps one provider key in its file.
func moduleWithKey(t *testing.T, keychain *testKeychain) *module {
	t.Helper()
	keychain.keys = map[string]string{}
	state := t.TempDir()
	m := &module{
		backend: lithe.NewBackend("agent-manager"), state: state,
		providerKeys: credentials.NewProviderKeyStore(filepath.Join(state, managerKeys), keychain, ""),
	}
	if err := m.providerKeys.Set(t.Context(), "mock", "default", fixtureKey); err != nil {
		t.Fatal(err)
	}
	return m
}

func wantKeyStorage(t *testing.T, m *module, mode string) {
	t.Helper()
	if secret, ok, err := m.providerKeys.Get(t.Context(), "mock", "default"); err != nil || !ok || secret != fixtureKey {
		t.Fatalf("the key is lost: %v %v", ok, err)
	}
	if got := m.providerKeys.Mode(); got != mode {
		t.Fatalf("the keys are kept in the %s, want the %s", got, mode)
	}
	kept, err := loadSettings(m.state)
	if err != nil || credentials.NormalizeProviderKeyStorage(kept.KeyStorage) != mode {
		t.Fatalf("the settings name %q: %v", kept.KeyStorage, err)
	}
}

func TestTheProviderKeysMoveWithTheSetting(t *testing.T) {
	m := moduleWithKey(t, &testKeychain{})
	for _, mode := range []string{credentials.ProviderKeyStorageKeychain, credentials.ProviderKeyStorageFile} {
		if err := m.changeSetting(settingKeys, mode); err != nil {
			t.Fatal(err)
		}
		wantKeyStorage(t, m, mode)
	}
}

func TestAKeychainThatRefusesKeepsTheKeysWhereTheyAre(t *testing.T) {
	refused := errors.New("refused")
	m := moduleWithKey(t, &testKeychain{err: refused})
	if err := m.changeSetting(settingKeys, credentials.ProviderKeyStorageKeychain); !errors.Is(err, refused) {
		t.Fatalf("err = %v", err)
	}
	wantKeyStorage(t, m, credentials.ProviderKeyStorageFile)
}

// A keychain can ask the user for as long as it likes; the page answers meanwhile.
func TestThePageAnswersWhileTheKeychainAsks(t *testing.T) {
	keychain := &testKeychain{release: make(chan struct{})}
	m := moduleWithKey(t, keychain)
	if err := m.changeSetting(settingKeys, credentials.ProviderKeyStorageKeychain); err != nil {
		t.Fatal(err)
	}
	moving := m.settings.keys.Load()
	page, err := json.Marshal(m.settingsNodes(i18n.English, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !moving.running() || !strings.Contains(string(page), "Moving the keys") {
		t.Fatalf("the page does not say the keys are being moved: %s", page)
	}
	if err := m.changeSetting(settingKeys, credentials.ProviderKeyStorageKeychain); !errors.Is(err, errKeySwitchRunning) {
		t.Fatalf("a second switch: %v", err)
	}
	close(keychain.release)
	select {
	case <-moving.done:
	case <-time.After(testTimeout):
		t.Fatal("the switch does not end")
	}
	wantKeyStorage(t, m, credentials.ProviderKeyStorageKeychain)
}

func TestTheSearchStaysOffWhenItCannotServe(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	writeImportFixture(t, filepath.Dir(state), "state", "a file")
	m := &module{backend: lithe.NewBackend("agent-manager"), state: state}
	if err := m.setMCPSearch(true); err == nil || m.settings.get().MCPSearch {
		t.Fatalf("the switch is on: %v", err)
	}
}
