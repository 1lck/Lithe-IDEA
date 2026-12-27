// Package live runs the CLIs of the agents and holds the conversations with them: the plugin of an
// agent translates between its CLI and the events of a session, and this package keeps the turns, the
// inputs that wait and the view that the windows show.
package live

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	recordViews = "history-"

	// The events kept for windows that are behind.
	maxEvents     = 8192
	maxEventBytes = 16 << 20
	// maxRefused and maxRefusedBytes bound the refused inputs that no window has restored yet.
	maxRefused      = 64
	maxRefusedBytes = 16 << 20

	defaultWaitLimit = 256
	maxWaitLimit     = 512
)

// Runtime implements agents.Executor and adapter.Host: it answers the commands about running sessions
// and hands the others on, and it serves the plugins of the agents.
type Runtime struct {
	next     agents.Executor
	plugins  *adapter.Plugins
	channels *adapter.Channels
	// failed records what went wrong without a caller to tell it to.
	failed func(operation string, err error)
	// Items are what an agent offers before its CLI said so, KeepRateLimits takes what an agent
	// reported. Both are set before the first command.
	Items          func(agent string) ([]agents.ComposerItem, error)
	KeepRateLimits func(plugin, agent string, windows []agents.RateWindow, plan string)

	// mu guards everything below and in the sessions and views. Nothing waits while it is held.
	mu       sync.Mutex
	sessions map[string]*session
	// A start occupies a slot while the plugin prepares its reply. Removing
	// it on revocation prevents a later grant from reviving the old request.
	starting map[*session]bool
	// views are those of the sessions, also of ended ones, and of the records that are read.
	views                   map[string]*view
	lastSession, lastRecord int

	events     []agents.SessionEvent
	eventBytes int
	// sequence is of the last event, dropped of the last one that is no longer kept.
	sequence, dropped uint64
	refused           []agents.SessionEvent
	refusedBytes      int
	// more is closed, and replaced, when there is an event.
	more chan struct{}
}

// New answers the commands about running sessions over next, and serves the plugins on channels.
func New(next agents.Executor, plugins *adapter.Plugins, channels *adapter.Channels, failed func(operation string, err error)) *Runtime {
	r := &Runtime{
		next: next, plugins: plugins, channels: channels, failed: failed,
		sessions: map[string]*session{}, starting: map[*session]bool{}, views: map[string]*view{}, more: make(chan struct{}),
	}
	channels.Host = r
	return r
}

type nothing struct{}

// Execute runs one command of agents.Client.
func (r *Runtime) Execute(ctx context.Context, command string, payload, result any) error {
	switch command {
	case "agents.sessions":
		return agents.Handle(ctx, payload, result, r.list)
	case "agents.start":
		return agents.Handle(ctx, payload, result, r.start)
	case "agents.prompt":
		return agents.Handle(ctx, payload, result, r.prompt)
	case "agents.updateQueue":
		return agents.Handle(ctx, payload, result, r.updateQueue)
	case "agents.cancel":
		return agents.Handle(ctx, payload, result, r.cancel)
	case "agents.respondQuestion":
		return agents.Handle(ctx, payload, result, r.respondQuestion)
	case "agents.respondPermission":
		return agents.Handle(ctx, payload, result, r.respondPermission)
	case "agents.setConfigOption":
		return agents.Handle(ctx, payload, result, r.setConfigOption)
	case "agents.close":
		return agents.Handle(ctx, payload, result, r.close)
	case "agents.waitEvents":
		return agents.Handle(ctx, payload, result, r.waitEvents)
	case "agents.composerSuggest":
		return agents.Handle(ctx, payload, result, r.suggest)
	case "agents.projection":
		request, ok := payload.(agents.ViewRequest)
		if !ok && agents.ConvertJSON(payload, &request) != nil {
			return invalid("agents.invalidPayload", "Invalid agent command payload")
		}
		switch request.Op {
		case agents.ViewOpen:
			return agents.Handle(ctx, payload, result, r.openView)
		case agents.ViewRead:
			return agents.Handle(ctx, payload, result, r.readView)
		case agents.ViewPage:
			return agents.Handle(ctx, payload, result, r.showPage)
		case agents.ViewClear:
			return agents.Handle(ctx, payload, result, r.clearView)
		case agents.ViewRelease:
			return agents.Handle(ctx, payload, result, r.releaseView)
		}
	}
	return r.next.Execute(ctx, command, payload, result)
}

