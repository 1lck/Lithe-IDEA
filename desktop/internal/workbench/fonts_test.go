package workbench

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
)

func TestTerminalFamilyPrefersAnInstalledNerdFontThenTheBundledOne(t *testing.T) {
	const bundledNerd = "JetBrainsMono Nerd Font Mono"
	for _, test := range []struct {
		name      string
		installed []string
		bundled   string
		want      string
	}{
		{"an installed MesloLGS comes first", []string{"Menlo", "MesloLGS Nerd Font Mono"}, bundledNerd, "MesloLGS Nerd Font Mono"},
		{"the bundled Nerd Font comes next", []string{"Menlo", "Hack Nerd Font Mono"}, bundledNerd, bundledNerd},
		{"without a bundled one an installed Nerd Font is used", []string{"Hack Nerd Font Mono"}, "", "Hack Nerd Font Mono"},
		{"no Nerd Font leaves the choice to the code font", []string{"Menlo"}, "", ""},
	} {
		if got := firstAvailableFamily(terminalNerdFonts, test.installed, test.bundled); got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}

func TestFontWeightReachesEditorTerminalAndOutput(t *testing.T) {
	fonts := []fontprefs.Font{{Family: "Menlo", Size: 15, Weight: fontprefs.Weight(450), Scopes: slices.Clone(fontprefs.Scopes)}}
	a := new(App)
	a.fonts = appFonts{
		editor:           resolveScopeFont(fonts, fontprefs.Editor),
		terminal:         resolveScopeFont(fonts, fontprefs.Terminal),
		terminalResolved: true,
		output:           resolveScopeFont(fonts, fontprefs.Output),
	}
	want := float32(0.075)
	if got := a.editorFont().Weight; got != want {
		t.Errorf("editor font weight = %v, want %v", got, want)
	}
	if got := a.terminalFont().Weight; got != want {
		t.Errorf("terminal font weight = %v, want %v", got, want)
	}
	if got := a.outputFont().Weight; got != fontprefs.Weight(450) {
		t.Errorf("output font weight = %d, want 450", got)
	}
	if got := a.outputFont().textStyle().Weight; got != want {
		t.Errorf("output text style weight = %v, want %v", got, want)
	}
}

func TestFontWeightInterfaceUsesDirectWriteValues(t *testing.T) {
	for weight, want := range map[fontprefs.Weight][2]int{
		fontprefs.WeightRegular:  {0, 0},
		fontprefs.WeightMedium:   {500, 700},
		fontprefs.WeightSemibold: {600, 700},
		450:                      {450, 700},
		900:                      {900, 900},
		fontprefs.WeightBold:     {700, 700},
	} {
		main, bold := interfaceWeights(weight)
		if main != want[0] || bold != want[1] {
			t.Errorf("interfaceWeights(%d) = %d, %d; want %v", weight, main, bold, want)
		}
	}
}
