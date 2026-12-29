package workbench

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

const historicalID = "io.github.example.test-historical"

func buildTestPluginArchive(t *testing.T, id, version string, withLanguageServer bool) ([]byte, string) {
	t.Helper()
	type vendorDoc struct {
		ID                   string `json:"id"`
		DisplayName          string `json:"displayName"`
		SignatureRequirement string `json:"signatureRequirement"`
	}
	type matcherDoc struct {
		ID      string `json:"id"`
		Pattern string `json:"pattern"`
		Scope   string `json:"scope"`
	}
	type languageDoc struct {
		ID             string   `json:"id"`
		DisplayName    string   `json:"displayName"`
		FileExtensions []string `json:"fileExtensions"`
	}
	type launchDoc struct {
		Kind string `json:"kind"`
		Path string `json:"path"`
	}
	type languageServerDoc struct {
		LanguageID string    `json:"languageID"`
		Launch     launchDoc `json:"launch"`
	}
	type manifestDoc struct {
		SchemaVersion      int                 `json:"schemaVersion"`
		ID                 string              `json:"id"`
		DisplayName        string              `json:"displayName"`
		Version            string              `json:"version"`
		PluginAPIVersion   int                 `json:"pluginAPIVersion"`
		Requires           map[string]int      `json:"requires"`
		Vendor             vendorDoc           `json:"vendor"`
		Permissions        []string            `json:"permissions"`
		ActivationEvents   []string            `json:"activationEvents"`
		Languages          []languageDoc       `json:"languages"`
		LanguageServers    []languageServerDoc `json:"languageServers,omitempty"`
		OutputLinkMatchers []matcherDoc        `json:"outputLinkMatchers"`
	}
	doc := manifestDoc{
		SchemaVersion:      0,
		ID:                 id,
		DisplayName:        "Test " + id,
		Version:            version,
		PluginAPIVersion:   0,
		Requires:           map[string]int{"outputLinkMatchers": 0},
		Vendor:             vendorDoc{ID: "io.github.example", DisplayName: "Example", SignatureRequirement: "none"},
		Permissions:        []string{},
		ActivationEvents:   []string{},
		Languages:          []languageDoc{},
		OutputLinkMatchers: []matcherDoc{{ID: "frame", Pattern: `at (?P<path>[\w/.]+\.txt):(?P<line>\d+)`, Scope: "run"}},
	}
	if withLanguageServer {
		doc.Requires["languages"] = 0
		doc.Requires["languageServers"] = 0
		doc.Permissions = []string{"languageServer.launch"}
		// Multiple enabled fixtures must not compete for the same language.
		language := "example"
		if id == historicalID {
			language = "historical"
		}
		doc.ActivationEvents = []string{"onLanguage:" + language}
		doc.Languages = []languageDoc{{ID: language, DisplayName: "Example", FileExtensions: []string{language}}}
		doc.LanguageServers = []languageServerDoc{{LanguageID: language, Launch: launchDoc{Kind: "packaged", Path: "bin/server"}}}
	}
	payloadManifest, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, err := writer.Create(id + "/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(payloadManifest); err != nil {
		t.Fatal(err)
	}
	if withLanguageServer {
		serverEntry, err := writer.Create(id + "/bin/server")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := serverEntry.Write([]byte("#!/bin/sh\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(digest[:])
}

func TestUpdateAllReusesPriorMarketplaceApprovalAndPreservesDisabledState(t *testing.T) {
	const (
		originA = "https://plugins.example.test/index-a.json"
		originB = "https://plugins.example.test/index-b.json"
	)

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service

	// Prepare initial v1 installations:
	// 1. same: enabled marketplace plugin from originA, no permissions
	// 2. disabled: disabled marketplace plugin from originA, no permissions
	// 3. changed: enabled marketplace plugin from originA, v2 adds languageServer.launch
	// 4. foreign: enabled marketplace plugin from originA, v2 comes from originB
	// 5. disk: enabled disk plugin, v2 comes from originA
	type seedSpec struct {
		id      string
		source  plugintrust.Source
		index   string
		enabled bool
	}
	seeds := []seedSpec{
		{id: "io.github.example.test-same", source: plugintrust.Marketplace, index: originA, enabled: true},
		{id: "io.github.example.test-disabled", source: plugintrust.Marketplace, index: originA, enabled: false},
		{id: "io.github.example.test-changed", source: plugintrust.Marketplace, index: originA, enabled: true},
		{id: "io.github.example.test-foreign", source: plugintrust.Marketplace, index: originA, enabled: true},
		{id: "io.github.example.test-disk", source: plugintrust.Disk, index: "", enabled: true},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// A previously approved v2 must not silently regain grants absent from the current v1.
	seeds = append(seeds, seedSpec{id: historicalID, source: plugintrust.Marketplace, index: originA, enabled: true})
	installSeed := func(seed seedSpec, version string, withServer bool) {
		t.Helper()
		raw, digest := buildTestPluginArchive(t, seed.id, version, withServer)
		archivePath := filepath.Join(t.TempDir(), seed.id+"-"+version+".zip")
		if err := os.WriteFile(archivePath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		plan, err := h.app.preparePlugin(ctx, plugininstall.Request{
			ArchivePath:         archivePath,
			Root:                service.Root,
			Source:              seed.source,
			ArchiveSHA256:       digest,
			MarketplaceIndexURL: seed.index,
			ExpectedID:          seed.id,
			ExpectedVersion:     version,
		})
		if err != nil {
			t.Fatalf("prepare seed %s: %v", seed.id, err)
		}
		if _, err := service.Installer.Commit(plan); err != nil {
			t.Fatalf("commit seed %s: %v", seed.id, err)
		}
	}
	for _, seed := range seeds {
		if seed.id == historicalID {
			installSeed(seed, "2.0.0", true)
			// Remove only the package, keeping its approval in the preference store.
			if err := pluginpkg.Uninstall(service.Root, seed.id, "2.0.0"); err != nil {
				t.Fatal(err)
			}
		}
		installSeed(seed, "1.0.0", false)
		if seed.enabled {
			if _, err := service.Manager.Enable(seed.id); err != nil {
				t.Fatalf("enable seed %s: %v", seed.id, err)
			}
		} else {
			if err := service.Manager.SetEnabled(seed.id, false); err != nil {
				t.Fatalf("disable seed %s: %v", seed.id, err)
			}
		}
	}

	archives := map[string][]byte{}
	digests := map[string]string{}
	addV2 := func(id string, withLanguageServer bool) string {
		url := "https://plugins.example.test/" + id + "-2.0.0.zip"
		raw, digest := buildTestPluginArchive(t, id, "2.0.0", withLanguageServer)
		archives[url] = raw
		digests[url] = digest
		return url
	}
	urlSame := addV2("io.github.example.test-same", false)
	urlDisabled := addV2("io.github.example.test-disabled", false)
	urlChanged := addV2("io.github.example.test-changed", true)
	urlForeign := addV2("io.github.example.test-foreign", false)
	urlDisk := addV2("io.github.example.test-disk", false)

	client := &http.Client{Transport: pluginArchiveTransport(func(request *http.Request) (*http.Response, error) {
		raw, ok := archives[request.URL.String()]
		if !ok {
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(nil)), Request: request}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw)), ContentLength: int64(len(raw)), Request: request}, nil
	})}
	downloads := marketplace.NewArchiveSession(marketplace.NewArchiveDownloader(client))
	h.app.pluginDownloads = downloads
	t.Cleanup(func() {
		if err := downloads.Close(); err != nil {
			t.Error(err)
		}
	})

	runUpdate := func(id, indexURL, archiveURL string) (reusedGot bool, err error) {
		var finished, failed atomic.Bool
		var failErr atomic.Pointer[error]
		plugin := core.MarketplacePlugin{
			ID:                  id,
			MarketplaceIndexURL: indexURL,
			Availability: core.MarketplaceAvailability{
				Status:      "available",
				Version:     "2.0.0",
				DownloadURL: archiveURL,
				SHA256:      digests[archiveURL],
			},
		}
		feedback := settingswindow.PluginInstallFeedback{
			Context:                ctx,
			ReuseInstalledApproval: true,
			Review: func(_ string, _ plugintrust.Review, reused bool) bool {
				reusedGot = reused
				return true
			},
			Failure: func(e error) {
				failErr.Store(&e)
			},
			Finish: func(f bool) {
				failed.Store(f)
				finished.Store(true)
			},
		}
		h.app.installPlugin(plugin, feedback)
		awaitStateWithin(t, h, 15*time.Second, id+" update finish", finished.Load)
		h.settle()
		if failed.Load() {
			if ep := failErr.Load(); ep != nil {
				return reusedGot, *ep
			}
			return reusedGot, os.ErrInvalid
		}
		return reusedGot, nil
	}

	cases := []struct {
		id         string
		indexURL   string
		archiveURL string
		wantReused bool
		wantEnable bool
	}{
		{id: historicalID, indexURL: originA, archiveURL: addV2(historicalID, true), wantReused: false, wantEnable: true},
		{id: "io.github.example.test-same", indexURL: originA, archiveURL: urlSame, wantReused: true, wantEnable: true},
		{id: "io.github.example.test-disabled", indexURL: originA, archiveURL: urlDisabled, wantReused: true, wantEnable: false},
		{id: "io.github.example.test-changed", indexURL: originA, archiveURL: urlChanged, wantReused: false, wantEnable: true},
		{id: "io.github.example.test-foreign", indexURL: originB, archiveURL: urlForeign, wantReused: false, wantEnable: true},
		{id: "io.github.example.test-disk", indexURL: originA, archiveURL: urlDisk, wantReused: false, wantEnable: true},
	}

	for _, tc := range cases {
		reused, err := runUpdate(tc.id, tc.indexURL, tc.archiveURL)
		if err != nil {
			t.Fatalf("%s update failed: %v", tc.id, err)
		}
		if reused != tc.wantReused {
			t.Fatalf("%s reused = %v, want %v", tc.id, reused, tc.wantReused)
		}
	}

	entries, err := service.CurrentInstalled(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]struct {
		version string
		enabled bool
	}{}
	for _, entry := range entries {
		byID[entry.Installed.ID] = struct {
			version string
			enabled bool
		}{version: entry.Installed.Version, enabled: entry.Enabled}
	}
	for _, tc := range cases {
		got, ok := byID[tc.id]
		if !ok {
			t.Fatalf("%s missing from installed plugins", tc.id)
		}
		if got.version != "2.0.0" {
			t.Fatalf("%s version = %q, want 2.0.0", tc.id, got.version)
		}
		if got.enabled != tc.wantEnable {
			t.Fatalf("%s enabled = %v, want %v", tc.id, got.enabled, tc.wantEnable)
		}
	}
	// Verify disk plugin stays on disk listable and clean.
	if _, err := pluginpkg.List(service.Root); err != nil {
		t.Fatal(err)
	}
}
