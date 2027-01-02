package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// catalogRequests are the requests of Core's shared contribution catalog fixture.
func catalogRequests(t testing.TB) [][]InstalledPluginManifest {
	t.Helper()
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/installed-contributions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Request struct {
				Plugins []InstalledPluginManifest `json:"plugins"`
			} `json:"request"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var requests [][]InstalledPluginManifest
	for _, item := range fixture.Cases {
		requests = append(requests, item.Request.Plugins)
	}
	return requests
}

// An answer that is asked for again is the one Core gave, whatever the first caller did with its
// copy, and a request that differs in any part is asked of Core.
func TestRepeatedCatalogsAreTheOnesCoreGave(t *testing.T) {
	client := NewClient()
	for index, plugins := range catalogRequests(t) {
		want, err := NewClient().InstalledContributionsOf(testContext(t), plugins)
		if err != nil {
			t.Fatal(err)
		}
		for round := range 2 {
			got, err := client.InstalledContributionsOf(testContext(t), plugins)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("case %d, round %d: catalog differs", index, round)
			}
			for i := range got.Plugins {
				got.Plugins[i].PluginID = "changed by the caller"
			}
			clear(got.Summaries)
		}
	}
	cancelled, cancel := context.WithCancel(testContext(t))
	cancel()
	if _, err := client.InstalledContributionsOf(cancelled, catalogRequests(t)[0]); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled request = %v", err)
	}
}

func TestEveryPartOfACatalogRequestIsInItsKey(t *testing.T) {
	plugin := func(id, manifest string, localizations map[string]string) InstalledPluginManifest {
		return InstalledPluginManifest{PluginID: id, Manifest: json.RawMessage(manifest), Localizations: localizations}
	}
	missing := plugin("a", "", nil)
	missing.Manifest = nil
	type request struct {
		plugins  []InstalledPluginManifest
		language string
	}
	requests := []request{
		{nil, ""},
		{nil, "de"},
		{[]InstalledPluginManifest{missing}, ""},
		{[]InstalledPluginManifest{plugin("a", "", nil)}, ""},
		{[]InstalledPluginManifest{plugin("a", "{}", nil)}, ""},
		{[]InstalledPluginManifest{plugin("a", "{}", nil)}, "de"},
		{[]InstalledPluginManifest{plugin("a{", "}", nil)}, ""},
		{[]InstalledPluginManifest{plugin("a", "{}", nil), plugin("b", "{}", nil)}, ""},
		{[]InstalledPluginManifest{plugin("b", "{}", nil), plugin("a", "{}", nil)}, ""},
		{[]InstalledPluginManifest{plugin("a", "{}", map[string]string{"x": "1"})}, ""},
		{[]InstalledPluginManifest{plugin("a", "{}", map[string]string{"x": "1", "y": "2"})}, ""},
		{[]InstalledPluginManifest{plugin("a", "{}", map[string]string{"x": "2", "y": "1"})}, ""},
	}
	seen := map[pluginCatalogKey]int{}
	for index, r := range requests {
		key := catalogKey(r.plugins, r.language)
		if other, ok := seen[key]; ok {
			t.Fatalf("requests %d and %d have one key", other, index)
		}
		if key != catalogKey(r.plugins, r.language) {
			t.Fatalf("request %d has no stable key", index)
		}
		seen[key] = index
	}
}

func TestTheCatalogUsedLongestAgoMakesRoom(t *testing.T) {
	var catalogs pluginCatalogs
	for i := range uint64(maxPluginCatalogs) {
		catalogs.keep(pluginCatalogKey{i}, json.RawMessage("{}"))
	}
	catalogs.get(pluginCatalogKey{0})
	catalogs.keep(pluginCatalogKey{100}, json.RawMessage("{}"))
	if len(catalogs.known) != maxPluginCatalogs || catalogs.get(pluginCatalogKey{1}) != nil ||
		catalogs.get(pluginCatalogKey{0}) == nil || catalogs.get(pluginCatalogKey{100}) == nil {
		t.Fatalf("catalogs kept = %v", catalogs.known)
	}
}

// BenchmarkInstalledCatalog is what the catalog of 28 installed plugins costs one caller.
func BenchmarkInstalledCatalog(b *testing.B) {
	var plugins []InstalledPluginManifest
	for len(plugins) < 28 {
		for _, request := range catalogRequests(b) {
			for _, plugin := range request {
				if plugin.Manifest != nil && len(plugins) < 28 {
					plugins = append(plugins, plugin)
				}
			}
		}
	}
	client := NewClient()
	for _, name := range []string{"first", "again"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if name == "first" {
					client = NewClient()
				}
				if _, err := client.InstalledContributionsOf(b.Context(), plugins); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
