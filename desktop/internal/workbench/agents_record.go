package workbench

import (
	"context"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file is the History tab's session viewer: a recorded session read page by page through
// Core, which hands the agent's plugin only whole lines of the file. What it shows lives in
// memory only and is never logged.

const (
	// Each page is bounded by Core. Evicted pages remain readable from their byte cursors.
	agentRecordKeptPages = 6
	agentRecordMaxText   = agents.MaxEntryBytes
)

type agentRecordChunk struct {
	start, end uint64
	messages   []agents.RecordedMessage
	keys       []uint64
}

// agentRecord owns a small window of the source snapshot and the presentation state of
// its resident messages. A resumed conversation uses the same window before its live rows.
type agentRecord struct {
	agent, pluginID, agentID, sessionID, title, cwd string
	path                                            string
	size                                            uint64
	start                                           uint64
	whole                                           *agents.RecordedSession
	hit                                             *agents.SearchHit
	low, next                                       uint64
	chunks                                          []agentRecordChunk
	messages                                        []agents.RecordedMessage
	keys                                            []uint64
	serial                                          uint64
	loading, done, changed, tooLong                 bool
	failure                                         string
	before                                          bool
	wantsBefore, wantsAfter                         bool
	tail, towardStart                               bool
	visible                                         bool
	view                                            *ui.ListState
	edgeBefore, edgeAfter                           int
	offset                                          float32
	generation                                      uint64
	selections                                      map[uint64]*ui.TextSelectionState
	markdown                                        map[uint64]*agentMarkdown
	list                                            ui.ListState
	box                                             ui.Box
	shown                                           []agentShownRow
	anchor                                          agentRecordAnchor
}

// agentRecordAnchor keeps a visible row at its pixel position when pages are inserted or
// evicted above it. The list measures variable-height rows while settling the target.
type agentRecordAnchor struct {
	key     int
	y       float32
	pending bool
	frames  int
}

func (record *agentRecord) remember(list *ui.ListState, box ui.Box, shown []agentShownRow) {
	if !box.Valid() || list.Key == nil {
		return
	}
	top := box.Rect().Y
	for _, row := range shown {
		if row.index == record.edgeBefore || row.index == record.edgeAfter {
			continue
		}
		rect := row.box.Rect()
		if rect.Y+rect.Height > top && rect.Y < top+box.Rect().Height {
			record.anchor = agentRecordAnchor{key: list.Key(row.index), y: rect.Y, pending: true}
			return
		}
	}
}

func (record *agentRecord) position(list *ui.ListState, count int) {
	if !record.anchor.pending {
		return
	}
	record.anchor.pending = false
	record.anchor.frames = 6
	for i := range count {
		if list.Key(i) == record.anchor.key {
			list.ScrollTo(i, ui.ListStart)
			return
		}
	}
	record.anchor.frames = 0
}

func (a *App) settleRecordAnchor(record *agentRecord, list *ui.ListState, box ui.Box, shown []agentShownRow) {
	if record.anchor.frames == 0 || !box.Valid() {
		return
	}
	record.anchor.frames--
	// Row heights settle after layout. Even a matching first estimate needs another
	// paint before it can be trusted; every adjustment has this fixed frame budget.
	if record.anchor.frames > 0 {
		a.invalidator.Invalidate()
	}
	for _, row := range shown {
		if list.Key(row.index) != record.anchor.key {
			continue
		}
		delta := row.box.Rect().Y - record.anchor.y
		if delta > -0.5 && delta < 0.5 {
			return
		}
		box.ScrollState().ScrollTo(box.ScrollState().Offset + delta)
		a.invalidator.Invalidate()
		return
	}
	for i := range len(record.keys) + 2 {
		if list.Key(i) == record.anchor.key {
			list.ScrollTo(i, ui.ListStart)
			return
		}
	}
}

func newAgentRecord(session agents.RecordedSession) *agentRecord {
	return &agentRecord{agent: session.Agent, pluginID: session.PluginID, agentID: session.AgentID,
		sessionID: session.SessionID, title: session.Title, cwd: session.Cwd, path: session.Path, size: session.ReadBytes}
}

// openRecordedSession shows a recorded session from its start.
func (a *App) openRecordedSession(p *project, session agents.RecordedSession) {
	a.performed("agents.history.view", surfaceButton)
	record := newAgentRecord(session)
	a.agentsView.history.record = record
	a.loadRecordPages(p, record, false)
}

// openRecordedHit shows the session of a search hit from the hit on. The hit's session is
// listed first: its title, and how much of the file the cache has read when the hit is in the
// session's file; a hit in another file of the session is read alone.
func (a *App) openRecordedHit(p *project, hit agents.SearchHit) {
	kernel := a.agentKernel
	if kernel == nil || p == nil {
		return
	}
	a.performed("agents.history.viewHit", surfaceButton)
	record := &agentRecord{
		agent: hit.Agent, pluginID: hit.PluginID, agentID: hit.AgentID, sessionID: hit.SessionID,
		path: hit.Path, start: hit.Range.Start, low: hit.Range.Start, next: hit.Range.Start, size: hit.Range.End, loading: true, hit: &hit,
	}
	a.agentsView.history.record = record
	record.generation++
	generation := record.generation
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		sessions, err := kernel.List(ctx, agents.ListQuery{Agents: []string{hit.Agent}, SessionID: hit.SessionID, Limit: 1, Titles: true})
		var whole *agents.RecordedSession
		size := hit.Range.End
		if err == nil && len(sessions) > 0 {
			whole = &sessions[0]
			if whole.Path == hit.Path && whole.ReadBytes > size {
				size = whole.ReadBytes
			}
		}
		var pages agents.RecordPage
		var readErr error
		if err == nil {
			pages, readErr = kernel.Page(ctx, hit.Agent, hit.Path, size, hit.Range.Start, false)
		}
		return func(a *App) {
			if a.agentsView.history.record != record || record.generation != generation {
				return
			}
			if err != nil {
				record.loading = false
				a.backgroundFailed("agents_record", err)
				record.failure = a.agentFailure(err)
				return
			}
			record.whole, record.size = whole, size
			record.hit = nil
			if whole != nil {
				record.title, record.cwd = whole.Title, whole.Cwd
			}
			a.applyRecordPages(record, pages, false, readErr)
		}
	})
}

