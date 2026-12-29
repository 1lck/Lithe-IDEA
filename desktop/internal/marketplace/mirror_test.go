package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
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

	// The index and its companions are read at the same time.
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
		case CNBCommunityUnreviewedURL, CNBCommunityDependenciesURL:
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

func TestOfficialMirrorAutoUsesCNBWhenGitHubTimesOutOrFails(t *testing.T) {
	ghErr := errors.New("github unreachable")
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case CNBOfficialIndexURL:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		case OfficialIndexURL:
			return nil, ghErr
		default:
			return nil, errors.New("unexpected request: " + r.URL.String())
		}
	})}

	var resolved string
	var fallbacks []error
	svc := New(core.NewClient(), client).
		PinToLatestCommit(nil, func(_ context.Context, err error) { fallbacks = append(fallbacks, err) }).
		WithMirror(MirrorOptions{
			Enabled:    true,
			Mode:       buildinfo.DownloadSourceAuto,
			OnResolved: func(origin string) { resolved = origin },
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := svc.Fetch(ctx, OfficialIndexURL, core.MarketplaceOfficial, "darwin-arm64", map[string][]int{})
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if len(snap.Index.Plugins) != 0 || len(snap.Index.Rejected) != 0 {
		t.Fatalf("unexpected plugins: %+v", snap.Index)
	}
	if snap.Source.IndexURL != OfficialIndexURL {
		t.Fatalf("canonical IndexURL = %q, want %q", snap.Source.IndexURL, OfficialIndexURL)
	}
	if resolved != "" {
		t.Fatalf("CNB 404 must not contaminate resolvedOrigin, got %q", resolved)
	}
	if len(fallbacks) != 1 || !errors.Is(fallbacks[0], ghErr) {
		t.Fatalf("fallback reports = %v, want GitHub error %v", fallbacks, ghErr)
	}
}

func TestOfficialMirrorAutoCNB404PrefersGitHubWhenAvailable(t *testing.T) {
	indexBody, err := os.ReadFile(contractfixture.Path("fixtures/marketplace/index.json"))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case CNBOfficialIndexURL:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		case OfficialIndexURL:
			// Respond after CNB 404 to prove the 404 does not cancel a reachable GitHub read.
			select {
			case <-time.After(30 * time.Millisecond):
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(indexBody))), Request: r}, nil
		default:
			return nil, errors.New("unexpected request: " + r.URL.String())
		}
	})}

	var resolved string
	svc := New(core.NewClient(), client).
		WithMirror(MirrorOptions{
			Enabled:    true,
			Mode:       buildinfo.DownloadSourceAuto,
			OnResolved: func(origin string) { resolved = origin },
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := svc.Fetch(ctx, OfficialIndexURL, core.MarketplaceOfficial, "darwin-arm64", map[string][]int{})
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if resolved != buildinfo.DownloadSourceGitHub {
		t.Fatalf("resolved = %q, want %q", resolved, buildinfo.DownloadSourceGitHub)
	}
	if len(snap.Index.Plugins) == 0 {
		t.Fatal("CNB 404 shadowed reachable GitHub official index")
	}
}

func TestOfficialMirrorCNB500FallsBackToGitHub(t *testing.T) {
	indexBody, err := os.ReadFile(contractfixture.Path("fixtures/marketplace/index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fallbacks []error
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case CNBOfficialIndexURL:
			return &http.Response{StatusCode: 500, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("error")), Request: r}, nil
		case OfficialIndexURL:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(indexBody))), Request: r}, nil
		default:
			return nil, errors.New("unexpected request: " + r.URL.String())
		}
	})}

	var resolved string
	svc := New(core.NewClient(), client).
		PinToLatestCommit(nil, func(_ context.Context, err error) { fallbacks = append(fallbacks, err) }).
		WithMirror(MirrorOptions{
			Enabled:    true,
			Mode:       buildinfo.DownloadSourceCNB,
			OnResolved: func(origin string) { resolved = origin },
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := svc.Fetch(ctx, OfficialIndexURL, core.MarketplaceOfficial, "darwin-arm64", map[string][]int{})
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if resolved != buildinfo.DownloadSourceGitHub {
		t.Fatalf("resolved = %q, want %q", resolved, buildinfo.DownloadSourceGitHub)
	}
	if len(fallbacks) != 1 || len(snap.Index.Plugins) == 0 {
		t.Fatalf("expected fallback to GitHub, fallbacks=%v plugins=%d", fallbacks, len(snap.Index.Plugins))
	}
}

func TestOfficialMirrorCNBServesIndexWhenPresent(t *testing.T) {
	indexBody, err := os.ReadFile(contractfixture.Path("fixtures/marketplace/index.json"))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == CNBOfficialIndexURL {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(indexBody))), Request: r}, nil
		}
		return nil, errors.New("unexpected request: " + r.URL.String())
	})}

	var resolved string
	svc := New(core.NewClient(), client).
		WithMirror(MirrorOptions{
			Enabled:    true,
			Mode:       buildinfo.DownloadSourceCNB,
			OnResolved: func(origin string) { resolved = origin },
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := svc.Fetch(ctx, OfficialIndexURL, core.MarketplaceOfficial, "darwin-arm64", map[string][]int{})
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if resolved != buildinfo.DownloadSourceCNB {
		t.Fatalf("resolved = %q, want %q", resolved, buildinfo.DownloadSourceCNB)
	}
	foundOfficial := false
	for _, plugin := range snap.Index.Plugins {
		if plugin.MarketplaceIndexURL != OfficialIndexURL {
			t.Fatalf("MarketplaceIndexURL = %q, want %q", plugin.MarketplaceIndexURL, OfficialIndexURL)
		}
		if strings.HasPrefix(plugin.ID, "dev.lithe.") {
			foundOfficial = true
		}
	}
	if !foundOfficial {
		t.Fatalf("official namespace plugin missing from CNB official index: %+v", snap.Index.Plugins)
	}
}

func TestOfficialMirrorGitHubModeSkipsCNB(t *testing.T) {
	wantErr := errors.New("github unreachable")
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == CNBOfficialIndexURL {
			t.Errorf("CNB mirror must not be queried in GitHub mode")
		}
		return nil, wantErr
	})}

	svc := New(core.NewClient(), client).
		WithMirror(MirrorOptions{
			Enabled: true,
			Mode:    buildinfo.DownloadSourceGitHub,
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := svc.Fetch(ctx, OfficialIndexURL, core.MarketplaceOfficial, "darwin-arm64", map[string][]int{}); !errors.Is(err, wantErr) {
		t.Fatalf("Fetch err = %v, want %v", err, wantErr)
	}
}

func TestOfficialMirrorBothOriginsFailReturnsError(t *testing.T) {
	ghErr := errors.New("github down")
	cnbErr := errors.New("cnb down")
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case OfficialIndexURL:
			return nil, ghErr
		case CNBOfficialIndexURL:
			return nil, cnbErr
		default:
			return nil, errors.New("unexpected request: " + r.URL.String())
		}
	})}

	svc := New(core.NewClient(), client).
		WithMirror(MirrorOptions{
			Enabled: true,
			Mode:    buildinfo.DownloadSourceAuto,
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := svc.Fetch(ctx, OfficialIndexURL, core.MarketplaceOfficial, "darwin-arm64", map[string][]int{})
	if !errors.Is(err, ghErr) || !errors.Is(err, cnbErr) {
		t.Fatalf("Fetch err = %v, want both %v and %v", err, ghErr, cnbErr)
	}
}

func TestOfficialRecommendationBundleMirrorCNB404(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case CNBOfficialRecommendationsURL:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		case "https://raw.githubusercontent.com/1lck/Lithe-IDEA/HEAD/Plugins/marketplace/lithe-plugin-recommendations.json":
			return nil, errors.New("github unreachable")
		default:
			return nil, errors.New("unexpected request: " + r.URL.String())
		}
	})}

	var resolved string
	svc := New(core.NewClient(), client).
		WithMirror(MirrorOptions{
			Enabled:    true,
			Mode:       buildinfo.DownloadSourceAuto,
			OnResolved: func(origin string) { resolved = origin },
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, ok, err := svc.FetchRecommendationBundle(ctx, OfficialIndexURL, core.MarketplaceOfficial)
	if err != nil || ok {
		t.Fatalf("FetchRecommendationBundle = (ok=%v, err=%v), want (false, nil)", ok, err)
	}
	if resolved != "" {
		t.Fatalf("CNB 404 must not contaminate resolvedOrigin, got %q", resolved)
	}
}

func TestOfficialRecommendationBundleCNBPartial404FallsBackToGitHub(t *testing.T) {
	const ghRecsURL = "https://raw.githubusercontent.com/1lck/Lithe-IDEA/HEAD/Plugins/marketplace/lithe-plugin-recommendations.json"
	const ghRecs = `{"schemaVersion":0,"recommendations":[]}`
	const ghIndex = `{"schemaVersion":0,"plugins":[{"id":"dev.lithe.demo"}]}`
	var fallbacks []error
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case CNBOfficialRecommendationsURL:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"schemaVersion":0}`)), Request: r}, nil
		case CNBOfficialIndexURL:
			return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		case ghRecsURL:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(ghRecs)), Request: r}, nil
		case OfficialIndexURL:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(ghIndex)), Request: r}, nil
		default:
			return nil, errors.New("unexpected request: " + r.URL.String())
		}
	})}

	var resolved string
	svc := New(core.NewClient(), client).
		PinToLatestCommit(nil, func(_ context.Context, err error) { fallbacks = append(fallbacks, err) }).
		WithMirror(MirrorOptions{
			Enabled:    true,
			Mode:       buildinfo.DownloadSourceCNB,
			OnResolved: func(origin string) { resolved = origin },
		})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bundle, ok, err := svc.FetchRecommendationBundle(ctx, OfficialIndexURL, core.MarketplaceOfficial)
	if err != nil || !ok {
		t.Fatalf("FetchRecommendationBundle = (ok=%v, err=%v), want (true, nil)", ok, err)
	}
	if resolved != buildinfo.DownloadSourceGitHub {
		t.Fatalf("resolved = %q, want %q", resolved, buildinfo.DownloadSourceGitHub)
	}
	if string(bundle.Index) != ghIndex || string(bundle.Recommendations) != ghRecs {
		t.Fatalf("unexpected bundle: index=%s recs=%s", bundle.Index, bundle.Recommendations)
	}
	if len(fallbacks) != 1 {
		t.Fatalf("expected 1 fallback report, got %d", len(fallbacks))
	}
}

func TestRaceOfficialMirrorFetchGraceTimeoutCancelsGitHubWithoutOrigin(t *testing.T) {
	ghCancelled := make(chan struct{}, 1)
	var fallbacks []error
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	origin, got, missing, err := raceOfficialMirrorFetch(
		ctx,
		OfficialIndexURL,
		"empty",
		func(callCtx context.Context) (string, error) {
			<-callCtx.Done()
			ghCancelled <- struct{}{}
			return "", callCtx.Err()
		},
		func(context.Context) (string, error) {
			return "", errOfficialMirrorMissing
		},
		20*time.Millisecond,
		func(_ context.Context, err error) {
			fallbacks = append(fallbacks, err)
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !missing || origin != "" || got != "empty" {
		t.Fatalf("got (origin=%q, val=%q, missing=%v), want (\"\", \"empty\", true)", origin, got, missing)
	}
	select {
	case <-ghCancelled:
	default:
		t.Fatal("expected GitHub branch to be cancelled after grace period")
	}
	if len(fallbacks) != 1 || !errors.Is(fallbacks[0], context.DeadlineExceeded) {
		t.Fatalf("fallbacks = %v, want single DeadlineExceeded fallback", fallbacks)
	}
}
