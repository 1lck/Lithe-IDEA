package workbench

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/vivaui/viva/gfx"
)

// pluginListingTimeout bounds one read of plugin icons, the index included.
const pluginListingTimeout = 30 * time.Second

// pluginListings gives the workbench the icon the settings window shows for an installed
// plugin: the one its marketplace listing names, or else the one Lithe ships. The project tabs
// of a window share it, so the index is read once and only when an icon needs it.
type pluginListings struct {
	// service reads the index and the icons: it learns the CNB icon mirrors from the index.
	service *marketplace.Service
	// fetch reads the index, and icon the SVG at an address in it.
	fetch func(context.Context) (marketplace.Snapshot, error)
	icon  func(ctx context.Context, address string) (gfx.Icon, error)

	// reading is held by the one worker that may use the network.
	reading chan struct{}
	mu      sync.Mutex
	// listed are the icon addresses in the index by plugin ID; nil until it has been read.
	listed   map[string]string
	compiled map[string]gfx.Icon
}

// newPluginListings makes the reads the settings window and the workbench share.
func (a *App) newPluginListings() *pluginListings {
	service := a.useMarketplaceIconCache(a.pinnedMarketplace())
	l := &pluginListings{service: service, reading: make(chan struct{}, 1), compiled: make(map[string]gfx.Icon)}
	l.fetch = func(ctx context.Context) (marketplace.Snapshot, error) {
		return service.Fetch(ctx, marketplace.CommunityRepositoryURL, core.MarketplaceThirdParty, marketplace.CurrentPlatform(), pluginhost.Declared().Clone())
	}
	// The cache keeps only SVGs the renderer compiled, so a file that cannot be drawn is never
	// stored and a stored one that no longer compiles is dropped and read again.
	// A bundled listing's icon is inside the executable and touches neither network nor cache.
	l.icon = func(ctx context.Context, address string) (gfx.Icon, error) {
		if a.plugins != nil {
			if icon, ok := a.plugins.BundledIcon(address); ok {
				return pluginicons.Compile(address, icon)
			}
		}
		var icon gfx.Icon
		_, err := service.ReadIcon(ctx, address, pluginicons.MaxFileBytes, func(data []byte) (err error) {
			icon, err = pluginicons.CompileSVG(address, data)
			return err
		})
		if err != nil {
			return gfx.Icon{}, err
		}
		return icon, nil
	}
	return l
}

// index reads the community index and keeps the icon addresses in it.
func (l *pluginListings) index(ctx context.Context) (marketplace.Snapshot, error) {
	snapshot, err := l.fetch(ctx)
	if err != nil {
		return snapshot, err
	}
	listed := make(map[string]string, len(snapshot.Index.Plugins))
	for _, plugin := range snapshot.Index.Plugins {
		if plugin.Icon != nil && *plugin.Icon != "" {
			listed[plugin.ID] = *plugin.Icon
		}
	}
	l.mu.Lock()
	l.listed = listed
	l.mu.Unlock()
	return snapshot, nil
}

// address is the icon address of a plugin, and whether the index has been read.
func (l *pluginListings) address(id string, shipped map[string]string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if address := l.listed[id]; address != "" {
		return address, true
	}
	return shipped[id], l.listed != nil
}

// read answers the icons of the plugins ids, off the window thread. A plugin without one is
// left out; what could not be read is in the error and is tried again by the next call.
func (l *pluginListings) read(ctx context.Context, ids []string, shipped []core.MarketplacePlugin) (map[string]gfx.Icon, error) {
	select {
	case l.reading <- struct{}{}:
		defer func() { <-l.reading }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	bundled := make(map[string]string, len(shipped))
	for _, plugin := range shipped {
		if plugin.Icon != nil {
			bundled[plugin.ID] = *plugin.Icon
		}
	}
	icons := make(map[string]gfx.Icon, len(ids))
	var failures []error
	asked := false
	for _, id := range ids {
		address, known := l.address(id, bundled)
		if address == "" && !known && !asked {
			asked = true
			if _, err := l.index(ctx); err != nil {
				failures = append(failures, fmt.Errorf("read the plugin index: %w", err))
			}
			address, _ = l.address(id, bundled)
		}
		if address == "" {
			continue
		}
		icon, ok := l.compiled[address]
		if !ok {
			var err error
			if icon, err = l.icon(ctx, address); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", id, err))
				continue
			}
			l.compiled[address] = icon
		}
		icons[id] = icon
	}
	return icons, errors.Join(failures...)
}
