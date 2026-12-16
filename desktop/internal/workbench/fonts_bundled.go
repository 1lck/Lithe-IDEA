package workbench

import (
	"runtime"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bundledfont"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/vivaui/viva/app"
)

// bundled is the set of fonts the packaged build carries, registered once per process for this
// process only. A build without them (development, tests, other platforms) has an empty set and
// the system's fonts apply.
var bundled = sync.OnceValue(func() bundledfont.Set {
	return bundledfont.Register(bundledfont.Files(), app.RegisterFont)
})

// interfaceWeights are the DirectWrite weights (main text, bold text) of weight for Viva's
// interface font engine. Regular leaves the platform's own weights.
func interfaceWeights(weight fontprefs.Weight) (main, bold int) {
	switch weight {
	case fontprefs.WeightMedium:
		return 500, 700
	case fontprefs.WeightSemibold:
		return 600, 700
	case fontprefs.WeightBold:
		return 700, 700
	default:
		return 0, 0
	}
}

// interfaceWeightSupported reports whether the platform's Viva engine chooses interface
// weights. Viva applies them in its Windows engine; the others keep the system weight.
func interfaceWeightSupported() bool {
	return runtime.GOOS == "windows"
}

// applyInterfaceFont applies the bundled interface font when there is one, with the chosen
// weight. On startup it runs before the first paint, because a family looked up before it is
// registered is drawn in the platform's stand-in. Platforms whose engine cannot choose
// interface weights ignore the weights and keep their own.
func applyInterfaceFont(weight fontprefs.Weight) {
	family := bundled().UI
	main, bold := interfaceWeights(weight)
	// Windows needs the zero weights too: they clear a previous choice on the system family.
	if family == "" && !interfaceWeightSupported() {
		return
	}
	app.SetInterfaceFont(family, main, bold)
}
