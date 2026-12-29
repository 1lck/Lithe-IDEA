package agentstest

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Agent is the agent whose sessions Session runs: one that starts conversations and goes on
// with those it recorded.
func Agent() agents.CatalogAgent {
	return agents.CatalogAgent{
		PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample", Tool: "sample-cli",
		Modes: []string{"native"}, Forms: []string{"conversation"}, MayRun: true, ReadsSessions: true, MayReadSessions: true,
	}
}

// Session is a Core that runs one session for the window that starts a conversation with Agent:
// the window reads View, then each piece Append adds to the text of its last row, the way an
// answer streams. A read waits for the next piece, as Core's does, so a test waits for what it
// looks for and not until no work is left. The window stops reading a View that ended.
type Session struct {
	Core
	View *agents.Transcript

	mu       sync.Mutex
	revision uint64
	// changed is closed at the next revision, and applied once the window has the last one.
	changed, applied chan struct{}
}

// NewSession is a session that shows view.
func NewSession(view *agents.Transcript) *Session {
	return &Session{View: view, revision: 1, changed: make(chan struct{}), applied: make(chan struct{})}
}

// EndedView is the view of a session that ended and can go on, under the ID recorded-1.
func EndedView() *agents.Transcript {
	view := agents.NewTranscript("agent-1", Agent().PluginID, Agent().AgentID)
	view.AgentSessionID, view.Exit = "recorded-1", &agents.Exit{Reason: "exited"}
	return view
}

// Append adds piece to the text of the last row. The answer is closed once the window reads on,
// having applied it.
func (s *Session) Append(piece string) (applied <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.View.Entries[len(s.View.Entries)-1].Text += piece
	return s.publish()
}

// SetText is Append for a last row that reads text from now on.
func (s *Session) SetText(text string) (applied <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.View.Entries[len(s.View.Entries)-1].Text = text
	return s.publish()
}

// Shown is closed once the window shows View as it is now and reads on, which it does not when
// View ended.
func (s *Session) Shown() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applied
}

func (s *Session) publish() <-chan struct{} {
	s.revision++
	close(s.changed)
	s.changed, s.applied = make(chan struct{}), make(chan struct{})
	return s.applied
}

func (s *Session) Execute(ctx context.Context, command string, args, result any) error {
	switch command {
	case "agents.start":
		if err := s.Core.Execute(ctx, command, args, nil); err != nil {
			return err
		}
		return answer(map[string]any{"session": s.View.Session}, result)
	case "agents.projection":
		if args.(agents.ViewRequest).Op == agents.ViewRead {
			s.mu.Lock()
			defer s.mu.Unlock()
			return answer(agents.ViewUpdate{
				Reset: true, Revision: s.revision, Room: true,
				Rows: s.View.Entries, Header: &s.View.Header, Files: &s.View.Files, Opening: s.View.Opening,
			}, result)
		}
	case "agents.waitEvents":
		return s.wait(ctx, args.(agents.WaitRequest), result)
	}
	return s.Core.Execute(ctx, command, args, result)
}

// wait answers a read of the window's events: one for each revision, by its number. The window has read
// View when it asks for what follows the last.
func (s *Session) wait(ctx context.Context, request agents.WaitRequest, result any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(request.Sessions) == 0 {
		// The window asks where the events of the session it starts will begin.
		return answer(agents.EventBatch{Next: s.revision - 1}, result)
	}
	if request.After == s.revision {
		select {
		case <-s.applied:
		default:
			close(s.applied)
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-changed:
		}
		s.mu.Lock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return answer(agents.EventBatch{Next: s.revision, Events: []agents.SessionEvent{
		{Sequence: s.revision, Session: s.View.Session, Event: agents.Event{Kind: "message"}},
	}}, result)
}

func answer(value, result any) error {
	encoded, err := json.Marshal(value)
	if err != nil || result == nil {
		return err
	}
	return json.Unmarshal(encoded, result)
}
