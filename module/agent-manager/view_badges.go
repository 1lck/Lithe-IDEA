package main

import (
	"context"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// badgeChange carries only the indicator, never the contents of a conversation.
type badgeChange struct {
	ViewID  string `json:"viewID"`
	Target  string `json:"target"`
	Key     string `json:"key,omitempty"`
	Visible bool   `json:"visible"`
}

// syncBadges runs on the windows' thread, including for changes that won't cause a paint.
// A single writer per workspace keeps a slow set from overtaking a subsequent clear. The
// completion goes through settle, which picks up the latest state, not a queue of old frames.
func (w *workspace) syncBadges() {
	if w.sendingBadges || w.project.Context.Err() != nil {
		return
	}
	var changes []badgeChange
	if _, visible := w.chat.StripeDot(w.ToolWindowOpen()); visible != w.stripeBadge {
		w.stripeBadge = visible
		changes = append(changes, badgeChange{ViewID: conversationsWindow, Target: "toolWindow", Visible: visible})
	}
	for id, visible := range w.chat.TabDots {
		tab := w.tabs[id]
		// OpenView is asynchronous. Only a connected tab is known to exist in the host.
		if tab != nil && tab.window != nil && visible != tab.badge {
			tab.badge = visible
			changes = append(changes, badgeChange{ViewID: conversationsWindow, Target: "editorTab", Key: w.tabKey(id), Visible: visible})
		}
	}
	if len(changes) == 0 {
		return
	}
	w.sendingBadges = true
	ref := w.place.Load().reference
	w.Background(w.project.Context, hostTimeout, func(ctx context.Context) func() {
		w.sendBadges(ctx, ref, changes)
		return func() { w.sendingBadges = false }
	})
}

func (w *workspace) sendBadges(ctx context.Context, ref lithe.WorkspaceContext, changes []badgeChange) {
	cancel := lithe.NewCancellation()
	stop := context.AfterFunc(ctx, cancel.Cancel)
	defer stop()
	host := w.host().WithCancellation(cancel)
	supported, err := host.Supports("lithe/host/window/setViewBadge")
	if err != nil {
		w.BackgroundFailedIn(ctx, "chat_view_badge", err)
	}
	if !supported {
		return
	}
	for _, change := range changes {
		if ctx.Err() != nil {
			return
		}
		if _, err := host.Window().SetViewBadge(ref, change); err != nil {
			w.BackgroundFailedIn(ctx, "chat_view_badge", err)
		}
	}
}
