package aiwindow

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// rankCards are the two cards under the calendar: the folders that used the most tokens and the
// sessions that cost the most. They stand side by side on a wide page and one over the other under
// it. A card with no rows is left out.
func (w *window) rankCards(c ui.C, o *overviewModel) {
	if !o.ranksOK {
		return
	}
	projects, sessions := len(o.projects) > 0, len(o.sessionRanks) > 0
	if !projects && !sessions {
		return
	}
	if c.AtLeast(ui.Width(breakdownWideWidth)) {
		ui.Row(c).FillWidth().Gap(10).Items(ui.Start).Children(func() {
			if projects {
				w.projectsCard(c.Part("projects"), o, true)
			} else {
				ui.Row(c.Part("noProjects")).Grow(1).Basis(0).MinWidth(0)
			}
			if sessions {
				w.sessionsRankCard(c.Part("sessions"), o, true)
			} else {
				ui.Row(c.Part("noSessions")).Grow(1).Basis(0).MinWidth(0)
			}
		})
		return
	}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		if projects {
			w.projectsCard(c.Part("projects"), o, false)
		}
		if sessions {
			w.sessionsRankCard(c.Part("sessions"), o, false)
		}
	})
}

// rankFrame is the box of a ranking card and its head: the title, how many rows there are in all and
// a help. rows declares the rows under it.
func (w *window) rankFrame(c ui.C, wide bool, title, tip string, total int, rows func()) {
	p := &w.pal
	card := ui.Column(c).Background(p.card).Border(1, p.line).Radius(12).Clip()
	if wide {
		card = card.Grow(1).Basis(0).MinWidth(0)
	} else {
		card = card.FillWidth()
	}
	card.Children(func() {
		ui.Row(c.Part("head")).FillWidth().PadSides(11, 14, 6, 14).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis().Shrink(1).MinWidth(0)
			ui.Text(c, count(uint64(total))).FontSize(11.5).Color(p.faint).Shrink(0)
			w.infoButton(c.Part("tip"), tip)
		})
		rows()
	})
}

// projectsCard is the folders ranked by the tokens they used over the requests the page shows, with
// a bar of the share of each. A click on a folder narrows the page to the requests that ran in it
// (Model.toggleProject), and a second click shows them all again.
func (w *window) projectsCard(c ui.C, o *overviewModel, wide bool) {
	u := &w.model.usage
	grand := u.tokens(o.totals)
	w.rankFrame(c, wide, i18n.Shared(w.lang, "desktop.aiWindow.usage.projectsTitle"),
		i18n.Shared(w.lang, "desktop.aiWindow.usage.projectsTip"), len(o.projects), func() {
			// A row is named by its folder, which the answer is not trusted to list once: a repeated
			// folder is a second row, not a second row of the same name.
			var keys rowkey.Keys
			for i, row := range o.projects[:min(len(o.projects), maxRankRows)] {
				w.rule(c)
				w.projectRow(c.Key(keys.Next("project\x00"+row.Key.Cwd)), i, row, grand, o.priced)
			}
		})
}

// projectRow is one folder of the card: its name and tokens, the cost, a bar of its share and its
// path with the requests it had. The rows of requests that ran in no folder are not clickable: there
// is no folder to narrow to.
func (w *window) projectRow(c ui.C, rank int, s agents.Summary, grand uint64, priced bool) {
	p := &w.pal
	u := &w.model.usage
	cwd := s.Key.Cwd
	used := tokensOf(s, u.excludeCache)
	share := 0.0
	if grand > 0 {
		share = float64(used) / float64(grand)
	}
	name := w.folderName(cwd)
	if cwd == "" {
		name = i18n.Shared(w.lang, "desktop.aiWindow.sessions.noFolder")
	}
	sub := w.callsLine(s.Calls, s.FailedCalls, "")
	if cwd != "" {
		sub = w.homePath(cwd) + " · " + sub
	}
	body := func() {
		ui.Column(c.Part("body")).Grow(1).Shrink(1).MinWidth(0).Gap(5).Children(func() {
			ui.Row(c.Part("line")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, strconv.Itoa(rank+1)).Width(14).Shrink(0).FontSize(11.5).Color(p.faint)
				ui.Text(c, name).FontSize(12.5).Weight(gfx.WeightMedium).Color(p.fg).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				ui.Text(c, compact(used)).FontSize(12.5).Weight(gfx.WeightSemibold).Color(p.fg).Shrink(0)
				if priced {
					cost := "—"
					if hasPrice(s) {
						cost = usd(s.Cost.USD)
					}
					ui.Text(c, cost).Width(50).Shrink(0).FontSize(12).Weight(gfx.WeightMedium).Color(p.green).TextEnd()
				}
			})
			ui.Row(c.Part("shareLine")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Row(c.Part("bar")).Grow(1).Basis(0).MinWidth(0).Children(func() {
					w.shareBar(c.Part("share"), share, p.accent, 4)
				})
				ui.Text(c, percent(share)).Width(34).Shrink(0).FontSize(11.5).Color(p.muted).TextEnd()
			})
			ui.Text(c, sub).FontSize(10.5).Color(p.muted).Ellipsis()
		})
	}
	if cwd == "" {
		ui.Row(c).FillWidth().PadSides(9, 14, 9, 14).Children(body)
		return
	}
	row := ui.ButtonBase(c, name).FillWidth().Shrink(0).PadSides(9, 14, 9, 14).Items(ui.Center).
		Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing()).
		Tooltip(i18n.Shared(w.lang, "desktop.aiWindow.usage.pickHint"))
	if u.projectOpen(cwd) {
		row = row.Background(p.accentSoft)
	}
	row.Children(body)
	if row.Clicked() {
		c.After(func() { w.model.toggleProject(cwd) })
	}
}

