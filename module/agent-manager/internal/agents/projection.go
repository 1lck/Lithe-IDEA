package agents

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
)

// Header contains the session facts published together by Core.
type Header struct {
	ExitSequence                                                   uint64
	PluginID, AgentID, AgentSessionID, Model, Effort, AgentVersion string
	ActiveTurn                                                     uint64
	CanPrompt                                                      bool
	Interaction                                                    *InteractionState
	Pending                                                        []Permission
	Plan                                                           []PlanEntry
	Usage                                                          *Usage
	RateLimits                                                     []RateWindow
	RatePlan                                                       string
	ConfigOptions                                                  []ConfigOption
	// nil means unreported; a non-nil empty slice is an authoritative CLI list.
	ComposerItems []ComposerItem
	Exit          *Exit
}

type ProjectedFiles struct {
	Session []string
	Turns   map[uint64][]string
	Spans   map[uint64][]string
}

type rowEdit struct {
	At     int
	Row    *Entry
	Append string
	Remove bool
	Cut    int
}

// ProjectionBatch is built on a background worker. Base guards against a page
// read and an event wait returning to the UI in the opposite order.
type ProjectionBatch struct {
	Base  uint64
	Pages []projectionPage
}

type projectionPage struct {
	Opening                    *uint64
	Frame                      uint64
	Chunk                      string
	NextByte                   int
	Revision, Ticket           uint64
	Reset, More, Room          bool
	Start, NextOffset, Dropped int
	Rows                       []Entry
	Edits                      []rowEdit
	Header                     *Header
	Files                      *ProjectedFiles
}

// ReadProjection drains bounded Core reads. A newer reset supersedes any
// snapshot pages already read from an obsolete version.
func (c *Client) ReadProjection(ctx context.Context, session string, after uint64) (ProjectionBatch, error) {
	batch := ProjectionBatch{Base: after}
	var snapshot *uint64
	offset := 0
	for {
		if err := ctx.Err(); err != nil {
			return ProjectionBatch{}, err
		}
		req := map[string]any{"op": "read", "session": session, "after": after}
		if snapshot != nil {
			req["snapshot"] = *snapshot
			req["offset"] = offset
		}
		var page projectionPage
		if err := c.core.Execute(ctx, "agents.projection", req, &page); err != nil {
			return ProjectionBatch{}, err
		}
		if page.Frame != 0 {
			var data strings.Builder
			data.WriteString(page.Chunk)
			for page.NextByte > 0 {
				req := map[string]any{"op": "chunk", "session": session, "frame": page.Frame, "offset": page.NextByte}
				page = projectionPage{}
				if err := c.core.Execute(ctx, "agents.projection", req, &page); err != nil {
					return ProjectionBatch{}, err
				}
				data.WriteString(page.Chunk)
			}
			page = projectionPage{}
			if err := json.NewDecoder(strings.NewReader(data.String())).Decode(&page); err != nil {
				return ProjectionBatch{}, err
			}
		}
		if page.Reset && page.Start == 0 {
			batch.Pages = nil
		}
		batch.Pages = append(batch.Pages, page)
		c.takeRateLimits(session, page.Header)
		if page.NextOffset != 0 {
			snapshot = &page.Revision
			offset = page.NextOffset
			continue
		}
		return batch, nil
	}
}

// takeRateLimits hands on the rate limits of a session that has reported some: the events only say
// that it did.
func (c *Client) takeRateLimits(session string, header *Header) {
	if header == nil || len(header.RateLimits) == 0 || c.RateLimits == nil {
		return
	}
	c.reporting.Lock()
	reported := c.reported[session]
	delete(c.reported, session)
	c.reporting.Unlock()
	if reported {
		c.RateLimits(header.PluginID, header.AgentID, header.RateLimits, header.RatePlan)
	}
}

func (c *Client) OpenRecordView(ctx context.Context, agent, cwd string) (string, error) {
	var result struct{ Session string }
	req := map[string]any{"op": "open", "cwd": cwd}
	if agent != "" {
		req["agent"] = agent
	}
	err := c.core.Execute(ctx, "agents.projection", req, &result)
	return result.Session, err
}

