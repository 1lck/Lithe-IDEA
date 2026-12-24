package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func syntheticCommunityIndexJSON(pluginID, downloadURL, archiveBody string) string {
	doc := map[string]any{
		"schemaVersion": 0,
		"plugins": []any{
			map[string]any{
				"id":          pluginID,
				"name":        "Demo Plugin",
				"author":      "Demo",
				"repository":  "https://github.com/example/demo-plugin",
				"description": "Synthetic plugin for mirror tests.",
				"license":     "MIT",
				"icon":        "https://raw.githubusercontent.com/example/demo-plugin/HEAD/icon.svg",
				"versions": []any{
					map[string]any{
						"version":          "1.0.0",
						"pluginAPIVersion": 0,
						"requires":         map[string]any{"languages": 0},
						"releaseDate":      "2026-11-29",
						"downloads": []any{
							map[string]any{
								"platforms":   []string{"darwin-arm64", "windows-x64"},
								"downloadURL": downloadURL,
								"sha256":      sha256Hex(archiveBody),
							},
						},
					},
				},
			},
		},
	}
	data, _ := json.Marshal(doc)
	return string(data)
}

func TestCandidateAssetURLs(t *testing.T) {
	plugin := core.MarketplacePlugin{
		ID:                  "io.example.demo-plugin",
		MarketplaceIndexURL: CommunityCanonicalIndexURL,
		Availability: core.MarketplaceAvailability{
			Status:      "available",
			DownloadURL: "https://github.com/example/demo-plugin/releases/download/v1.0.0/demo-1.0.0.zip",
		},
	}
	cnbArchive := CNBCommunityReleaseBaseURL + "/plugin-io.example.demo-plugin/demo-1.0.0.zip"
	if got, ok := CNBPluginAssetURL(plugin.ID, plugin.Availability.DownloadURL); !ok || got != cnbArchive {
		t.Fatalf("CNBPluginAssetURL = %q (%v), want %q", got, ok, cnbArchive)
	}
	if got := CandidateArchiveURLs(plugin, buildinfo.DownloadSourceGitHub, buildinfo.DownloadSourceCNB); len(got) != 1 || got[0] != plugin.Availability.DownloadURL {
		t.Fatalf("GitHub mode URLs = %v", got)
	}
	if got := CandidateArchiveURLs(plugin, buildinfo.DownloadSourceCNB, ""); len(got) != 2 || got[0] != cnbArchive || got[1] != plugin.Availability.DownloadURL {
		t.Fatalf("CNB mode URLs = %v", got)
	}
	if got := CandidateArchiveURLs(plugin, buildinfo.DownloadSourceAuto, buildinfo.DownloadSourceCNB); len(got) != 2 || got[0] != cnbArchive || got[1] != plugin.Availability.DownloadURL {
		t.Fatalf("Auto+CNB URLs = %v", got)
	}
	if got := CandidateArchiveURLs(plugin, buildinfo.DownloadSourceAuto, buildinfo.DownloadSourceGitHub); len(got) != 2 || got[0] != plugin.Availability.DownloadURL || got[1] != cnbArchive {
		t.Fatalf("Auto+GitHub URLs = %v", got)
	}

	custom := plugin
	custom.MarketplaceIndexURL = "https://example.com/custom/lithe-plugin-index.json"
	if got := CandidateArchiveURLs(custom, buildinfo.DownloadSourceCNB, buildinfo.DownloadSourceCNB); len(got) != 1 || got[0] != plugin.Availability.DownloadURL {
		t.Fatalf("custom index URLs = %v, want only primary", got)
	}

	patch := core.MarketplaceDelta{
		DownloadURL: "https://github.com/example/demo-plugin/releases/download/v1.0.0/demo-1.0.0.from-0.9.0.zip.zst",
	}
	cnbPatch := CNBCommunityReleaseBaseURL + "/plugin-io.example.demo-plugin/demo-1.0.0.from-0.9.0.zip.zst"
	if got := CandidateDeltaURLs(plugin, patch, buildinfo.DownloadSourceCNB, ""); len(got) != 2 || got[0] != cnbPatch || got[1] != patch.DownloadURL {
		t.Fatalf("CNB delta URLs = %v", got)
	}
}

