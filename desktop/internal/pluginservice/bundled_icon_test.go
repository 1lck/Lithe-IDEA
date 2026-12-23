package pluginservice

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
)

// The official source listed every shipped plugin without an icon, so all of them showed initials.
func TestBundledCatalogAddressesTheShippedIcon(t *testing.T) {
	const svg = `<svg viewBox="0 0 8 8"/>`
	s := &Service{distribution: distribution{bundles: []plugininstall.Bundle{
		{ID: "dev.lithe.test.drawn", Version: "1.0.0", Icon: []byte(svg)},
		{ID: "dev.lithe.test.plain", Version: "1.0.0"},
	}}}
	catalog := s.BundledCatalog()
	if len(catalog) != 2 || catalog[0].Icon == nil || catalog[1].Icon != nil {
		t.Fatalf("unexpected listing icons: %+v", catalog)
	}
	if got, ok := s.BundledIcon(*catalog[0].Icon); !ok || string(got) != svg {
		t.Fatalf("icon = %q, %v", got, ok)
	}
	if got, ok := s.ShippedIcon("dev.lithe.test.drawn"); !ok || string(got) != svg {
		t.Fatalf("shipped icon = %q, %v", got, ok)
	}
	for _, address := range []string{"", "https://example.com/icon.svg", bundledIconScheme + "dev.lithe.test.plain", bundledIconScheme + "dev.lithe.test.unknown"} {
		if _, ok := s.BundledIcon(address); ok {
			t.Fatalf("%q resolved to a shipped icon", address)
		}
	}
}
