package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildconfig"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/headless"
)

type fakeBuildNativeConfigHost struct {
	mu          sync.Mutex
	requireAsk  bool
	readErr     error
	readErrByID map[string]error
	saveErr     error
	stale       bool
	readCalls   []bool
	readUsers   []bool
	savedEdits  []core.BuildConfigurationEdits
	session     BuildNativeConfigSession
	saveStarted chan struct{}
	releaseSave chan struct{}
	blockNext   bool
}

func newFakeBuildNativeConfigHost(target WorkspaceBuildNativeConfig) *fakeBuildNativeConfigHost {
	return &fakeBuildNativeConfigHost{
		session: BuildNativeConfigSession{
			Target: target,
			Captured: buildconfig.CapturedSnapshot{
				Snapshot: core.BuildConfigurationSnapshot{
					Format:  core.BuildConfigurationFormat,
					Version: core.BuildConfigurationVersion,
				},
				Sources: []buildconfig.CapturedSource{
					{
						Source: core.BuildConfigurationSource{
							ID:       "installation",
							Scope:    core.BuildConfigurationScopeInstallation,
							URI:      "file:///fixture/install/settings.properties",
							Revision: "missing",
							Writable: false,
							Fields: []core.BuildConfigurationField{{
								ID:              "localRepository",
								Kind:            core.BuildConfigurationFieldDirectory,
								Value:           json.RawMessage(`"/install/repo"`),
								EffectiveValue:  json.RawMessage(`"/install/repo"`),
								EffectiveSource: "installation",
							}},
						},
						DisplayPath: "/fixture/install/settings.properties",
						Editable:    false,
					},
					{
						Source: core.BuildConfigurationSource{
							ID:       "workspace",
							Scope:    core.BuildConfigurationScopeWorkspace,
							URI:      "file:///fixture/project/settings.properties",
							Revision: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
							Writable: true,
							Fields: []core.BuildConfigurationField{
								{
									ID:              "localRepository",
									Kind:            core.BuildConfigurationFieldDirectory,
									Value:           json.RawMessage("null"),
									EffectiveValue:  json.RawMessage(`"/install/repo"`),
									EffectiveSource: "installation",
								},
								{
									ID:              "offline",
									Kind:            core.BuildConfigurationFieldBoolean,
									Value:           json.RawMessage("false"),
									EffectiveValue:  json.RawMessage("false"),
									EffectiveSource: "workspace",
								},
								{
									ID:              "activeProfiles",
									Kind:            core.BuildConfigurationFieldStringList,
									Value:           json.RawMessage(`["ci"]`),
									EffectiveValue:  json.RawMessage(`["ci"]`),
									EffectiveSource: "workspace",
								},
							},
						},
						DisplayPath: "/fixture/project/settings.properties",
						Editable:    true,
					},
				},
			},
		},
	}
}

func (f *fakeBuildNativeConfigHost) ReadBuildNativeConfiguration(_ context.Context, instanceID string, allowProjectTool, userInitiated bool) (BuildNativeConfigSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readCalls = append(f.readCalls, allowProjectTool)
	f.readUsers = append(f.readUsers, userInitiated)
	if f.requireAsk && !allowProjectTool {
		return BuildNativeConfigSession{}, buildconfig.ErrExplicitReadRequired
	}
	if err := f.readErrByID[instanceID]; err != nil {
		return BuildNativeConfigSession{}, err
	}
	if f.readErr != nil {
		return BuildNativeConfigSession{}, f.readErr
	}
	return f.session, nil
}

func (f *fakeBuildNativeConfigHost) SaveBuildNativeConfiguration(ctx context.Context, session BuildNativeConfigSession, edits core.BuildConfigurationEdits) (BuildNativeConfigSession, error) {
	f.mu.Lock()
	block := f.blockNext
	started := f.saveStarted
	release := f.releaseSave
	f.blockNext = false
	f.savedEdits = append(f.savedEdits, edits)
	saveErr := f.saveErr
	f.mu.Unlock()
	if block {
		if started != nil {
			close(started)
		}
		select {
		case <-release:
		case <-ctx.Done():
			return session, ctx.Err()
		}
	}
	if saveErr != nil {
		return session, saveErr
	}
	return session, nil
}

func (f *fakeBuildNativeConfigHost) IsBuildNativeConfigurationStale(_ BuildNativeConfigSession) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stale
}

