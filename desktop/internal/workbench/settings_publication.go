package workbench

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// Live native windows own subscriptions. There is no background polling or
// retained history; each queue is bounded and closing releases blocked writers.
var settingsWindows = struct {
	sync.Mutex
	live map[*App]*settingsSubscription
}{live: make(map[*App]*settingsSubscription)}

type settingsNotice struct {
	owner    core.PluginSettingsOwner
	root     *string
	delivery core.SettingsDelivery
}

type settingsSubscription struct {
	notices chan settingsNotice
	done    chan struct{}
	once    sync.Once
	// Shared by live native windows and project tabs using the same directory.
	editorPreferences *editorPreferencesPublication
	themeSource       func(context.Context) []core.ThemePlugin
	editorGeneration  uint64
	recentRevision    uint64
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
	startWatch := true
	for target, existing := range settingsWindows.live {
		if samePreferencesDirectory(a, target) {
			sub.editorPreferences = existing.editorPreferences
			startWatch = false
			break
		}
	}
	if startWatch {
		state := sub.editorPreferences
		state.themes = appearance.Start(a.store.Dir(), state.invalidate, sub.themeSource)
	} else if sub.themeSource != nil {
		// A system document may join a project after the last file event.
		sub.editorPreferences.themes.ReloadPlugins(sub.themeSource)
	}
	a.settingsSubscription = sub
	a.settingsPublication = sub.editorPreferences
	settingsWindows.live[a] = sub
	settingsWindows.Unlock()
	if startWatch {
		a.startEditorPreferencesWatch(sub.editorPreferences)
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
	sub := a.settingsSubscription
	if sub != nil {
		sub.once.Do(func() {
			a.retirePluginPrograms()
			close(sub.done)
		})
	}
	delete(settingsWindows.live, a)
	last := sub != nil
	for _, other := range settingsWindows.live {
		if sub != nil && sub.editorPreferences == other.editorPreferences {
			last = false
			break
		}
	}
	settingsWindows.Unlock()
	if sub != nil {
		if last {
			sub.editorPreferences.Lock()
			watch := sub.editorPreferences.watch
			sub.editorPreferences.Unlock()
			watch.close()
			sub.editorPreferences.themes.Close()
		}
	}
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
		delivery, err := target.plugins.PlanSettingsDelivery(ctx, editor, scope, effects, workspace)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !delivery.Refresh {
			continue
		}
		notice := settingsNotice{owner: editor.SettingsOwner(), root: root, delivery: delivery}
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
	a.drainRecentChange(sub)
	// Capture this frame's bounded batch; concurrent publishers request another wake.
	count := len(sub.notices)
	for i := 0; i < count; i++ {
		notice := <-sub.notices
		if a.settingsWindow != nil {
			a.settingsWindow.PluginSettingsChanged(notice.owner.PluginID)
		}
		if notice.root != a.toolchainRoot.Load() {
			continue
		}
		a.applyPluginSettingsEffects(notice.owner, notice.delivery)
	}
}
