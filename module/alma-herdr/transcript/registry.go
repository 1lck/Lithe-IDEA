package transcript

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"alma-herdr/core"
)

// DiscoveredSession describes a coding-agent transcript file found on disk.
type DiscoveredSession struct {
	Agent     core.AgentKind `json:"agent"`
	SessionID string         `json:"session_id"`
	Path      string         `json:"path"`
	Cwd       string         `json:"cwd,omitempty"`
	Title     string         `json:"title,omitempty"`
	StartedAt time.Time      `json:"started_at,omitempty"`
	UpdatedAt time.Time      `json:"updated_at,omitempty"`
	Size      int64          `json:"size,omitempty"`
}

// DiscoverOptions controls where transcript discovery looks for session files.
type DiscoverOptions struct {
	HomeDir         string
	Cwd             string
	ExtraDirs       []string
	ClaudeConfigDir string
	CodexHome       string
	AgyDataDir      string
	TmpDir          string

	Since time.Time // skip transcripts last written before this
	Limit int       // stop after this many sessions per agent, newest first (0: all)
}

// ParseState carries cross-chunk tool-call pairing state and parser metadata
// across incremental reads.
type ParseState struct {
	Path      string
	Sidechain bool
	// Tools maps tool_call_id -> pointer to the previously parsed ChatItem so a
	// tool_result arriving in a later chunk updates and re-emits the tool call.
	Tools map[string]*core.ChatItem
}

// Parser is the unified per-agent transcript parser and discovery contract.
type Parser interface {
	Agent() core.AgentKind
	ParseLines(lines []byte, state *ParseState) []core.ChatItem
	ReadSettings(tail, head []byte, path string) core.AgentSettings
	PendingQueue(tail []byte) []core.QueuedMessage
	Discover(opts DiscoverOptions) ([]DiscoveredSession, error)
	FindTranscript(sessionID, cwd string, opts DiscoverOptions) string
}

// Registry holds parsers for all supported coding CLI agents.
type Registry struct {
	mu      sync.RWMutex
	parsers map[core.AgentKind]Parser
	order   []core.AgentKind
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{parsers: map[core.AgentKind]Parser{}}
}

// DefaultRegistry returns a Registry pre-populated with all 5 supported
// agents: claude, codex, agy, pi, and omp.
func DefaultRegistry() *Registry {
	r := NewRegistry()
	r.Register(NewClaudeParser())
	r.Register(NewCodexParser())
	r.Register(NewAgyParser())
	r.Register(NewPiParser())
	r.Register(NewOmpParser())
	return r
}

// Register installs or replaces a Parser for its Agent().
func (r *Registry) Register(p Parser) {
	if p == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := p.Agent()
	if _, exists := r.parsers[k]; !exists {
		r.order = append(r.order, k)
	}
	r.parsers[k] = p
}

// Get looks up the Parser registered for agent.
func (r *Registry) Get(agent core.AgentKind) (Parser, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.parsers[agent]
	return p, ok
}

// Agents returns the registered AgentKinds in registration order.
func (r *Registry) Agents() []core.AgentKind {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]core.AgentKind, len(r.order))
	copy(out, r.order)
	return out
}

// Open creates an incremental Reader for the transcript file at path.
func (r *Registry) Open(agent core.AgentKind, path string, opts ...OpenOption) (*Reader, error) {
	p, ok := r.Get(agent)
	if !ok {
		return nil, fmt.Errorf("transcript: unsupported agent %q", agent)
	}
	return NewReader(p, path, opts...), nil
}

// Discover lists discovered sessions for a single agent, newest first.
func (r *Registry) Discover(agent core.AgentKind, opts DiscoverOptions) ([]DiscoveredSession, error) {
	p, ok := r.Get(agent)
	if !ok {
		return nil, fmt.Errorf("transcript: unsupported agent %q", agent)
	}
	sessions, err := p.Discover(opts)
	if err != nil {
		return nil, err
	}
	sortSessionsNewest(sessions)
	return sessions, nil
}

// DiscoverAll lists discovered sessions across all registered agents, newest first.
func (r *Registry) DiscoverAll(opts DiscoverOptions) ([]DiscoveredSession, error) {
	r.mu.RLock()
	parsers := make([]Parser, 0, len(r.order))
	for _, k := range r.order {
		parsers = append(parsers, r.parsers[k])
	}
	r.mu.RUnlock()

	var all []DiscoveredSession
	for _, p := range parsers {
		list, err := p.Discover(opts)
		if err != nil {
			continue
		}
		all = append(all, list...)
	}
	sortSessionsNewest(all)
	return all, nil
}

// FindTranscript locates the JSONL transcript file for sessionID (and optional cwd).
func (r *Registry) FindTranscript(agent core.AgentKind, sessionID, cwd string, opts DiscoverOptions) string {
	p, ok := r.Get(agent)
	if !ok {
		return ""
	}
	return p.FindTranscript(sessionID, cwd, opts)
}

func sortSessionsNewest(list []DiscoveredSession) {
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].UpdatedAt.Equal(list[j].UpdatedAt) {
			return list[i].UpdatedAt.After(list[j].UpdatedAt)
		}
		return list[i].Path > list[j].Path
	})
}
