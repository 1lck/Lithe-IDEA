package agentchat

import (
	"context"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file is how the History tab tells apart the conversations that came out of another one.
// A subagent's belongs to the session that ran it: it folds under that session's row, closed
// until the user opens it, and is read through Core only then. A fork is a session of its own:
// it stays a row beside the others, with a tag before its title that the session's data does not
// hold.

const (
	// agentSubagentIndent is the inset of a subagent's row from its session's, and of each
	// further level: a subagent another subagent started.
	agentSubagentIndent = 14
	// agentSubagentLevels is the most levels the inset grows by.
	agentSubagentLevels = 3
	// agentSubagentHeight is the height of a subagent's row.
	agentSubagentHeight = 26
	// agentSubagentWeight is the weight of the count that unfolds them.
	agentSubagentWeight = gfx.WeightMedium
)

// agentHistorySubagents is what the tab read of one session's subagents.
type agentHistorySubagents struct {
	// updatedAt is the session's last change when they were read; a later one reads them again.
	updatedAt int64
	loading   bool
	failed    bool
	truncated bool
	rows      []agents.NestedSubagent
}

// showsSubagents reports whether session's subagents are unfolded under its row.
func (h *agentHistory) showsSubagents(session agents.RecordedSession) bool {
	return session.SubagentCount > 0 && h.unfolded[agentSessionKey(session.Agent, session.SessionID)]
}

// toggleSubagents unfolds or folds the subagents of session.
func (h *agentHistory) toggleSubagents(session agents.RecordedSession) {
	key := agentSessionKey(session.Agent, session.SessionID)
	if h.unfolded[key] {
		delete(h.unfolded, key)
	} else {
		if h.unfolded == nil {
			h.unfolded = map[string]bool{}
		}
		h.unfolded[key] = true
	}
	h.rebuildRows()
}

// subagentRowsOf are the rows under the session at index: its subagents, and a row for what the
// list does not hold (still being read, failed, more than Core lists). It notes the session when
// its subagents have to be read.
func (h *agentHistory) subagentRowsOf(index int) []agentHistoryRow {
	session := h.sessions[index]
	if h.searching() || !h.showsSubagents(session) {
		return nil
	}
	read := h.subagents[agentSessionKey(session.Agent, session.SessionID)]
	if read == nil || !read.loading && read.updatedAt != session.UpdatedAtMs {
		h.wantsSubagents = append(h.wantsSubagents, session)
	}
	var rows []agentHistoryRow
	if read != nil {
		for i := range read.rows {
			rows = append(rows, agentHistoryRow{kind: agentRowSubagent, cwd: session.Cwd, session: index, subagent: i})
		}
	}
	if read == nil || read.failed || read.truncated || len(read.rows) == 0 {
		rows = append(rows, agentHistoryRow{kind: agentRowSubagentNote, cwd: session.Cwd, session: index})
	}
	return rows
}

// loadHistorySubagents reads the subagents of the unfolded sessions that need it, off the window
// thread.
func (a *Chat) loadHistorySubagents(p *Project, h *agentHistory) {
	wanted := h.wantsSubagents
	h.wantsSubagents = nil
	kernel := a.agentKernel
	if kernel == nil {
		return
	}
	for _, session := range wanted {
		key := agentSessionKey(session.Agent, session.SessionID)
		read := h.subagents[key]
		if read == nil {
			read = &agentHistorySubagents{}
			if h.subagents == nil {
				h.subagents = map[string]*agentHistorySubagents{}
			}
			h.subagents[key] = read
		}
		if read.loading {
			continue
		}
		read.loading, read.failed, read.updatedAt = true, false, session.UpdatedAtMs
		a.background(p, agentCallTimeout, func(ctx context.Context) func(*Chat) {
			found, err := kernel.Subagents(ctx, session.Agent, session.SessionID)
			return func(a *Chat) {
				// A revoked agent, or a tab that closed, dropped what it was reading.
				if h.subagents[key] != read {
					return
				}
				read.loading = false
				if err != nil {
					read.failed = true
					a.backgroundFailed("agents_subagents", err)
				} else {
					read.rows, read.truncated = agents.NestSubagents(found.Subagents), found.Truncated
				}
				h.rebuildRows()
			}
		})
	}
}

// subagentHit is where a subagent's conversation is: the start of its own file, or its first
// request when the agent keeps it in the session's file. It reports false for one that made no
// request, whose file Core does not name.
func subagentHit(session agents.RecordedSession, subagent agents.Subagent) (agents.SearchHit, bool) {
	if len(subagent.Calls) == 0 || subagent.Calls[0].Path == "" {
		return agents.SearchHit{}, false
	}
	first := subagent.Calls[0]
	hit := agents.SearchHit{
		Agent: session.Agent, PluginID: session.PluginID, AgentID: session.AgentID, SessionID: session.SessionID,
		Path: first.Path, ReadBytes: first.ReadBytes, Generation: first.Generation,
	}
	if first.Path == session.Path {
		hit.Range, hit.AtMs = first.Call.Range, first.Call.StartedAtMs
	}
	return hit, true
}

// openHistorySubagent shows a subagent's conversation where the session's own would show.
func (a agentHistoryView) openHistorySubagent(p *Project, session agents.RecordedSession, subagent agents.Subagent, inEditor bool) {
	hit, ok := subagentHit(session, subagent)
	switch {
	case !ok:
	case inEditor || a.h != &a.agentsView.history:
		a.OpenHit(p, hit)
	default:
		a.openRecordedHit(p, hit)
	}
}

// subagentOf is the subagent a row shows.
func (h *agentHistory) subagentOf(row agentHistoryRow) (agents.RecordedSession, agents.NestedSubagent, bool) {
	session := h.sessions[row.session]
	read := h.subagents[agentSessionKey(session.Agent, session.SessionID)]
	if read == nil || row.subagent >= len(read.rows) {
		return session, agents.NestedSubagent{}, false
	}
	return session, read.rows[row.subagent], true
}

// agentSubagentTitle names a subagent: its title, else its kind.
func agentSubagentTitle(lang i18n.Language, subagent agents.Subagent) string {
	switch {
	case subagent.Title != "":
		return subagent.Title
	case subagent.Kind != "":
		return subagent.Kind
	}
	return i18n.Shared(lang, "desktop.aiWindow.sessions.subagentUntitled")
}

// agentHistorySubagentRow shows a subagent on one line under its session: its title, its kind and
// its age. A click opens its conversation.
func (a agentHistoryView) agentHistorySubagentRow(row ui.ListRow, p *Project, item agentHistoryRow, lang i18n.Language) {
	session, subagent, ok := a.h.subagentOf(item)
	if !ok {
		row.Element.FillWidth().Height(0)
		return
	}
	tokens := a.agentTokens()
	_, opens := subagentHit(session, subagent.Subagent)
	title := agentSubagentTitle(lang, subagent.Subagent)
	inset := float32(9 + agentSubagentIndent*(1+min(subagent.Level, agentSubagentLevels)))
	element := row.Element.FillWidth().Height(agentSubagentHeight).PadSides(0, 9, 0, inset).Gap(6).Items(ui.Center).Radius(agentRadiusMD)
	if opens {
		element = element.Hover(ui.Look{}.Background(tokens.surfaceHover))
	}
	element.Children(func() {
		ui.Icon(icons.CornerDownRight).Size(12, 12).Color(tokens.textMuted).Shrink(0)
		ui.Text(title).FontSize(11.5).Color(tokens.textSecondary).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		if subagent.Kind != "" && subagent.Kind != title {
			ui.Text(subagent.Kind).FontSize(10.5).Color(tokens.textMuted).Shrink(0)
		}
		if at := max(subagent.UpdatedAtMs, subagent.StartedAtMs); at > 0 {
			ui.Text(agentRelativeTime(lang, time.Now(), time.UnixMilli(at))).FontSize(10.5).Color(tokens.textMuted).Shrink(0)
		}
	})
	if !opens {
		return
	}
	ui.ContextMenu(row.Element, func(menu *ui.MenuItems) {
		if menu.Item(i18n.Shared(lang, "desktop.agents.history.openRecord")).Icon(icons.Eye).Clicked() {
			ui.After(func() { a.openHistorySubagent(p, session, subagent.Subagent, false) })
		}
		if menu.Item(i18n.Shared(lang, "desktop.agents.history.openInEditor")).Icon(icons.ArrowUpRight).Clicked() {
			ui.After(func() { a.openHistorySubagent(p, session, subagent.Subagent, true) })
		}
	})
	if row.Element.Clicked() {
		ui.After(func() { a.openHistorySubagent(p, session, subagent.Subagent, false) })
	}
}

// agentHistorySubagentNoteRow says why the subagents above it are not all of the session's: they
// are being read, could not be (a click tries again), or are more than Core lists.
func (a agentHistoryView) agentHistorySubagentNoteRow(row ui.ListRow, item agentHistoryRow, lang i18n.Language) {
	h, session := a.h, a.h.sessions[item.session]
	key := agentSessionKey(session.Agent, session.SessionID)
	read := h.subagents[key]
	text, color := i18n.Shared(lang, "desktop.agents.history.loading"), a.agentTokens().textMuted
	switch {
	case read == nil || read.loading:
	case read.failed:
		text, color = i18n.Shared(lang, "desktop.agents.history.subagentsFailed"), a.colors.Warning
	case read.truncated:
		text = i18n.Shared(lang, "desktop.aiWindow.sessions.subagentsTruncated")
	default:
		text = i18n.Shared(lang, "desktop.agents.history.subagentsNone")
	}
	row.Element.FillWidth().Height(agentSubagentHeight).PadSides(0, 9, 0, 9+agentSubagentIndent).Items(ui.Center).Children(func() {
		ui.Text(text).FontSize(11).Color(color).Ellipsis().Shrink(1).MinWidth(0)
	})
	if read != nil && read.failed && row.Element.Clicked() {
		ui.After(func() { a.retryHistorySubagents(key) })
	}
}

// retryHistorySubagents reads a session's subagents again after a failure.
func (a agentHistoryView) retryHistorySubagents(key string) {
	delete(a.h.subagents, key)
	a.h.rebuildRows()
}

// agentHistorySubagentToggle is the count of a session's subagents, which folds and unfolds them.
// It reports a click, which is not one on the session's row.
func (a agentHistoryView) agentHistorySubagentToggle(session agents.RecordedSession, lang i18n.Language) bool {
	const size, icon, gap, pad = 10.5, 9, 2, 4
	tokens := a.agentTokens()
	label := agentCount(lang, agentCountSubagents, session.SubagentCount)
	chevron, tip := icons.ChevronRight, i18n.Shared(lang, "desktop.agents.history.subagentsShow")
	if a.h.showsSubagents(session) {
		chevron, tip = icons.ChevronDown, i18n.Shared(lang, "desktop.agents.history.subagentsHide")
	}
	width := ui.Canvas().TextWidthWeight(label, size, agentSubagentWeight) + icon + gap + 2*pad + 1
	ui.Key("subagents")
	button := ui.ButtonBase(label).Width(width).Height(18).Shrink(0).PadX(pad).Gap(gap).Radius(agentRadiusXS).
		Background(tokens.surface2).Items(ui.Center).Tooltip(tip).Hover(ui.Look{}.Background(tokens.surfaceHover))
	button.Children(func() {
		ui.Icon(chevron).Size(icon, icon).Color(tokens.accentText).Shrink(0)
		ui.Text(label).FontSize(size).Weight(agentSubagentWeight).Color(tokens.accentText).Shrink(0)
	})
	if !button.Clicked() {
		return false
	}
	ui.After(func() { a.h.toggleSubagents(session) })
	return true
}

// forgetSubagents drops what was read of the subagents of agents the user no longer lets Lithe
// read.
func (h *agentHistory) forgetSubagents(readable []string) {
	h.wantsSubagents = nil
	for _, session := range h.sessions {
		if !slices.Contains(readable, session.Agent) {
			key := agentSessionKey(session.Agent, session.SessionID)
			delete(h.subagents, key)
			delete(h.unfolded, key)
		}
	}
}
