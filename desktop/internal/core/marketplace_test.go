package core

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// readMarketFixture uses the shared fixtures of the pinned Core contract.
func readMarketFixture(t *testing.T, name string, value any) {
	t.Helper()
	data, err := os.ReadFile(contractfixture.Path("fixtures/" + name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, value); err != nil {
		t.Fatal(err)
	}
}

func TestMarketplaceSourceFixture(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Input    string `json:"input"`
			Commit   string `json:"commit"`
			Expected struct {
				IndexURL           string               `json:"indexURL"`
				RecommendationsURL string               `json:"recommendationsURL"`
				UnreviewedURL      string               `json:"unreviewedURL"`
				DisplayName        string               `json:"displayName"`
				Revision           *MarketplaceRevision `json:"revision"`
				Pinned             *MarketplacePinned   `json:"pinned"`
			} `json:"expected"`
			ExpectedCode string `json:"expectedCode"`
		} `json:"cases"`
	}
	readMarketFixture(t, "marketplace/source-urls.json", &fixture)
	client := NewClient()
	for _, item := range fixture.Cases {
		t.Run(item.Input+"@"+item.Commit, func(t *testing.T) {
			var source MarketplaceSource
			var err error
			if item.Commit != "" {
				source, err = client.PinMarketplaceSource(testContext(t), item.Input, item.Commit)
			} else {
				source, err = client.ResolveMarketplaceSource(testContext(t), item.Input)
			}
			if item.ExpectedCode != "" {
				rejection, ok := err.(*MarketplaceRejection)
				if !ok || rejection.Code != item.ExpectedCode {
					t.Fatalf("rejection = %#v; want %s", err, item.ExpectedCode)
				}
				return
			}
			if err != nil ||
				source.IndexURL != item.Expected.IndexURL ||
				source.RecommendationsURL != item.Expected.RecommendationsURL ||
				source.UnreviewedURL != item.Expected.UnreviewedURL ||
				source.DisplayName != item.Expected.DisplayName ||
				!reflect.DeepEqual(source.Revision, item.Expected.Revision) ||
				!reflect.DeepEqual(source.Pinned, item.Expected.Pinned) {
				t.Fatalf("source = %#v, error = %v", source, err)
			}
		})
	}
}

func TestMarketplaceIndexFixture(t *testing.T) {
	var index json.RawMessage
	readMarketFixture(t, "marketplace/index.json", &index)
	var fixture struct {
		Cases []struct {
			Name             string                `json:"name"`
			SourceKind       MarketplaceSourceKind `json:"sourceKind"`
			Platform         string                `json:"platform"`
			HostCapabilities map[string][]int      `json:"hostCapabilities"`
			Expected         struct {
				Plugins []struct {
					ID           string `json:"id"`
					Availability struct {
						Status string `json:"status"`
						Code   string `json:"code"`
					} `json:"availability"`
					// ReleaseTagPrefix is checked where a case states it; null is stated too.
					ReleaseTagPrefix json.RawMessage `json:"releaseTagPrefix"`
				} `json:"plugins"`
				Rejected []struct {
					ID   string `json:"id"`
					Code string `json:"code"`
				} `json:"rejected"`
			} `json:"expected"`
		} `json:"cases"`
	}
	readMarketFixture(t, "marketplace/index-cases.json", &fixture)
	client := NewClient()
	for _, item := range fixture.Cases {
		t.Run(item.Name, func(t *testing.T) {
			result, err := client.ValidateMarketplaceIndex(testContext(t), MarketplaceFiles{Index: index}, item.SourceKind, item.Platform, item.HostCapabilities)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Plugins) != len(item.Expected.Plugins) || len(result.Rejected) != len(item.Expected.Rejected) {
				t.Fatalf("index = %#v", result)
			}
			for i, expected := range item.Expected.Plugins {
				got := result.Plugins[i]
				if got.ID != expected.ID || got.Availability.Status != expected.Availability.Status || got.Availability.Code != expected.Availability.Code {
					t.Errorf("plugin[%d] = %#v, want %#v", i, got, expected)
				}
				if expected.ReleaseTagPrefix != nil {
					var want *string
					if err := json.Unmarshal(expected.ReleaseTagPrefix, &want); err != nil {
						t.Fatal(err)
					}
					if (want == nil) != (got.ReleaseTagPrefix == nil) || (want != nil && *want != *got.ReleaseTagPrefix) {
						t.Errorf("plugin[%d] %s releaseTagPrefix = %v, want %s", i, got.ID, got.ReleaseTagPrefix, expected.ReleaseTagPrefix)
					}
				}
			}
			for i, expected := range item.Expected.Rejected {
				got := result.Rejected[i]
				if got.ID == nil || *got.ID != expected.ID || got.Error.Code != expected.Code {
					t.Errorf("rejection[%d] = %#v, want %#v", i, got, expected)
				}
			}
		})
	}
}