func TestCommunityFetchAutoRacesCNBAndGitHub(t *testing.T) {
	indexBody := syntheticCommunityIndexJSON(
		"io.example.demo-plugin",
		"https://github.com/example/demo-plugin/releases/download/v1.0.0/demo-1.0.0.zip",
		"zip-bytes",
	)
	ghGate := make(chan struct{})
	ghStarted := make(chan struct{})
	var closeOnce sync.Once
	t.Cleanup(func() { closeOnce.Do(func() { close(ghGate) }) })

	var fallbacks int
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case CNBCommunityIndexURL:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(indexBody)), Request: r}, nil
		case CommunityCanonicalIndexURL:
			close(ghStarted)
			select {
			case <-ghGate:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(indexBody)), Request: r}, nil
		default:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
	})}

	var resolved string
	svc := New(core.NewClient(), client).
		PinToLatestCommit(nil, func(context.Context, error) { fallbacks++ }).
		WithMirror(MirrorOptions{
			Enabled: true,
			Mode:    buildinfo.DownloadSourceAuto,
			OnResolved: func(origin string) {
				resolved = origin
			},
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := svc.Fetch(ctx, CommunityRepositoryURL, core.MarketplaceThirdParty, "darwin-arm64", map[string][]int{"languages": {0}})
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if resolved != buildinfo.DownloadSourceCNB {
		t.Fatalf("resolved = %q, want %q", resolved, buildinfo.DownloadSourceCNB)
	}
	if snap.Source.IndexURL != CommunityCanonicalIndexURL {
		t.Fatalf("canonical IndexURL = %q, want %q", snap.Source.IndexURL, CommunityCanonicalIndexURL)
	}
	if len(snap.Index.Plugins) != 1 || snap.Index.Plugins[0].MarketplaceDeltasURL != CNBCommunityDeltasURL {
		t.Fatalf("unexpected plugins: %+v", snap.Index.Plugins)
	}
	if fallbacks != 0 {
		t.Fatalf("unexpected fallback reports on clean race win: %d", fallbacks)
	}
	select {
	case <-ghStarted:
	default:
		// GitHub request may have been cancelled before hitting RoundTrip, which is also fine.
	}
}

func TestCommunityFetchFallsBackWhenPreferredFails(t *testing.T) {
	indexBody := syntheticCommunityIndexJSON(
		"io.example.demo-plugin",
		"https://github.com/example/demo-plugin/releases/download/v1.0.0/demo-1.0.0.zip",
		"zip-bytes",
	)
	var fallbacks []error
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case CNBCommunityIndexURL:
			return &http.Response{StatusCode: 503, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("down")), Request: r}, nil
		case CommunityCanonicalIndexURL:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(indexBody)), Request: r}, nil
		default:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
	})}

	var resolved string
	svc := New(core.NewClient(), client).
		PinToLatestCommit(nil, func(_ context.Context, err error) { fallbacks = append(fallbacks, err) }).
		WithMirror(MirrorOptions{
			Enabled: true,
			Mode:    buildinfo.DownloadSourceCNB,
			OnResolved: func(origin string) {
				resolved = origin
			},
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := svc.Fetch(ctx, CommunityRepositoryURL, core.MarketplaceThirdParty, "darwin-arm64", map[string][]int{"languages": {0}})
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if resolved != buildinfo.DownloadSourceGitHub {
		t.Fatalf("resolved = %q, want %q", resolved, buildinfo.DownloadSourceGitHub)
	}
	if len(fallbacks) != 1 {
		t.Fatalf("expected 1 fallback report, got %d", len(fallbacks))
	}
	if snap.Index.Plugins[0].MarketplaceDeltasURL == CNBCommunityDeltasURL {
		t.Fatalf("fallback snapshot should point deltas at GitHub, got %q", snap.Index.Plugins[0].MarketplaceDeltasURL)
	}
}

func TestCommunityIconAndArchiveMirrorFallback(t *testing.T) {
	const ghAsset = "https://github.com/example/demo-plugin/releases/download/v1.0.0/demo-1.0.0.zip"
	const archiveBody = "verified-plugin-zip"
	indexBody := syntheticCommunityIndexJSON("io.example.demo-plugin", ghAsset, archiveBody)
	cnbIcon := CNBPluginIconURL("io.example.demo-plugin")
	cnbAsset, _ := CNBPluginAssetURL("io.example.demo-plugin", ghAsset)

	// The index and its unreviewed companion are read at the same time.
	var seenMu sync.Mutex
	var seen []string
	var fallbacks []error
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		seenMu.Lock()
		seen = append(seen, r.URL.String())
		seenMu.Unlock()
		switch r.URL.String() {
		case CNBCommunityIndexURL:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(indexBody)), Request: r}, nil
		case CNBCommunityUnreviewedURL:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		case cnbIcon:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		case "https://raw.githubusercontent.com/example/demo-plugin/HEAD/icon.svg":
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("<svg/>")), Request: r}, nil
		case cnbAsset:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		case ghAsset:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(archiveBody)), Request: r}, nil
		default:
			return nil, errors.New("unexpected request: " + r.URL.String())
		}
	})}

	svc := New(core.NewClient(), client).
		PinToLatestCommit(nil, func(_ context.Context, err error) { fallbacks = append(fallbacks, err) }).
		WithMirror(MirrorOptions{Enabled: true, Mode: buildinfo.DownloadSourceCNB})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := svc.Fetch(ctx, CommunityRepositoryURL, core.MarketplaceThirdParty, "darwin-arm64", map[string][]int{"languages": {0}})
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}

	if snap.Index.Plugins[0].Icon == nil {
		t.Fatal("expected icon URL on plugin")
	}
	iconBytes, err := svc.FetchIcon(ctx, *snap.Index.Plugins[0].Icon, 1024)
	if err != nil || string(iconBytes) != "<svg/>" {
		t.Fatalf("FetchIcon = %q, %v", iconBytes, err)
	}

	session := NewArchiveSession(newArchiveDownloader(client, t.TempDir()))
	t.Cleanup(func() { _ = session.Close() })
	urls := CandidateArchiveURLs(snap.Index.Plugins[0], buildinfo.DownloadSourceCNB, "")
	archive, err := session.DownloadMirrors(ctx, snap.Index.Plugins[0].Availability, urls, nil, func(err error) {
		fallbacks = append(fallbacks, err)
	})
	if err != nil {
		t.Fatalf("DownloadMirrors failed: %v", err)
	}
	t.Cleanup(func() { _ = archive.Discard() })
	if len(fallbacks) != 2 {
		t.Fatalf("expected 2 fallbacks (icon + archive), got %d (%v)", len(fallbacks), seen)
	}
}
