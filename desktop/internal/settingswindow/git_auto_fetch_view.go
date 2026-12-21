package settingswindow

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file is the Background Fetch card of the Git settings page (matrix id
// git-branches-remotes): a switch that fetches the repositories of open projects in the
// background, its interval, and per-repository switches for the active project. Core's
// git.autoFetchPlan owns the intervals, the default and how long a failing fetch waits; the card
// only lists what Core answered.

// gitAutoFetchCard declares the Background Fetch card. The interval lists Core's choices with
// its default marked, and the stored interval among them when it is not one of them.
func (w *window) gitAutoFetchCard(language i18n.Language) {
	values := &w.sess.values
	on := values.GitAutoFetch
	fallback := values.GitAutoFetchDefault
	interval := values.GitAutoFetchInterval
	if interval == 0 {
		interval = fallback
	}
	choices := values.GitAutoFetchChoices
	if interval != 0 && !slices.Contains(choices, interval) {
		choices = slices.Sorted(slices.Values(append(slices.Clone(choices), interval)))
	}
	label := func(seconds int) string {
		text := autoFetchIntervalText(language, seconds)
		if seconds == fallback {
			return i18n.SharedFormat(language, "desktop.git.settings.autoFetchDefault", map[string]string{"interval": text})
		}
		return text
	}
	switchTitle := i18n.Shared(language, "desktop.git.settings.autoFetch")
	intervalTitle := i18n.Shared(language, "desktop.git.settings.autoFetchInterval")
	repos := w.gitAutoFetchRepos()
	w.card(i18n.Shared(language, "desktop.git.settings.autoFetchSection"), i18n.Shared(language, "desktop.git.settings.autoFetchSectionHelp"), func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			w.settingsRow(switchTitle, i18n.Shared(language, "desktop.git.settings.autoFetchHelp"), func() {
				ui.Part("autoFetch")
				if ui.Switch(&on, "").Label(switchTitle).Changed() {
					w.setGitAutoFetch(on, values.GitAutoFetchInterval)
				}
			})
			w.settingsRow(intervalTitle, i18n.Shared(language, "desktop.git.settings.autoFetchIntervalHelp"), func() {
				ui.Part("autoFetchInterval")
				if ui.Select(&interval, choices, label).Width(selectWidth).Label(intervalTitle).
					Disabled(!on || len(choices) == 0).Changed() {
					stored := interval
					if stored == fallback {
						stored = 0
					}
					w.setGitAutoFetch(on, stored)
				}
			})
			if len(repos) > 0 {
				ui.Row().FillWidth().Height(1).Background(w.pal.line)
				ui.Row().FillWidth().MinHeight(24).Items(ui.Center).Gap(6).Children(func() {
					ui.Text(i18n.Shared(language, "desktop.git.settings.autoFetchRepos")).FontSize(12).Weight(gfx.WeightMedium).Color(w.pal.text).Ellipsis().Shrink(1)
					w.infoButton(i18n.Shared(language, "desktop.git.settings.autoFetchReposHelp"))
				})
				ui.Part("autoFetchRepos")
				ui.Column().FillWidth().Gap(4).Children(func() {
					var keys rowkey.Keys
					for _, repo := range repos {
						repo := repo
						enabled := !slices.Contains(values.GitAutoFetchDisabledRepos, repo.Key)
						display := repo.Name
						if display == "" {
							display = repo.Key
						}
						switchLabel := i18n.SharedFormat(language, "desktop.git.settings.autoFetchRepoSwitch", map[string]string{"repo": display})
						ui.Key(keys.Next(repo.Key))
						ui.Row().FillWidth().MinHeight(28).Items(ui.Center).Gap(12).Children(func() {
							ui.Row().WidthPercent(40).Shrink(1).MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
								ui.Icon(icons.GitBranch).Size(13, 13).Color(w.pal.muted).Shrink(0)
								ui.Text(display).FontSize(12).Color(w.pal.text).Ellipsis().Shrink(1)
								if repo.Path != "" {
									ui.Text(repo.Path).FontSize(11).Color(w.pal.muted).Ellipsis().Shrink(1)
								}
							})
							ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).Gap(8).Children(func() {
								ui.Part("switch")
								if ui.Switch(&enabled, "").Label(switchLabel).Disabled(!on).Changed() {
									w.setGitAutoFetchRepo(repo.Key, enabled)
								}
								if on && enabled && repo.AuthPaused {
									ui.Row().Shrink(0).PadX(7).PadY(2).Radius(100).Background(w.pal.warning.WithAlpha(0.12)).Children(func() {
										ui.Text(i18n.Shared(language, "desktop.git.settings.autoFetchRepoAuthPaused")).
											FontSize(11).Weight(gfx.WeightMedium).Color(w.pal.warning)
									})
								}
							})
						})
					}
				})
			}
		})
	})
}

