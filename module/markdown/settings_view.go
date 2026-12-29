package main

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const (
	settingsViewTextLimit  = 1000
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
	settingToolbar         = "formattingToolbar"
	settingFloatingBar     = "floatingBar"
	settingSlashMenu       = "slashMenu"
)

func (m *module) settingsView(event *lithe.ViewEvent, _ *lithe.Context) (lithe.ViewResult, error) {
	if event.Kind == lithe.ViewClose {
		return lithe.Unchanged(), nil
	}
	var saveErr error
	if event.Kind == lithe.ViewChange {
		name, _, _ := strings.Cut(event.Node, ".")
		on, _ := event.Value.(bool)
		choice, _ := event.Value.(string)
		switch name {
		case settingCodeWrap:
			saveErr = m.settings.update(func(s *moduleSettings) { s.DisableCodeWrapByDefault = !on })
		case settingCodeLineNumbers:
			saveErr = m.settings.update(func(s *moduleSettings) { s.CodeLineNumbersByDefault = on })
		case settingFrontMatterOpen:
			saveErr = m.settings.update(func(s *moduleSettings) { s.FrontMatterExpanded = on })
		case settingContentWidth:
			saveErr = m.settings.update(func(s *moduleSettings) { s.ContentWidthPreset = normalizeWidthPreset(choice) })
		case settingCustomWidth:
			width, err := strconv.Atoi(choice)
			if err != nil || width < widthCustomMinPx || width > widthCustomMaxPx {
				return lithe.Unchanged(), nil
			}
			saveErr = m.settings.update(func(s *moduleSettings) { s.CustomContentWidth = width })
		case settingSplitPlacement:
			saveErr = m.settings.update(func(s *moduleSettings) { s.SplitPlacement = normalizePlacement(choice) })
		case settingDefaultMode:
			saveErr = m.settings.update(func(s *moduleSettings) { s.DefaultViewMode = string(normalizeViewMode(choice)) })
		case settingRememberMode:
			saveErr = m.settings.update(func(s *moduleSettings) { s.RememberFileMode = on })
		case settingSyncScroll:
			saveErr = m.settings.update(func(s *moduleSettings) { s.DisableSyncScroll = !on })
		case settingSourceLineNums:
			saveErr = m.settings.update(func(s *moduleSettings) { s.ShowSourceLineNumbers = on })
		case settingToolbar:
			saveErr = m.settings.update(func(s *moduleSettings) { s.ShowFormattingToolbar = on })
		case settingFloatingBar:
			saveErr = m.settings.update(func(s *moduleSettings) { s.HideFloatingBar = !on })
		case settingSlashMenu:
			saveErr = m.settings.update(func(s *moduleSettings) { s.DisableSlashMenu = !on })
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
	customWidth := cur.CustomContentWidth
	if customWidth <= 0 {
		customWidth = widthStandardPx
	}
	nodes := make([]any, 0, 20)
	modes := make([]map[string]any, 0, len(editorModes))
	for _, entry := range editorModes {
		value := string(entry.mode)
		modes = append(modes, map[string]any{"value": value, "label": tr(lang, "mode."+value)})
	}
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
			"type":  "label",
			"style": "caption",
			"text":  tr(lang, "settings.note"),
		},
		map[string]any{
			"type":    "segmented",
			"id":      m.settingID(settingDefaultMode),
			"label":   tr(lang, "settings.defaultMode"),
			"value":   string(normalizeViewMode(cur.DefaultViewMode)),
			"options": modes,
		},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingRememberMode),
			"label": tr(lang, "settings.rememberMode"),
			"value": cur.RememberFileMode,
		},
		map[string]any{
			"type":  "select",
			"id":    m.settingID(settingSplitPlacement),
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
			"type":  "toggle",
			"id":    m.settingID(settingSyncScroll),
			"label": tr(lang, "settings.syncScroll"),
			"value": !cur.DisableSyncScroll,
		},
		map[string]any{"type": "label", "style": "strong", "text": tr(lang, "settings.writing")},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingSlashMenu),
			"label": tr(lang, "settings.slashMenu"),
			"value": !cur.DisableSlashMenu,
		},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingToolbar),
			"label": tr(lang, "settings.toolbar"),
			"value": cur.ShowFormattingToolbar,
		},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingFloatingBar),
			"label": tr(lang, "settings.floatingBar"),
			"value": !cur.HideFloatingBar,
		},
		map[string]any{"type": "label", "style": "strong", "text": tr(lang, "settings.preview")},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingSourceLineNums),
			"label": tr(lang, "settings.sourceLineNumbers"),
			"value": cur.ShowSourceLineNumbers,
		},
		map[string]any{
			"type":  "toggle",
			"id":    m.settingID(settingFrontMatterOpen),
			"label": tr(lang, "settings.frontMatterExpanded"),
			"value": cur.FrontMatterExpanded,
		},
		map[string]any{
			"type":  "select",
			"id":    m.settingID(settingContentWidth),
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
			"id":      m.settingID(settingCustomWidth),
			"label":   tr(lang, "width.pixels"),
			"value":   strconv.Itoa(customWidth),
			"enabled": cur.ContentWidthPreset == "custom",
			"width":   6,
		},
		map[string]any{"type": "label", "style": "strong", "text": tr(lang, "settings.code")},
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
	)
	return nodes
}
