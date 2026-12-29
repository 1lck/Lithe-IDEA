package workbench

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

type pluginArchiveTransport func(*http.Request) (*http.Response, error)

func (f pluginArchiveTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRefreshPluginStateKeepsInstalledFactsAndReportsMetadataFailures(t *testing.T) {
	const id, version = "dev.lithe.test.broken-facts", "1.0.0"
	preferences := newPluginSnapshotStore(t)
	root := t.TempDir()
	install := func(id, manifest string) pluginpkg.Installed {
		t.Helper()
		staging, err := pluginpkg.NewStaging(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(staging, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		installed, err := pluginpkg.Install(root, id, version, staging)
		if err != nil {
			t.Fatal(err)
		}
		return installed
	}
	installed := install(id, "{")
	fixture, err := os.ReadFile(contractfixture.Path("fixtures/manifest/hello-lithe.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Core validates the manifest, so the healthy row is the hello fixture under this test's ID.
	healthyManifest := strings.ReplaceAll(strings.ReplaceAll(string(fixture), "dev.lithe.fixture.hello", "dev.lithe.test.healthy-facts"), `"Hello Lithe"`, `"Fixture"`)
	healthy := install("dev.lithe.test.healthy-facts", healthyManifest)
	viewManifest, err := os.ReadFile(contractfixture.Path("fixtures/ui/view-panel.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	drawn := install("dev.lithe.fixture.view-panel", string(viewManifest))
	if err := os.WriteFile(filepath.Join(preferences.Dir(), "plugin-approvals.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &testKernel{Client: core.NewClient()}
	logger := &treeRecordingLog{}
	h := newHarnessWithOptions(t, Options{Kernel: kernel, PluginKernel: kernel, PluginRoot: root, Store: preferences, Logs: logger, LogKernel: kernel})
	h.settle()
	h.app.refreshPluginState()
	h.settle()

	facts := h.app.pluginFacts.Load()
	if facts == nil || len(*facts) != 3 {
		t.Fatalf("installed facts = %v, want the degraded row and the two healthy ones", facts)
	}
	if item := (*facts)[0]; item.ID != id || item.Version != version || item.Path != installed.Path || item.Name != "" || item.Source != "" {
		t.Fatalf("installed row = %+v, want basic package facts", item)
	}
	if item := (*facts)[1]; item.ID != healthy.ID || item.Name != "Fixture" {
		t.Fatalf("installed row = %+v, want the readable manifest despite the approval failure", item)
	}
	if item := (*facts)[2]; item.ID != drawn.ID || !slices.Equal(item.Interfaces, []string{settingswindow.PluginInterfaceView}) {
		t.Fatalf("installed row = %+v, want how the plugin draws its interface", item)
	}
	var diagnostics []string
	for _, event := range loggedEvents(logger, backgroundFailedEvent) {
		if event.Fields["operation"] == "plugin_list" {
			diagnostics = append(diagnostics, event.Fields["error"].(string))
		}
	}
	if len(diagnostics) != 1 || strings.Count(diagnostics[0], "read plugin approvals") != 1 ||
		!strings.Contains(diagnostics[0], "decode installed manifest") || !strings.Contains(diagnostics[0], id) {
		t.Fatalf("inventory diagnostics = %v, want one event with both causes", diagnostics)
	}
}

func TestMarketplaceRetryReusesBytesAndStillRejectsTampering(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	var body bytes.Buffer
	writer := zip.NewWriter(&body)
	entry, err := writer.Create("io.github.example.output-links/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(installablePluginManifest)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(body.Bytes())
	plugin := core.MarketplacePlugin{ID: "io.github.example.output-links", Availability: core.MarketplaceAvailability{
		Status: "available", DownloadURL: "https://plugins.example.test/archive.zip", Version: "1.0.0", SHA256: hex.EncodeToString(digest[:]),
	}}
	requests := 0
	client := &http.Client{Transport: pluginArchiveTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body.Bytes())), ContentLength: int64(body.Len()), Request: request}, nil
	})}
	downloads := marketplace.NewArchiveSession(marketplace.NewArchiveDownloader(client))
	h.app.pluginDownloads = downloads
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	t.Cleanup(func() {
		if err := downloads.Close(); err != nil {
			t.Error(err)
		}
	})
	reviews, failures, preparing := 0, 0, 0
	feedback := settingswindow.PluginInstallFeedback{
		Context:   ctx,
		Preparing: func() { preparing++ },
		Review:    func(string, plugintrust.Review, bool) bool { reviews++; return false },
		Finish: func(failed bool) {
			if failed {
				failures++
			}
		},
	}
	for range 2 {
		h.app.installPlugin(plugin, feedback)
		h.app.wait()
	}
	if requests != 1 || reviews != 2 || preparing != 2 || failures != 0 {
		t.Fatalf("cancel/retry requests=%d reviews=%d preparing=%d failures=%d", requests, reviews, preparing, failures)
	}
	installed, err := pluginpkg.List(service.Root)
	if err != nil || len(installed) != 0 {
		t.Fatalf("declined review left installed packages: %v, error = %v", installed, err)
	}
	if _, found, err := plugintrust.New(h.store).Record(plugin.ID, plugin.Availability.Version); err != nil || found {
		t.Fatalf("declined review recorded approval: found = %v, error = %v", found, err)
	}
	archive, err := downloads.Download(ctx, plugin.Availability, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := archive.Discard(); err != nil {
			t.Error(err)
		}
	})
	path := archive.Path()
	if err := os.WriteFile(path, []byte("changed after download"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := archive.Discard(); err != nil {
		t.Fatal(err)
	}
	h.app.installPlugin(plugin, feedback)
	h.app.wait()
	if reviews != 2 || failures != 1 {
		t.Fatalf("tampered cache reached review: reviews=%d failures=%d", reviews, failures)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed preparation retained bad bytes: %v", err)
	}
	h.app.installPlugin(plugin, feedback)
	h.app.wait()
	if requests != 2 || reviews != 3 {
		t.Fatalf("retry did not fetch clean bytes: requests=%d reviews=%d", requests, reviews)
	}
	archive, err = downloads.Download(ctx, plugin.Availability, nil)
	if err != nil {
		t.Fatal(err)
	}
	path = archive.Path()
	if err := archive.Discard(); err != nil {
		t.Fatal(err)
	}
	h.app.closePluginDownloads()
	h.app.wait()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("settings close retained the archive: %v", err)
	}
}

// TestMarketplaceDownloadIsNotBoundedByThePreparationTime installs a marketplace plugin and
// looks at the request that downloads it: the request carries no deadline, so a large archive
// on a slow connection that keeps delivering is not cut off part way. Closing the review
// window ends the download, and the downloader ends one that goes silent.
func TestMarketplaceDownloadIsNotBoundedByThePreparationTime(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	var deadlines []bool
	client := &http.Client{Transport: pluginArchiveTransport(func(request *http.Request) (*http.Response, error) {
		_, has := request.Context().Deadline()
		deadlines = append(deadlines, has)
		return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil)), Request: request}, nil
	})}
	downloads := marketplace.NewArchiveSession(marketplace.NewArchiveDownloader(client))
	h.app.pluginDownloads = downloads
	t.Cleanup(func() {
		if err := downloads.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	failed := false
	plugin := core.MarketplacePlugin{ID: "dev.lithe.test.download", Availability: core.MarketplaceAvailability{
		Status: "available", DownloadURL: "https://plugins.example.test/archive.zip", Version: "1.0.0", SHA256: hex.EncodeToString(make([]byte, sha256.Size)),
	}}
	h.app.installPlugin(plugin, settingswindow.PluginInstallFeedback{Context: ctx, Finish: func(f bool) { failed = f }})
	h.app.wait()
	if len(deadlines) != 1 || deadlines[0] || !failed {
		t.Fatalf("the download requests carried deadlines %v and failed = %v, want one request with none", deadlines, failed)
	}
}

func approvingPluginInstall(t *testing.T) settingswindow.PluginInstallFeedback {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return settingswindow.PluginInstallFeedback{
		Context: ctx,
		Review:  func(string, plugintrust.Review, bool) bool { return true },
		Finish: func(failed bool) {
			if failed {
				t.Error("plugin installation failed")
			}
		},
	}
}

func TestPluginStateIsReadFromTheCache(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	if state := h.app.pluginState.Load(); state != nil {
		t.Fatalf("state = %v", state)
	}
	states := map[string]settingswindow.PluginState{"example": {Installed: true, Version: "1.0.0", Enabled: true}}
	h.app.pluginState.Store(&states)
	loaded := h.app.pluginState.Load()
	if loaded == nil || (*loaded)["example"].Version != "1.0.0" {
		t.Fatalf("loaded = %v", loaded)
	}
}

// installablePluginManifest is a plugin without programs, so installing it from
// disk needs no publisher and starts nothing.
const installablePluginManifest = `{
  "schemaVersion": 0,
  "id": "io.github.example.output-links",
  "displayName": "Output Links",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"outputLinkMatchers": 0},
  "vendor": {"id": "io.github.example", "displayName": "Example", "signatureRequirement": "none"},
  "permissions": [],
  "activationEvents": [],
  "languages": [],
  "outputLinkMatchers": [{"id": "frame", "pattern": "at (?P<path>[\\w/.]+\\.txt):(?P<line>\\d+)", "scope": "run"}]
}`

// A confirmed installation works at once, and uninstalling leaves nothing of the
// plugin below the plugin root: not its package, not the state its programs
// wrote.
func TestConfirmedInstallIsEnabledAndUninstallRemovesItsState(t *testing.T) {
	const id = "io.github.example.output-links"
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	pluginRoot := t.TempDir()
	service, err := pluginservice.Open(core.NewClient(), h.store, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	archive := filepath.Join(t.TempDir(), "output-links-1.0.0.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create(id + "/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(installablePluginManifest)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(writer.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}

	feedback := approvingPluginInstall(t)
	reviewing := make(chan struct{})
	approve := make(chan struct{})
	feedback.Review = func(string, plugintrust.Review, bool) bool {
		close(reviewing)
		select {
		case <-approve:
			return true
		case <-time.After(5 * time.Second):
			return false
		}
	}
	h.app.installPluginFromFile(archive, feedback)
	select {
	case <-reviewing:
	case <-time.After(5 * time.Second):
		t.Fatal("the package did not reach review")
	}
	if h.shows(i18n.Shared(h.app.language(), "desktop.marketplace.reviewTitle")) {
		t.Fatal("the review is drawn on the workbench behind Settings")
	}
	close(approve)
	state := func() settingswindow.PluginState {
		states := h.app.pluginState.Load()
		if states == nil {
			return settingswindow.PluginState{}
		}
		return (*states)[id]
	}
	awaitStateWithin(t, h, 30*time.Second, "the installed plugin", func() bool { return state().Installed })
	if !state().Enabled {
		t.Fatal("the confirmed installation is not enabled")
	}

	written := filepath.Join(pluginRoot, pluginpkg.StateDirectory, id, "1.0.0", "cache", "entry")
	if err := os.MkdirAll(filepath.Dir(written), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(written, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.uninstallPlugin(id)
	awaitStateWithin(t, h, 30*time.Second, "the uninstalled plugin", func() bool { return !state().Installed })
	for _, gone := range []string{filepath.Join(pluginRoot, id), filepath.Join(pluginRoot, pluginpkg.StateDirectory, id)} {
		if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s survived the uninstall: %v", gone, err)
		}
	}
}

// Removing an adapter's package must wait for the native process, not just the
// plugin backend: on Windows the executable cannot be removed while it runs.
func TestUninstallWaitsForTheDebugAdapter(t *testing.T) {
	logger := &treeRecordingLog{}
	options := debugFixtureOptions(t, debugFixtureManifest)
	options.Logs = logger
	h := newHarnessWithOptions(t, options)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := openDebugPanel(t, h, root)
	// Publishing the installed plugins also starts a fresh read of the adapter package.
	pluginID := p.debug.adapters[0].PluginID
	h.app.refreshPluginState()
	awaitStateWithin(t, h, debugAdapterExitWait, "the installed adapter list to finish refreshing", func() bool {
		states := h.app.pluginState.Load()
		return states != nil && (*states)[pluginID].Installed && p.debug.loaded && !p.debug.loading
	})
	h.app.startDebug(p)
	session := p.debug.activeSession()
	awaitStateWithin(t, h, debugAdapterExitWait, "the adapter's ready event", func() bool { return p.debug.state == "paused" })
	h.app.uninstallPlugin(session.adapter.PluginID)
	awaitStateWithin(t, h, debugAdapterExitWait, "the adapter package's removal", func() bool {
		for _, event := range loggedEvents(logger, operationFailedEvent) {
			if event.Fields["operation"] == "plugin_uninstall" {
				t.Fatalf("uninstalling the adapter: %v", event.Fields["error"])
			}
		}
		_, err := os.Stat(session.adapter.Directory)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return errors.Is(err, os.ErrNotExist)
	})
	select {
	case <-session.exitObserved:
	default:
		t.Fatal("the package was removed before its adapter exited")
	}
	if p.debug.hasSession(session) {
		t.Fatal("the uninstalled adapter's session is still in the panel")
	}
}

type uninstallOrderKernel struct {
	*testKernel
	directory string
	destroyed chan bool
}

func (k *uninstallOrderKernel) DestroyPluginBackend(ctx context.Context, id string) (core.PluginBackendDestroyReceipt, error) {
	_, statErr := os.Stat(k.directory)
	receipt, err := k.Client.DestroyPluginBackend(ctx, id)
	if err == nil && receipt.Destroyed {
		k.destroyed <- statErr == nil
	}
	return receipt, err
}

func TestUninstallStopsProviderSessionsBeforeDeletingFiles(t *testing.T) {
	for _, role := range []string{"build", "vcs"} {
		t.Run(role, func(t *testing.T) {
			manifest := providerTestsManifest
			if role == "vcs" {
				manifest = vcsFixtureManifest
			}
			kernel := &uninstallOrderKernel{testKernel: &testKernel{Client: core.NewClient()}, destroyed: make(chan bool, 16)}
			logger := &treeRecordingLog{}
			options := providerTestsOptions(t, manifest, kernel)
			options.Logs = logger
			h := newHarnessWithOptions(t, options)
			const id = "dev.lithe.test.provider-tests"
			directory := filepath.Join(h.app.plugins.Root, id, "1.0.0")
			kernel.directory = directory
			// Uninstall ignores an unknown plugin. Publish its installation before
			// opening a project, so the first refresh cannot trigger new adapter
			// reads of the package while the test is trying to delete it.
			h.app.refreshPluginState()
			h.await("the installed provider", func() bool {
				states := h.app.pluginState.Load()
				return states != nil && (*states)[id].Installed && (*states)[id].Version == "1.0.0"
			})
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "fixture.marker"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
				t.Fatal(err)
			}
			h.open(root)
			p := h.app.project
			var client *buildprovider.Client
			runtime := p.vcs.runtime()
			appKernel := h.app.kernel
			h.app.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
				uri, err := appKernel.PluginDocumentURI(ctx, root, "auto")
				var started *buildprovider.Client
				if err == nil && role == "build" {
					started, err = h.app.buildProvider(ctx, appKernel, p, buildInstance{
						BuildInstance: core.BuildInstance{BuildSystemID: "fixture-provider-tests"},
						PluginID:      id, Version: "1.0.0", PackageDirectory: directory, Manifest: json.RawMessage(manifest),
					})
				} else if err == nil {
					started, err = runtime.session(ctx, h.app, p, uri,
						vcsWindow{PluginID: id, Version: "1.0.0", Directory: directory, Manifest: json.RawMessage(manifest), Vcs: "fakevcs"}, core.PluginSettingsState{}, nil)
				}
				return func(*App) {
					if err != nil {
						t.Fatalf("start %s: %v", role, err)
					}
					client = started
				}
			})
			h.settle()
			if client == nil {
				t.Fatal("the provider did not start")
			}
			if client.Closed() {
				t.Fatal("the provider stopped before uninstall")
			}
			h.app.uninstallPlugin(id)
			awaitStateWithinDiag(t, h, 30*time.Second, "the provider package's removal", func() bool {
				for _, event := range loggedEvents(logger, operationFailedEvent) {
					if event.Fields["operation"] == "plugin_uninstall" {
						t.Fatalf("uninstalling the provider: %v", event.Fields["error"])
					}
				}
				_, err := os.Stat(directory)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				return errors.Is(err, os.ErrNotExist)
			}, func() string {
				return fmt.Sprintf("closed=%t, active lifecycle=%t, %s", client.Closed(), h.app.plugins.HasActiveLifecycle(id), h.taskState())
			})
			if !client.Closed() {
				t.Fatal("the provider was still live when its files were removed")
			}
			h.settle()
			select {
			case present := <-kernel.destroyed:
				if !present {
					t.Fatal("the provider process was destroyed after its package was removed")
				}
			default:
				t.Fatal("the provider process was never destroyed")
			}
			state := filepath.Join(h.app.plugins.Root, pluginpkg.StateDirectory, id)
			if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the provider's state survived: %v", err)
			}
			if role == "vcs" {
				// Even a refresh already queued before uninstall must retain the
				// launch barrier when it replaces the VCS runtime.
				h.app.invalidateVcs(p)
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				_, err := p.vcs.runtime().session(ctx, h.app, p, "",
					vcsWindow{PluginID: id, Version: "1.0.0"}, core.PluginSettingsState{}, nil)
				if !errors.Is(err, buildprovider.ErrClosed) {
					t.Fatalf("catalog refresh reopened a removed plugin: %v", err)
				}
				if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("a stale VCS request recreated state: %v", err)
				}
			}
		})
	}
}

// Hold a native start inside Core's launch plan after it has created its state
// directory. Uninstall must cancel it and wait even if that call returns late.
type uninstallStartKernel struct {
	*testKernel
	entered, cancelled, release chan struct{}
	once                        sync.Once
}

func (k *uninstallStartKernel) PlanPluginBuildProvider(ctx context.Context, _ json.RawMessage, _ string, _ core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	k.once.Do(func() { close(k.entered) })
	select {
	case <-ctx.Done():
		close(k.cancelled)
	case <-time.After(30 * time.Second):
		return core.PluginBackendPlan{}, errors.New("the start was never cancelled")
	}
	select {
	case <-k.release:
		return core.PluginBackendPlan{}, ctx.Err()
	case <-time.After(30 * time.Second):
		return core.PluginBackendPlan{}, errors.New("the test never released the start")
	}
}

func TestUninstallWaitsForAProviderStillStartingInHiddenTab(t *testing.T) {
	kernel := &uninstallStartKernel{testKernel: &testKernel{Client: core.NewClient()}, entered: make(chan struct{}), cancelled: make(chan struct{}), release: make(chan struct{})}
	h := providerTestsHarness(t, kernel)
	hidden := newHarness(t, &testKernel{Client: core.NewClient()})
	service, err := pluginservice.OpenAnother(kernel, h.app.store, h.app.plugins.Root)
	if err != nil {
		t.Fatal(err)
	}
	hidden.app.plugins = service
	hidden.open(t.TempDir())
	h.app.sessions = &windowSessions{list: []*App{h.app, hidden.app}, active: h.app}
	const id = "dev.lithe.test.provider-tests"
	h.app.refreshPluginState()
	h.await("provider installed in the active tab", func() bool {
		states := h.app.pluginState.Load()
		return states != nil && (*states)[id].Installed
	})
	directory := filepath.Join(service.Root, id, "1.0.0")
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(kernel.release) }) })
	hiddenKernel := hidden.app.kernel
	hidden.app.background(hidden.app.project, 30*time.Second, func(ctx context.Context) func(*App) {
		_, err := hidden.app.buildProvider(ctx, hiddenKernel, hidden.app.project, buildInstance{
			BuildInstance: core.BuildInstance{BuildSystemID: "fixture-provider-tests"}, PluginID: id,
			Version: "1.0.0", PackageDirectory: directory, Manifest: json.RawMessage(providerTestsManifest),
		})
		return func(*App) {
			if !errors.Is(err, context.Canceled) {
				t.Errorf("the cancelled start returned %v", err)
			}
		}
	})
	select {
	case <-kernel.entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the provider never reached its launch plan")
	}
	h.app.uninstallPlugin(id)
	select {
	case <-kernel.cancelled:
	case <-time.After(30 * time.Second):
		t.Fatal("uninstall did not cancel the hidden tab's start")
	}
	if _, err := os.Stat(directory); err != nil {
		t.Fatalf("uninstall removed the package while its start was still in flight: %v", err)
	}
	release.Do(func() { close(kernel.release) })
	h.settle()
	hidden.settle()
	for _, gone := range []string{directory, filepath.Join(service.Root, pluginpkg.StateDirectory, id)} {
		if _, err := os.Stat(gone); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the cancelled start left %s: %v", gone, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = hidden.app.buildProvider(ctx, hidden.app.kernel, hidden.app.project, buildInstance{PluginID: id})
	if !errors.Is(err, buildprovider.ErrClosed) {
		t.Fatalf("a stale request could start the uninstalled plugin: %v", err)
	}
}

