package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// ViewBadge identifies a single update of a tool button or an existing editor tab.
// The pointer also identifies its lease: a late release cannot erase a newer dot.
type ViewBadge struct {
	PluginID, ViewID, Target, Key string
	Visible                       bool
	expired                       atomic.Bool
	forget                        func()
}

// Expired reports whether the session or context ended before the window applied the update.
func (b *ViewBadge) Expired() bool { return b.expired.Load() }

// Forget drops the lease when a surface is closed, cleared or given a replacement dot.
func (b *ViewBadge) Forget() {
	if b != nil && b.forget != nil {
		b.forget()
	}
}

// ViewBadgeHost owns the visible dots. ReleaseViewBadge must not wait for the window thread.
type ViewBadgeHost interface {
	SetViewBadge(ctx context.Context, root string, badge *ViewBadge) error
	ReleaseViewBadge(root string, badge *ViewBadge)
}

// Core checked the declaration, target and optional key. handleWorkflow has already tied ctx
// to both the caller and workspace. Only a visible dot needs to outlive that request.
func (s *Service) setViewBadge(ctx context.Context, root, pluginID, viewID, target, key string, visible bool) (json.RawMessage, *HostError) {
	host, ok := s.workbench.(ViewBadgeHost)
	if !ok {
		return nil, &HostError{Code: CodeUnsupportedOption, Message: "View badges are unavailable."}
	}
	badge := &ViewBadge{PluginID: pluginID, ViewID: viewID, Target: target, Key: key, Visible: visible}
	if visible {
		caller, ok := pluginhost.CallerFrom(ctx)
		if !ok || caller.PluginID != pluginID {
			return nil, &HostError{Code: CodePermissionDenied, Message: "The caller does not own this view."}
		}
		workspace, ok := s.Contexts.ByPath(root)
		if !ok {
			return nil, &HostError{Code: CodeContextExpired, Message: "The workspace is no longer open."}
		}
		lease := s.resources.register(caller, workspace.ContextRef, func() {
			badge.expired.Store(true)
			host.ReleaseViewBadge(root, badge)
		}, 0, "", true)
		badge.forget = func() { s.resources.forget(caller, lease) }
	}
	if err := host.SetViewBadge(ctx, root, badge); err != nil {
		badge.Forget()
		if visible && ctx.Err() != nil {
			// Cancellation can win the race with the result of an already started UI update.
			badge.expired.Store(true)
			host.ReleaseViewBadge(root, badge)
		}
		var refusal *HostError
		if errors.As(err, &refusal) {
			return nil, refusal
		}
		failure := hostFailureOf(err)
		return nil, &HostError{Code: failure.Code, Message: failure.Message}
	}
	return json.RawMessage(`null`), nil
}
