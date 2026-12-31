package workbench

import (
	"context"
	"errors"
	"sync"
	"time"
	"weak"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// Live native windows own subscriptions. There is no background polling or
// retained history; each queue is bounded and closing releases blocked writers.
var settingsWindows = struct {
	sync.Mutex
	live    map[*App]*settingsSubscription
	opening map[weak.Pointer[App]]chan struct{}
}{
	live:    make(map[*App]*settingsSubscription),
	opening: make(map[weak.Pointer[App]]chan struct{}),
}

type settingsNotice struct {
	owner    core.PluginSettingsOwner
	root     *string
	remote   *remoteSettingsWorkspace
	delivery core.SettingsDelivery
}

type settingsSubscription struct {
	notices chan settingsNotice
	done    chan struct{}
	// Shared by live native windows and project tabs using the same directory.
	editorPreferences *editorPreferencesPublication
	themes            *appearance.Runtime
	themeSource       func(context.Context) []core.ThemePlugin
	editorGeneration  uint64
	recentRevision    uint64
}

// Reserve the directory before New starts workers that capture the proxy queue.
// Config can run much later, or never run for a window that was only constructed.
// The opening registry must not keep such windows alive.
func (a *App) beginSettings(first *App) func() {
	settingsWindows.Lock()
	if first == nil {
		for other := range settingsWindows.live {
			if samePreferencesDirectory(a, other) {
				first = other
				break
			}
		}
	}
	var wait <-chan struct{}
	for ref, ready := range settingsWindows.opening {
		other := ref.Value()
		if other == nil {
			delete(settingsWindows.opening, ref)
		} else if first == nil && samePreferencesDirectory(a, other) {
			first, wait = other, ready
		}
	}
	ready := make(chan struct{})
	settingsWindows.opening[weak.Make(a)] = ready
	settingsWindows.Unlock()

	// Only another constructor for this directory waits for the initial
	// snapshot. No registry lock spans disk or Core access.
	if wait != nil {
		<-wait
	}
	if first != nil {
		a.settingsPublication = first.settingsPublication
	}
	return func() { close(ready) }
}

func (a *App) subscribeSettings() {
	settingsWindows.Lock()
	if a.settingsSubscription != nil {
		settingsWindows.Unlock()
		return
	}
	sub := &settingsSubscription{notices: make(chan settingsNotice, 8), done: make(chan struct{})}
	sub.editorPreferences = a.settingsSaveState()
	sub.themeSource = a.singleFileThemeSource()
	delete(settingsWindows.opening, weak.Make(a))
	pub := sub.editorPreferences
	pub.Lock()
	startWatch := pub.themes == nil
	if startWatch {
		pub.themes = appearance.Start(a.store.Dir(), pub.invalidate, sub.themeSource)
	} else if sub.themeSource != nil {
		// A system document may join a project after the last file event.
		pub.themes.ReloadPlugins(sub.themeSource)
	}
	// Late callbacks from a closed window must not target a successor runtime.
	sub.themes = pub.themes
	latestEditorGen := pub.latest.generation
	latestAppGen := pub.appLatest.generation
	pub.Unlock()
	if a.settingsEditorGeneration > 0 {
		sub.editorGeneration = a.settingsEditorGeneration
	} else {
		sub.editorGeneration = 1
	}
	needsDrain := latestEditorGen != sub.editorGeneration || (latestAppGen > 0 && latestAppGen != a.settingsAppGeneration)
	a.settingsSubscription = sub
	settingsWindows.live[a] = sub
	settingsWindows.Unlock()
	if startWatch {
		a.startEditorPreferencesWatch(sub.editorPreferences)
	}
	if needsDrain {
		a.invalidator.Invalidate()
	}
}

// The first tab to drain a directory event can be a project. Pick a live
// single-file reader for that directory regardless of which tab opened first.
func (state *editorPreferencesPublication) reloadSingleFileThemes() {
	settingsWindows.Lock()
	defer settingsWindows.Unlock()
	for _, sub := range settingsWindows.live {
		if sub.editorPreferences == state && sub.themeSource != nil {
			state.themes.ReloadPlugins(sub.themeSource)
			return
		}
	}
}

func (a *App) unsubscribeSettings() {
	settingsWindows.Lock()
	delete(settingsWindows.opening, weak.Make(a))
	sub := settingsWindows.live[a]
	if sub == nil {
		settingsWindows.Unlock()
		return
	}
	a.retirePluginPrograms()
	delete(settingsWindows.live, a)
	close(sub.done)
	state := sub.editorPreferences
	for _, other := range settingsWindows.live {
		if other.editorPreferences == state {
			settingsWindows.Unlock()
			return
		}
	}
	// A window between New and Config may still own the snapshot. Detach
	// the last subscriber's resources before its successor starts new ones.
	state.Lock()
	watch, themes := state.watch, state.themes
	state.watch, state.themes = &documentWatch{}, nil
	state.watchReady, state.themeModeRevision = false, 0
	state.Unlock()
	settingsWindows.Unlock()
	watch.close()
	themes.Close()
}

// Publication has already committed. A page cancellation must not undo delivery;
// an independent deadline bounds native identity reads and backpressure instead.
func (a *App) publishSettings(editor pluginservice.SettingsEditor, scope string, effects []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	settingsWindows.Lock()
	targets := make(map[*App]*settingsSubscription, len(settingsWindows.live))
	for target, sub := range settingsWindows.live {
		targets[target] = sub
	}
	settingsWindows.Unlock()
	var failures []error
	for target, sub := range targets {
		select {
		case <-sub.done:
			continue
		default:
		}
		if target.plugins == nil {
			continue
		}
		root := target.toolchainRoot.Load()
		workspace := ""
		if root != nil {
			workspace = *root
		}
		remote := target.settingsRemote.Load()
		var connection *core.RemoteWorkspaceConnection
		if remote != nil {
			connection = remote.binding.CaptureConnection()
		}
		delivery, err := target.plugins.PlanSettingsDelivery(ctx, editor, scope, effects, workspace, connection)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !delivery.Refresh {
			continue
		}
		notice := settingsNotice{owner: editor.SettingsOwner(), root: root, remote: remote, delivery: delivery}
		select {
		case sub.notices <- notice:
			target.invalidator.Invalidate()
		case <-sub.done:
			// log-exempt: 预期的缺失：接收窗口已经关闭，不再需要这条刷新通知。
		case <-ctx.Done():
			failures = append(failures, ctx.Err())
		}
	}
	return errors.Join(failures...)
}

func (a *App) drainSettings() {
	sub := a.settingsSubscription
	if sub == nil {
		return
	}
	select {
	case <-sub.done:
		return
	default:
	}
	a.drainEditorPreferencesWatch()
	a.drainEditorPreferences()
	a.drainThemes(sub.editorPreferences)
	a.drainAppSettings()
	a.drainRecentChange(sub)
	// Leave unopened plugin lists lazy. A listing in flight also needs a
	// refresh when another window changes an execution preference.
	if a.pluginFactsRequest != 0 && a.pluginExecutionRevision != sub.editorPreferences.pluginExecutionRevision.Load() {
		a.refreshPluginState()
	}
	// Capture this frame's bounded batch; concurrent publishers request another wake.
	count := len(sub.notices)
	for i := 0; i < count; i++ {
		notice := <-sub.notices
		if a.settingsWindow != nil {
			a.settingsWindow.PluginSettingsChanged(notice.owner.PluginID)
		}
		if notice.root != a.toolchainRoot.Load() || notice.remote != a.settingsRemote.Load() {
			continue
		}
		a.applyPluginSettingsEffects(notice.owner, notice.delivery)
	}
}
