package workbench

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file reads recorded sessions page by page through Core, which hands the agent's plugin
// only whole lines of the session file. Each page folds into a conversation's transcript the way
// live events do in Rust Core, so a recorded turn shows with the rows of a live one: the
// History tab's session viewer is an ended conversation of recorded turns, and a resumed
// conversation shows its record before its live turns. What it shows lives in memory only and is
// never logged.

// agentRecord is the paging state of one recorded session folded into conversation.
type agentRecord struct {
	view                                            agents.RecordView
	agent, pluginID, agentID, sessionID, title, cwd string
	path                                            string
	// continuing is set while the viewer's message resumes the session it will be sent to; the
	// message stays in the field until the conversation takes it (agents_resume.go).
	continuing bool
	// warmed is set once the viewer's field took focus and resumed the session in the background,
	// so its settings can be read and changed before anything is sent; warming while that start
	// runs (warmRecord).
	warmed, warming bool
	// size is how much of the file the cache had read when the session was listed, and
	// generation which version of the file that was; Core refuses a page of another version.
	size       uint64
	generation int64
	// start is where the viewer opened: the file's end, or a search hit's line.
	start uint64
	// low and next are the cursors before the first and after the last page folded.
	low, next uint64
	// whole is the listed session of a viewer opened at a search hit, which View from the Start
	// opens; hit is the hit while its session is being listed.
	whole *agents.RecordedSession
	hit   *agents.SearchHit
	// seek is the search hit a running conversation scrolls to once the pages folded reach it
	// (seekRecordHit).
	seek *agents.SearchHit
	// conversation is the conversation the pages fold into; viewer says it is the History tab's
	// session viewer rather than a resumed conversation.
	conversation *agentConversation
	viewer       bool
	// read says a page was folded; loading that a read runs, before in which direction.
	loading, before, read bool
	changed, tooLong      bool
	failure               string
	// serial numbers the reads, so a reply to a replaced read is dropped.
	serial uint64
	// keep is the serial of the entry that was first before an earlier page was folded in front
	// of it; keepPending asks the next paint to scroll it back to the top of the list.
	keep        uint64
	keepPending bool
	// earlierShown and laterShown say the last paint showed the row before the earliest page or
	// after the last one: scrolling to either edge reads the next page there, as a chat does.
	earlierShown, laterShown bool
	// atTop counts the paints in a row that showed the top edge: a list opening at its end
	// lays out its first rows on the paint before it settles there.
	atTop int
}

func newAgentRecord(session agents.RecordedSession) *agentRecord {
	return &agentRecord{agent: session.Agent, pluginID: session.PluginID, agentID: session.AgentID,
		sessionID: session.SessionID, title: session.Title, cwd: session.Cwd, path: session.Path,
		size: session.ReadBytes, generation: session.Generation}
}

// recordViewer makes record the History tab's viewer: an ended conversation of the record's
// agent whose transcript holds only recorded turns.
func (a *App) recordViewer(record *agentRecord) *agentRecord {
	var agent agents.CatalogAgent
	for _, each := range a.agentsView.catalog {
		if each.Key() == record.agent {
			agent = each
			break
		}
	}
	transcript := agents.NewTranscript("", record.pluginID, record.agentID)
	transcript.AgentSessionID = record.sessionID
	transcript.Exit = &agents.Exit{Reason: "recorded"}
	record.conversation = &agentConversation{agent: agent, transcript: transcript, resumed: true, title: record.title, history: record}
	record.viewer = true
	return record
}

// openHistoryInEditor opens a recorded session directly as a first-class dormant conversation
// in an editor tab without starting its CLI until the user sends a prompt. If a live or dormant
// conversation for the same session is already open in the window, it focuses that tab instead.
func (a *App) openHistoryInEditor(p *project, session agents.RecordedSession) {
	if p == nil {
		return
	}
	if existing := a.findSessionConversation(session.PluginID, session.AgentID, session.SessionID); existing != nil {
		existing.historyOpen, existing.historyPanel = false, nil
		a.openAgentTab(p, existing)
		return
	}
	a.performed("agents.history.view", surfaceButton)
	record := a.recordViewer(newAgentRecord(session))
	record.start, record.low, record.next = record.size, record.size, record.size
	a.attachDormantConversation(p, record.conversation)
	a.loadRecordPage(p, record, true)
}

