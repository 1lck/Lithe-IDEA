package workbench

import (
	"context"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// pluginViewFeatures keeps the first successful manifest check for one
// showing, including a reply with every optional capability off. Close can
// race a cancelled open. It uses an existing result or the ordinary close
// path and never waits for another call to finish.
func pluginViewFeatures(probe func(context.Context) (core.PluginViewFeatures, error)) func(context.Context, bool) (core.PluginViewFeatures, error) {
	var cached atomic.Pointer[core.PluginViewFeatures]
	return func(ctx context.Context, closing bool) (core.PluginViewFeatures, error) {
		if known := cached.Load(); known != nil {
			return *known, nil
		}
		if closing {
			return core.PluginViewFeatures{}, nil
		}
		features, err := probe(ctx)
		if err != nil {
			return core.PluginViewFeatures{}, err
		}
		cached.CompareAndSwap(nil, &features)
		return *cached.Load(), nil
	}
}