func TestBuildNativeConfigViewOnInstalledSettingsTab(t *testing.T) {
	target := WorkspaceBuildNativeConfig{
		InstanceID:    "inst-1",
		PluginID:      "dev.lithe.test.native",
		BuildSystemID: "fixture",
		Name:          "Fixture Build",
		ProjectKey:    "project-1",
		Trusted:       true,
	}
	host := newFakeBuildNativeConfigHost(target)
	host.requireAsk = true
	fetch := func(context.Context) (marketplace.Snapshot, error) {
		return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: target.PluginID, Name: "Fixture Native", LatestVersion: "1.0.0"}}}}, nil
	}
	ctrl := NewController(Options{
		Text:              func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:          func() i18n.Language { return i18n.English },
		SystemLanguage:    i18n.English,
		BuildNativeConfig: host,
		Marketplace:       fetch, MarketplaceInstalled: fetch,
		PluginState: func(string) PluginState { return PluginState{Installed: true, Enabled: true, Version: "1.0.0"} },
		InstalledPlugins: func() []PluginFacts {
			return []PluginFacts{{ID: target.PluginID, Name: "Fixture Native", Version: "1.0.0", Settings: 0}}
		},
	})
	ctrl.SetWorkspaceBuildNativeConfigs([]WorkspaceBuildNativeConfig{target})
	w := newWindow(ctrl, Values{Theme: "light", Language: i18n.English.Code()})
	w.sess.page = pagePlugins
	w.installed.tab = installedSettings
	w.installed.selected = target.PluginID
	config := w.config()
	config.Height = 1000
	session, err := headless.Open(config, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	d := &windowDriver{t: t, w: w, driver: session.Driver()}

	// Automatic read hits explicit-read gate and is NOT marked userInitiated.
	d.until("explicit read gate", func() bool {
		return w.buildNativeConfig != nil && w.buildNativeConfig.needsRead && !w.buildNativeConfig.busy()
	})
	host.mu.Lock()
	autoInitiated := host.readUsers[0]
	host.mu.Unlock()
	if autoInitiated {
		t.Fatal("automatic initial read must pass userInitiated=false")
	}

	d.click("Read using project tool")
	d.until("snapshot loaded after explicit read", func() bool {
		return w.buildNativeConfig.loaded && !w.buildNativeConfig.busy()
	})
	host.mu.Lock()
	explicitInitiated := host.readUsers[len(host.readUsers)-1]
	host.mu.Unlock()
	if !explicitInitiated {
		t.Fatal("explicit read button must pass userInitiated=true")
	}

	// Toggle offline via the real switch control; un-overridden localRepository stays untouched.
	d.click("offline")
	d.until("workspace source dirty", func() bool {
		return w.buildNativeConfig.sourceDirty("workspace")
	})
	d.click("Save")
	d.until("save finished", func() bool {
		host.mu.Lock()
		defer host.mu.Unlock()
		return len(host.savedEdits) == 1 && !w.buildNativeConfig.busy()
	})
	host.mu.Lock()
	edits := host.savedEdits[0]
	host.mu.Unlock()
	if edits.SourceID != "workspace" || len(edits.Values) != 1 || string(edits.Values["offline"]) != "true" {
		t.Fatalf("saved edits = %+v, want only offline=true", edits)
	}
	if _, leaked := edits.Values["localRepository"]; leaked {
		t.Fatal("unchanged inherited field localRepository must not be included in Save edits")
	}

	// Reload keeps explicit-read consent for this instance.
	host.mu.Lock()
	beforeReads := len(host.readCalls)
	host.mu.Unlock()
	d.click("Reload")
	d.until("reload finished", func() bool {
		host.mu.Lock()
		defer host.mu.Unlock()
		return len(host.readCalls) > beforeReads && !w.buildNativeConfig.busy()
	})
	host.mu.Lock()
	lastAllow := host.readCalls[len(host.readCalls)-1]
	host.mu.Unlock()
	if !lastAllow {
		t.Fatal("Reload after explicit consent lost allowProjectTool=true")
	}
}