// openHistoryHitInEditor opens the recorded session of a search hit in an editor tab at the
// matched span, keeping the user inside the editor area instead of switching back to the sidebar.
// A session has one tab: a conversation the window already has for it, running or not, is shown
// at the match instead of a second tab opening.
func (a *App) openHistoryHitInEditor(p *project, hit agents.SearchHit) {
	if a.agentKernel == nil || p == nil {
		return
	}
	a.performed("agents.history.viewHit", surfaceButton)
	existing := a.findSessionConversation(hit.PluginID, hit.AgentID, hit.SessionID)
	if existing == nil {
		record := a.recordViewer(a.hitRecord(hit))
		a.attachDormantConversation(p, record.conversation)
		a.readHitRecord(p, record)
		return
	}
	existing.historyOpen, existing.historyPanel = false, nil
	a.openAgentTab(p, existing)
	if existing.isDormantHistory() && !existing.continuing {
		// A reader not resumed yet reads again from the match, as a tab opened at it does; what
		// was typed and attached under it stays.
		record := a.hitRecord(hit)
		record.viewer, record.conversation = true, existing
		if old := existing.history; old != nil {
			a.releaseRecordView(old)
			record.title, record.cwd = old.title, old.cwd
			record.warmed, record.warming = old.warmed, old.warming
		}
		existing.history = record
		existing.transcript = agents.NewTranscript("", hit.PluginID, hit.AgentID)
		existing.transcript.AgentSessionID = hit.SessionID
		existing.transcript.Exit = &agents.Exit{Reason: "recorded"}
		existing.list = ui.ListState{}
		a.readHitRecord(p, record)
		return
	}
	a.seekRecordHit(p, existing, hit)
}

// hitRecord is the record of a search hit's session, read from the hit on.
func (a *App) hitRecord(hit agents.SearchHit) *agentRecord {
	return &agentRecord{
		agent: hit.Agent, pluginID: hit.PluginID, agentID: hit.AgentID, sessionID: hit.SessionID,
		path: hit.Path, size: max(hit.ReadBytes, hit.Range.End), generation: hit.Generation,
		start: hit.Range.Start, low: hit.Range.Start, next: hit.Range.Start, hit: &hit,
	}
}

// readHitRecord reads the first page of a record opened at a search hit, and lists its session
// for its title and for View from the Start when the hit is in the session's own file.
func (a *App) readHitRecord(p *project, record *agentRecord) {
	kernel, hit := a.agentKernel, *record.hit
	record.loading = true
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		sessions, err := kernel.List(ctx, agents.ListQuery{Agents: []string{hit.Agent}, SessionID: hit.SessionID, Limit: 1, Titles: true})
		return func(a *App) {
			if !a.recordOpen(record) {
				return
			}
			record.loading = false
			defer a.loadRecordPage(p, record, false)
			if err != nil || len(sessions) == 0 {
				return
			}
			whole := sessions[0]
			record.title, record.cwd = whole.Title, whole.Cwd
			record.conversation.title = whole.Title
			if whole.Path == hit.Path {
				record.whole = &whole
			}
		}
	})
}

// seekRecordHit scrolls a conversation that runs, or is being resumed, to the message a search
// hit matched. Its record is folded in front of its live turns from the end backwards, so the
// pages down to the match are read first (applyRecordPage goes on with the seek). A match in
// another file of the session (a subagent's), in a version of the file the conversation did not
// read, or after the part read before the session was resumed has no recorded turn here to
// scroll to: the conversation is shown as it is.
func (a *App) seekRecordHit(p *project, conversation *agentConversation, hit agents.SearchHit) {
	record := conversation.history
	if record == nil || hit.AtMs <= 0 || record.path != hit.Path || record.generation != hit.Generation || hit.Range.Start >= record.size {
		return
	}
	record.seek = &hit
	a.continueRecordSeek(p, record)
}

// continueRecordSeek scrolls to the match the record seeks once the pages folded reach it, and
// reads the page before them until then. The seek ends where the record cannot read on.
func (a *App) continueRecordSeek(p *project, record *agentRecord) {
	hit := record.seek
	if hit == nil || record.loading {
		return
	}
	if record.read && record.low <= hit.Range.Start {
		record.seek = nil
		for _, entry := range record.conversation.transcript.Entries {
			if agents.RecordedTurn(entry.Turn) && entry.AtMs >= hit.AtMs {
				record.keep, record.keepPending = entry.Serial, true
				return
			}
		}
		return
	}
	if record.failure != "" || record.changed || record.tooLong || !record.recordHasEarlier() || !record.recordRoom() {
		record.seek = nil
		return
	}
	a.loadRecordPage(p, record, true)
	if !record.loading {
		record.seek = nil
	}
}