// The unreviewed list's plugins follow the index's own and are the only ones marked, and a
// refused list leaves the index as it was.
func TestMarketplaceUnreviewedFixture(t *testing.T) {
	var index json.RawMessage
	readMarketFixture(t, "marketplace/index.json", &index)
	var entries struct {
		Plugins []map[string]any `json:"plugins"`
	}
	if err := json.Unmarshal(index, &entries); err != nil {
		t.Fatal(err)
	}
	var template map[string]any
	for _, plugin := range entries.Plugins {
		if plugin["id"] == "io.example.zig-support" {
			template = plugin
			break
		}
	}
	if template == nil {
		t.Fatal("the fixture's template entry is gone")
	}
	var fixture struct {
		Cases []struct {
			Name       string           `json:"name"`
			Entries    []map[string]any `json:"entries"`
			Unreviewed json.RawMessage  `json:"unreviewed"`
			Accepted   []string         `json:"accepted"`
			Rejected   []struct {
				Code string `json:"code"`
			} `json:"rejected"`
		} `json:"cases"`
	}
	readMarketFixture(t, "marketplace/unreviewed-cases.json", &fixture)
	if len(fixture.Cases) == 0 {
		t.Fatal("the fixture has no cases")
	}
	client := NewClient()
	validate := func(t *testing.T, unreviewed json.RawMessage) MarketplaceIndex {
		t.Helper()
		result, err := client.ValidateMarketplaceIndex(testContext(t), MarketplaceFiles{Index: index, Unreviewed: unreviewed}, MarketplaceThirdParty, "darwin-arm64", map[string][]int{})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	alone := validate(t, nil)
	for _, item := range fixture.Cases {
		t.Run(item.Name, func(t *testing.T) {
			list := item.Unreviewed
			if list == nil {
				plugins := make([]map[string]any, len(item.Entries))
				for i, changes := range item.Entries {
					plugins[i] = maps.Clone(template)
					maps.Copy(plugins[i], changes)
				}
				data, err := json.Marshal(map[string]any{"schemaVersion": 0, "plugins": plugins})
				if err != nil {
					t.Fatal(err)
				}
				list = data
			}
			result := validate(t, list)
			own := len(alone.Plugins)
			if len(result.Plugins) != own+len(item.Accepted) || len(result.Rejected) != len(alone.Rejected)+len(item.Rejected) {
				t.Fatalf("index = %#v", result)
			}
			for i, plugin := range result.Plugins {
				want := i >= own
				if plugin.Unreviewed != want || want && plugin.ID != item.Accepted[i-own] || !want && plugin.ID != alone.Plugins[i].ID {
					t.Errorf("plugin[%d] = %s, unreviewed %v", i, plugin.ID, plugin.Unreviewed)
				}
			}
			for i, expected := range item.Rejected {
				if got := result.Rejected[len(alone.Rejected)+i]; got.Error.Code != expected.Code {
					t.Errorf("rejection[%d] = %#v, want %s", i, got, expected.Code)
				}
			}
		})
	}
}

// An empty host capability table must not be omitted: Core's default means its own
// capabilities, which the new desktop host has not implemented yet.
func TestMarketplaceReviewRejectsMissingHostCapabilities(t *testing.T) {
	var manifest json.RawMessage
	readMarketFixture(t, "build-providers/build-provider-language-server.plugin.json", &manifest)
	_, err := NewClient().ReviewMarketplaceInstall(testContext(t), manifest, "", "", nil, map[string][]int{})
	rejection, ok := err.(*MarketplaceRejection)
	if !ok || rejection.Code != "plugin.api.unsupported" {
		t.Fatalf("error = %#v; want unsupported host", err)
	}
}

// The Store fixture is the public community index at Lithe-store revision
// 53676c51c756d8ead093053f0128735626ff64ec (Apache-2.0), written in contract
// v2 form: every level and capability version is 0.
func TestMarketplaceValidatesCommunityStore(t *testing.T) {
	index, err := os.ReadFile(filepath.Join("testdata", "marketplace", "lithe-store-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := NewClient().ValidateMarketplaceIndex(testContext(t), MarketplaceFiles{Index: index}, MarketplaceThirdParty, "darwin-arm64", map[string][]int{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rejected) != 0 || len(result.Plugins) != 12 {
		t.Fatalf("plugins = %d, rejected = %#v", len(result.Plugins), result.Rejected)
	}
	// Every snapshot entry requires host capabilities and the host here
	// declares none, so none of them may be offered as installable.
	for _, entry := range result.Plugins {
		if entry.Availability.Status != "unsupported" {
			t.Fatalf("%s must not be offered without the host capabilities it requires: %#v", entry.ID, entry.Availability)
		}
	}
}

func TestMarketplaceRecommendationFixture(t *testing.T) {
	var index json.RawMessage
	readMarketFixture(t, "marketplace/index.json", &index)
	var recommendations json.RawMessage
	readMarketFixture(t, "marketplace/recommendations.json", &recommendations)
	var fixture struct {
		Cases []struct {
			Name               string                `json:"name"`
			SourceKind         MarketplaceSourceKind `json:"sourceKind"`
			Platform           string                `json:"platform"`
			HostCapabilities   map[string][]int      `json:"hostCapabilities"`
			WorkspaceFiles     []string              `json:"workspaceFiles"`
			InstalledPluginIDs []string              `json:"installedPluginIDs"`
			DismissedPluginIDs []string              `json:"dismissedPluginIDs"`
			ExpectedPlugins    []struct {
				ID                string   `json:"id"`
				MatchedMarkers    []string `json:"matchedMarkers"`
				MatchedExtensions []string `json:"matchedExtensions"`
			} `json:"expectedPlugins"`
		} `json:"cases"`
	}
	readMarketFixture(t, "marketplace/recommendations-cases.json", &fixture)
	client := NewClient()
	const indexURL = "https://example.com/lithe-plugin-index.json"
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			result, err := client.RecommendMarketplacePlugins(
				testContext(t),
				tc.Platform,
				tc.WorkspaceFiles,
				[]MarketplaceRecommendationCatalog{{
					Index:           index,
					SourceKind:      tc.SourceKind,
					IndexURL:        indexURL,
					Recommendations: recommendations,
				}},
				tc.HostCapabilities,
				tc.InstalledPluginIDs,
				tc.DismissedPluginIDs,
			)
			if err != nil {
				t.Fatalf("RecommendMarketplacePlugins: %v", err)
			}
			if len(result.Rejected) != 0 {
				t.Fatalf("rejected = %#v, want empty", result.Rejected)
			}
			if len(result.Plugins) != len(tc.ExpectedPlugins) {
				t.Fatalf("plugins = %#v, want %d entries", result.Plugins, len(tc.ExpectedPlugins))
			}
			for i, got := range result.Plugins {
				want := tc.ExpectedPlugins[i]
				if got.Plugin.ID != want.ID ||
					!slices.Equal(got.MatchedMarkers, want.MatchedMarkers) ||
					!slices.Equal(got.MatchedExtensions, want.MatchedExtensions) ||
					got.MarketplaceIndexURL != indexURL ||
					got.Plugin.MarketplaceIndexURL != indexURL {
					t.Fatalf("plugin[%d] = %#v, want %#v", i, got, want)
				}
			}
		})
	}
}
