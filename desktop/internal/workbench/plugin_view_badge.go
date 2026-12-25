package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

var _ pluginservice.ViewBadgeHost = pluginWorkbench{}

func (w pluginWorkbench) SetViewBadge(ctx context.Context, root string, badge *pluginservice.ViewBadge) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, a.applyViewBadge(p, badge, false)
	})
	return err
}

func (w pluginWorkbench) ReleaseViewBadge(root string, badge *pluginservice.ViewBadge) {
	w.app.post(func(a *App) {
		if p, err := a.projectAt(root); err == nil {
			// log-exempt: 预期的缺失：声明被移除或标签已关闭时，圆点已随之释放。
			_ = a.applyViewBadge(p, badge, true)
		}
	})
}

// applyViewBadge never opens or selects anything. A release only affects the very update
// that was leased, even if a new tab or backend has since reused the same identifiers.
func (a *App) applyViewBadge(p *project, badge *pluginservice.ViewBadge, release bool) error {
	if !release && badge.Expired() {
		return hostError(pluginservice.CodeContextExpired, "The view badge has expired.")
	}
	window := a.pluginToolWindow(badge.PluginID, badge.ViewID)
	if window == nil {
		return hostError(pluginservice.CodeNotFound, "The plugin does not declare that view.")
	}
	var next *pluginservice.ViewBadge
	if badge.Visible && !release {
		next = badge
	}
	switch badge.Target {
	case "toolWindow":
		old := p.toolBadges[window]
		if release && old != badge {
			return nil
		}
		old.Forget()
		if next == nil {
			delete(p.toolBadges, window)
		} else {
			if p.toolBadges == nil {
				p.toolBadges = make(map[*pluginservice.ToolWindow]*pluginservice.ViewBadge)
			}
			p.toolBadges[window] = next
		}
		return nil
	case "editorTab":
		for _, tab := range p.pluginViewTabs.list {
			if tab.pluginID == badge.PluginID && tab.viewID == badge.ViewID && tab.key == badge.Key {
				if !release && window.NativeView != nil && tab.title != window.Title {
					continue // As in editor/openView without a title, use the default native tab.
				}
				if release && tab.badge != badge {
					continue
				}
				tab.badge.Forget()
				tab.badge = next
				return nil
			}
		}
		return hostError(pluginservice.CodeNotFound, "The view tab is not open.")
	default:
		return hostError(pluginservice.CodeInvalidParams, "Unknown view badge target.")
	}
}

// reconcileToolBadges follows unchanged buttons across catalog rebuilds, but never transfers
// a badge to a different plugin or a replacement package.
func (a *App) reconcileToolBadges() {
	p := a.project
	if p == nil || len(p.toolBadges) == 0 {
		return
	}
	kept := make(map[*pluginservice.ToolWindow]*pluginservice.ViewBadge)
	for old, badge := range p.toolBadges {
		if window := a.pluginToolWindow(old.PluginID, old.ID); window != nil && sameToolWindow(old, window) {
			kept[window] = badge
		} else {
			badge.Forget()
		}
	}
	p.toolBadges = kept
}
