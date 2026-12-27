package agents

import (
	"context"
	"slices"
	"sync"
)

// Header contains the facts of a session that its view publishes together. Its lists never change.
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

// RowEdit changes the rows of a view: Row, if any, goes to At, and then Cut rows leave at the start.
type RowEdit struct {
	At  int
	Row *Entry
	Cut int
}

// ViewUpdate brings a reader of a view from the revision Base to Revision. With Reset the reader starts
// over with Rows; otherwise Edits apply in order. Header and Files are nil when they did not change.
// It is built on a background worker: Base guards against two reads returning to the UI in the
// opposite order.
type ViewUpdate struct {
	Base             uint64
	Revision, Ticket uint64
	Reset, Room      bool
	Dropped          int
	Opening          uint64
	Rows             []Entry
	Edits            []RowEdit
	Header           *Header
	Files            *ProjectedFiles
}

// ReadView reads what changed in a view since after.
func (c *Client) ReadView(ctx context.Context, session string, after uint64) (ViewUpdate, error) {
	var update ViewUpdate
	err := c.core.Execute(ctx, "agents.projection", ViewRequest{Op: ViewRead, Session: session, After: after}, &update)
	update.Base = after
	return update, err
}

func (c *Client) OpenRecordView(ctx context.Context, agent, cwd string) (string, error) {
	var opened Started
	err := c.core.Execute(ctx, "agents.projection", ViewRequest{Op: ViewOpen, Agent: agent, Cwd: cwd}, &opened)
	return opened.Session, err
}

func (c *Client) ReleaseView(ctx context.Context, session string) error {
	return c.core.Execute(ctx, "agents.projection", ViewRequest{Op: ViewRelease, Session: session}, nil)
}

func (c *Client) ProjectRecord(ctx context.Context, session string, ticket uint64, page RecordPage, before, replace bool) (bool, error) {
	var out PageShown
	err := c.core.Execute(ctx, "agents.projection", ViewRequest{
		Op: ViewPage, Session: session, Ticket: ticket, Messages: page.Messages, Start: page.Start, End: page.End, Before: before, Replace: replace,
	}, &out)
	return out.Restarted, err
}

func (c *Client) ClearRecord(ctx context.Context, session string, ticket uint64) error {
	return c.core.Execute(ctx, "agents.projection", ViewRequest{Op: ViewClear, Session: session, Ticket: ticket}, nil)
}

// Install brings the rows and the header to update. An update that is stale by now changes nothing.
func (t *Transcript) Install(update ViewUpdate) bool {
	if update.Revision == 0 || update.Ticket < t.minimumTicket || update.Revision < t.Revision || !update.Reset && update.Base != t.Revision {
		return false
	}
	pending := t.pendingPrompt
	if pending != nil && len(t.Entries) > 0 && t.Entries[len(t.Entries)-1].Serial == pending.Serial {
		t.Entries = t.Entries[:len(t.Entries)-1]
	}
	if update.Reset {
		t.Entries = update.Rows
	}
	for _, edit := range update.Edits {
		switch {
		case edit.Row != nil && edit.At == len(t.Entries):
			t.Entries = append(t.Entries, *edit.Row)
		case edit.Row != nil:
			t.Entries[edit.At] = *edit.Row
		}
		t.Entries = slices.Delete(t.Entries, 0, edit.Cut)
	}
	if h := update.Header; h != nil {
		previous := t.Header
		t.Header = *h
		if h.PluginID == "" {
			t.PluginID, t.AgentID = previous.PluginID, previous.AgentID
		}
		if h.AgentSessionID == "" {
			t.AgentSessionID = previous.AgentSessionID
		}
	}
	if update.Files != nil {
		t.Files = *update.Files
	}
	t.Opening, t.Revision, t.Room, t.Dropped, t.More = update.Opening, update.Revision, update.Room, update.Dropped, false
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

// ReadRecordPage reads a page of a recorded session into the view id.
func (c *Client) ReadRecordPage(ctx context.Context, agent, path string, size uint64, generation int64, cursor uint64, before bool, id string, ticket, after uint64) (RecordPage, error) {
	page, err := c.readPage(ctx, agent, path, size, generation, cursor, before, &PageTarget{Session: id, Ticket: ticket})
	if err != nil || page.Start == page.End || page.Changed || page.TooLong {
		return page, err
	}
	update, err := c.ReadView(ctx, id, after)
	if err == nil {
		page.View = &update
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
	update, err := c.ReadView(ctx, id, after)
	if err == nil {
		page.View = &update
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
