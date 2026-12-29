package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/inputnumber"
)

const (
	defaultTreeNameLimit      = 50
	maxTreeNameLimit          = 255
	defaultTreeNameDurationMS = 220
	maxTreeNameDurationMS     = 1000
)

// TreeNameLimit resolves the desktop preview length for old and new settings.
func TreeNameLimit(value int) int {
	if value <= 0 {
		return defaultTreeNameLimit
	}
	return min(value, maxTreeNameLimit)
}

// TreeNameDurationMS distinguishes older preferences from an explicit instant reveal.
func TreeNameDurationMS(ms *int) int {
	if ms == nil {
		return defaultTreeNameDurationMS
	}
	return min(max(*ms, 0), maxTreeNameDurationMS)
}

func (w *window) treeNameDurationRow() {
	language := w.marketLanguage()
	title := i18n.Shared(language, "desktop.settings.treeNameDuration")
	if w.treeDurationField == nil {
		w.treeDurationField = inputnumber.New().Min(0).Max(maxTreeNameDurationMS).Precision(0)
		w.treeDurationValue = float64(TreeNameDurationMS(w.sess.values.TreeNameDurationMS))
	}
	w.treeDurationField.ButtonLabels(i18n.Shared(language, "desktop.settings.treeNameFaster"), i18n.Shared(language, "desktop.settings.treeNameSlower"))
	w.settingsRow(title, i18n.Shared(language, "desktop.settings.treeNameDurationHelp"), func() {
		ui.Part("tree-name-duration")
		w.treeDurationField.View(title, &w.treeDurationValue).Width(150)
	})
	if w.treeDurationField.Changed() {
		w.setTreeNameDurationMS(int(w.treeDurationValue))
	}
}

func (w *window) setTreeNameDurationMS(ms int) {
	if w.sess.finished.Load() {
		return
	}
	w.treeDurationValue = float64(ms)
	if TreeNameDurationMS(w.sess.values.TreeNameDurationMS) != ms {
		w.sess.values.TreeNameDurationMS = &ms
		if set := w.ctrl.opts.SetTreeNameDurationMS; set != nil {
			set(ms)
		}
	}
}

func (w *window) treeNameLimitRow() {
	language := w.marketLanguage()
	title := i18n.Shared(language, "desktop.settings.treeNameLimit")
	if w.treeNameField == nil {
		w.treeNameField = inputnumber.New().Min(1).Max(maxTreeNameLimit).Precision(0)
		w.treeNameValue = float64(TreeNameLimit(w.sess.values.TreeNameLimit))
	}
	w.treeNameField.ButtonLabels(i18n.Shared(language, "desktop.settings.treeNameLess"), i18n.Shared(language, "desktop.settings.treeNameMore"))
	w.settingsRow(title, i18n.Shared(language, "desktop.settings.treeNameHelp"), func() {
		ui.Part("tree-name-limit")
		w.treeNameField.View(title, &w.treeNameValue).Width(150)
	})
	if w.treeNameField.Changed() {
		w.setTreeNameLimit(int(w.treeNameValue))
	}
}

func (w *window) setTreeNameLimit(value int) {
	if w.sess.finished.Load() {
		return
	}
	w.treeNameValue = float64(value)
	if TreeNameLimit(w.sess.values.TreeNameLimit) != value {
		w.sess.values.TreeNameLimit = value
		if set := w.ctrl.opts.SetTreeNameLimit; set != nil {
			set(value)
		}
	}
}