// attachDormantConversation registers a dormant recorded conversation in the window and opens
// an editor tab for it.
func (a *App) attachDormantConversation(p *project, conversation *agentConversation) {
	v := &a.agentsView
	v.conversations = append(v.conversations, conversation)
	a.trimConversations(p, conversation)
	a.selectConversation(conversation)
	a.openAgentTab(p, conversation)
}

// openRecordedSession shows a recorded session from its end, as its conversation was left.
func (a *App) openRecordedSession(p *project, session agents.RecordedSession) {
	a.performed("agents.history.view", surfaceButton)
	record := a.recordViewer(newAgentRecord(session))
	record.start, record.low, record.next = record.size, record.size, record.size
	a.closeRecord()
	a.agentsView.history.record = record
	a.loadRecordPage(p, record, true)
}

// openRecordedHit shows the session of a search hit from the hit on. The hit carries how much of
// its file the cache had read and which version of the file that was; the session is listed for
// its title and for View from the Start when the hit is in the session's own file.
func (a *App) openRecordedHit(p *project, hit agents.SearchHit) {
	if a.agentKernel == nil || p == nil {
		return
	}
	a.performed("agents.history.viewHit", surfaceButton)
	record := a.recordViewer(a.hitRecord(hit))
	a.closeRecord()
	a.agentsView.history.record = record
	a.readHitRecord(p, record)
}

// viewRecordFromStart reads the session a search hit opened from its start.
func (a *App) viewRecordFromStart(p *project, record *agentRecord) {
	if record.whole == nil {
		return
	}
	a.performed("agents.history.view", surfaceButton)
	a.releaseRecordView(record)
	whole := a.recordViewer(newAgentRecord(*record.whole))
	// The reader changes, not the session: what was typed and attached under it stays in the field.
	whole.conversation.prompt = record.conversation.prompt
	whole.conversation.attachments = slices.Clone(record.conversation.attachments)
	whole.conversation.references = slices.Clone(record.conversation.references)
	whole.conversation.composer.mentions = slices.Clone(record.conversation.composer.mentions)
	whole.continuing = record.continuing
	whole.warmed, whole.warming = record.warmed, record.warming
	if a.agentsView.history.record == record {
		a.agentsView.history.record = whole
	} else if record.conversation != nil {
		// When opened as an editor tab conversation, replace its transcript and record in place.
		conv := record.conversation
		whole.conversation = conv
		conv.history = whole
		conv.transcript = agents.NewTranscript("", record.pluginID, record.agentID)
		conv.transcript.AgentSessionID = record.sessionID
		conv.transcript.Exit = &agents.Exit{Reason: "recorded"}
		conv.list = ui.ListState{}
	}
	a.loadRecordPage(p, whole, false)
}

// closeRecord goes back to the History tab's list.
func (a *App) closeRecord() {
	a.releaseRecordView(a.agentsView.history.record)
	a.agentsView.history.record = nil
}

func (a *App) releaseRecordView(r *agentRecord) {
	if r != nil && r.conversation != nil {
		a.dismissAgentComposer(r.conversation)
		if r.conversation.models.cancel != nil {
			r.conversation.models.cancel()
			r.conversation.models.cancel = nil
		}
		for _, md := range r.conversation.markdown {
			md.cancelUserLinks()
		}
	}
	if r != nil && r.viewer && a.agentKernel != nil {
		kernel := a.agentKernel
		a.background(nil, agentCallTimeout, func(ctx context.Context) func(*App) {
			if err := r.view.Close(ctx, kernel); err != nil {
				a.backgroundFailedIn(ctx, "agents_close", err)
			}
			return nil
		})
	}
}

// recordHasEarlier reports whether the record has messages before the first page folded that
// the conversation can show.
func (record *agentRecord) recordHasEarlier() bool {
	return record.low > 0 && !record.changed && !record.tooLong
}

// recordHasLater reports whether the record has messages after the last page folded.
func (record *agentRecord) recordHasLater() bool {
	return record.viewer && record.next < record.size && !record.changed && !record.tooLong
}

