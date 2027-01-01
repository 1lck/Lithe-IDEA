package pluginservice

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
)

// The official source showed a shipped plugin's name and version only, because the pins carried
// nothing else about it.
func TestBundledCatalogDescribesTheShippedPlugin(t *testing.T) {
	s := &Service{distribution: distribution{bundles: []plugininstall.Bundle{
		{ID: "dev.lithe.test.described", Version: "1.0.0", Listing: &plugininstall.Listing{
			Description: "Ships", LocalizedDescriptions: map[string]string{"zh-Hans": "随包"},
			Overview: "## Use", LocalizedOverviews: map[string]string{"zh-Hans": "## 用法"},
			Tags: []string{"test"}, License: "Apache-2.0", Homepage: "https://example.com/described", Experimental: true,
		}},
		{ID: "dev.lithe.test.plain", Version: "1.0.0"},
	}}}
	catalog := s.BundledCatalog()
	if len(catalog) != 2 {
		t.Fatalf("listed %d plugins", len(catalog))
	}
	got := catalog[0]
	if got.Description != "Ships" || got.LocalizedDescriptions["zh-Hans"] != "随包" || got.Overview != "## Use" || got.LocalizedOverviews["zh-Hans"] != "## 用法" {
		t.Fatalf("lost the description: %+v", got)
	}
	if len(got.Tags) != 1 || got.License != "Apache-2.0" || got.Homepage == nil || *got.Homepage != "https://example.com/described" {
		t.Fatalf("lost the facts: %+v", got)
	}
	if !got.Experimental || catalog[1].Experimental {
		t.Fatalf("experimental is %v and %v, want it from the listing alone", got.Experimental, catalog[1].Experimental)
	}
	// The changelog reads the releases of a listing's repository, and a shipped plugin has none there.
	if got.Repository != "" {
		t.Fatalf("claimed the repository %q", got.Repository)
	}
	if plain := catalog[1]; plain.Description != "" || plain.Overview != "" || plain.Homepage != nil {
		t.Fatalf("a plugin without a listing got one: %+v", plain)
	}
}
