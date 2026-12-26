package ui

import (
	"path"
	"regexp"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/catalog"
	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// agentCatalog is what the CLIs offer. It answers at once with what it knows.
type agentCatalog interface {
	Launch(agent, cwd string) catalog.AgentLaunch
	Commands(agent, cwd string) []catalog.SlashCommand
	Mentions(agent, cwd string) []catalog.SlashCommand
}

var _ agentCatalog = (*catalog.Catalog)(nil)

// completion is the panel over the composer: the commands of "/", what "$" and
// "@" name, and the files of the folder.
type completion struct {
	title string
	at    int // the byte of the draft that a pick replaces from
	items []completionItem
}

type completionItem struct {
	icon   gfx.Icon
	label  string
	hint   string
	detail string
	insert string
}

// completionState is where the user is in the panel of one conversation.
type completionState struct {
	text   string // the draft the panel is for
	at     int
	hover  int
	reveal bool   // the row at has to come into view
	closed string // the draft it was closed at
}

var fileQuery = regexp.MustCompile(`(^|\s)@([^\s@]*)$`)

// completion is the panel for the draft, if it has one.
func (a *App) completion(sess core.Session, ps *paneState) (completion, bool) {
	text := ps.draft
	if text != ps.comp.text {
		ps.comp = completionState{text: text, hover: -1, reveal: true, closed: ps.comp.closed}
	}
	if text == "" || sess.External || sess.Archived || ps.comp.closed == text {
		return completion{}, false
	}
	agent, cwd := string(sess.Agent), sessionCwd(sess)
	var c completion
	if query, ok := catalog.SlashQuery(text); ok {
		c.title = i18n.T("chat.commands", "Commands")
		for _, cmd := range catalog.MatchSlashCommands(a.catalog.Commands(agent, cwd), query) {
			c.items = append(c.items, commandItem(cmd, "/", iconTerminal, "/"+cmd.Name+" "))
		}
	} else {
		sigil := catalog.MentionSigil(agent)
		if query, at, ok := catalog.MentionQueryOf(sigil, text); ok {
			c.at, c.title = at, i18n.T("herdr.composer.subagents", "Subagents")
			icon := iconAtSign
			if sigil == "$" {
				c.title, icon = i18n.T("chat.skills.title", "Skills"), iconSparkles
			}
			for _, m := range catalog.MatchMentions(sigil, a.catalog.Mentions(agent, cwd), query) {
				c.items = append(c.items, commandItem(m, sigil, icon, catalog.MentionText(sigil, m.Name)+" "))
			}
		}
		if m := fileQuery.FindStringSubmatchIndex(text); m != nil {
			c.at = m[4] - 1
			if len(c.items) == 0 {
				c.title = i18n.T("lithe.complete.files", "Files")
			}
			for _, f := range matchFiles(a.files.files(cwd, a.wake), text[m[4]:m[5]]) {
				item := completionItem{icon: iconFileText, label: path.Base(f.path), insert: "@" + f.path + " "}
				if f.isDir {
					item.icon, item.insert = iconFolder, "@"+f.path+"/ "
				}
				if dir := path.Dir(f.path); dir != "." {
					item.detail = dir
				}
				c.items = append(c.items, item)
			}
		}
	}
	ps.comp.at = min(max(ps.comp.at, 0), max(len(c.items)-1, 0))
	return c, len(c.items) > 0
}

func commandItem(cmd catalog.SlashCommand, sigil string, icon gfx.Icon, insert string) completionItem {
	return completionItem{
		icon: icon, label: sigil + cmd.Name, detail: cleanSingleLine(cmd.Description), insert: insert,
		hint: strings.TrimSuffix(strings.TrimPrefix(cmd.Hint, "<"), ">"),
	}
}

func sessionCwd(sess core.Session) string {
	if sess.Cwd != "" {
		return sess.Cwd
	}
	return sess.Settings.Cwd
}

// complete puts item i into the draft.
func (ps *paneState) complete(c completion, i int) {
	ps.draft = ps.draft[:c.at] + c.items[i].insert
}

// handleCompletionKey moves through the panel, takes from it or closes it.
func (a *App) handleCompletionKey(sess core.Session, ps *paneState, ev gfx.KeyEvent) gfx.EventResult {
	c, ok := a.completion(sess, ps)
	if !ok || ev.Modifiers != 0 {
		return gfx.EventResult{}
	}
	n := len(c.items)
	switch ev.Key {
	case gfx.KeyUp:
		ps.comp.at, ps.comp.reveal = (ps.comp.at+n-1)%n, true
	case gfx.KeyDown:
		ps.comp.at, ps.comp.reveal = (ps.comp.at+1)%n, true
	case gfx.KeyEscape:
		ps.comp.closed = ps.draft
	case gfx.KeyTab:
		ps.complete(c, ps.comp.at)
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

// renderCompletion draws the panel over the composer, whose card is height high.
func (a *App) renderCompletion(p theme.Palette, sess core.Session, ps *paneState, height float32) {
	c, ok := a.completion(sess, ps)
	if !ok {
		return
	}
	ui.Key("completion")
	ui.Column().Absolute().Left(0).Bottom(height+8).Width(min(320, max(a.chatWidth-24, 200))).
		Radius(theme.RadiusRow).Background(p.Popover).Border(1, p.Border).Shadow(gfx.ShadowMD).Clip().Children(func() {
		ui.Text(c.title).FontSize(theme.FontMeta).Weight(gfx.WeightMedium).Color(p.MutedForeground).PadSides(5, 9.75, 4, 9.75)
		ui.Key("completion-list")
		area := ui.Scroll().FillWidth().MaxHeight(240)
		var on ui.Box
		area.Children(func() {
			ui.Column().FillWidth().PadSides(0, 3.25, 3.25, 3.25).Children(func() {
				hover := -1
				for i, item := range c.items {
					row := a.renderCompletionRow(p, item, i == ps.comp.at)
					if row.StateWithin().Hovered {
						hover = i
					}
					if i == ps.comp.at {
						on = row
					}
					if row.Clicked() {
						ps.complete(c, i)
					}
				}
				if hover != ps.comp.hover {
					if hover >= 0 {
						ps.comp.at = hover
					}
					ps.comp.hover = hover
					ui.Canvas().RequestFrame()
				}
			})
		})
		if ps.comp.reveal && on.Valid() {
			revealIn(area, on, func() { ps.comp.reveal = false })
		}
	})
}

func (a *App) renderCompletionRow(p theme.Palette, item completionItem, on bool) ui.Box {
	ui.Key("complete-" + item.insert)
	row := ui.ButtonBase(item.label).FillWidth().PadSides(4.875, 6.5, 4.875, 6.5).Gap(8).Radius(theme.RadiusControl).Items(ui.Center)
	if on {
		row.Background(p.Foreground.WithAlpha(.1))
	} else {
		row.Hover(ui.Look{}.Background(p.Foreground.WithAlpha(.05)))
	}
	return row.Children(func() {
		ui.Icon(item.icon).Size(14, 14).Color(p.MutedForeground).Shrink(0)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(1.625).Children(func() {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(item.label).FontSize(theme.FontMeta).Mono().Color(p.Foreground.WithAlpha(.85)).Ellipsis().Shrink(1).MinWidth(0)
				if item.hint != "" {
					ui.Text(item.hint).FontSize(theme.FontMeta).Color(p.MutedForeground.WithAlpha(.8)).Ellipsis().Shrink(2).MinWidth(0)
				}
			})
			if item.detail != "" {
				ui.Text(item.detail).FontSize(theme.FontMeta).Color(p.MutedForeground).Ellipsis().FillWidth().MinWidth(0)
			}
		})
	})
}

// revealIn scrolls area so far that row is in view, and calls done.
func revealIn(area, row ui.Box, done func()) {
	state := area.ScrollState()
	area.DrawOver(func(d *ui.DrawContext) {
		done()
		r, view := row.Rect(), d.Rect
		by := float32(0)
		switch {
		case r.Y < view.Y:
			by = r.Y - view.Y - 4
		case r.Y+r.Height > view.Y+view.Height:
			by = r.Y + r.Height - view.Y - view.Height + 4
		default:
			return
		}
		state.ScrollTo(max(0, state.Offset+by))
		d.Canvas.RequestFrame()
	})
}
