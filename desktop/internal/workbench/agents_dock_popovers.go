package workbench

import (
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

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

func agentTriggerRowHeight(row agentComposerRow) float32 {
	if row.path != "" || (row.item != nil && (row.item.Description != "" || row.item.ArgumentHint != "")) {
		return 43.5
	}
	return 29
}

// agentDockCandidateBadge draws the 15 pt file badge for a completion row.
func (a *App) agentDockCandidateBadge(c ui.C, kind, name, chip string) {
	t := a.agentTokens()
	fill, ink := t.accentSoft, t.accentText
	switch kind {
	case "file":
		chip, fill, ink, _ = a.agentFileBadge(name)
		if strings.EqualFold(filepath.Ext(name), ".java") {
			chip, fill, ink = "C", t.accentSoft, t.accentText
			if strings.HasSuffix(strings.ToLower(name), "test.java") {
				chip, fill, ink = "T", t.successSoft, t.successText
			}
		}
	case "command":
		fill, ink = t.warningSoft, t.warningText
	case "skill":
		fill, ink = t.purpleSoft, t.purpleText
	case "mcp":
		chip = "M"
	}
	ui.Row(c).Size(15, 15).Radius(3).Background(fill).Shrink(0).Items(ui.Center).Justify(ui.Center).Children(func() {
		if chip == "" {
			ui.Icon(c, icons.FileCode).Size(12, 12).Color(t.textMuted)
			return
		}
		if len(chip) > 2 {
			chip = strings.ToUpper(chip[:1])
		}
		ui.Text(c, chip).Mono().FontSize(9.5).Weight(gfx.WeightBold).Color(ink)
	})
}