// viewRecordFromStart reads the session a search hit opened from its start.
func (a *App) viewRecordFromStart(p *project, record *agentRecord) {
	if record.whole == nil {
		return
	}
	a.openRecordedSession(p, *record.whole)
}

// closeRecord goes back to the History tab's list.
func (a *App) closeRecord() {
	a.agentsView.history.record = nil
}

// loadRecordPages asks Core for the adjacent window. Errors pause automatic loading until
// Retry; identity and generation discard replies for a closed or replaced viewer.
func (a *App) loadRecordPages(p *project, record *agentRecord, before bool) {
	kernel := a.agentKernel
	if kernel == nil || p == nil || record.loading || record.changed || record.tooLong {
		return
	}
	if record.tail && record.path == "" {
		a.retryRecordMetadata(p, record)
		return
	}
	if record.hit != nil {
		a.openRecordedHit(p, *record.hit)
		return
	}
	cursor := record.next
	if before {
		cursor = record.low
	}
	if before && cursor == 0 || !before && cursor >= record.size {
		record.done = record.next >= record.size
		return
	}
	record.loading, record.failure, record.before = true, "", before
	record.generation++
	generation := record.generation
	agent, path, size := record.agent, record.path, record.size
	a.background(p, agentCallTimeout, func(ctx context.Context) func(*App) {
		page, err := kernel.Page(ctx, agent, path, size, cursor, before)
		return func(a *App) {
			if !a.recordOpen(record) || record.generation != generation {
				return
			}
			if record.visible {
				record.remember(record.view, record.box, record.shown)
			}
			a.applyRecordPages(record, page, before, err)
		}
	})
}

func (a *App) recordOpen(record *agentRecord) bool {
	if a.agentsView.history.record == record {
		return true
	}
	return slices.ContainsFunc(a.agentsView.conversations, func(c *agentConversation) bool { return c.history == record })
}

