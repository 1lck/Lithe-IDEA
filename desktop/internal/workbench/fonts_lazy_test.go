package workbench

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/vivaui/viva/gfx"
)

// The terminal's font is worked out when a terminal first asks for it, not when the window
// starts, and again after the fonts change.
func TestTerminalFontIsWorkedOutWhenATerminalAsks(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	a := h.app
	if a.fonts.terminalResolved {
		t.Fatal("the terminal's font was worked out before a terminal asked for it")
	}
	want := resolveScopeFont(a.settings.Fonts, fontprefs.Terminal)
	got := a.terminalFont()
	if !a.fonts.terminalResolved || got.Face != want.face || got.Size != want.Size || got.LineSpacing != want.LineSpacing {
		t.Fatalf("the terminal's font is %+v, want %+v", got, want)
	}

	a.setFonts([]fontprefs.Font{{Family: "Menlo", Size: 15, LineSpacing: 1.3, Scopes: slices.Clone(fontprefs.Scopes)}})
	if a.fonts.terminalResolved {
		t.Fatal("the terminal's font stayed worked out after the fonts changed")
	}
	if got := a.terminalFont(); got.Face != gfx.MonoFamily("Menlo") || got.Size != 15 {
		t.Fatalf("the terminal's font is %+v after the fonts changed, want Menlo at 15", got)
	}
}
