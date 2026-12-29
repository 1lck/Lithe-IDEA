package workbench

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/bundledfont"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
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
	if fontprefs.ClampWeight(weight) == fontprefs.WeightRegular {
		return 0, 0
	}
	main = weight.Number()
	return main, max(main, 700)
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
	tellInterfaceFont(func(font *pluginview.ProcessInterfaceFont) {
		font.Family, font.Weight, font.BoldWeight = family, main, bold
	})
}

// pluginInterfaceFont is the interface font as the plugins' processes are told of it, nil for the
// system's at its own weights. What it points to does not change.
var (
	pluginInterfaceFont atomic.Pointer[pluginview.ProcessInterfaceFont]
	tellingInterface    sync.Mutex
)

func tellInterfaceFont(change func(*pluginview.ProcessInterfaceFont)) {
	tellingInterface.Lock()
	defer tellingInterface.Unlock()
	var system, font pluginview.ProcessInterfaceFont
	before := pluginInterfaceFont.Load()
	if before != nil {
		font = *before
	}
	change(&font)
	switch {
	case reflect.DeepEqual(font, system):
		pluginInterfaceFont.Store(nil)
	case before == nil || !reflect.DeepEqual(font, *before):
		pluginInterfaceFont.Store(&font)
	}
}

// unpackInterfaceFont makes the bundled interface font available to the plugins' processes, once.
var unpackInterfaceFont = sync.OnceValue(func() error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	files, err := bundledfont.Unpack(bundledfont.Files(), filepath.Join(cache, "Lithe", "Fonts"))
	if len(files) > 0 {
		tellInterfaceFont(func(font *pluginview.ProcessInterfaceFont) { font.Files = files })
	}
	return err
})

// openProcessView has a plugin connect to a window it draws, on a worker.
func (a *App) openProcessView(ctx context.Context, request pluginservice.ProcessViewRequest) (io.ReadWriteCloser, error) {
	if err := unpackInterfaceFont(); err != nil {
		a.viewCallFailed(ctx, processViewOperation, err) // the plugin's text may not fit, which is no reason not to show it
	}
	return a.plugins.OpenProcessView(ctx, request)
}