func TestEnableReopensVcsAfterCatalogRefresh(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	p := h.app.project
	const id = "dev.lithe.test.provider-tests"
	_, stop := h.app.detachLocalPluginPrograms(id)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := stop(ctx); err != nil {
		t.Fatal(err)
	}
	h.app.invalidateVcs(p)
	h.app.setPluginEnabled(id, true)
	h.settle()
	sessions := p.vcs.runtime()
	h.app.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
		uri, err := h.app.kernel.PluginDocumentURI(ctx, root, "auto")
		if err == nil {
			_, err = sessions.session(ctx, h.app, p, uri,
				vcsWindow{PluginID: id, Version: "1.0.0", Directory: filepath.Join(h.app.plugins.Root, id, "1.0.0"), Manifest: json.RawMessage(vcsFixtureManifest), Vcs: "fakevcs"}, core.PluginSettingsState{}, nil)
		}
		return func(*App) {
			if err != nil {
				t.Errorf("the enabled VCS provider could not start after a catalog refresh: %v", err)
			}
		}
	})
	h.settle()
}

type localeRecordingKernel struct {
	*testKernel
	mu     sync.Mutex
	starts []core.PluginBackendStart
	stops  int
}

func (k *localeRecordingKernel) StartPluginBackend(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.mu.Lock()
	k.starts = append(k.starts, request)
	k.mu.Unlock()
	return core.PluginBackendStarted{SessionID: "locale-session"}, nil
}