// applyRecordPages keeps a bounded set of complete pages. Paging in the opposite direction
// rereads an evicted page; reaching the memory bound never marks the source exhausted.
func (a *App) applyRecordPages(record *agentRecord, page agents.RecordPage, before bool, err error) {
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
		// An empty snapshot or an exhausted edge is a successful read.
		record.done = record.next >= record.size
		record.tooLong = record.size > 0 && ((!before && record.next < record.size) || (before && record.low > record.start))
		return
	}
	chunk := agentRecordChunk{start: page.Start, end: page.End, messages: page.Messages}
	identities := map[string]uint64{}
	for i, message := range record.messages {
		if message.ID != "" {
			identities[message.ID] = record.keys[i]
		}
	}
	for _, message := range chunk.messages {
		key := identities[message.ID]
		if key == 0 {
			record.serial++
			key = record.serial
		}
		chunk.keys = append(chunk.keys, key)
	}
	if before {
		record.chunks = append([]agentRecordChunk{chunk}, record.chunks...)
	} else {
		record.chunks = append(record.chunks, chunk)
	}
	if len(record.chunks) > agentRecordKeptPages {
		if before {
			record.chunks = record.chunks[:agentRecordKeptPages]
		} else {
			record.chunks = slices.Clone(record.chunks[len(record.chunks)-agentRecordKeptPages:])
		}
	}
	record.low = record.chunks[0].start
	record.next = record.chunks[len(record.chunks)-1].end
	record.done = record.next >= record.size
	record.messages, record.keys = nil, nil
	ids := map[string]bool{}
	kept := map[uint64]bool{}
	for _, chunk := range record.chunks {
		for i, message := range chunk.messages {
			if message.ID != "" && ids[message.ID] {
				continue
			}
			if message.ID != "" {
				ids[message.ID] = true
			}
			record.messages = append(record.messages, message)
			record.keys = append(record.keys, chunk.keys[i])
			kept[chunk.keys[i]] = true
		}
	}
	for key := range record.selections {
		if !kept[key] {
			delete(record.selections, key)
		}
	}
	for key := range record.markdown {
		if !kept[key] {
			delete(record.markdown, key)
		}
	}
}

func (record *agentRecord) selection(index int) *ui.TextSelectionState {
	if record.selections == nil {
		record.selections = map[uint64]*ui.TextSelectionState{}
	}
	key := record.keys[index]
	if record.selections[key] == nil {
		record.selections[key] = &ui.TextSelectionState{}
	}
	return record.selections[key]
}

func (a *App) recordMessage(c ui.C, record *agentRecord, index int) {
	message := record.messages[index]
	if message.Role != "assistant" {
		a.agentRecordRow(c, a.language(), message, record.selection(index))
		return
	}
	if record.markdown == nil {
		record.markdown = map[uint64]*agentMarkdown{}
	}
	key := record.keys[index]
	md := record.markdown[key]
	if md == nil {
		md = a.newAgentMarkdown(nil)
		md.setSource(message.Text)
		record.markdown[key] = md
	}
	a.agentMarkdownBlock(c, md, true)
}

// beginAgentRecordFrame drops the previous paint's viewport handles.
func (a *App) beginAgentRecordFrame() {
	a.eachAgentRecord(func(record *agentRecord) {
		record.visible = false
		record.wantsBefore, record.wantsAfter = false, false
	})
}

func (a *App) eachAgentRecord(visit func(*agentRecord)) {
	if record := a.agentsView.history.record; record != nil {
		visit(record)
	}
	for _, conversation := range a.agentsView.conversations {
		if record := conversation.history; record != nil {
			visit(record)
		}
	}
}

func (record *agentRecord) present(list *ui.ListState, box ui.Box, shown []agentShownRow, before, after int) {
	record.visible, record.view, record.box, record.shown = true, list, box, shown
	record.edgeBefore, record.edgeAfter = before, after
}

