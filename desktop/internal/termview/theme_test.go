package termview

import (
	"context"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestThemeTerminalPalettePreservesNativeColorsAndExplicitOverrides(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	white, black := "#FFFFFF", "#000000"
	for _, profile := range [][]*string{nil, {nil, &white, &black}} {
		input := core.ThemeInput{NativeANSI: profile}
		catalog, err := core.NewClient().ResolveTheme(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		for _, slot := range []core.ThemeSlot{catalog.Light, catalog.Dark} {
			snapshot, err := appearance.Compile(slot)
			if err != nil {
				t.Fatal(err)
			}
			original := Look{Dark: slot.Dark, Background: gfx.RGB24(0xffffff)}
			if slot.Dark {
				original.Background = gfx.RGB24(0x191a1c)
			}
			if profile != nil {
				original.Native = &[16]NativeColor{1: {RGB: [3]uint8{255, 255, 255}, Set: true}, 2: {Set: true}}
			}
			next := original
			next.Resolved = &snapshot.ANSI
			if got, want := next.ANSI(), original.ANSI(); got != want {
				t.Fatalf("dark=%v native=%v, got %v want %v", slot.Dark, profile != nil, got, want)
			}
		}
	}
	override := `{"terminal.ansi1":"#113355"}`
	cat, err := core.NewClient().ResolveTheme(ctx, core.ThemeInput{NativeANSI: []*string{nil, &white}, Overrides: &override})
	if err != nil {
		t.Fatal(err)
	}
	next, err := appearance.Compile(cat.Dark)
	if err != nil {
		t.Fatal(err)
	}
	if got := (Look{Resolved: &next.ANSI}).ANSI()[1]; got != [3]uint8{17, 51, 85} {
		t.Fatalf("native profile overrode explicit red: %v", got)
	}
}
