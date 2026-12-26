package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type restartBoundaryKernel struct {
	*testKernel
	started          chan context.Context
	release          chan struct{}
	destroyed        chan struct{}
	destroyOnce      sync.Once
	planned          chan struct{}
	mu               sync.Mutex
	plannedLanguages []string
}

func (k *restartBoundaryKernel) StopPluginBackend(ctx context.Context, _ string, _ int) (core.PluginBackendStopReceipt, error) {
	select {
	case k.started <- ctx:
	default:
	}
	select {
	case <-k.release:
		return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
	case <-ctx.Done():
		return core.PluginBackendStopReceipt{}, ctx.Err()
	}
}
func (k *restartBoundaryKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	k.destroyOnce.Do(func() { close(k.destroyed) })
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}
func (k *restartBoundaryKernel) PlanPluginLanguageServer(_ context.Context, _ json.RawMessage, languageID string, _ core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	select {
	case <-k.destroyed:
	default:
		return core.PluginBackendPlan{}, errors.New("replacement planned before old native owner was destroyed")
	}
	k.mu.Lock()
	k.plannedLanguages = append(k.plannedLanguages, languageID)
	k.mu.Unlock()
	k.planned <- struct{}{}
	return core.PluginBackendPlan{}, errors.New("test stopped at replacement planning; no process was started")
}

func TestPluginSettingsRestartWaitsForTeardownAndHonorsRevocation(t *testing.T) {
	for _, mode := range []string{"restart", "disable", "close-workspace"} {
		t.Run(mode, func(t *testing.T) {
			kernel := &restartBoundaryKernel{testKernel: &testKernel{Client: core.NewClient()}, started: make(chan context.Context, 1), release: make(chan struct{}), destroyed: make(chan struct{}), planned: make(chan struct{}, 1)}
			h := newHarness(t, kernel)
			h.open(t.TempDir())
			p := h.app.project
			preferences, plugins := t.TempDir(), t.TempDir()
			raw, err := os.ReadFile(contractfixture.CoreFixture("plugins/settings-documents.json"))
			if err != nil {
				t.Fatal(err)
			}
			var fixture struct {
				Manifest json.RawMessage `json:"manifest"`
			}
			if err := json.Unmarshal(raw, &fixture); err != nil {
				t.Fatal(err)
			}
			directory := filepath.Join(plugins, "dev.example.settings", "1.0.0")
			if err := os.MkdirAll(directory, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), fixture.Manifest, 0o600); err != nil {
				t.Fatal(err)
			}
			service, err := pluginservice.Open(kernel, store.At(preferences), plugins)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.Manager.SetEnabled("dev.example.settings", true); err != nil {
				t.Fatal(err)
			}
			h.app.plugins = service
			// The service is attached after the project opened, so give the
			// project the workspace identity opening would have registered;
			// a replacement start is refused without it.
			p.pluginContext = service.Contexts.Open(p.root).ContextRef
			session := &pluginservice.LanguageSession{PluginID: "dev.example.settings", Version: "1.0.0", LanguageID: "fixture", Session: pluginbackend.Session{ID: "old-session"}}
			server := &pluginServer{session: session, project: p, cancel: func() {}, done: kernel.destroyed}
			h.app.pluginServers = map[string]*pluginServer{session.PluginID: server}
			h.app.pluginServerStarting = make(map[string]bool)
			h.app.pluginServerLanguages = map[string]string{"fixture": session.PluginID}
			var once sync.Once
			release := func() { once.Do(func() { close(kernel.release) }) }
			t.Cleanup(release)
			h.app.restartSettingsPlugin(session.PluginID, "1.0.0", "project", p.root)
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			var cleanup context.Context
			select {
			case cleanup = <-kernel.started:
			case <-timer.C:
				t.Fatal("native teardown did not start")
			}
			if len(kernel.planned) != 0 {
				t.Fatal("replacement planned while teardown was blocked")
			}
			switch mode {
			case "disable":
				h.app.stopPluginServer(session.PluginID)
			case "close-workspace":
				p.cancel()
				h.app.stopAllPluginServers()
			}
			if cleanup.Err() != nil {
				t.Fatalf("workspace lifecycle cancelled native cleanup: %v", cleanup.Err())
			}
			release()
			h.settle()
			h.settle()
			if mode == "restart" {
				if len(kernel.planned) != 1 {
					t.Fatal("explicit restart did not plan a replacement after teardown")
				}
				if h.app.pluginServerSuppressed[session.PluginID] {
					t.Fatal("completed restart retained suppression")
				}
			} else {
				if len(kernel.planned) != 0 {
					t.Fatal("revoked restart planned a replacement")
				}
				if mode == "close-workspace" && h.app.pluginServerSuppressed[session.PluginID] {
					t.Fatal("workspace closure retained a restart-only suppression")
				}
			}
		})
	}
}