// trackAgentRecordScroll sees wheel gestures even when the content has no scroll range.
func (a *App) trackAgentRecordScroll(event gfx.ScrollEvent) {
	if event.DeltaY == 0 {
		return
	}
	a.eachAgentRecord(func(record *agentRecord) {
		if !record.visible || !record.box.Valid() {
			return
		}
		r := record.box.Rect()
		if event.X >= r.X && event.X < r.Right() && event.Y >= r.Y && event.Y < r.Bottom() {
			towardStart := event.DeltaY < 0
			if record.towardStart != towardStart || record.anchor.pending || record.anchor.frames > 0 {
				// A short resident window cannot scroll, so its wheel event may not
				// otherwise schedule the paint that reads an evicted adjacent page.
				a.invalidator.Invalidate()
			}
			record.towardStart = towardStart
			record.anchor = agentRecordAnchor{}
		}
	})
}

// endAgentRecordFrame follows the laid-out viewport, excluding overscan and hidden lists.
// Remembering the scroll direction prevents two visible edges from rereading evicted pages.
func (a *App) endAgentRecordFrame() {
	p := a.project
	if p == nil {
		return
	}
	a.eachAgentRecord(func(record *agentRecord) {
		if !record.visible || !record.box.Valid() {
			return
		}
		offset := record.box.ScrollState().Offset
		if record.anchor.frames == 0 && !record.anchor.pending && offset != record.offset {
			record.towardStart = offset < record.offset
		}
		a.settleRecordAnchor(record, record.view, record.box, record.shown)
		record.offset = record.box.ScrollState().Offset
		if record.failure != "" || record.anchor.frames > 0 {
			return
		}
		edge, wanted := record.edgeAfter, record.wantsAfter && !record.done
		if record.towardStart {
			edge, wanted = record.edgeBefore, record.wantsBefore && record.low > record.start
		}
		if !wanted {
			return
		}
		viewport := record.box.Rect()
		for _, row := range record.shown {
			r := row.box.Rect()
			if row.index == edge && r.Y < viewport.Y+viewport.Height && r.Y+r.Height > viewport.Y {
				a.loadRecordPages(p, record, record.towardStart)
				return
			}
		}
	})
}

// agentRecordPanel declares the session viewer: its header with the way back and the resume
// button, then the messages read so far and what more there is.
func (a *App) agentRecordPanel(c ui.C, p *project, record *agentRecord) {
	lang := a.language()
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().Height(panelHeaderHeight).Shrink(0).PadX(8).Gap(4).Items(ui.Center).Children(func() {
			if _, hit := a.toolIconButton(c.Part("back"), i18n.Shared(lang, "desktop.agents.record.back"), icons.ChevronLeft, false, false); hit {
				c.After(a.closeRecord)
			}
			title := record.title
			if title == "" {
				title = record.sessionID
			}
			ui.Text(c, title).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
			if _, hit := a.toolIconButton(c.Part("resume"), i18n.Shared(lang, "desktop.agents.history.resume"), icons.Play, false, !a.canResume(record.pluginID, record.agentID)); hit {
				c.After(func() {
					a.resumeSessionRecord(p, agents.RecordedSession{PluginID: record.pluginID, AgentID: record.agentID, SessionID: record.sessionID, Cwd: record.cwd})
				})
			}
		})
		if record.loading && len(record.messages) == 0 && record.failure == "" {
			a.panelMessage(c.Part("loading"), i18n.Shared(lang, "desktop.agents.record.loading"), a.colors.Subtle)
			return
		}
		record.shown = record.shown[:0]
		record.list.Key = func(i int) int {
			if i == 0 {
				return 0
			}
			if i > len(record.keys) {
				return 1
			}
			return int(record.keys[i-1]%(1<<29)) + 2
		}
		count := len(record.messages) + 2
		record.position(&record.list, count)
		box := ui.List(c, &record.list, count, func(row ui.ListRow) {
			record.shown = append(record.shown, agentShownRow{index: row.Index, box: row.Element})
			row.Element.FillWidth().PadX(10).PadY(5)
			switch index := row.Index - 1; {
			case index < 0:
				if record.start > 0 && record.whole != nil && ui.Button(row.C.Key("from-start"), i18n.Shared(lang, "desktop.agents.record.fromStart")).Outline().Clicked() {
					row.C.After(func() { a.viewRecordFromStart(p, record) })
				}
				a.agentRecordEdge(row.C.Part("earlier"), p, record, true)
			case index < len(record.messages):
				a.recordMessage(row.C, record, index)
			default:
				a.agentRecordEdge(row.C, p, record, false)
			}
		}).Label(i18n.Shared(lang, "desktop.agents.record.messages")).Scrollbars().Grow(1).Shrink(1).MinHeight(0).FillWidth()
		record.present(&record.list, box, record.shown, 0, count-1)
	})
}