// recordRoom reports whether the conversation can show another page of its record. The viewer
// always can: a full viewer starts again from the page it reads.
func (record *agentRecord) recordRoom() bool {
	t := record.conversation.transcript
	return record.viewer || (t.Dropped == 0 && t.Room)
}

// loadRecordPage asks Core for the page before the first or after the last page folded. A
// failure waits for Retry; the serial drops a reply to a closed or replaced read.
func (a *App) loadRecordPage(p *project, record *agentRecord, before bool) {
	kernel := a.agentKernel
	if kernel == nil || p == nil || record.conversation.continuing || record.loading || record.changed || record.tooLong || !record.recordRoom() {
		return
	}
	if !record.viewer && record.path == "" {
		a.retryRecordMetadata(p, record)
		return
	}
	cursor := record.next
	if before {
		cursor = record.low
	}
	if before && cursor == 0 || !before && cursor >= record.size {
		return
	}
	record.loading, record.failure, record.before = true, "", before
	record.serial++
	serial := record.serial
	conversation := record.conversation
	conversation.recordTicket++
	ticket, id, revision := conversation.recordTicket, conversation.transcript.Session, conversation.transcript.Revision
	viewer, cwd := record.viewer, agentFileDir(p, conversation)
	agent, path, size, generation := record.agent, record.path, record.size, record.generation
	service := a.plugins
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		var page agents.RecordPage
		var err error
		if viewer {
			id, err = record.view.Open(ctx, kernel, agent, cwd)
		}
		if err == nil {
			page, err = kernel.ReadRecordPage(ctx, agent, path, size, generation, cursor, before, id, ticket, revision)
			if isAgentBackendUnavailable(err) && service != nil {
				if ensureErr := ensureAgentBackendByKey(ctx, asAgentBackendEnsurer(service), agent); ensureErr == nil {
					page, err = kernel.ReadRecordPage(ctx, agent, path, size, generation, cursor, before, id, ticket, revision)
				} else {
					err = ensureErr
				}
			}
		}
		return func(a *App) {
			if !a.recordOpen(record) || record.serial != serial {
				return
			}
			a.applyRecordPage(record, page, before, err)
		}
	})
}

func (a *App) recordOpen(record *agentRecord) bool {
	if a.agentsView.history.record == record {
		return true
	}
	return slices.ContainsFunc(a.agentsView.conversations, func(c *agentConversation) bool { return c.history == record })
}

// applyRecordPage folds a page into the record's conversation: an earlier page in front of what
// it shows, keeping the entry that was first at the top of the list, a later one after it.
func (a *App) applyRecordPage(record *agentRecord, page agents.RecordPage, before bool, err error) {
	record.loading = false
	if err != nil {
		a.backgroundFailed("agents_record", err)
		record.failure = a.agentFailure(err)
		return
	}
	record.changed, record.tooLong = page.Changed, page.TooLong
	if page.Changed || page.TooLong {
		return
	}
	if page.End <= page.Start {
		// An empty snapshot is a successful read; an empty page short of an edge means the
		// line there could not be read.
		if before {
			record.tooLong = record.low > 0
		} else {
			record.tooLong = record.next < record.size
		}
		record.read = true
		return
	}
	conversation := record.conversation
	t := conversation.transcript
	if record.viewer && (page.Restarted) {
		// The viewer holds a bounded part of the session: it starts again from this page,
		// which can read on in either direction.
		fresh := agents.NewTranscript("", t.PluginID, t.AgentID)
		fresh.AgentSessionID, fresh.Exit = t.AgentSessionID, t.Exit
		conversation.transcript = fresh
		t = fresh
		record.low, record.next = page.Start, page.End
		record.read = false
		conversation.list = ui.ListState{}
	}
	if !record.read && record.viewer {
		// The list laid out only its loading row; the first page opens it afresh, at its end
		// or at the search hit.
		conversation.list = ui.ListState{}
		if record.start == record.size {
			conversation.list.ScrollToEnd()
		}
	}
	if before {
		if record.read && len(t.Entries) > 0 {
			record.keep, record.keepPending = t.Entries[0].Serial, true
		}

		record.low = page.Start
		if !record.read {
			record.next = page.End
		}
	} else {

		record.next = page.End
		if !record.read {
			record.low = page.Start
		}
	}
	if page.Projection != nil {
		t.Install(*page.Projection)
		if record.viewer {
			t.Exit = &agents.Exit{Reason: "recorded"}
		}
	}
	record.read = true
	conversation.timeRecordedTurns()
	a.continueRecordSeek(a.project, record)
}