func TestBuildNativeConfigSwitchClearsFormAndDropsLateSave(t *testing.T) {
	targetA := WorkspaceBuildNativeConfig{
		InstanceID: "inst-a", PluginID: "dev.lithe.test.native", BuildSystemID: "fixture",
		Name: "App A", ProjectKey: "project-1", Trusted: true,
	}
	targetB := WorkspaceBuildNativeConfig{
		InstanceID: "inst-b", PluginID: "dev.lithe.test.native", BuildSystemID: "fixture",
		Name: "App B", ProjectKey: "project-1", Trusted: true,
	}
	host := newFakeBuildNativeConfigHost(targetA)
	host.readErrByID = map[string]error{"inst-b": errors.New("boom")}
	host.saveStarted = make(chan struct{})
	host.releaseSave = make(chan struct{})
	host.blockNext = true

	fetch := func(context.Context) (marketplace.Snapshot, error) {
		return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: targetA.PluginID, Name: "Fixture Native", LatestVersion: "1.0.0"}}}}, nil
	}
	ctrl := NewController(Options{
		Text:              func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:          func() i18n.Language { return i18n.English },
		SystemLanguage:    i18n.English,
		BuildNativeConfig: host,
		Marketplace:       fetch, MarketplaceInstalled: fetch,
		PluginState: func(string) PluginState { return PluginState{Installed: true, Enabled: true, Version: "1.0.0"} },
		InstalledPlugins: func() []PluginFacts {
			return []PluginFacts{{ID: targetA.PluginID, Name: "Fixture Native", Version: "1.0.0", Settings: 0}}
		},
	})
	ctrl.SetWorkspaceBuildNativeConfigs([]WorkspaceBuildNativeConfig{targetA, targetB})
	w := newWindow(ctrl, Values{Theme: "light", Language: i18n.English.Code()})
	w.sess.page = pagePlugins
	w.installed.tab = installedSettings
	w.installed.selected = targetA.PluginID
	config := w.config()
	config.Height = 1000
	session, err := headless.Open(config, nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	d := &windowDriver{t: t, w: w, driver: session.Driver()}

	d.until("initial instance loaded", func() bool {
		return w.buildNativeConfig != nil && w.buildNativeConfig.loaded && !w.buildNativeConfig.busy()
	})
	// Start a blocking Save on inst-a, then switch to inst-b (whose read fails).
	d.click("offline")
	d.until("dirty", func() bool { return w.buildNativeConfig.sourceDirty("workspace") })
	d.click("Save")
	select {
	case <-host.saveStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for Save to start")
	}
	// Simulate switching to another plugin/project while inst-a Save is in flight.
	ctrl.SetWorkspaceBuildNativeConfigs([]WorkspaceBuildNativeConfig{targetB})
	d.until("switched to inst-b and read failed", func() bool {
		return w.buildNativeConfig.selectedID == "inst-b" && w.buildNativeConfig.failed != nil && !w.buildNativeConfig.busy()
	})
	close(host.releaseSave)
	d.pump()
	if w.buildNativeConfig.loaded || len(w.buildNativeConfig.controls) != 0 || w.buildNativeConfig.saved {
		t.Fatalf("stale inst-a Save or previous form leaked into inst-b: loaded=%v controls=%d saved=%v",
			w.buildNativeConfig.loaded, len(w.buildNativeConfig.controls), w.buildNativeConfig.saved)
	}
}

func TestBuildNativeConfigFailureStates(t *testing.T) {
	lang := i18n.English
	if kind, msg := buildNativeConfigFailure(lang, &core.MarketplaceRejection{Code: core.BuildUntrustedWorkspace}, false); kind != boxWarn || msg == "" {
		t.Fatalf("untrusted = %d, %q", kind, msg)
	}
	if kind, msg := buildNativeConfigFailure(lang, errors.Join(buildconfig.ErrCommitted, errors.New("boom")), true); kind != boxWarn || msg != i18n.Shared(lang, "desktop.buildNativeConfig.committedRefreshFailed") {
		t.Fatalf("committed = %d, %q", kind, msg)
	}
	if kind, msg := buildNativeConfigFailure(lang, buildconfig.ErrConflict, true); kind != boxWarn || msg != i18n.Shared(lang, "desktop.buildNativeConfig.conflict") {
		t.Fatalf("conflict = %d, %q", kind, msg)
	}
	if kind, msg := buildNativeConfigFailure(lang, errors.New("boom"), true); kind != boxErr || msg != i18n.Shared(lang, "desktop.buildNativeConfig.saveFailed") {
		t.Fatalf("saveFailed = %d, %q", kind, msg)
	}
	if kind, msg := buildNativeConfigFailure(lang, errors.New("boom"), false); kind != boxErr || msg != i18n.Shared(lang, "desktop.buildNativeConfig.readFailed") {
		t.Fatalf("readFailed = %d, %q", kind, msg)
	}
}
