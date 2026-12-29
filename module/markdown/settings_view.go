package main

import (
	"errors"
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
	lang, _ := i18n.Parse(event.Language)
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
			width, err := strconv.Atoi(strings.TrimSpace(choice))
			if err != nil || width < widthCustomMinPx || width > widthCustomMaxPx {
				saveErr = errors.New(tr(lang, "width.invalid"))
				break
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
	type node = map[string]any
	control := func(kind, id, label string, value any) node {
		return node{"type": kind, "id": m.settingID(id), "label": tr(lang, label), "value": value}
	}
	option := func(value, label string) node {
		return node{"value": value, "label": tr(lang, label)}
	}
	section := func(title string, children ...node) node {
		return node{"type": "section", "title": tr(lang, title), "children": children}
	}

	modes := make([]node, 0, len(editorModes))
	for _, entry := range editorModes {
		value := string(entry.mode)
		modes = append(modes, option(value, "mode."+value))
	}
	mode := control("segmented", settingDefaultMode, "settings.defaultMode", string(normalizeViewMode(cur.DefaultViewMode)))
	mode["options"] = modes
	mode["info"] = tr(lang, "settings.modeHelp")
	remember := control("toggle", settingRememberMode, "settings.rememberMode", cur.RememberFileMode)
	remember["info"] = tr(lang, "settings.rememberHelp")
	opening := section("settings.heading", node{"type": "row", "children": []node{mode, remember}})
	opening["info"] = tr(lang, "settings.openingHelp")

	writing := section("settings.writing",
		control("toggle", settingSlashMenu, "settings.slashMenu", !cur.DisableSlashMenu),
		control("toggle", settingToolbar, "settings.toolbar", cur.ShowFormattingToolbar),
		control("toggle", settingFloatingBar, "settings.floatingBar", !cur.HideFloatingBar),
	)
	preset := normalizeWidthPreset(cur.ContentWidthPreset)
	width := control("select", settingContentWidth, "settings.contentWidth", preset)
	width["options"] = []node{
		option("narrow", "width.narrow"), option("standard", "width.standard"),
		option("wide", "width.wide"), option("full", "width.full"), option("custom", "width.custom"),
	}
	previewControls := []node{width}
	if preset == "custom" {
		pixels := resolveLayout(cur, 0, 0, 0, "").MaxWidth
		field := control("textField", settingCustomWidth, "width.pixels", strconv.Itoa(pixels))
		field["width"] = 6
		previewControls = append(previewControls, field)
	}
	previewControls = append(previewControls,
		control("toggle", settingSourceLineNums, "settings.sourceLineNumbers", cur.ShowSourceLineNumbers),
		control("toggle", settingFrontMatterOpen, "settings.frontMatterExpanded", cur.FrontMatterExpanded),
	)
	preview := section("settings.preview", previewControls...)
	preview["info"] = tr(lang, "settings.previewHelp")

	placement := control("select", settingSplitPlacement, "settings.splitPlacement", normalizePlacement(cur.SplitPlacement))
	placement["options"] = []node{
		option("right", "split.right"), option("left", "split.left"),
		option("bottom", "split.bottom"), option("top", "split.top"),
	}
	split := section("mode.split", placement,
		control("toggle", settingSyncScroll, "settings.syncScroll", !cur.DisableSyncScroll),
	)
	code := section("settings.code",
		control("toggle", settingCodeWrap, "settings.defaultWrap", !cur.DisableCodeWrapByDefault),
		control("toggle", settingCodeLineNumbers, "settings.defaultLines", cur.CodeLineNumbersByDefault),
	)
	code["info"] = tr(lang, "settings.codeHelp")

	var nodes []any
	if saveErr != nil {
		nodes = append(nodes, node{"type": "banner", "tone": "error", "text": formatSettingsSaveError(lang, saveErr)})
	}
	return append(nodes, opening,
		node{"type": "row", "children": []node{writing, preview}},
		node{"type": "row", "children": []node{split, code}},
	)
}