// timeRecordedTurns notes when each recorded turn started and ended from the times its messages
// were written, so its worked line says how long it took as a live turn's does.
func (conversation *agentConversation) timeRecordedTurns() {
	for _, entry := range conversation.transcript.Entries {
		if !agents.RecordedTurn(entry.Turn) || entry.AtMs <= 0 {
			continue
		}
		if conversation.turnTimes == nil {
			conversation.turnTimes = map[uint64]agentTurnTime{}
		}
		at := time.UnixMilli(entry.AtMs)
		times := conversation.turnTimes[entry.Turn]
		if times.started.IsZero() || at.Before(times.started) {
			times.started = at
		}
		if at.After(times.ended) {
			times.ended = at
		}
		conversation.turnTimes[entry.Turn] = times
	}
}

// keepRecordRow scrolls the row of the entry that was first before an earlier page came in back
// to the top of the list, so reading on upward does not jump.
func (conversation *agentConversation) keepRecordRow(list *ui.ListState) {
	record := conversation.history
	if record == nil || !record.keepPending {
		return
	}
	record.keepPending = false
	entries := conversation.transcript.Entries
	at := slices.IndexFunc(entries, func(entry agents.Entry) bool { return entry.Serial == record.keep })
	if at < 0 {
		return
	}
	for i, row := range conversation.rows {
		switch row.kind {
		case agentRowRecordBefore, agentRowRecordAfter, agentRowGap, agentRowWorking, agentRowActions:
			continue
		case agentRowWorked:
			if row.from <= at && at < row.from+row.count && conversation.folded[row.turn] {
				list.ScrollTo(i, ui.ListStart)
				return
			}
			continue
		}
		if row.entry == at {
			list.ScrollTo(i, ui.ListStart)
			return
		}
	}
}

// endAgentRecordFrame reads the next page at the edge the paint showed of the viewer or of the
// conversation shown: the earlier one first, which keeps the row that was first in its place.
func (a *App) endAgentRecordFrame() {
	p := a.project
	if p == nil {
		return
	}
	a.closeAbandonedWarmup(p)
	records := []*agentRecord{a.agentsView.history.record}
	for _, conversation := range a.agentsView.conversations {
		records = append(records, conversation.history)
	}
	for _, record := range records {
		if record == nil || !record.earlierShown && !record.laterShown {
			continue
		}
		// The paint declares the edge rows it lays out; only one the list shows after laying out,
		// not one on the first paint before it follows the end, reads a page.
		first, last := record.conversation.list.Visible()
		rows := len(record.conversation.rows)
		if record.earlierShown && first == 0 {
			record.atTop++
		} else {
			record.atTop = 0
		}
		earlier := record.atTop >= 2
		later := record.laterShown && last == rows-1
		record.earlierShown, record.laterShown = false, false
		if !earlier && !later {
			continue
		}
		if record.loading || record.failure != "" || record.changed || record.tooLong {
			continue
		}
		if earlier && record.recordHasEarlier() && record.recordRoom() {
			a.loadRecordPage(p, record, true)
		} else if !earlier && record.viewer && record.recordHasLater() {
			a.loadRecordPage(p, record, false)
		}
	}
}

// agentRecordPanel declares the session viewer: its header with the way back, the session's
// title and, for an agent that can resume it, the button that goes on with it in an editor tab;
// then the session's turns as a conversation shows them.
func (a *App) agentRecordPanel(p *project, record *agentRecord) {
	lang := a.language()
	conversation := record.conversation
	column := a.agentDropArea(ui.Column().Fill(), conversation)
	column.Children(func() {
		ui.Part("banner")
		a.agentRecordBanner(p, record, lang)
		conversation.pruneSelections()
		conversation.layRows()
		if conversation.list.Key == nil {
			conversation.list.Key = conversation.rowKey
		}
		ui.Part("frame")
		ui.Container().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			layout := min(agentLayoutAt(), agentLayoutTab)
			ui.Row().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
				navigates := len(conversation.prompts) >= 2
				if navigates && layout == agentLayoutNarrow {
					ui.Part("navigator")
					a.agentPromptNavigator(conversation, false)
				}
				ui.Part("transcript")
				a.agentTranscriptView(p, conversation, layout)
				if navigates && layout != agentLayoutNarrow {
					ui.Part("navigator")
					a.agentPromptNavigator(conversation, true)
				}
			})
			a.agentRecordComposer(p, record)
		})
	})
}

