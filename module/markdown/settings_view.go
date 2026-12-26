package main

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const (
	settingsViewFunction   = "settings.view"
	settingCodeWrap        = "codeWrap"
	settingCodeLineNumbers = "codeLineNumbers"
	settingFrontMatterOpen = "frontMatterExpanded"
	settingCustomWidth     = "customContentWidth"
	settingContentWidth    = "contentWidthPreset"
	settingSplitPlacement  = "splitPlacement"
	settingDefaultMode     = "defaultViewMode"
	settingRememberMode    = "rememberFileMode"
	settingSyncScroll      = "syncScroll"
	settingSourceLineNums  = "sourceLineNumbers"
)

func (m *module) settingsView(event *lithe.ViewEvent, _ *lithe.Context) (lithe.ViewResult, error) {
	if event.Kind == lithe.ViewClose {
		return lithe.Unchanged(), nil
	}
	if event.Kind == lithe.ViewChange {
		on, _ := event.Value.(bool)
		choice, _ := event.Value.(string)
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
		case settingContentWidth:
			_ = m.settings.update(func(s *moduleSettings) { s.ContentWidthPreset = normalizeWidthPreset(choice) })
			m.invalidateAll()
		case settingCustomWidth:
			width, err := strconv.Atoi(choice)
			if err == nil && width >= widthCustomMinPx && width <= widthCustomMaxPx {
				if err := m.settings.update(func(s *moduleSettings) { s.CustomContentWidth = width }); err != nil {
					return lithe.Unchanged(), err
				}
				m.invalidateAll()
			}
		case settingSplitPlacement:
			_ = m.settings.update(func(s *moduleSettings) { s.SplitPlacement = normalizePlacement(choice) })
			m.invalidateAll()
		case settingDefaultMode:
			_ = m.settings.update(func(s *moduleSettings) { s.DefaultViewMode = string(normalizeViewMode(choice)) })
			m.invalidateAll()
		case settingRememberMode:
			_ = m.settings.update(func(s *moduleSettings) { s.RememberFileMode = on })
			m.invalidateAll()
		case settingSyncScroll:
			_ = m.settings.update(func(s *moduleSettings) { s.DisableSyncScroll = !on })
			m.invalidateAll()
		case settingSourceLineNums:
			_ = m.settings.update(func(s *moduleSettings) { s.ShowSourceLineNumbers = on })
			m.invalidateAll()
		}
	}
	lang, _ := i18n.Parse(event.Language)
	return lithe.View(m.settingsNodes(lang)...), nil
}

func (m *module) settingsNodes(lang i18n.Language) []any {
	cur := m.settings.get()
	customWidth := cur.CustomContentWidth
	if customWidth <= 0 {
		customWidth = widthStandardPx
	}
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
		map[string]any{
			"type":  "select",
			"id":    settingContentWidth,
			"label": tr(lang, "settings.contentWidth"),
			"value": normalizeWidthPreset(cur.ContentWidthPreset),
			"options": []map[string]any{
				{"value": "narrow", "label": tr(lang, "width.narrow")},
				{"value": "standard", "label": tr(lang, "width.standard")},
				{"value": "wide", "label": tr(lang, "width.wide")},
				{"value": "full", "label": tr(lang, "width.full")},
				{"value": "custom", "label": tr(lang, "width.custom")},
			},
		},
		map[string]any{
			"type":    "textField",
			"id":      settingCustomWidth,
			"label":   tr(lang, "width.pixels"),
			"value":   strconv.Itoa(customWidth),
			"enabled": cur.ContentWidthPreset == "custom",
			"width":   6,
		},
		map[string]any{
			"type":  "select",
			"id":    settingSplitPlacement,
			"label": tr(lang, "settings.splitPlacement"),
			"value": normalizePlacement(cur.SplitPlacement),
			"options": []map[string]any{
				{"value": "right", "label": tr(lang, "split.right")},
				{"value": "left", "label": tr(lang, "split.left")},
				{"value": "bottom", "label": tr(lang, "split.bottom")},
				{"value": "top", "label": tr(lang, "split.top")},
			},
		},
		map[string]any{
			"type":  "select",
			"id":    settingDefaultMode,
			"label": tr(lang, "settings.defaultMode"),
			"value": string(normalizeViewMode(cur.DefaultViewMode)),
			"options": []map[string]any{
				{"value": "split", "label": tr(lang, "mode.split")},
				{"value": "source", "label": tr(lang, "mode.source")},
				{"value": "preview", "label": tr(lang, "mode.preview")},
			},
		},
		map[string]any{
			"type":  "toggle",
			"id":    settingRememberMode,
			"label": tr(lang, "settings.rememberMode"),
			"value": cur.RememberFileMode,
		},
		map[string]any{
			"kind":  "toggle",
			"id":    settingSyncScroll,
			"label": tr(lang, "settings.syncScroll"),
			"value": !cur.DisableSyncScroll,
		},
		map[string]any{
			"kind":  "toggle",
			"id":    settingSourceLineNums,
			"label": tr(lang, "settings.sourceLineNumbers"),
			"value": cur.ShowSourceLineNumbers,
		},
	}
}