func (c *Client) ReleaseView(ctx context.Context, session string) error {
	return c.core.Execute(ctx, "agents.projection", map[string]any{"op": "release", "session": session}, nil)
}

func (c *Client) ProjectRecord(ctx context.Context, session string, ticket uint64, page RecordPage, before, replace bool) (bool, error) {
	var out struct{ Restarted bool }
	if page.Messages == nil {
		page.Messages = []RecordedMessage{}
	}
	err := c.core.Execute(ctx, "agents.projection", map[string]any{"op": "page", "session": session, "ticket": ticket, "messages": page.Messages, "start": page.Start, "end": page.End, "before": before, "replace": replace}, &out)
	return out.Restarted, err
}

func (c *Client) ClearRecord(ctx context.Context, session string, ticket uint64) error {
	return c.core.Execute(ctx, "agents.projection", map[string]any{"op": "clearHistory", "session": session, "ticket": ticket}, nil)
}

// Install updates presentation rows by position. Core owns their order,
// retention and identity. A stale asynchronous result must not roll back a view.
func (t *Transcript) Install(batch ProjectionBatch) bool {
	if len(batch.Pages) == 0 {
		return false
	}
	last := batch.Pages[len(batch.Pages)-1]
	if last.Ticket < t.minimumTicket || last.Revision < t.Revision || (!batch.Pages[0].Reset && batch.Base != t.Revision) {
		return false
	}
	pending := t.pendingPrompt
	if pending != nil && len(t.Entries) > 0 && t.Entries[len(t.Entries)-1].Serial == pending.Serial {
		t.Entries = t.Entries[:len(t.Entries)-1]
	}
	for _, p := range batch.Pages {
		if p.Opening != nil {
			t.Opening = *p.Opening
		}
		if p.Reset {
			if p.Start == 0 {
				t.Entries = nil
			}
			t.Entries = append(t.Entries, p.Rows...)
		}
		for _, edit := range p.Edits {
			switch {
			case edit.Remove:
				t.Entries = slices.Delete(t.Entries, edit.At, edit.At+1)
			case edit.Row != nil:
				if edit.At == len(t.Entries) {
					t.Entries = append(t.Entries, *edit.Row)
				} else {
					t.Entries[edit.At] = *edit.Row
				}
			case edit.Append != "":
				t.Entries[edit.At].Text += edit.Append
			}
			if edit.Cut > 0 {
				t.Entries = slices.Delete(t.Entries, 0, edit.Cut)
			}
		}
		if h := p.Header; h != nil {
			previous := t.Header
			t.Header = *h
			if h.PluginID == "" {
				t.PluginID, t.AgentID = previous.PluginID, previous.AgentID
			}
			if h.AgentSessionID == "" {
				t.AgentSessionID = previous.AgentSessionID
			}
		}
		if p.Files != nil {
			t.Files = *p.Files
		}
		t.Revision, t.Room, t.Dropped, t.More = p.Revision, p.Room, p.Dropped, p.More
	}
	if pending != nil {
		confirmed := slices.ContainsFunc(t.Entries, func(e Entry) bool {
			return e.Kind == EntryUser && !e.Supplement && e.Serial > t.pendingAfter && !RecordedTurn(e.Turn) && e.ID == ""
		})
		if confirmed {
			t.pendingPrompt = nil
		} else {
			t.Entries = append(t.Entries, *pending)
		}
	}
	return true
}

// ReadyForPrompt waits for the accepted turn to replace the provisional row.
func (t *Transcript) ReadyForPrompt() bool { return t.pendingPrompt == nil }

// ShowPending keeps the input visible until the first projected prompt for this send arrives.
func (t *Transcript) ShowPending(text string, attachments []string, references ...ComposerReference) {
	for _, e := range t.Entries {
		if e.Serial > t.pendingAfter && e.Serial != ^uint64(0) {
			t.pendingAfter = e.Serial
		}
	}
	row := Entry{Kind: EntryUser, Serial: ^uint64(0), Text: Clip(text, MaxEntryBytes), Attachments: attachments, References: references}
	t.pendingPrompt = &row
	t.Entries = append(t.Entries, row)
}

