package main

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"strconv"
	"strings"
)

const (
	settingsViewTextLimit  = 1000
	settingsViewFunction   = "settings.view"
	settingCodeWrap        = "codeWrap"
	settingCodeLineNumbers = "codeLineNumbers"
	settingFrontMatterOpen = "frontMatterExpanded"
)

func (m *module) settingsView(event *lithe.ViewEvent, _ *lithe.Context) (lithe.ViewResult, error) {
	if event.Kind == lithe.ViewClose {
		return lithe.Unchanged(), nil
	}
	var saveErr error
	if event.Kind == lithe.ViewChange {
		name, _, _ := strings.Cut(event.Node, ".")
		on, _ := event.Value.(bool)
		switch name {
		case settingCodeWrap:
			saveErr = m.settings.update(func(s *moduleSettings) { s.DisableCodeWrapByDefault = !on })
		case settingCodeLineNumbers:
			saveErr = m.settings.update(func(s *moduleSettings) { s.CodeLineNumbersByDefault = on })
		case settingFrontMatterOpen:
			saveErr = m.settings.update(func(s *moduleSettings) { s.FrontMatterExpanded = on })
		default:
			return lithe.Unchanged(), nil
		}
		if saveErr != nil {
			m.settings.reverted.Add(1)
		} else {
			m.invalidateAll()
		}
	}
	lang, _ := i18n.Parse(event.Language)
	return lithe.View(m.settingsNodes(lang, saveErr)...), nil
}

// settingID appends a generation suffix after a failed write so the host resets
// a toggle back to its persisted value instead of keeping the unsaved choice.
func (m *module) settingID(name string) string {
	if n := m.settings.reverted.Load(); n > 0 {
		return name + "." + strconv.FormatUint(n, 10)
	}
	return name
}

func formatSettingsSaveError(lang i18n.Language, err error) string {
	reason := strings.Join(strings.Fields(err.Error()), " ")
	msg := []rune(trFormat(lang, "settings.saveFailed", map[string]string{"reason": reason}))
	return string(msg[:min(len(msg), settingsViewTextLimit)])
}

func (m *module) settingsNodes(lang i18n.Language, saveErr error) []any {
	cur := m.settings.get()
	nodes := make([]any, 0, 6)
	if saveErr != nil {
		nodes = append(nodes, map[string]any{
			"type": "banner",
			"tone": "error",
			"text": formatSettingsSaveError(lang, saveErr),
		})
	}
	nodes = append(nodes,
		map[string]any{
			"type":  "label",
			"style": "title",
			"text":  tr(lang, "settings.heading"),
		},
		map[string]any{
			"type": "label",
			"text": tr(lang, "settings.note"),
		},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingCodeWrap),
			"label": tr(lang, "settings.defaultWrap"),
			"value": !cur.DisableCodeWrapByDefault,
		},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingCodeLineNumbers),
			"label": tr(lang, "settings.defaultLines"),
			"value": cur.CodeLineNumbersByDefault,
		},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingFrontMatterOpen),
			"label": tr(lang, "settings.frontMatterExpanded"),
			"value": cur.FrontMatterExpanded,
		},
	)
	return nodes
}