func invalid(details, message string) error {
	return agents.Refuse(coreapi.CodeInvalidRequest, details, message)
}

// AgentsChanged ends the sessions of agents that are gone or may not run any more, and takes what Lithe
// may not read any more out of the views.
func (r *Runtime) AgentsChanged() {
	known := r.plugins.Agents()
	r.mu.Lock()
	defer r.mu.Unlock()
	for s := range r.starting {
		if agent := known.Find(s.agent.Key); agent == nil || !agent.MayRun {
			delete(r.starting, s)
		}
	}
	for _, s := range r.sessions {
		if agent := known.Find(s.agent.Key); agent == nil || !agent.MayRun {
			r.end(s, endClosed, true)
		}
	}
	for _, v := range r.views {
		if v.recorded && !r.readable(v.owner) {
			v.clearRecorded()
		}
	}
}

// readable says whether Lithe may show the records of an agent. A view of no agent shows any.
func (r *Runtime) readable(key string) bool {
	agent := r.plugins.Agents().Find(key)
	return key == "" || agent != nil && agent.MayReadSessions
}

func (r *Runtime) list(context.Context, nothing) (agents.LiveSessions, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	running := agents.LiveSessions{Sessions: []agents.LiveSession{}}
	for _, s := range r.sessions {
		of := agents.LiveSession{
			Session: s.id, PluginID: s.agent.PluginID, AgentID: s.agent.AgentID, ActiveTurn: s.active, AgentSessionID: s.agentSession,
			PendingPermissions: []string{}, Interaction: s.interaction(), ComposerItems: s.items,
		}
		for _, pending := range s.pending {
			of.PendingPermissions = append(of.PendingPermissions, pending.Permission)
		}
		running.Sessions = append(running.Sessions, of)
	}
	slices.SortFunc(running.Sessions, func(a, b agents.LiveSession) int {
		return cmp.Or(cmp.Compare(len(a.Session), len(b.Session)), cmp.Compare(a.Session, b.Session))
	})
	return running, nil
}

// session is the running session of an ID. r.mu is held.
func (r *Runtime) session(id string) (*session, error) {
	if s := r.sessions[id]; s != nil {
		return s, nil
	}
	return nil, agents.Refuse(coreapi.CodeEntryNotFound, "agents.unknownSession", "The agent session is not running.")
}

// push shows an event of a session and tells the windows about it. r.mu is held.
func (r *Runtime) push(id string, event agents.Event) {
	r.sequence++
	if v := r.views[id]; v != nil {
		v.apply(&event)
		if event.Kind == "exited" {
			v.header.ExitSequence = r.sequence
		}
	}
	entry := agents.SessionEvent{Sequence: r.sequence, Session: id, Event: agents.Event{Kind: event.Kind}}
	switch event.Kind {
	case "turnStarted", "turnEnded", "questionAnswered", "inputResolved":
		// The windows act on these; what the others say is in the view.
		entry.Event = event
	}
	if event.Kind == "inputResolved" && !event.Accepted {
		entry.Event.Message = ""
		r.refused = append(r.refused, entry)
		r.refusedBytes += eventSize(&entry)
	}
	r.events = append(r.events, entry)
	r.eventBytes += eventSize(&entry)
	for len(r.events) > maxEvents || r.eventBytes > maxEventBytes {
		r.dropped = r.events[0].Sequence
		r.eventBytes -= eventSize(&r.events[0])
		r.events[0] = agents.SessionEvent{}
		r.events = r.events[1:]
	}
	close(r.more)
	r.more = make(chan struct{})
}

// eventSize is about how much memory an event holds beyond that of every event.
func eventSize(entry *agents.SessionEvent) int {
	size := len(entry.Event.Message)
	if content := entry.Event.Content; content != nil {
		size += len(content.Text)
		for _, attached := range content.Attachments {
			size += len(attached.Path)
		}
	}
	return size
}