func (a *App) agentRecordBanner(p *project, record *agentRecord, lang i18n.Language) {
	t := a.agentTokens()
	ui.Column().FillWidth().Height(37).Shrink(0).Background(t.elevated).Children(func() {
		ui.Row().FillWidth().Height(36).PadSides(7, 12, 7, 12).Gap(8).Items(ui.Center).Justify(ui.Between).Children(func() {
			conversation := record.conversation
			backText := i18n.Shared(lang, "desktop.agents.record.bannerBack")
			ui.Part("back")
			back := ui.ButtonBase(backText).Height(22).Shrink(0).PadSides(0, 7, 0, 2).Gap(4).Radius(agentRadiusXS).Items(ui.Center).
				Color(t.textSecondary).Hover(ui.Look{}.Background(t.surfaceHover).Color(t.textPrimary))
			back.Children(func() {
				ui.Text(backText).FontSize(11).Weight(gfx.WeightMedium).Color(t.textSecondary).StateFrom(back).Hover(ui.Look{}.Color(t.textPrimary))
			})
			if back.Clicked() {
				ui.After(func() {
					if conversation.tab != 0 {
						conversation.historyOpen = true
						a.wantAgentHistory(p)
						return
					}
					a.closeRecord()
				})
			}
			status := i18n.Shared(lang, "desktop.agents.record.readOnlyPreview")
			if record.warming {
				status = i18n.Shared(lang, "desktop.agents.record.warmingBanner")
			}
			ui.Part("status")
			statusPill := ui.Row().Height(20).PadX(7).Gap(4).Radius(99).Background(t.accentSoft).Shrink(1).MinWidth(0).
				Hit(func() gfx.ID {
					ui.Part("status-hit")
					return ui.ID()
				}(), status).Tooltip(status).Items(ui.Center)
			statusPill.Children(func() {
				ui.Text(status).FontSize(10.5).Weight(gfx.WeightMedium).Color(t.accentText).Ellipsis().Shrink(1).MinWidth(0)
			})
			if conversation.tab != 0 {
				ui.Part("open-placeholder")
				ui.Row().Width(0)
			} else {
				openText := i18n.Shared(lang, "desktop.agents.record.openTab")
				ui.Part("open")
				open := ui.ButtonBase(i18n.Shared(lang, "desktop.agents.openInEditor")).Height(22).Shrink(0).PadX(7).Gap(4).Radius(agentRadiusXS).
					Items(ui.Center).Disabled(record.continuing || !a.canResume(record.pluginID, record.agentID)).Color(t.textSecondary).
					Hover(ui.Look{}.Background(t.surfaceHover).Color(t.textPrimary))
				open.Children(func() {
					ui.Icon(icons.ArrowUpRight).Size(10, 10).Color(t.textSecondary).StateFrom(open).Hover(ui.Look{}.Color(t.textPrimary)).Shrink(0)
					ui.Text(openText).FontSize(11).Weight(gfx.WeightMedium).Color(t.textSecondary).StateFrom(open).Hover(ui.Look{}.Color(t.textPrimary))
				})
				if open.Clicked() {
					ui.After(func() { a.openRecordInEditor(p, record) })
				}
			}
		})
		ui.Divider().Color(t.borderSubtle)
	})
}

