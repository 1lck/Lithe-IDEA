package workbench

import (
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Context bar dimensions follow prototype.html 1545–1548 and probe 16-usage-ctx-popup-dark-dock.json.
const agentUsageBarHeight = 6

// The usage popup content is 288px wide with 11px padding and a 1px border (probe 16), so the
// prototype's context and rate tracks are 264px wide.
const agentUsageBarWidth = 288 - 2*11 - 2

func agentUsageContextBar(c ui.C, fraction float32, tokens agentTokens) {
	ui.Row(c).Width(agentUsageBarWidth).Height(agentUsageBarHeight).Radius(99).Background(tokens.surfaceActive).Children(func() {
		if fraction > 0 {
			ui.Row(c.Part("fill")).Grow(fraction).Height(agentUsageBarHeight).Radius(99).Background(tokens.accent)
		}
		if fraction < 1 {
			ui.Row(c.Part("remaining")).Grow(1 - fraction).Height(agentUsageBarHeight)
		}
	})
}

// Rate bars follow prototype.html 1429–1430. Their width comes from the laid-out card content.
func agentUsageRateBar(c ui.C, fraction float32, tokens agentTokens) {
	ui.Row(c).Width(agentUsageBarWidth).Height(5).Radius(99).Background(tokens.surfaceActive).Children(func() {
		if fraction > 0 {
			ui.Row(c.Part("fill")).Grow(fraction).Height(5).Radius(99).Background(tokens.success)
		}
		if fraction < 1 {
			ui.Row(c.Part("remaining")).Grow(1 - fraction).Height(5)
		}
	})
}

func agentDockCandidateDirectory(dir string) string {
	if dir == "." {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(dir), "/")
	if len(parts) <= 2 {
		return strings.Join(parts, "/")
	}
	return strings.Join(parts[:1], "/") + "/.../" + parts[len(parts)-1]
}

// agentDockPopupHeading draws the shared .pop-head and its bottom rule.
func (a *App) agentDockPopupHeading(c ui.C, title, hint string) {
	t := a.agentTokens()
	ui.Row(c).FillWidth().Height(27.75).PadSides(6, 10, 6, 10).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(10.5).Weight(gfx.WeightSemibold).Color(t.textMuted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if hint != "" {
			ui.Text(c, hint).Mono().FontSize(10.5).Weight(gfx.WeightSemibold).Color(t.textMuted).Shrink(0)
		}
	})
	ui.Divider(c).Background(t.borderSubtle)
}

func (a *App) agentTriggerRowText(p *project, row agentComposerRow) (name, sub string) {
	lang := a.language()
	if item := row.item; item != nil {
		name, sub = item.Name, item.Description
		switch item.Kind {
		case "command":
			if item.ArgumentHint != "" {
				if sub == "" {
					sub = item.ArgumentHint
				} else {
					sub = i18n.SharedFormat(lang, "desktop.agents.dock2.commandSub", map[string]string{
						"hint": item.ArgumentHint, "description": sub,
					})
				}
			}
		case "skill", "mcp":
			kind := i18n.Shared(lang, "desktop.agents.dock2.kindSkill")
			if item.Kind == "mcp" {
				kind = i18n.Shared(lang, "desktop.agents.dock2.kindMCP")
			}
			if sub == "" {
				sub = kind
			} else {
				sub = i18n.SharedFormat(lang, "desktop.agents.dock2.resourceSub", map[string]string{
					"kind": kind, "description": sub,
				})
			}
		}
		return name, sub
	}
	name = filepath.Base(row.path)
	sub = agentDockCandidateDirectory(filepath.Dir(agentShownPath(p, row.path)))
	if row.openFile {
		sub = i18n.SharedFormat(lang, "desktop.agents.dock2.fileSubState", map[string]string{
			"dir": sub, "state": i18n.Shared(lang, "desktop.agents.dock2.fileOpen"),
		})
	}
	return name, sub
}

func (a *App) agentTriggerRowHeight(p *project, row agentComposerRow) float32 {
	if _, sub := a.agentTriggerRowText(p, row); sub != "" {
		return 43.5
	}
	return 29
}

// The trigger badge palette follows prototype.html 478–485.
func agentBadgeYellow(dark bool) (fill, ink gfx.Color) {
	if dark {
		return gfx.RGBA(179, 174, 96, 0.20), gfx.RGB24(0xD4CB6A)
	}
	return gfx.RGBA(158, 136, 13, 0.14), gfx.RGB24(0x8A7406)
}

func agentBadgePink() (fill, ink gfx.Color) {
	return gfx.RGBA(199, 125, 187, 0.20), gfx.RGB24(0xC77DBB)
}

func agentBadgeBlue(dark bool) (fill, ink gfx.Color) {
	if dark {
		return gfx.RGBA(86, 168, 245, 0.18), gfx.RGB24(0x56A8F5)
	}
	return gfx.RGBA(53, 116, 240, 0.12), gfx.RGB24(0x245CD1)
}

// agentDockCandidateBadge draws the 15 pt file badge for a completion row.
func (a *App) agentDockCandidateBadge(c ui.C, kind, name string) {
	t := a.agentTokens()
	chip, fill, ink := "", t.accentSoft, t.accentText
	switch kind {
	case "file":
		chip, fill, ink, _ = a.agentFileBadge(name)
	case "command":
		chip = "/"
		fill, ink = agentBadgeYellow(a.colors.Dark)
	case "skill":
		chip = "$"
		fill, ink = agentBadgePink()
	case "mcp":
		chip = "M"
		fill, ink = agentBadgeBlue(a.colors.Dark)
	}
	ui.Row(c).Size(15, 15).Radius(3).Background(fill).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
		if chip == "" {
			ui.Icon(c, icons.FileCode).Size(12, 12).Color(t.textMuted)
			return
		}
		if len(chip) > 2 {
			chip = strings.ToUpper(chip[:1])
		}
		// i18n-exempt: identifier: single-letter MCP or file-kind badge glyph
		ui.Text(c, chip).Mono().FontSize(9.5).Weight(gfx.WeightBold).Color(ink)
	})
}

func agentPopupWidthForComposer(cap int, composerWidth float32) float32 {
	width := float32(cap)
	if composerWidth > 0 {
		width = min(width, max(composerWidth-16, 1))
	}
	return width
}

// agentDockHasSettings reports whether a transcript carries session settings, model or effort
// information that agentSettingsPills can render in the composer toolbar.
func agentDockHasSettings(t *agents.Transcript) bool {
	if t == nil {
		return false
	}
	if len(t.ConfigOptions) > 0 {
		return true
	}
	model := t.Model
	if t.Usage != nil && t.Usage.Model != "" {
		model = t.Usage.Model
	}
	return strings.TrimSpace(model+" "+t.Effort) != ""
}
