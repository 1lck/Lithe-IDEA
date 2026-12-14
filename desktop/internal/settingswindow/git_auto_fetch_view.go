package settingswindow

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file is the Background Fetch card of the Git settings page (matrix id
// git-branches-remotes): a switch that fetches the repositories of open projects in the
// background, and its interval. Core's git.autoFetchPlan owns the intervals, the default and how
// long a failing fetch waits; the card only lists what Core answered.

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
		})
	})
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
