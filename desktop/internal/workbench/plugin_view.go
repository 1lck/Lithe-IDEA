package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/ui"
)

// A plugin tool window with a view function (API-13) shows a plugin view: the plugin's
// backend answers each view event with the nodes to draw, Core checks the answer, and the
// workbench draws it with its own controls (pluginview). The view shows while the window's
// body is declared: the first paint that declares it opens it, and the first paint that does
// not, because the window closed, the project closed or the plugin changed, closes it. What the
// view shows lives in memory only and ends with the showing; nothing is saved for it.

// pluginViewState is one tool window's view in the open project.
type pluginViewState struct {
	window pluginservice.ToolWindow
	// language is the interface language the view was opened in: the plugin returns its
	// text in it, so a language change opens the view anew.
	language i18n.Language
	session  *pluginview.Session
	images   *pluginview.Images
	host     pluginview.Host
	// shown says this paint declared the window's body.
	shown bool
	// Lazily allocated. A second click cannot launch another provider for
	// the same thread while a destination is still starting.
	starting              map[string]bool
	agentSurface          bool
	relayCapable          atomic.Bool
	workspaceRelayCapable atomic.Bool
	pickerCapable         atomic.Bool
	pair                  *pluginAgentPair
	relay                 *agentRelayRun
	// Created after a selection, preview or explicit share. Revocation must
	// also abandon any action queued behind an unrelated call to this view.
	replyGrant    context.Context
	revokeReplies context.CancelFunc
}

// pluginViewOperation is the operation a tool window view's failures are logged under: a call
// that failed and a view the window cannot read, both drawn in the view with a retry. A canvas
// image it cannot read is drawn without and logged as background work.
const pluginViewOperation = "plugin_view"

// viewCallFailed logs a view call that failed, from the call's goroutine, under operation: the
// view draws the failure. A call the view's closing or the project's cancelled is not one.
func (a *App) viewCallFailed(ctx context.Context, operation string, err error) {
	// log-exempt: 用户取消：视图关闭或项目关闭时取消的调用不是失败。
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	a.operationFailedIn(ctx, operation, err)
}

// pluginViewKey names a tool window's view among the project's.
func pluginViewKey(window *pluginservice.ToolWindow) string {
	return window.PluginID + "\x00" + window.ID
}

// close ends the showing and drops the images it read.
func (v *pluginViewState) close() {
	v.clearDrafts()
	if v.relay != nil {
		v.relay.finish(false, "")
	}
	v.session.Close()
	v.images.Close()
}

func (v *pluginViewState) clearDrafts() {
	v.starting = nil
	v.pair = nil
	if v.revokeReplies != nil {
		v.revokeReplies()
		v.replyGrant, v.revokeReplies = nil, nil
	}
}

// pluginView is the view of window in p, made the first time the window shows and made anew
// when the plugin's installed manifest, package or view function, or the interface language,
// changed under it.
func (a *App) pluginView(p *project, window *pluginservice.ToolWindow) *pluginViewState {
	key := pluginViewKey(window)
	if v := p.pluginViews[key]; v != nil {
		if v.window.View == window.View && v.window.Package == window.Package && bytes.Equal(v.window.Manifest, window.Manifest) && v.language == a.language() {
			return v
		}
		v.close()
	}
	if p.pluginViews == nil {
		p.pluginViews = map[string]*pluginViewState{}
	}
	// The wake is taken now: the window's invalidator is installed before the first paint and
	// is safe to call from the call's goroutine.
	wake := a.invalidator.Invalidate
	plugins, root, current, language, ctx := a.plugins, p.root, *window, a.language(), p.ctx
	imageFailed := func(err error) { a.backgroundFailedIn(ctx, "plugin_view_image", err) }
	v := &pluginViewState{window: current, language: language, images: pluginview.NewImages(current.Package, wake, imageFailed)}
	// Probe off the UI thread. A failed probe disables optional actions for this event only.
	probe, canProbe := a.kernel.(interface {
		CheckPluginView(context.Context, json.RawMessage, core.PluginViewSurface) (core.PluginViewFeatures, error)
	})
	local := canProbe && p.remote == nil
	v.agentSurface = local && a.agentKernel != nil
	var lifetime pluginservice.ViewLifetime
	features := pluginViewFeatures(func(ctx context.Context) (core.PluginViewFeatures, error) {
		return probe.CheckPluginView(ctx, current.Manifest, core.PluginViewSurface{ToolWindowID: current.ID})
	})
	v.session = pluginview.NewSession(pluginview.Options{
		Call: func(ctx context.Context, event, view json.RawMessage, closing bool) (json.RawMessage, bool, error) {
			call := pluginservice.ToolWindowViewCall(current, root, event, view, closing)
			if local {
				supported, err := features(ctx, closing)
				if err != nil {
					a.viewCallFailed(ctx, pluginViewOperation, err)
				}
				// The manifest is fixed for this showing. Trust can change while
				// the view is open, including while a previous event is in flight.
				allowed := !closing && v.agentSurface && p.trust.allowed()
				call.AgentDrafts = allowed && supported.AgentDrafts
				call.AgentPicker = call.AgentDrafts && supported.AgentPicker
				v.pickerCapable.Store(call.AgentPicker)
				call.AgentRelays = allowed && supported.AgentRelays
				v.relayCapable.Store(call.AgentRelays)
				call.AgentWorkspaceRelays = call.AgentRelays && supported.AgentWorkspaceRelays
				v.workspaceRelayCapable.Store(call.AgentWorkspaceRelays)
				if supported.ReleaseOnClose {
					call.Lifetime = &lifetime
				}
			}
			drawn, changed, err := plugins.CallView(ctx, call)
			a.viewCallFailed(ctx, pluginViewOperation, err)
			return drawn, changed, err
		},
		Params:  func() map[string]any { return map[string]any{"language": language.Code()} },
		Wake:    wake,
		Failed:  func(err error) { a.operationFailed(pluginViewOperation, err) },
		Context: ctx,
		Applied: func(event pluginview.Event, err error) {
			if run := v.relay; run != nil {
				run.applied(event, err)
			} else if event.Preview != "" && err == nil {
				a.previewAgentProposal(p, v, event)
			}
		},
		Page: a.plugins.PluginWorkflow,
		Watch: func(instance string, refresh func()) func() {
			return plugins.WatchView(current.PluginID, instance, refresh)
		},
		Go: func(work func()) {
			a.tasks.running.Add(1)
			go func() {
				defer a.tasks.running.Done()
				work()
			}()
		},
	})
	v.host = pluginview.Host{
		Icon:   pluginview.HostIcon,
		Images: v.images,
		Info:   a.pluginViewInfo,
	}
	a.setPluginViewTrust(p, v)
	p.pluginViews[key] = v
	return v
}

