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
	// piece is what the last revision added, "" when it changed more than that; changed is
	// closed at the next revision, and applied once the window has the last one.
	piece            string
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
	return s.publish(piece)
}

// SetText is Append for a last row that reads text, for which the window reads View again.
func (s *Session) SetText(text string) (applied <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.View.Entries[len(s.View.Entries)-1].Text = text
	return s.publish("")
}

// Shown is closed once the window shows View as it is now and reads on, which it does not when
// View ended.
func (s *Session) Shown() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applied
}

func (s *Session) publish(piece string) <-chan struct{} {
	s.revision, s.piece = s.revision+1, piece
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
		if request, ok := args.(map[string]any); ok && request["op"] == "read" {
			s.mu.Lock()
			defer s.mu.Unlock()
			return answer(map[string]any{
				"reset": true, "revision": s.revision, "room": true,
				"rows": s.View.Entries, "header": s.View.Header, "files": s.View.Files, "opening": s.View.Opening,
			}, result)
		}
	case "agents.waitEvents":
		if views, ok := args.(map[string]any)["views"].(map[string]uint64); ok {
			return s.wait(ctx, views[s.View.Session], result)
		}
		return answer(map[string]any{"next": 1}, result)
	}
	return s.Core.Execute(ctx, command, args, result)
}

// wait answers a read of the window, which has View as of revision seen, zero for not at all.
func (s *Session) wait(ctx context.Context, seen uint64, result any) error {
	if seen == 0 {
		return answer(map[string]any{"next": 1}, result)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if seen == s.revision {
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
	if s.piece != "" && seen == s.revision-1 {
		return answer(map[string]any{"next": s.revision, "inline": map[string]any{
			s.View.Session: map[string]any{"revision": s.revision, "room": true, "at": len(s.View.Entries) - 1, "text": s.piece},
		}}, result)
	}
	// An event of the session has the window read the view.
	return answer(map[string]any{"next": s.revision, "events": []any{
		map[string]any{"sequence": s.revision, "session": s.View.Session, "event": map[string]any{"kind": "message"}},
	}}, result)
}

func answer(value, result any) error {
	encoded, err := json.Marshal(value)
	if err != nil || result == nil {
		return err
	}
	return json.Unmarshal(encoded, result)
}
