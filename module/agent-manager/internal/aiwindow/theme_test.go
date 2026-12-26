package aiwindow

import (
	"context"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestThemeWindowPaletteDefaultsAndDerivedColors(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, source := range []string{"{}", `{"ui.primary":"#801234","ui.background":"#987654"}`} {
		catalog, err := core.NewClient().ResolveTheme(ctx, core.ThemeInput{Overrides: &source})
		if err != nil {
			t.Fatal(err)
		}
		for _, slot := range []core.ThemeSlot{catalog.Light, catalog.Dark} {
			s, err := appearance.Compile(slot)
			if err != nil {
				t.Fatal(err)
			}
			original := lightPalette()
			if slot.Dark {
				original = darkPalette()
			}
			got := themedPalette(original, s)
			if source == "{}" && got != original {
				t.Fatalf("default palette changed: %+v, want %+v", got, original)
			}
			if source != "{}" && (got.accent != gfx.RGB24(0x801234) || got.bg != gfx.RGB24(0x987654)) {
				t.Fatal("derived colors missing")
			}
		}
	}
}