// FinishPending handles the delivery reply, which may follow the projected turn.
func (t *Transcript) FinishPending(turn uint64) {
	if t.pendingPrompt == nil {
		return
	}
	at := len(t.Entries) - 1
	if turn == 0 {
		if at >= 0 && t.Entries[at].Serial == t.pendingPrompt.Serial {
			t.Entries = t.Entries[:at]
		}
		t.pendingPrompt = nil
		return
	}
	t.pendingPrompt.Turn = turn
	if at >= 0 && t.Entries[at].Serial == t.pendingPrompt.Serial {
		t.Entries[at].Turn = turn
	}
}

// ReadRecordPage folds the authorized disk read in Core. Only the cursor and
// the projected rows cross the application boundary.
func (c *Client) ReadRecordPage(ctx context.Context, agent, path string, size uint64, generation int64, cursor uint64, before bool, id string, ticket, after uint64) (RecordPage, error) {
	page, err := c.readPage(ctx, agent, path, size, generation, cursor, before, map[string]any{"session": id, "ticket": ticket})
	if err != nil || page.Start == page.End || page.Changed || page.TooLong {
		return page, err
	}
	update, err := c.ReadProjection(ctx, id, after)
	if err == nil {
		page.Projection = &update
	}
	return page, err
}

// InstallRecordPage attaches a page captured before the CLI resumed writing.
func (c *Client) InstallRecordPage(ctx context.Context, id string, ticket uint64, page RecordPage, before, replace bool, after uint64) (RecordPage, error) {
	if page.Changed || page.TooLong || page.Start == page.End {
		return page, nil
	}
	restarted, err := c.ProjectRecord(ctx, id, ticket, page, before, replace)
	if err != nil {
		return page, err
	}
	update, err := c.ReadProjection(ctx, id, after)
	if err == nil {
		page.Projection = &update
		page.Restarted = restarted
		page.Messages = nil
	}
	return page, err
}

// RecordView serializes lazy opening against closing a tab during its first page read.
type RecordView struct {
	mu     sync.Mutex
	id     string
	closed bool
}

func (v *RecordView) Open(ctx context.Context, c *Client, agent, cwd string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return "", context.Canceled
	}
	if v.id != "" {
		return v.id, nil
	}
	id, err := c.OpenRecordView(ctx, agent, cwd)
	if err == nil {
		v.id = id
	}
	return id, err
}
func (v *RecordView) Close(ctx context.Context, c *Client) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closed = true
	if v.id == "" {
		return nil
	}
	err := c.ReleaseView(ctx, v.id)
	if err == nil {
		v.id = ""
	}
	return err
}

// Raw compact notifications keep UI effects independent from transcript deltas.
func (c *Client) WaitProjected(ctx context.Context, after uint64, timeoutMs int64, limit int, ack []uint64, views map[string]uint64) (EventBatch, error) {
	var out EventBatch
	req := map[string]any{"after": after, "timeoutMilliseconds": timeoutMs, "limit": limit, "compact": true, "views": views}
	if len(ack) > 0 {
		req["acknowledge"] = ack
	}
	err := c.core.Execute(ctx, "agents.waitEvents", req, &out)
	c.reporting.Lock()
	for _, event := range out.Events {
		if event.Event.Kind == "rateLimits" {
			c.reported[event.Session] = true
		}
	}
	c.reporting.Unlock()
	out.Projections = make(map[string]ProjectionBatch, len(out.Inline))
	for id, suffix := range out.Inline {
		page := projectionPage{
			Revision: suffix.Revision, Ticket: suffix.Ticket, Room: suffix.Room, Dropped: suffix.Dropped,
			Edits: []rowEdit{{At: suffix.At, Append: suffix.Text}},
		}
		out.Projections[id] = ProjectionBatch{Base: views[id], Pages: []projectionPage{page}}
	}
	return out, err
}
