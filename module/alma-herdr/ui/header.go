package ui

import (
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// renderHeader draws the bar above the chat: what it shows, the switch between
// the chat and the terminal, and the button that moves the chat to its other
// place. A past conversation can only be read, or taken back into the list.
func (a *App) renderHeader(p theme.Palette, sess core.Session, open bool) {
	narrow := a.narrow()
	left := float32(20)
	if narrow {
		left = 12
	}
	right := float32(10)
	if a.place == PlaceSidebar {
		right = max(right, a.opts.HeaderRoom)
	}
	ui.Row().FillWidth().Height(theme.HeaderHeight).PadSides(0, right, 0, left).Items(ui.Center).Gap(8.125).Background(p.Canvas).Shrink(0).Children(func() {
		if a.shell == nil || narrow {
			a.renderMoveButton(p)
		}
		if open && a.chatWidth >= 300 {
			a.renderBreadcrumb(p, sess, narrow)
		}
		if open && sess.Archived {
			renderArchivedBadge(p, narrow)
		}
		ui.Spacer()
		switch {
		case open && sess.Archived:
			a.renderReopenButton(p, sess)
		case open:
			a.renderViewSwitch(p)
		}
		if a.shell != nil && !narrow {
			a.renderMoveButton(p)
		}
	})
}

// renderBreadcrumb names the conversation, and where there is room its folder
// and branch.
func (a *App) renderBreadcrumb(p theme.Palette, sess core.Session, narrow bool) {
	if narrow {
		renderAgentMark(p, sess.Agent, 13, false)
	}
	ui.Row().Items(ui.Center).Gap(6.5).Shrink(1).MinWidth(0).Children(func() {
		if label := a.workspaceLabel(sess.WorkspaceID); label != "" && !narrow {
			ui.Text(label).FontSize(theme.FontBody).Color(p.MutedForeground).Shrink(0)
			ui.Text("/").FontSize(12).Color(p.MutedForeground.WithAlpha(.5)).Shrink(0)
		}
		ui.Text(sess.DisplayTitle()).FontSize(theme.FontBody).Weight(gfx.WeightMedium).Color(p.Foreground).Ellipsis().Shrink(1).MinWidth(0)
	})
	branch := sess.EffectiveGitBranch()
	if narrow || branch == "" {
		return
	}
	ui.Row().Items(ui.Center).Gap(3.25).MinWidth(48).Shrink(2).Children(func() {
		ui.Icon(iconGitBranch).Size(9.75, 9.75).Color(p.MutedForeground).Shrink(0)
		ui.Text(branch).FontSize(theme.FontMeta).Color(p.MutedForeground).Ellipsis().Shrink(1).MinWidth(0)
	})
}

func renderArchivedBadge(p theme.Palette, narrow bool) {
	text := i18n.T("herdr.archive.readOnlyBadge", "Archived · Read-only")
	if narrow {
		text, _, _ = strings.Cut(text, " · ")
	}
	ui.Row().Height(20).PadX(7).Items(ui.Center).Radius(theme.RadiusPill).Background(p.Muted.WithAlpha(.7)).Border(1, p.Border.WithAlpha(.7)).Shrink(0).Children(func() {
		ui.Text(text).FontSize(theme.FontMeta).Color(p.MutedForeground)
	})
}

func (a *App) renderReopenButton(p theme.Palette, sess core.Session) {
	label := i18n.T("herdr.archive.reopen", "Reopen")
	ui.Key("header-reopen")
	b := ui.ButtonBase(label).Height(24).PadSides(0, 9, 0, 8).Gap(5).Items(ui.Center).Radius(theme.RadiusControl).Border(1, p.Border).
		Hover(ui.Look{}.Background(p.Hover)).Shrink(0)
	b.Children(func() {
		ui.Icon(iconArchiveRestore).Size(12, 12).Color(p.ControlForeground)
		ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(p.Foreground)
	})
	if b.Clicked() {
		a.reopen(sess.ID)
	}
}

// renderMoveButton moves the chat between the editor and the sidebar.
func (a *App) renderMoveButton(p theme.Palette) {
	label, icon := i18n.T("lithe.move.sidebar", "Move chat to the sidebar"), iconPanelRight
	if a.place == PlaceSidebar {
		label, icon = i18n.T("lithe.move.editor", "Move chat to the editor"), iconPanelTop
	}
	ui.Key("move-chat")
	if iconButton(p, label, icon, theme.IconButtonSize, 14).Tooltip(label).Clicked() {
		a.moveChat()
	}
}

// renderViewSwitch draws the two views as segments, with a thumb that slides
// under the one in use.
func (a *App) renderViewSwitch(p theme.Palette) {
	const padX, inset = 8.125, 1.625
	labels := []string{i18n.T("herdr.pane.chat", "Chat"), i18n.T("herdr.pane.screen", "Terminal")}
	tips := []string{i18n.T("herdr.pane.chatTip", "Chat view"), i18n.T("herdr.pane.screenTip", "Terminal view")}
	left, width := float32(0), float32(0)
	for i, label := range labels {
		w := ui.Canvas().TextWidth(label, 12) + 2*padX
		if i == int(a.viewMode) {
			width = w
		} else if i < int(a.viewMode) {
			left += w
		}
	}
	ui.Key("view-switch")
	spring, id := gfx.SpringMotion(280*time.Millisecond, 0), ui.ID()
	left, width = ui.Canvas().Animate(id, 0, left, spring), ui.Canvas().Animate(id, 1, width, spring)
	ui.Row().Items(ui.Center).Pad(inset).Radius(theme.RadiusRow).Background(p.Foreground.WithAlpha(.045)).Shrink(0).Draw(func(d *ui.DrawContext) {
		thumb := gfx.Rect{X: d.Rect.X + inset + left, Y: d.Rect.Y + inset, Width: width, Height: 22}
		if p.Dark {
			d.Canvas.Rounded(thumb, 5, d.Fade(p.Foreground.WithAlpha(.1)))
			return
		}
		edge := gfx.Rect{X: thumb.X - .5, Y: thumb.Y - .5, Width: thumb.Width + 1, Height: thumb.Height + 1}
		d.Canvas.Rounded(edge, 5.5, d.Fade(p.Border))
		d.Canvas.Rounded(thumb, 5, d.Fade(p.Canvas))
	}).Children(func() {
		for i, label := range labels {
			ui.Key("view-" + label)
			b := ui.ButtonBase(label).Tooltip(tips[i]).Height(22).PadX(padX).Radius(5).Center()
			ink := p.MutedForeground
			if i == int(a.viewMode) {
				ink = p.Foreground
			}
			b.Children(func() {
				ui.Text(label).FontSize(12).Color(ink).StateFrom(b).Hover(ui.Look{}.Color(p.Foreground))
			})
			if b.Clicked() {
				a.SetViewMode(ViewMode(i))
			}
		}
	})
}
