package settingswindow

import (
	"context"
	"errors"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	marketIconCacheEntries = 64
	marketIconConcurrency  = 4
	marketIconTimeout      = 10 * time.Second

	// Retain a few viewports, not every plugin browsed in the marketplace.
	installedIconPreviewLimit = 32
	installedIconPreviewTTL   = time.Hour
)

// Before the community index arrives, reuse only a preview from that same
// source and package. Other sources must confirm the exact URL first. Never
// use a preview's address for a request.
type installedIconPreview struct {
	address, version, source string
	community                bool
	icon                     gfx.Icon
	loaded, used             time.Time
}

func (w *window) installedPreview(fact *PluginFacts, address string) *installedIconPreview {
	c := w.ctrl
	c.mu.Lock()
	defer c.mu.Unlock()
	item := c.installedIcons[fact.ID]
	if item == nil {
		return nil
	}
	now := w.market.now()
	pending := w.market.status != marketReady
	if pending && (!item.community || w.market.source != linkedSource) && item.address != address {
		return nil
	}
	// Check freshness on reuse, not mid-frame while a page still owns the icon.
	expired := (pending || w.marketIcons.entries[address] == nil) && now.Sub(item.loaded) >= installedIconPreviewTTL
	if expired || item.version != fact.Version || item.source != fact.Source || (!pending && item.address != address) {
		delete(c.installedIcons, fact.ID)
		return nil
	}
	item.used = now
	return item
}

func (w *window) rememberInstalledIcon(fact *PluginFacts, address string, icon gfx.Icon) {
	c := w.ctrl
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.installedIcons == nil {
		c.installedIcons = make(map[string]*installedIconPreview)
	}
	if len(c.installedIcons) == installedIconPreviewLimit && c.installedIcons[fact.ID] == nil {
		var oldest *installedIconPreview
		var victim string
		for id, item := range c.installedIcons {
			if oldest == nil || item.used.Before(oldest.used) {
				oldest, victim = item, id
			}
		}
		delete(c.installedIcons, victim)
	}
	now := w.market.now()
	c.installedIcons[fact.ID] = &installedIconPreview{
		address: address, version: fact.Version, source: fact.Source,
		community: w.market.source == linkedSource, icon: icon, loaded: now, used: now,
	}
}

// marketplaceIcons owns only presentation resources, by the index's icon URL.
// Visible list rows and the detail declare their own page Effects, so scrolling
// away cancels an unfinished read. Finished icons and failures use a bounded LRU
// cache. A new catalog, leaving the tab or closing the window releases it.
type marketplaceIcons struct {
	load    func(context.Context, string) (gfx.Icon, error)
	report  func(error)
	slots   chan struct{}
	entries map[string]*marketIconEntry
	catalog uint64
	clock   uint64
}

type marketIconEntry struct {
	effect *ui.EffectState[gfx.Icon, string]
	icon   gfx.Icon
	done   bool
	used   uint64
}

func newMarketplaceIcons(load func(context.Context, string) (gfx.Icon, error), report func(error)) marketplaceIcons {
	return marketplaceIcons{load: load, report: report, slots: make(chan struct{}, marketIconConcurrency)}
}

func (s *marketplaceIcons) reset(catalog uint64) {
	s.entries, s.catalog = nil, catalog
}

// take applies completions before declaring any row, so a result that arrives
// mid-paint cannot leave the row and detail showing different avatars at rest.
func (s *marketplaceIcons) take() {
	for _, entry := range s.entries {
		if entry.done {
			continue
		}
		if icon, err, ok := entry.effect.Take(); ok {
			entry.icon, entry.done = icon, true
			// log-exempt: 同一次失败已经记录过：后台读取边界已记录降级原因。
			if err != nil {
				entry.icon = gfx.Icon{}
			}
		}
	}
}

func (s *marketplaceIcons) lookup(address string, preview *installedIconPreview) (gfx.Icon, bool) {
	if s.load == nil || address == "" {
		return gfx.Icon{}, false
	}
	s.clock++
	entry := s.entries[address]
	if entry == nil {
		if s.entries == nil {
			s.entries = make(map[string]*marketIconEntry)
		}
		if len(s.entries) == marketIconCacheEntries {
			var oldest string
			var used uint64 = ^uint64(0)
			for url, cached := range s.entries {
				if cached.used < used {
					oldest, used = url, cached.used
				}
			}
			delete(s.entries, oldest)
		}
		if preview != nil {
			s.entries[address] = &marketIconEntry{icon: preview.icon, done: true, used: s.clock}
			return preview.icon, true
		}
		// Capture dependencies rather than the window-owned cache. Its map can be
		// cleared while a cancelled worker finishes.
		load, report, slots := s.load, s.report, s.slots
		entry = &marketIconEntry{effect: ui.NewEffectKeyed[gfx.Icon, string](func(parent context.Context, url string) (icon gfx.Icon, err error) {
			ctx, cancel := context.WithTimeout(parent, marketIconTimeout)
			defer cancel()
			defer func() {
				// log-exempt: 用户取消：滚动离屏、切换目录或关闭窗口结束图标读取。
				if err != nil && !errors.Is(err, context.Canceled) && report != nil {
					report(err)
				}
			}()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return gfx.Icon{}, ctx.Err()
			}
			if err := ctx.Err(); err != nil {
				return gfx.Icon{}, err
			}
			return load(ctx, url)
		}).Sequential()}
		s.entries[address] = entry
	}
	entry.used = s.clock
	if !entry.done {
		ui.Effect(entry.effect, address)
	}
	return entry.icon, len(entry.icon.Commands) > 0 || len(entry.icon.Layers) > 0 || entry.icon.Bitmap != nil
}
