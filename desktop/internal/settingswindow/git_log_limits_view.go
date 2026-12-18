package settingswindow

import (
	"slices"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file is the Git Log card of the Git settings page (matrix id git-history): the most
// commits the log reads of one repository, and of several merged by date. The log ends there
// and says it reached the limit, with a way back to this card.

var gitLogLimitChoices = []int{1000, 2000, 5000, 10000, 20000, 50000, 100000}

// gitLogLimitsCard declares the Git Log card: a row for each limit, each a list of the choices
// with the default marked, and the stored value among them when it is not one of them.
func (w *window) gitLogLimitsCard(language i18n.Language) {
	prefs, ok := w.resolveWorkbenchPreferences(w.storedWorkbenchPreferences())
	if !ok {
		return
	}
	single, merged := prefs.GitLogLimit.Value, prefs.GitLogMergedLimit.Value
	row := func(key, title, help string, value *int, limit core.PreferenceLimit) bool {
		choices := slices.DeleteFunc(slices.Clone(gitLogLimitChoices), func(n int) bool {
			return n < limit.Min || n > limit.Max
		})
		for _, n := range []int{*value, limit.Default} {
			if !slices.Contains(choices, n) {
				choices = append(choices, n)
			}
		}
		slices.Sort(choices)
		label := func(n int) string {
			if n == limit.Default {
				return i18n.SharedFormat(language, "desktop.git.settings.logLimitDefault", map[string]string{"count": strconv.Itoa(n)})
			}
			return strconv.Itoa(n)
		}
		changed := false
		w.settingsRow(title, help, func() {
			ui.Part(key)
			changed = ui.Select(value, choices, label).Width(selectWidth).Label(title).Changed()
		})
		return changed
	}
	w.card(i18n.Shared(language, "desktop.git.settings.logLimits"), i18n.Shared(language, "desktop.git.settings.logLimitsHelp"), func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			singleChanged := row("logLimit", i18n.Shared(language, "desktop.git.settings.logLimitSingle"),
				i18n.Shared(language, "desktop.git.settings.logLimitSingleHelp"), &single, prefs.GitLogLimit)
			mergedChanged := row("logMergedLimit", i18n.Shared(language, "desktop.git.settings.logLimitMerged"),
				i18n.Shared(language, "desktop.git.settings.logLimitMergedHelp"), &merged, prefs.GitLogMergedLimit)
			if singleChanged || mergedChanged {
				w.setGitLogLimits(single, merged, false)
			}
		})
	})
}

// setGitLogLimits stores the Git Log's limits and hands them to the settings owner.
// force notifies the owner even when the displayed values already match the defaults, so
// Restore Defaults can clear an explicit numeric default stored on disk.
func (w *window) setGitLogLimits(single, merged int, force bool) {
	if w.sess.finished.Load() {
		return
	}
	stored := w.storedWorkbenchPreferences()
	current, ok := w.resolveWorkbenchPreferences(stored)
	if !ok {
		return
	}
	stored.GitLogLimit, stored.GitLogMergedLimit = single, merged
	next, ok := w.resolveWorkbenchPreferences(stored)
	if !ok || (!force && current.GitLogLimit == next.GitLogLimit && current.GitLogMergedLimit == next.GitLogMergedLimit) {
		return
	}
	single, merged = next.GitLogLimit.Value, next.GitLogMergedLimit.Value
	values := &w.sess.values
	values.GitLogLimit, values.GitLogMergedLimit = single, merged
	if w.ctrl.opts.SetGitLogLimits != nil {
		w.ctrl.opts.SetGitLogLimits(single, merged)
	}
}