func (r *Runtime) waitEvents(ctx context.Context, request agents.WaitRequest) (agents.EventBatch, error) {
	timeout := time.NewTimer(min(time.Duration(request.TimeoutMilliseconds)*time.Millisecond, agents.MaxWait))
	defer timeout.Stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refused = slices.DeleteFunc(r.refused, func(entry agents.SessionEvent) bool {
		restored := slices.Contains(request.Acknowledge, entry.Sequence)
		if restored {
			r.refusedBytes -= eventSize(&entry)
		}
		return restored
	})
	for waiting := true; waiting && r.sequence <= request.After; {
		more := r.more
		r.mu.Unlock()
		select {
		case <-more:
		case <-timeout.C:
			waiting = false
		case <-ctx.Done():
			waiting = false
		}
		r.mu.Lock()
	}
	if err := ctx.Err(); err != nil {
		return agents.EventBatch{}, err
	}
	batch := agents.EventBatch{Next: r.sequence, Missed: request.After < r.dropped}
	shown := func(entry *agents.SessionEvent) bool {
		return len(request.Sessions) == 0 || slices.Contains(request.Sessions, entry.Session)
	}
	if request.After > r.sequence {
		return batch, nil
	}
	left := min(cmp.Or(max(request.Limit, 0), defaultWaitLimit), maxWaitLimit)
	// The sequences of the events have no gaps.
	for i := int(max(request.After, r.dropped) - r.dropped); i < len(r.events) && left > 0; i++ {
		entry := &r.events[i]
		left--
		batch.Next = entry.Sequence
		if shown(entry) {
			batch.Events = append(batch.Events, *entry)
		}
	}
	for i := range r.refused {
		if entry := &r.refused[i]; entry.Sequence <= batch.Next && shown(entry) {
			batch.Recoveries = append(batch.Recoveries, *entry)
		}
	}
	return batch, nil
}

func (r *Runtime) openView(_ context.Context, request agents.ViewRequest) (agents.Started, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastRecord++
	id := recordViews + strconv.Itoa(r.lastRecord)
	v := newView(request.Agent, request.Cwd)
	v.header = agents.Header{Exit: &agents.Exit{Reason: "recorded"}}
	r.views[id] = v
	return agents.Started{Session: id}, nil
}

func (r *Runtime) releaseView(_ context.Context, request agents.ViewRequest) (nothing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.views, request.Session)
	return nothing{}, nil
}

// view is the view of an ID. r.mu is held.
func (r *Runtime) view(id string) (*view, error) {
	if v := r.views[id]; v != nil {
		return v, nil
	}
	return nil, invalid("agents.unknownSession", "The transcript was released.")
}

func (r *Runtime) readView(_ context.Context, request agents.ViewRequest) (agents.ViewUpdate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, err := r.view(request.Session)
	if err != nil {
		return agents.ViewUpdate{}, err
	}
	return v.read(request.After), nil
}

func (r *Runtime) showPage(_ context.Context, request agents.ViewRequest) (agents.PageShown, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, err := r.view(request.Session)
	viewer := strings.HasPrefix(request.Session, recordViews)
	switch {
	case err != nil:
		return agents.PageShown{}, err
	case !r.readable(v.owner):
		return agents.PageShown{}, agents.Refuse(coreapi.CodePermissionDenied, "agentSessions.readNotGranted", "Session history access was withdrawn.")
	case request.End <= request.Start:
		return agents.PageShown{}, invalid("agentSessions.invalidPage", "The loaded byte range is empty.")
	case viewer && !v.fits(request.Messages):
		return agents.PageShown{}, invalid("agentSessions.invalidPage", "The page exceeds the viewer window.")
	}
	return agents.PageShown{Restarted: v.page(request.Ticket, pageRange{request.Start, request.End, request.Before}, request.Messages, viewer, request.Replace)}, nil
}

func (r *Runtime) clearView(_ context.Context, request agents.ViewRequest) (nothing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, err := r.view(request.Session)
	if err == nil && request.Ticket > v.ticket {
		v.clearRecorded()
		v.ticket, v.restarted = request.Ticket, false
	}
	return nothing{}, err
}
