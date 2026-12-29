package marketplace

import (
	"context"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// storeFiles answers each address with its status and body, 404 for any other, and keeps what was
// asked for.
type storeFiles struct {
	mu    sync.Mutex
	files map[string]storeFile
	asked []string
}

type storeFile struct {
	status int
	body   string
}

func (f *storeFiles) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, r.URL.String())
	file, ok := f.files[r.URL.String()]
	if !ok {
		file.status = http.StatusNotFound
	}
	return &http.Response{StatusCode: file.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(file.body)), Request: r}, nil
}

func (f *storeFiles) wasAsked(url string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.asked, url)
}

const (
	reviewedID    = "io.example.demo-plugin"
	unreviewedID  = "io.github.example.demo-extra"
	demoAsset     = "https://github.com/example/demo-plugin/releases/download/v1.0.0/demo-1.0.0.zip"
	customIndex   = "https://example.com/plugins/index.json"
	customSibling = "https://example.com/plugins/lithe-plugin-unreviewed.json"
)

func fetchStore(t *testing.T, input string, files map[string]storeFile, mirror MirrorOptions) (Snapshot, *storeFiles, []error) {
	t.Helper()
	store := &storeFiles{files: files}
	var mu sync.Mutex
	var reported []error
	service := New(core.NewClient(), &http.Client{Transport: store}).
		PinToLatestCommit(nil, func(_ context.Context, err error) {
			mu.Lock()
			defer mu.Unlock()
			reported = append(reported, err)
		}).
		WithMirror(mirror)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snapshot, err := service.Fetch(ctx, input, core.MarketplaceThirdParty, "darwin-arm64", map[string][]int{"languages": {0}})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	return snapshot, store, reported
}

func TestCommunityURLsAreWhatCoreResolves(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	source, err := core.NewClient().ResolveMarketplaceSource(ctx, CommunityRepositoryURL)
	if err != nil {
		t.Fatal(err)
	}
	if source.IndexURL != CommunityCanonicalIndexURL || source.UnreviewedURL != CommunityUnreviewedURL ||
		path.Base(source.DependenciesURL) != path.Base(CNBCommunityDependenciesURL) {
		t.Fatalf("source = %+v", source)
	}
}

// What was approved from the unreviewed list must never look as if it came from the reviewed
// index: the source recorded with an approval is what lets an update install on its own.
func TestCommunityFetchKeepsUnreviewedPluginsApart(t *testing.T) {
	reviewed := storeFile{http.StatusOK, syntheticCommunityIndexJSON(reviewedID, demoAsset, "zip")}
	unreviewed := storeFile{http.StatusOK, syntheticCommunityIndexJSON(unreviewedID, demoAsset, "zip")}
	for name, tc := range map[string]struct {
		mirror MirrorOptions
		files  map[string]storeFile
		deltas string
	}{
		"GitHub": {
			files:  map[string]storeFile{CommunityCanonicalIndexURL: reviewed, CommunityUnreviewedURL: unreviewed},
			deltas: strings.Replace(CommunityCanonicalIndexURL, "index.json", "deltas.json", 1),
		},
		"CNB": {
			mirror: MirrorOptions{Enabled: true, Mode: buildinfo.DownloadSourceCNB},
			files:  map[string]storeFile{CNBCommunityIndexURL: reviewed, CNBCommunityUnreviewedURL: unreviewed},
			deltas: CNBCommunityDeltasURL,
		},
	} {
		t.Run(name, func(t *testing.T) {
			snapshot, _, reported := fetchStore(t, CommunityRepositoryURL, tc.files, tc.mirror)
			plugins := snapshot.Index.Plugins
			if len(plugins) != 2 || len(reported) != 0 {
				t.Fatalf("plugins = %+v, reported %v", plugins, reported)
			}
			if got := plugins[0]; got.ID != reviewedID || got.Unreviewed || got.MarketplaceIndexURL != CommunityCanonicalIndexURL || got.MarketplaceDeltasURL != tc.deltas {
				t.Errorf("reviewed plugin = %+v", got)
			}
			got := plugins[1]
			if got.ID != unreviewedID || !got.Unreviewed || got.MarketplaceIndexURL != CommunityUnreviewedURL || got.MarketplaceDeltasURL != "" {
				t.Errorf("unreviewed plugin = %+v", got)
			}
			// The mirror holds neither the package nor the icon of an unreviewed plugin.
			if urls := CandidateArchiveURLs(got, buildinfo.DownloadSourceCNB, buildinfo.DownloadSourceCNB); !slices.Equal(urls, []string{demoAsset}) {
				t.Errorf("archive URLs = %v", urls)
			}
		})
	}
}

