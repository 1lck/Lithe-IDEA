package live

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/processes"
)

// startSlack is how much earlier than its tool call a command may seem to start: clocks differ, and
// the plugin reports the call after the CLI made it.
const startSlack = 2 * time.Second

// closeIdle ends a session that nobody used for idle, unless that cuts something short.
func (r *Runtime) closeIdle(ctx context.Context, id string, idle time.Duration) (agents.IdleClose, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.session(id)
	if err != nil {
		return agents.IdleClose{}, err
	}
	if kept := s.inUse(idle); kept.Reason != "" {
		return kept, nil
	}
	if first := s.tool; !first.IsZero() {
		r.mu.Unlock()
		reason := s.commands(ctx, first.Add(-startSlack).UnixMilli())
		r.mu.Lock()
		if reason != "" {
			return agents.IdleClose{Reason: reason}, nil
		}
		// The user may have come back in the meantime.
		if kept := s.inUse(idle); kept.Reason != "" {
			return kept, nil
		}
	}
	r.end(s, endIdle, false)
	return agents.IdleClose{Closed: true}, nil
}

// inUse says why a session is not closed, without a reason when it can be. r.mu is held.
func (s *session) inUse(idle time.Duration) agents.IdleClose {
	switch left := idle - time.Since(s.used); {
	case len(s.pending) > 0 || len(s.questions) > 0:
		return agents.IdleClose{Reason: "waitingForUser"}
	case s.active != 0 || s.closed || len(s.queue) > 0 || s.steering != nil:
		return agents.IdleClose{Reason: "working"}
	case s.agentSession == "" || !s.resumed && s.last == 0:
		return agents.IdleClose{Reason: "notResumable"}
	case left > 0:
		return agents.IdleClose{Reason: "recentlyActive", RetryAfterMilliseconds: left.Milliseconds() + 1}
	}
	return agents.IdleClose{}
}

// commands says why the processes of a session keep it: one that the CLI started since a time, in
// milliseconds since 1970, may be a command of the agent that goes on.
func (s *session) commands(ctx context.Context, since int64) string {
	table, err := processes.Read(ctx)
	if err != nil {
		return "processesUnknown"
	}
	cli := int32(s.process.Pid())
	started := map[*processes.Process]bool{}
	for _, p := range table {
		if p.ID == cli {
			for _, each := range table.Tree(p) {
				started[each] = true
			}
		}
	}
	if len(started) == 0 {
		return ""
	}
	for _, p := range table {
		// One whose parent ended is not in the tree any more.
		if p.ID != cli && p.Started >= since && (started[p] || s.process.Owns(int(p.ID))) {
			return "commandsRunning"
		}
	}
	return ""
}
