package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/library"
)

type importFixture struct {
	base, desktop, library, plugins, state string
}

func importProfile(t *testing.T) importFixture {
	t.Helper()
	base := t.TempDir()
	desktop := filepath.Join(base, store.Directory)
	plugins := filepath.Join(desktop, "plugins")
	return importFixture{base, desktop, filepath.Join(desktop, "agent-library"), plugins, pluginpkg.DataRoot(plugins, managerID)}
}

func (f importFixture) run(t *testing.T) (*agentSettings, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	return migrateDesktop(ctx, f.base, f.plugins, f.state)
}

func writeImportFixture(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func importResult(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func wantAbsent(t *testing.T, dir, name string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("unexpected migration output")
	}
}

const fixtureList = `{"providers":[{"id":"mock","name":"Fixture","protocol":"chatCompletions","baseUrl":"https://example.invalid","accounts":[{"id":"a"},{"id":"b"}],"activeAccount":"b","models":[{"id":"m","selected":true}]}]}`
const fixtureKeys = `{"version":1,"keys":{"mock/a":"fixture-a","mock/b":"fixture-b","unused/b":"orphan"}}`

func TestDesktopImportRoundTrip(t *testing.T) {
	f := importProfile(t)
	// Use the library's own on-disk representation rather than deriving a fixture
	// from the importer's types. No provider connection or CLI is needed.
	ctx := core.WithOrigin(t.Context(), core.Origin{Operation: "generation-test", Trigger: "test.aiProviders"})
	kernel := libraryClient()
	if err := kernel.ConfigureLibrary(ctx, agents.LibraryConfig{Directory: f.library, UserHome: f.base}); err != nil {
		t.Fatal("could not configure fixture library")
	}
	_, err := kernel.SaveGlobalProvider(ctx, agents.GlobalProvider{
		ID: "mock", Name: "Fixture", BaseURL: "https://example.invalid/v1", Protocol: "chatCompletions",
		ActiveAccount: "b", Accounts: []agents.GlobalAccount{{ID: "a"}, {ID: "b"}},
		Models: []agents.GlobalModel{{ID: "other"}, {ID: "m", Selected: true}},
	}, "")
	if err != nil {
		t.Fatal("could not save fixture provider")
	}
	writeImportFixture(t, f.library, "ai-provider-keys.json", fixtureKeys)
	writeImportFixture(t, f.library, "models.json", `{"agents":{"test/sample":{"activeGlobal":["mock/m"],"hideBuiltin":true}}}`)
	writeImportFixture(t, f.library, "saved-providers.json", `{"agents":{}}`)
	writeImportFixture(t, f.library, "other.json", `{"unrelated":"private-fixture"}`)
	writeImportFixture(t, f.desktop, "settings.json", `{"agentSessionConsent":{"allowed":true,"denied":false},"agentAlertsMode":"toast","agentIdleMinutes":"off","agentVersionCheckOff":true,"aiGeneration":{"provider":"global:mock","model":"m","customInstructions":"private-fixture"},"unrelated":"private-fixture"}`)
	initial := map[string][]byte{}
	for _, name := range []string{"settings.json", "agent-library/ai-providers.json", "agent-library/ai-provider-keys.json", "agent-library/models.json", "agent-library/saved-providers.json"} {
		initial[name] = importResult(t, f.desktop, name)
	}
	s, err := f.run(t)
	if err != nil || s == nil || s.MCPSearch || !s.VersionCheckOff {
		t.Fatal("desktop settings were not preserved")
	}
	if bytes.Contains(importResult(t, f.state, managerSettings), []byte("agentSessionConsent")) {
		t.Fatal("the old session consent was imported")
	}
	m, err := newModuleForImportTest(ctx, f, s)
	if err != nil {
		t.Fatal("could not open imported library")
	}
	w := workspace{m: m}
	if w.IdleAfter() != 0 || w.Alerts() != agentchat.AlertsToast {
		t.Fatal("chat ignored imported preferences")
	}
	if s.Generation.Provider != "global:mock" || s.Generation.Model != "m" {
		t.Fatal("fixture provider was not pinned")
	}
	provider, err := m.resolveGenerationProvider(ctx, "", "", false)
	if err != nil || provider.Model != "m" || provider.APIKey != "fixture-b" {
		t.Fatal("generation did not use the selected model and account")
	}
	for name, data := range initial {
		if !bytes.Equal(data, importResult(t, f.desktop, name)) {
			t.Fatal("source changed")
		}
	}
	for _, name := range []string{"agent-library/models.json", "agent-library/saved-providers.json"} {
		if !bytes.Equal(initial[name], importResult(t, f.state, name)) {
			t.Fatal("lost per-agent preferences")
		}
	}
	wantAbsent(t, f.state, "agent-library/other.json")
	wantAbsent(t, f.state, "agent-library/ai-provider-keys.json")
	if err := filepath.WalkDir(f.state, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte("private-fixture")) || bytes.Contains(data, []byte("orphan")) || (entry.Name() != "provider-keys.json" && bytes.Contains(data, []byte("fixture-b"))) {
			t.Fatal("private data crossed its storage boundary")
		}
		if entry.Name() == "provider-keys.json" && runtime.GOOS != "windows" {
			info, err := entry.Info()
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatal("key file is not private")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// libraryClient has only the library behind it.
func libraryClient() *agents.Client {
	return agents.NewClient(library.New(nil, adapter.New(nil), func(string, error) {}))
}

func newModuleForImportTest(ctx context.Context, f importFixture, s *agentSettings) (*module, error) {
	kernel := libraryClient()
	if err := kernel.ConfigureLibrary(ctx, agents.LibraryConfig{Directory: filepath.Join(f.state, "agent-library"), UserHome: f.base}); err != nil {
		return nil, err
	}
	keys := credentials.NewProviderKeyStore(filepath.Join(f.state, "provider-keys.json"), nil, credentials.ProviderKeyStorageFile)
	m := &module{kernel: kernel, providerKeys: keys, libraryReady: true}
	m.settings.current.Store(s)
	return m, nil
}

func TestDesktopImportRetryAndPreservation(t *testing.T) {
	f := importProfile(t)
	writeImportFixture(t, f.library, "ai-providers.json", fixtureList)
	writeImportFixture(t, f.library, "ai-provider-keys.json", fixtureKeys)
	writeImportFixture(t, f.state, "provider-keys.json", `{"version":1,"keys":{"mock/a":"module","other/c":"keep"}}`)
	writeImportFixture(t, f.state, "agent-settings.json", `{"agentSessionsMcpSearch":true,"agentIdleMinutes":"30","custom":42}`)
	local := filepath.Join(f.state, "agent-library")
	writeImportFixture(t, local, "ai-providers.json", `{"providers":[{"id":"other","name":"Existing","protocol":"responses","baseUrl":"https://other.invalid"}]}`)
	writeImportFixture(t, local, "models.json", `{"agents":{"owned":{"hideBuiltin":true}}}`)
	writeImportFixture(t, f.library, "models.json", `{"agents":`)
	if _, err := f.run(t); err != errImport {
		t.Fatal("invalid source not rejected with a safe error")
	}
	wantAbsent(t, f.state, importMarker)
	writeImportFixture(t, f.library, "models.json", `{"agents":{"owned":{},"new":{"activeGlobal":["mock/m"]}}}`)
	s, err := f.run(t)
	if err != nil || !s.MCPSearch || s.IdleMinutes != "30" || !bytes.Contains(importResult(t, f.state, "agent-settings.json"), []byte(`"custom":42`)) {
		t.Fatal("retry lost existing module settings")
	}
	var list providerList
	if json.Unmarshal(importResult(t, local, "ai-providers.json"), &list) != nil || len(list.Providers) != 2 || list.Providers[0].ID != "other" || list.Providers[1].ID != "mock" {
		t.Fatal("retry duplicated or replaced providers")
	}
	var keys keyFile
	if json.Unmarshal(importResult(t, f.state, "provider-keys.json"), &keys) != nil || len(keys.Keys) != 3 || keys.Keys["mock/a"] != "module" || keys.Keys["mock/b"] != "fixture-b" || keys.Keys["other/c"] != "keep" {
		t.Fatal("key merge ignored local ownership")
	}
	models := importResult(t, local, "models.json")
	if !bytes.Contains(models, []byte("mock/m")) || !bytes.Contains(models, []byte(`"hideBuiltin":true`)) {
		t.Fatal("activation merge discarded settings")
	}
	// After completion even a corrupt old profile must no longer be consulted.
	writeImportFixture(t, f.desktop, "settings.json", "invalid")
	if err := os.Remove(filepath.Join(f.state, "provider-keys.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(t); err != nil {
		t.Fatal("completed import consulted the old profile")
	}
	wantAbsent(t, f.state, "provider-keys.json")
}

func TestDesktopImportNoCrossProviderKeys(t *testing.T) {
	f := importProfile(t)
	writeImportFixture(t, f.library, "ai-providers.json", fixtureList)
	writeImportFixture(t, f.library, "ai-provider-keys.json", fixtureKeys)
	writeImportFixture(t, filepath.Join(f.state, "agent-library"), "ai-providers.json", `{"providers":[{"id":"mock","baseUrl":"https://different.invalid","accounts":[{"id":"a"}]}]}`)
	if _, err := f.run(t); err != nil {
		t.Fatal(err)
	}
	wantAbsent(t, f.state, "provider-keys.json")
}

func TestDesktopImportKeychainStaysInKeychain(t *testing.T) {
	f := importProfile(t)
	writeImportFixture(t, f.desktop, "settings.json", `{"providerKeyStorage":"keychain"}`)
	writeImportFixture(t, f.library, "ai-providers.json", fixtureList)
	writeImportFixture(t, f.library, "ai-provider-keys.json", "stale file must not be read")
	s, err := f.run(t)
	if err != nil || s == nil || s.KeyStorage != "keychain" || s.MCPSearch {
		t.Fatal("keychain or default-deny consent changed")
	}
	wantAbsent(t, f.state, "provider-keys.json")
}

func TestDesktopImportRejectsConflictingKeychainEndpoint(t *testing.T) {
	f := importProfile(t)
	writeImportFixture(t, f.desktop, "settings.json", `{"providerKeyStorage":"keychain"}`)
	writeImportFixture(t, f.library, "ai-providers.json", fixtureList)
	local := filepath.Join(f.state, "agent-library")
	const existing = `{"providers":[{"id":"mock","baseUrl":"https://different.invalid","accounts":[{"id":"a"}]}]}`
	writeImportFixture(t, local, "ai-providers.json", existing)
	if _, err := f.run(t); err != errImport {
		t.Fatal("keychain would have been exposed to a different endpoint")
	}
	if string(importResult(t, local, "ai-providers.json")) != existing {
		t.Fatal("module provider was overwritten")
	}
	wantAbsent(t, f.state, importMarker)
	wantAbsent(t, f.state, managerSettings)
	wantAbsent(t, f.state, managerKeys)
}

func TestDesktopImportEmptyAndIsolatedProfiles(t *testing.T) {
	f := importProfile(t)
	s, err := f.run(t)
	if err != nil || s != nil {
		t.Fatal("fresh module defaults changed")
	}
	wantAbsent(t, f.state, importMarker)
	writeImportFixture(t, f.library, "ai-providers.json", fixtureList)
	writeImportFixture(t, f.library, "ai-provider-keys.json", fixtureKeys)
	f.state = t.TempDir()
	if _, err := f.run(t); err != errImport {
		t.Fatal("accepted a destination outside the plugin profile")
	}
	wantAbsent(t, f.state, managerKeys)
	wantAbsent(t, f.state, importMarker)
}

func TestDesktopImportStartupUsesOnlyDefaultState(t *testing.T) {
	// Exercise platform-specific profile lookup with every base redirected.
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, home)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal("fixture config directory unavailable")
	}
	plugins, err := pluginpkg.DefaultRoot()
	if err != nil {
		t.Fatal("fixture plugin directory unavailable")
	}
	for _, dir := range []string{base, plugins} {
		rel, err := filepath.Rel(home, dir)
		if err != nil || !filepath.IsLocal(rel) {
			t.Fatal("profile escaped fixture home")
		}
	}
	writeImportFixture(t, filepath.Join(base, store.Directory), "settings.json", `{"agentSessionConsent":{"fixture":true},"agentIdleMinutes":"30"}`)
	custom := t.TempDir()
	if s, err := desktopSettings(custom); err != nil || s != nil {
		t.Fatal("custom install imported a desktop profile")
	}
	wantAbsent(t, custom, managerSettings)
	state := pluginpkg.DataRoot(plugins, managerID)
	m, err := newModule(nil, nil, state)
	if err != nil || m.settings.get().MCPSearch {
		t.Fatal("startup did not apply the old settings")
	}
	if w := (&workspace{m: m}); w.IdleAfter() != 30*time.Minute {
		t.Fatal("startup ignored the old idle timeout")
	}
}

func TestDesktopImportUnsafePaths(t *testing.T) {
	for _, kind := range []string{"source-dir", "source-key", "target-dir", "target-key", "marker", "traversal", "invalid-key", "oversize"} {
		t.Run(kind, func(t *testing.T) {
			f := importProfile(t)
			outside := t.TempDir()
			writeImportFixture(t, outside, "private", fixtureKeys)
			writeImportFixture(t, f.library, "ai-providers.json", fixtureList)
			if err := os.MkdirAll(f.state, 0o700); err != nil {
				t.Fatal(err)
			}
			link := func(target, path string) {
				if err := os.Symlink(target, path); err != nil {
					if runtime.GOOS == "windows" {
						t.Skip("symlink creation unavailable")
					}
					t.Fatal(err)
				}
			}
			switch kind {
			case "source-dir":
				link(outside, filepath.Join(f.library, "ai-provider-icons"))
			case "source-key":
				link(filepath.Join(outside, "private"), filepath.Join(f.library, "ai-provider-keys.json"))
			case "target-dir":
				link(outside, filepath.Join(f.state, "agent-library"))
			case "target-key":
				link(filepath.Join(outside, "private"), filepath.Join(f.state, "provider-keys.json"))
			case "marker":
				link(filepath.Join(outside, "private"), filepath.Join(f.state, importMarker))
			case "traversal":
				writeImportFixture(t, f.library, "ai-providers.json", `{"providers":[{"id":"../private"}]}`)
			case "invalid-key":
				writeImportFixture(t, f.library, "ai-provider-keys.json", `{"version":1,"keys":{"mock/a":"fixture-secret"}`)
			case "oversize":
				writeImportFixture(t, f.library, "ai-provider-keys.json", "")
				if err := os.Truncate(filepath.Join(f.library, "ai-provider-keys.json"), maxImportBytes+1); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.run(t); err != errImport {
				t.Fatal("unsafe input succeeded or exposed a raw error")
			}
			if kind != "marker" {
				wantAbsent(t, f.state, importMarker)
			}
			if string(importResult(t, outside, "private")) != fixtureKeys {
				t.Fatal("modified an external file")
			}
			wantAbsent(t, outside, "ai-providers.json")
		})
	}
}