func (k *localeRecordingKernel) WaitBackendEvents(ctx context.Context, _ string, _ int) ([]core.BackendEvent, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (k *localeRecordingKernel) StopPluginBackend(context.Context, string, int) (core.PluginBackendStopReceipt, error) {
	k.mu.Lock()
	k.stops++
	k.mu.Unlock()
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *localeRecordingKernel) DestroyPluginBackend(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

func TestWorkbenchSeedsAndUpdatesPluginLocaleWithoutRestartingRunningSessions(t *testing.T) {
	kernel := &localeRecordingKernel{testKernel: &testKernel{Client: core.NewClient()}}
	root := t.TempDir()
	preferences := newPluginSnapshotStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel: kernel, PluginKernel: kernel, PluginRoot: root, Store: preferences, Languages: []string{"zh-Hans"},
	})
	h.settle()
	if h.app.plugins == nil || h.app.plugins.Backend == nil {
		t.Fatal("workbench did not attach plugin service")
	}
	if got := h.app.plugins.Backend.Locale(); got != "zh-Hans" {
		t.Fatalf("startup runner Locale = %q, want zh-Hans", got)
	}

	const pluginID = "org.example.workbench-locale"
	packageDir := filepath.Join(root, pluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(packageDir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	currentExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exeBytes, err := os.ReadFile(currentExe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packageDir, "bin", "backend"), exeBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schemaVersion":0,"id":"` + pluginID + `","displayName":"Locale Fixture","version":"1.0.0","pluginAPIVersion":0,"requires":{"backend":0},"vendor":{"id":"org.example","displayName":"Test","signatureRequirement":"none"},"permissions":["backend.launch"],"activationEvents":["onWorkspaceOpen"],"backend":{"launch":{"kind":"packaged","path":"bin/backend"}}}`
	if err := os.WriteFile(filepath.Join(packageDir, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	startSession := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, startErr := h.app.plugins.Backend.Start(ctx, pluginbackend.StartRequest{
			Manifest:         json.RawMessage(manifest),
			PackageDirectory: packageDir,
			PluginID:         pluginID,
			ProviderID:       "pluginBackend:" + pluginID,
			StateDirectory:   t.TempDir(),
			Architecture:     core.PluginArchitecture(),
			RootURI:          "file:///workspace",
			WorkingDirectory: t.TempDir(),
		}); startErr != nil {
			t.Fatal(startErr)
		}
	}

	startSession()
	h.app.setLanguage("en")
	h.settle()
	if got := h.app.plugins.Backend.Locale(); got != "en" {
		t.Fatalf("updated runner Locale = %q, want en", got)
	}
	kernel.mu.Lock()
	stopsAfterSwitch := kernel.stops
	startsBeforeNext := len(kernel.starts)
	kernel.mu.Unlock()
	if stopsAfterSwitch != 0 || startsBeforeNext != 1 {
		t.Fatalf("language switch restarted running session: starts=%d stops=%d", startsBeforeNext, stopsAfterSwitch)
	}

	startSession()
	kernel.mu.Lock()
	starts := append([]core.PluginBackendStart(nil), kernel.starts...)
	kernel.mu.Unlock()
	if len(starts) != 2 || starts[0].Locale != "zh-Hans" || starts[1].Locale != "en" {
		t.Fatalf("recorded start locales = %+v, want [zh-Hans en]", starts)
	}
}
