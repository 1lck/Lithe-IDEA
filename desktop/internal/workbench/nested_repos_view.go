package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// drawRepositoryHeader draws the workspace change group's fold, staging checkbox and identity.
func (a *App) drawRepositoryHeader(rc ui.C, p *project, group core.WorkspaceChangeGroup) {
	t := a.text.Commit
	lang := a.language()
	id := group.ID
	all := group.AllStaged
	color := a.colors.Text
	if group.Role != core.RepositoryWorkspace && p.nested.focus == id {
		color = a.colors.Accent
	}
	folded := p.nested.folded[id]
	// The group is one level under the line of the change list: its fold under the list's
	// checkbox, its checkbox under the list's title.
	ui.Row(rc).Height(logItemHeight).FillWidth().Shrink(0).Items(ui.Center).PadSides(0, 8, 0, 8+a.changeTreeLevel()).Children(func() {
		if a.drawChangeTreeFold(rc, folded, i18n.Shared(lang, "desktop.nested.collapse"), i18n.Shared(lang, "desktop.nested.expand")) {
			rc.After(func() {
				if p.nested.folded == nil {
					p.nested.folded = map[string]bool{}
				}
				p.nested.folded[id] = !folded
				p.commit.files.visible = nil
			})
		}
		ui.Row(rc).Grow(1).Shrink(1).Items(ui.Center).Gap(changeTreeGap).Children(func() {
			if a.treeCheckbox(rc, &all, group.Name).Disabled(p.commit.busy || group.Staging == nil).Clicked() && group.Staging != nil {
				plan := *group.Staging
				rc.After(func() { a.applyStaging(p, id, plan) })
			}
			a.drawRepositorySwatch(rc, p, id)
			ui.Text(rc, group.Name).Color(color).Weight(gfx.WeightMedium).Ellipsis().Shrink(1)
			ui.Text(rc, t.Files(group.FileCount)).Muted().Shrink(0)
			a.drawRepositoryBranch(rc, p, id)
		})
	})
}

// drawRepositoryBranch declares the tag of the branch the repository of a group has checked out,
// the way IDEA's change tree names it after the group's count; there is none until its status is
// read.
func (a *App) drawRepositoryBranch(c ui.C, p *project, id string) {
	branch := p.branchOf(id)
	switch branch {
	case "":
		return
	case "detached":
		branch = i18n.Shared(a.language(), "git.detachedHead")
	}
	ui.Row(c.Part("branch")).Height(logRefChipHeight).Shrink(1).Items(ui.Center).Gap(logRefChipGap).PadX(logRefChipPad).
		Radius(a.theme.Metrics.RadiusItem()).Background(a.colors.Hover).Children(func() {
		ui.Icon(c, icons.GitBranch).Size(logRefIconSize, logRefIconSize).Color(a.colors.Subtle)
		ui.Text(c, branch).FontSize(a.theme.Metrics.FontSizeS).Ellipsis()
	})
}

func (a *App) drawDiscoveryTruncatedBanner(c ui.C, p *project) {
	if !p.nested.truncated {
		return
	}
	lang := a.language()
	text := i18n.SharedFormat(lang, "desktop.nested.discoveryTruncated", map[string]string{
		"maxDirectories": strconv.Itoa(p.nested.maxDirectories),
		"maxDepth":       strconv.Itoa(p.nested.maxDepth),
	})
	ui.Row(c.Part("discoveryTruncated")).FillWidth().Shrink(0).Items(ui.Center).Gap(6).PadSides(4, 8, 2, 8).Children(func() {
		ui.Icon(c, icons.CircleAlert).Size(12, 12).Color(a.colors.Warning).Shrink(0)
		ui.Paragraph(c, text, 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Grow(1).Shrink(1)
	})
}