func TestCommunityListingsNameTheirDependencies(t *testing.T) {
	reviewed := storeFile{http.StatusOK, syntheticCommunityIndexJSON(reviewedID, demoAsset, "zip")}
	list := storeFile{http.StatusOK, `{"schemaVersion":0,"plugins":[{"id":"` + reviewedID + `","version":"1.0.0","dependencies":[{"id":"io.example.charts","name":"Charts"}]}]}`}
	github := strings.Replace(CommunityCanonicalIndexURL, "index.json", "dependencies.json", 1)
	cnb := MirrorOptions{Enabled: true, Mode: buildinfo.DownloadSourceCNB}
	charts := []core.PluginDependency{{ID: "io.example.charts", Name: "Charts"}}
	for name, tc := range map[string]struct {
		mirror   MirrorOptions
		files    map[string]storeFile
		want     []core.PluginDependency
		reported int
	}{
		"GitHub":        {MirrorOptions{}, map[string]storeFile{CommunityCanonicalIndexURL: reviewed, github: list}, charts, 0},
		"CNB":           {cnb, map[string]storeFile{CNBCommunityIndexURL: reviewed, CNBCommunityDependenciesURL: list}, charts, 0},
		"not published": {MirrorOptions{}, map[string]storeFile{CommunityCanonicalIndexURL: reviewed}, nil, 0},
		"unavailable":   {MirrorOptions{}, map[string]storeFile{CommunityCanonicalIndexURL: reviewed, github: {status: http.StatusServiceUnavailable}}, nil, 1},
	} {
		t.Run(name, func(t *testing.T) {
			snapshot, _, reported := fetchStore(t, CommunityRepositoryURL, tc.files, tc.mirror)
			plugins := snapshot.Index.Plugins
			if len(plugins) != 1 || !slices.Equal(plugins[0].Dependencies, tc.want) || len(reported) != tc.reported {
				t.Fatalf("plugins = %+v, reported %v", plugins, reported)
			}
		})
	}
}

func TestUnreviewedIconIsNotReadFromTheMirror(t *testing.T) {
	const icon = "https://raw.githubusercontent.com/example/demo-plugin/HEAD/icon.svg"
	service := New(core.NewClient(), &http.Client{}).WithMirror(MirrorOptions{Enabled: true, Mode: buildinfo.DownloadSourceCNB})
	address := icon
	service.rememberIcons([]core.MarketplacePlugin{{ID: unreviewedID, Icon: &address, Unreviewed: true}})
	if mirrored, ok := service.iconMirror(icon); ok {
		t.Fatalf("mirror = %q", mirrored)
	}
	service.rememberIcons([]core.MarketplacePlugin{{ID: reviewedID, Icon: &address}})
	if _, ok := service.iconMirror(icon); !ok {
		t.Fatal("a reviewed plugin's icon lost its mirror")
	}
}

func TestCommunityFetchSurvivesWithoutTheUnreviewedList(t *testing.T) {
	reviewed := storeFile{http.StatusOK, syntheticCommunityIndexJSON(reviewedID, demoAsset, "zip")}
	for name, tc := range map[string]struct {
		list     storeFile
		reported int
	}{
		"not published": {storeFile{status: http.StatusNotFound}, 0},
		"unavailable":   {storeFile{status: http.StatusServiceUnavailable}, 1},
		"not JSON":      {storeFile{http.StatusOK, "<html>"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]storeFile{CommunityCanonicalIndexURL: reviewed, CommunityUnreviewedURL: tc.list}
			snapshot, _, reported := fetchStore(t, CommunityRepositoryURL, files, MirrorOptions{})
			if plugins := snapshot.Index.Plugins; len(plugins) != 1 || plugins[0].ID != reviewedID {
				t.Fatalf("plugins = %+v", plugins)
			}
			if len(reported) != tc.reported {
				t.Fatalf("reported %v, want %d", reported, tc.reported)
			}
		})
	}
}

func TestOnlyTheCommunityStoreIsAskedForAnUnreviewedList(t *testing.T) {
	list := storeFile{http.StatusOK, syntheticCommunityIndexJSON(unreviewedID, demoAsset, "zip")}
	files := map[string]storeFile{customIndex: {http.StatusOK, syntheticCommunityIndexJSON(reviewedID, demoAsset, "zip")}, customSibling: list}
	snapshot, store, _ := fetchStore(t, customIndex, files, MirrorOptions{})
	if len(snapshot.Index.Plugins) != 1 || store.wasAsked(customSibling) {
		t.Fatalf("plugins = %+v, asked %v", snapshot.Index.Plugins, store.asked)
	}
}

// A store whose index cannot be read fails at once, without waiting for its companion.
func TestFailedIndexDoesNotWaitForTheUnreviewedList(t *testing.T) {
	listAsked := make(chan struct{})
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == CommunityUnreviewedURL {
			close(listAsked)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		<-listAsked
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := New(core.NewClient(), client).Fetch(ctx, CommunityRepositoryURL, core.MarketplaceThirdParty, "darwin-arm64", map[string][]int{})
	if err == nil || ctx.Err() != nil {
		t.Fatalf("error = %v, context = %v", err, ctx.Err())
	}
}