func (w *window) gitAutoFetchRepos() []GitAutoFetchRepo {
	if w.ctrl.opts.GitAutoFetchRepos == nil {
		return nil
	}
	return w.ctrl.opts.GitAutoFetchRepos()
}

// setGitAutoFetchRepo updates the window's local exclusion list immediately and notifies the
// settings owner.
func (w *window) setGitAutoFetchRepo(key string, enabled bool) {
	key = strings.TrimSpace(key)
	if w.sess.finished.Load() || key == "" {
		return
	}
	values := &w.sess.values
	alreadyDisabled := slices.Contains(values.GitAutoFetchDisabledRepos, key)
	if enabled == !alreadyDisabled {
		return
	}
	next := make([]string, 0, len(values.GitAutoFetchDisabledRepos)+1)
	for _, existing := range values.GitAutoFetchDisabledRepos {
		if existing != key {
			next = append(next, existing)
		}
	}
	if !enabled {
		next = append(next, key)
	}
	if len(next) == 0 {
		next = nil
	}
	values.GitAutoFetchDisabledRepos = next
	if w.ctrl.opts.SetGitAutoFetchRepo != nil {
		w.ctrl.opts.SetGitAutoFetchRepo(key, enabled)
	}
}

// resetGitAutoFetchRepos clears every per-repository exclusion and notifies the settings owner.
func (w *window) resetGitAutoFetchRepos() {
	if w.sess.finished.Load() {
		return
	}
	w.sess.values.GitAutoFetchDisabledRepos = nil
	if w.ctrl.opts.ResetGitAutoFetchRepos != nil {
		w.ctrl.opts.ResetGitAutoFetchRepos()
	}
}

// autoFetchIntervalText words an interval of seconds in whole hours or minutes.
func autoFetchIntervalText(language i18n.Language, seconds int) string {
	switch seconds {
	case 3600:
		return i18n.Shared(language, "desktop.git.settings.autoFetchHour")
	case 60:
		return i18n.Shared(language, "desktop.git.settings.autoFetchMinute")
	}
	if seconds >= 3600 && seconds%3600 == 0 {
		return i18n.SharedFormat(language, "desktop.git.settings.autoFetchHours", map[string]string{"count": strconv.Itoa(seconds / 3600)})
	}
	if seconds >= 60 && seconds%60 == 0 {
		return i18n.SharedFormat(language, "desktop.git.settings.autoFetchMinutes", map[string]string{"count": strconv.Itoa(seconds / 60)})
	}
	return i18n.SharedFormat(language, "desktop.git.settings.autoFetchSeconds", map[string]string{"count": strconv.Itoa(seconds)})
}

type gitAutoFetchStateUpdate struct {
	on       bool
	interval int
	disabled []string
}

// SetGitAutoFetchState publishes the latest background auto-fetch preferences to an open
// settings window so changes made in another tab take effect on its UI thread without
// overwriting unrelated settings.
func (c *Controller) SetGitAutoFetchState(on bool, interval int, disabled []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current == nil {
		return
	}
	var cloned []string
	if len(disabled) > 0 {
		cloned = slices.Clone(disabled)
	}
	c.current.gitAutoFetchChanged.Store(&gitAutoFetchStateUpdate{
		on:       on,
		interval: interval,
		disabled: cloned,
	})
	c.current.inv.Invalidate()
}

func (w *window) takeGitAutoFetchState() {
	next := w.gitAutoFetchChanged.Swap(nil)
	if next == nil {
		return
	}
	values := &w.sess.values
	if values.GitAutoFetch == next.on &&
		values.GitAutoFetchInterval == next.interval &&
		slices.Equal(values.GitAutoFetchDisabledRepos, next.disabled) {
		return
	}
	values.GitAutoFetch = next.on
	values.GitAutoFetchInterval = next.interval
	values.GitAutoFetchDisabledRepos = next.disabled
}

// setGitAutoFetch stores the background fetch switch and interval and hands them to the settings
// owner at once, like setHideGitGutter.
func (w *window) setGitAutoFetch(on bool, interval int) {
	values := &w.sess.values
	if w.sess.finished.Load() || values.GitAutoFetch == on && values.GitAutoFetchInterval == interval {
		return
	}
	values.GitAutoFetch, values.GitAutoFetchInterval = on, interval
	if w.ctrl.opts.SetGitAutoFetch != nil {
		w.ctrl.opts.SetGitAutoFetch(on, interval)
	}
}
