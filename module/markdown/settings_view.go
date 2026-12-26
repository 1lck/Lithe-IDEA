package main

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const (
	settingsViewFunction   = "settings.view"
	settingCodeWrap        = "codeWrap"
	settingCodeLineNumbers = "codeLineNumbers"
	settingFrontMatterOpen = "frontMatterExpanded"
)

func (m *module) settingsView(event *lithe.ViewEvent, _ *lithe.Context) (lithe.ViewResult, error) {
	if event.Kind == lithe.ViewClose {
		return lithe.Unchanged(), nil
	}
	if event.Kind == lithe.ViewChange {
		on, _ := event.Value.(bool)
		switch event.Node {
		case settingCodeWrap:
			_ = m.settings.update(func(s *moduleSettings) { s.DisableCodeWrapByDefault = !on })
			m.invalidateAll()
		case settingCodeLineNumbers:
			_ = m.settings.update(func(s *moduleSettings) { s.CodeLineNumbersByDefault = on })
			m.invalidateAll()
		case settingFrontMatterOpen:
			_ = m.settings.update(func(s *moduleSettings) { s.FrontMatterExpanded = on })
			m.invalidateAll()
		}
	}
	lang, _ := i18n.Parse(event.Language)
	return lithe.View(m.settingsNodes(lang)...), nil
}

func (m *module) settingsNodes(lang i18n.Language) []any {
	cur := m.settings.get()
	return []any{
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
			"id":    settingCodeWrap,
			"label": tr(lang, "settings.defaultWrap"),
			"value": !cur.DisableCodeWrapByDefault,
		},
		map[string]any{
			"type":  "toggle",
			"id":    settingCodeLineNumbers,
			"label": tr(lang, "settings.defaultLines"),
			"value": cur.CodeLineNumbersByDefault,
		},
		map[string]any{
			"type":  "toggle",
			"id":    settingFrontMatterOpen,
			"label": tr(lang, "settings.frontMatterExpanded"),
			"value": cur.FrontMatterExpanded,
		},
	}
}