// agentRecordComposer declares the field under a recorded session: what is typed or attached
// there is the session's next turn, sent by resuming the session (continueRecord). Focusing the
// field resumes the session in the background (warmRecord), and once it runs the settings it
// reports show as the chat's pills, which change the session the message goes to. An agent that
// cannot start a conversation now says so in its place.
func (a *App) agentRecordComposer(p *project, record *agentRecord) {
	lang := a.language()
	conversation := record.conversation
	a.prepareAgentAttachments(conversation)
	live := a.resumedConversation(record.pluginID, record.agentID, record.sessionID)
	if live == nil && !record.warming && !a.canResume(record.pluginID, record.agentID) {
		// The caller names this region; a text takes no name, so a column carries it.
		ui.Part("composer")
		ui.Column().FillWidth().Shrink(0).PadSides(10, 12, 12, 12).Children(func() {
			ui.Wrap(i18n.Shared(lang, "desktop.agents.record.cannotContinue")).FontSize(a.theme.Metrics.FontSizeS).
				Color(a.colors.Subtle).FillWidth().TextCenter()
		})
		return
	}
	tokens := a.agentTokens()
	ready := (strings.TrimSpace(conversation.prompt) != "" || len(conversation.attachments) > 0) && !record.continuing && conversation.pasting == 0 && len(conversation.composer.pendingFiles) == 0
	wide := agentLayoutAt() != agentLayoutNarrow
	settingsConv := live
	if settingsConv == nil || !agentDockHasSettings(settingsConv.transcript) {
		if agentDockHasSettings(conversation.transcript) {
			settingsConv = conversation
		} else {
			settingsConv = nil
		}
	}
	metersConv := live
	if metersConv == nil || !agentShowsMeters(metersConv.transcript, wide) {
		metersConv = conversation
	}
	ui.Part("composer")
	ui.Column().FillWidth().Shrink(0).PadSides(6, 12, 0, 12).Children(func() {
		shell := ui.Column().FillWidth().Radius(agentPromptCardRadius).Border(1, tokens.borderStrong).
			Background(tokens.elevated).Pad(0).Clip()
		if conversation.drop.Over() {
			shell = shell.Border(1, tokens.accent).Ring(2, tokens.accentSoft)
		}
		var field ui.Box
		shell.Children(func() {
			if a.agentHasImages(conversation.attachments) {
				ui.Column().FillWidth().PadSides(8, 11, 0, 11).Children(func() {
					var remove func(string)
					if !record.continuing {
						remove = conversation.detach
					}
					a.agentAttachments(p, conversation.attachments, remove)
				})
			}
			ui.Key("prompt")
			field = ui.TextArea(&conversation.prompt, i18n.Shared(lang, "desktop.agents.promptLabel"),
				i18n.SharedFormat(lang, "desktop.agents.dock2.dormantPlaceholder", map[string]string{
					"send": shortcuts.Keycaps(agentSendChord),
				})).
				ReadOnly(record.continuing).FillWidth().AutoGrow(7).MaxHeight(156).PadSides(9, 11, 6, 11).FontSize(13).Color(tokens.textPrimary).
				Border(0, gfx.Color{}).Background(gfx.Color{}).Shadow(gfx.ShadowNone).
				OnPaste(func(text string) bool {
					if record.continuing {
						return false
					}
					return a.pasteIntoPrompt(conversation, text)
				})
			if field.State().Focused && live == nil && !record.warmed {
				ui.After(func() { a.warmRecord(p, record) })
			}
			if field.Shortcut(ui.Primary, "enter") && ready {
				ui.After(func() { a.continueRecord(p, record) })
			}
			if record.continuing {
				ui.Part("status")
				ui.Row().FillWidth().PadSides(0, 11, 4, 11).Gap(6).Items(ui.Center).Children(func() {
					ui.Spinner().Size(10, 10)
					ui.Text(i18n.Shared(lang, "desktop.agents.record.continuing")).FontSize(agentMetaFontSize).Color(tokens.textMuted).
						Ellipsis().Shrink(1).MinWidth(0)
				})
			}
			ui.Row().FillWidth().PadSides(4, 8, 7, 8).Gap(6).Items(ui.Center).Children(func() {
				ui.Row().Shrink(1).MinWidth(0).Gap(4).Items(ui.Center).Children(func() {
					if !record.continuing {
						ui.Part("attach")
						a.agentAttachButton(conversation)
					}
					switch {
					case settingsConv != nil:
						width := ui.State[float32]("composer-width")
						shell.Draw(func(draw *ui.DrawContext) { *width = draw.Rect.Width })
						a.agentSettingsPills(p, settingsConv, wide, *width)
					case !record.continuing:
						if record.warming {
							ui.Spinner().Size(12, 12)
						}
						ui.Text(a.agentDisplayName(record.agent)).FontSize(agentMetaFontSize).Color(tokens.textMuted).
							Ellipsis().Shrink(1).MinWidth(0)
					}
				})
				ui.Spacer()
				ui.Row().Shrink(0).Gap(4).Items(ui.Center).Children(func() {
					if agentShowsMeters(metersConv.transcript, wide) {
						ui.Part("meters")
						a.agentMeters(metersConv, wide)
					}
					ui.Key("send")
					if a.agentRoundButton(i18n.Shared(lang, "desktop.agents.send"), icons.AgentSend, !ready) {
						ui.After(func() { a.continueRecord(p, record) })
					}
				})
			})
		})
		a.agentInlinePrompt(field, conversation, tokens.textPrimary)
		shell.StateFrom(field).Focused(ui.Look{}.Border(tokens.accent).Ring(2, tokens.accentSoft))
		a.agentComposerPopover(p, conversation, shell, field, wide)
	})
}