// Keep the instance and its unsent fields. The native controls change on the
// window thread immediately, then refresh asks the backend for the new view.
func (a *App) setPluginViewTrust(p *project, v *pluginViewState) {
	if !v.agentSurface {
		return
	}
	if !p.trust.allowed() {
		v.host.OfferDraft, v.host.OfferRelay = nil, nil
		v.host.Participants, v.host.RequestPreview = nil, nil
		if v.relay != nil {
			v.relay.finish(true, "unavailable")
		}
		v.clearDrafts()
	} else {
		v.host.Participants = func(key pluginview.NodeKey, node *pluginview.Node, value string) bool {
			return a.pluginParticipants(key, p, v, node, value)
		}
		v.host.RequestPreview = func(node, kind string) {
			if !v.pickerCapable.Load() || v.relay != nil || !p.trust.allowed() {
				return
			}
			v.session.Send(pluginview.Event{Grant: v.userActionContext(p), Name: "click", Node: node, Preview: kind})
		}
		v.host.OfferRelay = func(node string, proposal pluginview.AgentRelay) {
			a.offerPluginRelay(p, v, node, proposal)
		}
		v.host.OfferDraft = func(node string, draft pluginview.AgentDraft) {
			a.offerPluginDraft(p, v, node, draft)
		}
	}
	if v.session.Opened() {
		v.session.Refresh()
	}
}

// pluginViewBody declares a plugin tool window's body: its view, opened the first time.
func (a *App) pluginViewBody(p *project, window *pluginservice.ToolWindow) {
	v := a.pluginView(p, window)
	v.shown = true
	v.session.Open()
	v.host.Palette, v.host.Language = a.pluginViewPalette(), a.language()
	ui.Key("plugin-view")
	ui.Column().Fill().Background(a.colors.Editor).Children(func() {
		if run := v.relay; run != nil {
			run.controls()
		}
		pluginview.Draw(v.session, &v.host, true)
	})
}

// pluginViewInfo is the workbench's ⓘ for a view's info text, a hover tip as elsewhere.
func (a *App) pluginViewInfo(text string) {
	ui.Button(i18n.Shared(a.language(), "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().
		Size(18, 18).Shrink(0).Tooltip(text)
}

// pluginViewPalette maps the workbench's look onto the tokens a view names, so a view reads
// as part of the window in the light and the dark theme.
func (a *App) pluginViewPalette() pluginview.Palette {
	t, k := a.theme, a.colors
	return pluginview.Palette{
		Dark: k.Dark, Text: k.Text, TextSecondary: t.MutedForeground, TextMuted: k.Subtle,
		Accent: k.Accent, Success: k.Success, Warning: k.Warning, Error: t.Danger,
		Surface: t.Card, Background: k.Ground, Sidebar: k.Chrome, Line: k.Line,
		Hover: k.Hover, Selection: k.Selection, Badge: t.Secondary,
		Popover: t.Popover, PopoverText: t.PopoverForeground,
	}
}

// endPluginViews runs at the end of each paint: a view of the open project that the paint did
// not declare closes, and every view is marked as not declared until the next paint declares it.
func (a *App) endPluginViews() {
	p := a.project
	if p == nil {
		return
	}
	for key, v := range p.pluginViews {
		if !v.shown {
			v.close()
			delete(p.pluginViews, key)
			continue
		}
		v.shown = false
	}
}

// closePluginViews closes every view of p, as the project closes.
func (a *App) closePluginViews(p *project) {
	for _, v := range p.pluginViews {
		v.close()
	}
	p.pluginViews = nil
}
