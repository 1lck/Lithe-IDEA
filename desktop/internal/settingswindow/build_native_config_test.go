package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildconfig"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/headless"
)

type fakeBuildNativeConfigHost struct {
	mu         sync.Mutex
	requireAsk bool
	readErr    error
	saveErr    error
	stale      bool
	readCalls  []bool
	savedEdits []core.BuildConfigurationEdits
	session    BuildNativeConfigSession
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

func (f *fakeBuildNativeConfigHost) ReadBuildNativeConfiguration(_ context.Context, _ string, allowProjectTool bool) (BuildNativeConfigSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readCalls = append(f.readCalls, allowProjectTool)
	if f.requireAsk && !allowProjectTool {
		return BuildNativeConfigSession{}, buildconfig.ErrExplicitReadRequired
	}
	if f.readErr != nil {
		return BuildNativeConfigSession{}, f.readErr
	}
	return f.session, nil
}

func (f *fakeBuildNativeConfigHost) SaveBuildNativeConfiguration(_ context.Context, session BuildNativeConfigSession, edits core.BuildConfigurationEdits) (BuildNativeConfigSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.savedEdits = append(f.savedEdits, edits)
	if f.saveErr != nil {
		return session, f.saveErr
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
		ProjectKey:    "proj-1",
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

	// Automatic read hits explicit-read gate.
	d.until("explicit read gate", func() bool {
		return w.buildNativeConfig != nil && w.buildNativeConfig.needsRead && !w.buildNativeConfig.busy()
	})
	d.click("Read using project tool")
	d.until("snapshot loaded after explicit read", func() bool {
		return w.buildNativeConfig.loaded && !w.buildNativeConfig.busy()
	})

	// Un-overridden localRepository stays null; editing offline only sends offline.
	wsControls := w.buildNativeConfig.controls["workspace"]
	wsControls["offline"].flag = true
	w.inv.Invalidate()
	d.pump()
	if !w.buildNativeConfig.sourceDirty("workspace") {
		t.Fatal("expected workspace source dirty after toggling offline")
	}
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
