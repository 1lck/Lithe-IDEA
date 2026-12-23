package workbench

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// Both transports use the application's default transport. Keep these tests serial and
// exercise the real Core plans and normalization without contacting either GitHub host.
func marketplaceHTTP(t *testing.T, reply func(*http.Request) (int, string)) {
	t.Helper()
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = pluginArchiveTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" {
			t.Errorf("expected anonymous GET for %s", r.URL.Path)
		}
		status, body := reply(r)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
}

func TestMarketplacePinWithoutGitHubAccount(t *testing.T) {
	const lookup = "https://api.github.com/repos/example/plugins/commits?per_page=1&sha=HEAD"
	const sha = "0123456789abcdef0123456789abcdef01234567"
	const pinned = "https://raw.githubusercontent.com/example/plugins/" + sha + "/lithe-plugin-index.json"
	const canonical = "https://raw.githubusercontent.com/example/plugins/HEAD/lithe-plugin-index.json"
	for _, tc := range []struct {
		name   string
		kernel Kernel
		status int
		want   []string
	}{
		{"latest commit", core.NewClient(), http.StatusOK, []string{lookup, pinned}},
		{"lookup failed", core.NewClient(), http.StatusForbidden, []string{lookup, canonical}},
		{"no planner", struct{ Kernel }{core.NewClient()}, 0, []string{canonical}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requested []string
			marketplaceHTTP(t, func(r *http.Request) (int, string) {
				requested = append(requested, r.URL.String())
				if r.URL.String() == lookup {
					return tc.status, `[{"sha":"` + sha + `"}]`
				}
				return http.StatusOK, `{"schemaVersion":0,"plugins":[]}`
			})
			a := &App{kernel: tc.kernel}
			a.pluginListings = a.newPluginListings()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			snapshot, err := a.settingsWindowOptions().FetchMarketplaceSource(ctx, "https://github.com/example/plugins")
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(requested, tc.want) || snapshot.Source.IndexURL != canonical {
				t.Fatalf("requested %v, want %v; source = %s", requested, tc.want, snapshot.Source.IndexURL)
			}
		})
	}
}

func TestMarketplaceReleasesWithoutGitHubAccount(t *testing.T) {
	var requested []string
	marketplaceHTTP(t, func(r *http.Request) (int, string) {
		requested = append(requested, r.URL.String())
		return http.StatusOK, `[
			{"tag_name":"other-v2.0.0","html_url":"https://github.com/example/plugins/releases/tag/other-v2.0.0"},
			{"tag_name":"tools-v1.2.3","html_url":"https://github.com/example/plugins/releases/tag/tools-v1.2.3","body":"notes"}
		]`
	})
	a := &App{kernel: core.NewClient()}
	a.pluginListings = a.newPluginListings()
	read := a.settingsWindowOptions().PluginReleases
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	source := settingswindow.PluginReleaseSource{Repository: "https://github.com/example/plugins", Filtered: true, TagPrefix: "tools-v"}
	items, supported, err := read(ctx, source)
	if err != nil || !supported || len(items) != 1 || items[0].Version != "1.2.3" || items[0].Notes != "notes" {
		t.Fatalf("releases = %+v, supported = %v, err = %v", items, supported, err)
	}
	source.Repository = "https://example.org/owner/plugins"
	if items, supported, err := read(ctx, source); err != nil || supported || items != nil {
		t.Fatalf("non-GitHub releases = %+v, supported = %v, err = %v", items, supported, err)
	}
	if !slices.Equal(requested, []string{"https://api.github.com/repos/example/plugins/releases?per_page=100"}) {
		t.Fatalf("requested %v", requested)
	}
}