// agentRecordRole is the caption of a recorded message's speaker; a tool call shows the tool's
// name as the plugin gave it.
func agentRecordRole(lang i18n.Language, message agents.RecordedMessage) string {
	switch message.Role {
	case "user":
		return i18n.Shared(lang, "desktop.agents.you")
	case "thought":
		return i18n.Shared(lang, "desktop.agents.thinking")
	case "tool":
		role := i18n.Shared(lang, "desktop.agents.record.tool")
		if message.ToolName != "" {
			role += " · " + message.ToolName
		}
		return role
	}
	return i18n.Shared(lang, "desktop.agents.record.agent")
}

// agentRecordEdge declares the row before the record's first page, or the viewer's row after its
// last: why the record stops there, or the way to read on. Showing the row after the last page
// reads the next one.
func (a *App) agentRecordEdge(p *project, record *agentRecord, before bool) {
	lang := a.language()
	small := a.theme.Metrics.FontSizeS
	ui.Column().FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if before && record.viewer && record.start > 0 && record.whole != nil {
			ui.Key("from-start")
			if ui.Button(i18n.Shared(lang, "desktop.agents.record.fromStart")).Outline().Clicked() {
				ui.After(func() { a.viewRecordFromStart(p, record) })
			}
		}
		switch {
		case record.changed:
			if record.before != before {
				return
			}
			ui.Wrap(i18n.Shared(lang, "desktop.agents.record.changed")).FontSize(small).Color(a.colors.Warning).TextCenter()
			ui.Key("refresh")
			if ui.Button(i18n.Shared(lang, "desktop.agents.history.refresh")).Outline().Clicked() {
				ui.After(func() {
					if record.viewer && record.conversation.tab != 0 {
						record.conversation.historyOpen = true
						a.refreshAgentHistory(p)
						return
					}
					a.refreshRecordHistory(p)
				})
			}
			return
		case record.tooLong:
			if record.before != before {
				return
			}
			ui.Wrap(i18n.Shared(lang, "desktop.agents.record.tooLong")).FontSize(small).Color(a.colors.Warning).TextCenter()
			return
		case record.failure != "" && record.before == before:
			ui.Wrap(i18n.SharedFormat(lang, "desktop.agents.record.failed", map[string]string{"reason": record.failure})).FontSize(small).Color(a.colors.Warning).TextCenter()
			ui.Key("retry")
			if ui.Button(i18n.Shared(lang, "desktop.agents.history.retry")).Outline().Clicked() {
				ui.After(func() { a.loadRecordPage(p, record, before) })
			}
			return
		case record.loading && record.before == before:
			ui.Text(i18n.Shared(lang, "desktop.agents.record.loading")).FontSize(small).Color(a.colors.Subtle)
			return
		}
		if before {
			if !record.recordHasEarlier() {
				return
			}
			if !record.recordRoom() {
				ui.Wrap(i18n.Shared(lang, "desktop.agents.record.full")).FontSize(small).Color(a.colors.Subtle).TextCenter()
				return
			}
			// Scrolling up to here, by pointer or keyboard, reads the page before.
			record.earlierShown = true
			ui.Text(i18n.Shared(lang, "desktop.agents.record.loading")).FontSize(small).Color(a.colors.Subtle)
			return
		}
		if record.recordHasLater() {
			record.laterShown = true
			ui.Text(i18n.Shared(lang, "desktop.agents.record.loading")).FontSize(small).Color(a.colors.Subtle)
			return
		}
		if record.read && len(record.conversation.transcript.Entries) == 0 && !record.loading {
			ui.Text(i18n.Shared(lang, "desktop.agents.record.empty")).FontSize(small).Color(a.colors.Subtle)
		}
	})
}

// recordReadable reports whether the session shown still belongs to an agent the user lets Lithe
// read; taking the consent back closes the viewer.
func (v *agentsState) recordReadable(record *agentRecord) bool {
	return slices.Contains(v.readableAgents(), record.agent)
}
