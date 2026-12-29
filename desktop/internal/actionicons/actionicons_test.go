package actionicons

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every icon has a light and a dark variant that draw something, and the two differ.
func TestEveryIconHasBothVariants(t *testing.T) {
	for icon := Icon(0); icon < count; icon++ {
		light, dark := For(icon, false), For(icon, true)
		if len(light.Commands)+len(light.Layers) == 0 || len(dark.Commands)+len(dark.Layers) == 0 {
			t.Fatalf("icon %d: light has %d commands and %d layers, dark %d and %d", icon, len(light.Commands), len(light.Layers), len(dark.Commands), len(dark.Layers))
		}
		if variants[icon][0] == variants[icon][1] {
			t.Fatalf("icon %d: the light and the dark variant are the same value", icon)
		}
	}
	if got := For(count, false); len(got.Commands)+len(got.Layers) != 0 {
		t.Fatal("an icon out of range draws something")
	}
}

// Every SVG pair in svg/ is named by an Icon, so that the package ships no icon no menu draws.
func TestEverySourceIsNamed(t *testing.T) {
	sources, err := filepath.Glob(filepath.Join("svg", "*_light.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != int(count) {
		t.Fatalf("svg/ has %d light icons, the package names %d", len(sources), count)
	}
	for _, source := range sources {
		dark := strings.TrimSuffix(source, "_light.svg") + "_dark.svg"
		if _, err := os.Stat(dark); err != nil {
			t.Fatalf("%s has no dark variant: %v", source, err)
		}
	}
}