func TestPluginSettingsRestartRestartsAllMappedLanguages(t *testing.T) {
	const pluginID = "dev.lithe.test.multilang"
	cases := []struct {
		name      string
		mapped    map[string]string
		sessionID string
		want      []string
	}{
		{
			name: "union-of-mapped-and-session-language",
			mapped: map[string]string{
				"gamma": pluginID,
				"beta":  pluginID,
				"other": "dev.lithe.test.other",
			},
			sessionID: "alpha",
			want:      []string{"alpha", "beta", "gamma"},
		},
		{
			name: "deduplicates-session-language",
			mapped: map[string]string{
				"beta":  pluginID,
				"alpha": pluginID,
				"other": "dev.lithe.test.other",
			},
			sessionID: "alpha",
			want:      []string{"alpha", "beta"},
		},
	}

	languages := make([]map[string]any, 0, 3)
	servers := make([]map[string]any, 0, 3)
	activations := make([]string, 0, 3)
	for _, lang := range []string{"alpha", "beta", "gamma"} {
		languages = append(languages, map[string]any{
			"id":             lang,
			"displayName":    lang,
			"fileExtensions": []string{lang},
		})
		servers = append(servers, map[string]any{
			"languageID": lang,
			"launch":     map[string]any{"kind": "systemCommand", "commands": []string{"synthetic-multilang-ls"}},
			"arguments":  []string{"--stdio"},
		})
		activations = append(activations, "onLanguage:"+lang)
	}
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion":    0,
		"id":               pluginID,
		"displayName":      "Synthetic Multi-Language LSP",
		"version":          "1.0.0",
		"pluginAPIVersion": 0,
		"requires":         map[string]any{"languageServers": 0, "languages": 0},
		"vendor":           map[string]any{"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions":      []string{"languageServer.launch"},
		"activationEvents": activations,
		"languages":        languages,
		"languageServers":  servers,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kernel := &restartBoundaryKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				started:    make(chan context.Context, 1),
				release:    make(chan struct{}),
				destroyed:  make(chan struct{}),
				planned:    make(chan struct{}, 8),
			}
			h := newHarness(t, kernel)
			h.open(t.TempDir())
			p := h.app.project
			preferences, plugins := t.TempDir(), t.TempDir()
			directory := filepath.Join(plugins, pluginID, "1.0.0")
			if err := os.MkdirAll(directory, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), manifest, 0o600); err != nil {
				t.Fatal(err)
			}
			service, err := pluginservice.Open(kernel, store.At(preferences), plugins)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.Manager.SetEnabled(pluginID, true); err != nil {
				t.Fatal(err)
			}
			h.app.plugins = service
			p.pluginContext = service.Contexts.Open(p.root).ContextRef

			session := &pluginservice.LanguageSession{
				PluginID:   pluginID,
				Version:    "1.0.0",
				LanguageID: tc.sessionID,
				Session:    pluginbackend.Session{ID: "old-session"},
			}
			server := &pluginServer{session: session, project: p, cancel: func() {}, done: kernel.destroyed}
			h.app.pluginServers = map[string]*pluginServer{pluginID: server}
			h.app.pluginServerStarting = make(map[string]bool)
			h.app.pluginServerLanguages = make(map[string]string, len(tc.mapped))
			for lang, owner := range tc.mapped {
				h.app.pluginServerLanguages[lang] = owner
			}

			var once sync.Once
			release := func() { once.Do(func() { close(kernel.release) }) }
			t.Cleanup(release)

			h.app.restartSettingsPlugin(pluginID, "1.0.0", "project", p.root)
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-kernel.started:
			case <-timer.C:
				t.Fatal("native teardown did not start")
			}
			release()
			h.settle()
			h.settle()

			kernel.mu.Lock()
			got := slices.Clone(kernel.plannedLanguages)
			kernel.mu.Unlock()
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("restarted languages = %v, want %v", got, tc.want)
			}
			h.app.pluginServerMu.Lock()
			otherOwner := h.app.pluginServerLanguages["other"]
			h.app.pluginServerMu.Unlock()
			if otherOwner != "dev.lithe.test.other" {
				t.Fatalf("unrelated language mapping disturbed: other=%q", otherOwner)
			}
		})
	}
}