// agentRecordRow declares one recorded message: who spoke and when, which stays out of a copy,
// then its words.
func (a *App) agentRecordRow(c ui.C, lang i18n.Language, message agents.RecordedMessage, selection *ui.TextSelectionState) {
	small := a.theme.Metrics.FontSizeS
	caption, color := agentRecordRole(lang, message), a.colors.Subtle
	if message.Role == "user" {
		color = a.colors.Accent
	}
	if message.AtMs > 0 {
		caption += " · " + time.UnixMilli(message.AtMs).Local().Format("2006-01-02 15:04")
	}
	text := agents.Clip(message.Text, agentRecordMaxText)
	ui.TextSelectionArea(c, selection).FillWidth().Gap(3).Children(func() {
		ui.Column(c).Unselectable().Children(func() {
			ui.Text(c, caption).FontSize(small).Weight(gfx.WeightSemibold).Color(color).Ellipsis()
		})
		switch message.Role {
		case "thought":
			ui.Wrap(c, text).FontSize(small).Color(a.colors.Subtle)
		case "tool":
			ui.Wrap(c, text).FontSize(small).Mono().Color(a.colors.Subtle)
		default:
			ui.Wrap(c, text).Color(a.colors.Text)
		}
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

// agentRecordEdge is a lazy list row: declaring it asks for the adjacent source page.
func (a *App) agentRecordEdge(c ui.C, p *project, record *agentRecord, before bool) {
	lang := a.language()
	small := a.theme.Metrics.FontSizeS
	if record.changed {
		ui.Wrap(c, i18n.Shared(lang, "desktop.agents.record.changed")).FontSize(small).Color(a.colors.Warning)
		if ui.Button(c.Key("refresh"), i18n.Shared(lang, "desktop.agents.history.refresh")).Outline().Clicked() {
			c.After(func() { a.refreshRecordHistory(p) })
		}
		return
	}
	if record.tooLong {
		ui.Wrap(c, i18n.Shared(lang, "desktop.agents.record.tooLong")).FontSize(small).Color(a.colors.Warning)
		return
	}
	if record.failure != "" {
		if record.before != before {
			return
		}
		ui.Wrap(c, i18n.SharedFormat(lang, "desktop.agents.record.failed", map[string]string{"reason": record.failure})).FontSize(small).Color(a.colors.Warning)
		if ui.Button(c.Key("retry"), i18n.Shared(lang, "desktop.agents.history.retry")).Outline().Clicked() {
			c.After(func() { a.loadRecordPages(p, record, before) })
		}
		return
	}
	hasMore := !record.done
	if before {
		hasMore = record.low > record.start
	}
	if !hasMore {
		if !before && len(record.messages) == 0 && !record.loading {
			ui.Text(c, i18n.Shared(lang, "desktop.agents.record.empty")).FontSize(small).Color(a.colors.Subtle)
		}
		return
	}
	ui.Text(c, i18n.Shared(lang, "desktop.agents.record.loading")).FontSize(small).Color(a.colors.Subtle)
	if before {
		record.wantsBefore = true
	} else {
		record.wantsAfter = true
	}
}

// recordReadable reports whether the session shown still belongs to an agent the user lets Lithe
// read; taking the consent back closes the viewer.
func (v *agentsState) recordReadable(record *agentRecord) bool {
	return slices.Contains(v.readableAgents(), record.agent)
}