// sessionsRankCard is the sessions ranked by what they cost over the requests the page shows, the
// ones with no price after them by their tokens. A click shows a session on the Sessions page
// (Model.showSession).
func (w *window) sessionsRankCard(c ui.C, o *overviewModel, wide bool) {
	w.rankFrame(c, wide, i18n.Shared(w.lang, "desktop.aiWindow.usage.topSessionsTitle"),
		i18n.Shared(w.lang, "desktop.aiWindow.usage.topSessionsTip"), len(o.sessionRanks), func() {
			// A row is named by its agent and session, which two rows of one answer may share.
			var keys rowkey.Keys
			for i, row := range o.sessionRanks[:min(len(o.sessionRanks), maxRankRows)] {
				w.rule(c)
				w.sessionRankRow(c.Key(keys.Next("session\x00"+row.Key.Agent+"\x00"+row.Key.SessionID)), i, row, o)
			}
		})
}

// sessionRankRow is one session of the card: its agent, title, folder and requests, the cost it had
// and its tokens.
func (w *window) sessionRankRow(c ui.C, rank int, s agents.Summary, o *overviewModel) {
	p := &w.pal
	u := &w.model.usage
	ref := sessionRef{s.Key.Agent, s.Key.SessionID}
	session, known := o.titles[ref]
	title := session.Title
	untitled := title == ""
	if untitled {
		title = i18n.Shared(w.lang, "desktop.aiWindow.usage.noPrompt")
	}
	sub := []string{w.agentName(s.Key.Agent)}
	if known && session.Cwd != "" {
		sub = append(sub, w.folderName(session.Cwd))
	}
	sub = append(sub, w.callsLine(s.Calls, s.FailedCalls, ""))
	cost := "—"
	if hasPrice(s) {
		cost = usd(s.Cost.USD)
	}
	tokens := i18n.Shared(w.lang, "desktop.aiWindow.usage.tokensCountOne")
	if n := tokensOf(s, u.excludeCache); n != 1 {
		tokens = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.tokensCount", map[string]string{"count": compact(n)})
	}
	row := ui.ButtonBase(c, title).FillWidth().Shrink(0).PadSides(9, 14, 9, 14).Gap(8).Items(ui.Center).
		Hover(ui.Look{}.Background(p.card2)).Pressed(ui.Look{}.Background(p.pill)).Focus(w.focusRing()).
		Tooltip(i18n.Shared(w.lang, "desktop.aiWindow.usage.topSessionsRowTip"))
	row.Children(func() {
		ui.Text(c, strconv.Itoa(rank+1)).Width(14).Shrink(0).FontSize(11.5).Color(p.faint)
		w.agentIcon(c, s.Key.Agent, 16)
		ui.Column(c.Part("body")).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			color := p.fg
			if untitled {
				color = p.faint
			}
			ui.Text(c, title).FontSize(12.5).Weight(gfx.WeightMedium).Color(color).Ellipsis()
			ui.Text(c, strings.Join(sub, " · ")).FontSize(10.5).Color(p.muted).Ellipsis()
		})
		ui.Column(c.Part("figures")).Shrink(0).Gap(2).Items(ui.End).Children(func() {
			tone := p.green
			if !hasPrice(s) {
				tone = p.faint
			}
			ui.Text(c, cost).FontSize(12.5).Weight(gfx.WeightSemibold).Color(tone)
			ui.Text(c, tokens).FontSize(10.5).Color(p.muted)
		})
	})
	if row.Clicked() {
		cwd := session.Cwd
		c.After(func() { w.model.showSession(ref, cwd) })
	}
}
