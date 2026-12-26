package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/ai"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

// A function can be the first operation, before any view has configured the library.
func (m *module) ensureGenerationLibrary(ctx context.Context) error {
	m.configuring.Lock()
	defer m.configuring.Unlock()
	if m.libraryReady {
		return nil
	}
	err := m.kernel.ConfigureLibrary(ctx, agents.LibraryConfig{Directory: filepath.Join(m.state, "agent-library"), UserHome: m.home, Environment: pathEnvironment(m.plugins.Load().catalog)})
	m.libraryReady = err == nil
	return err
}

type streamOwner struct {
	plugin, workspace string
	generation        uint64
}

func generationOwner(c *lithe.Context) (streamOwner, error) {
	if c == nil || c.Caller() == nil || c.WorkspaceContext() == nil {
		return streamOwner{}, lithe.NewPluginError("ai.invalidRequest", "A workspace and calling plugin are required.")
	}
	w := c.WorkspaceContext()
	return streamOwner{c.Caller().PluginID(), w.ID(), w.Generation()}, nil
}

type generationStreams struct {
	sync.Mutex
	active map[string]*generationStream
	closed bool
}
type generationStream struct {
	owner   streamOwner
	ctx     context.Context
	cancel  context.CancelFunc
	reading atomic.Bool
	parts   chan generationPart
}
type generationPart struct {
	delta string
	done  bool
	err   error
}

func (g *generationStreams) close() {
	g.Lock()
	defer g.Unlock()
	g.closed = true
	for _, s := range g.active {
		s.cancel()
	}
	clear(g.active)
}
func (s *generationStream) send(p generationPart) error {
	select {
	case s.parts <- p:
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}
func (m *module) startGeneration(raw json.RawMessage, c *lithe.Context) (any, error) {
	owner, err := generationOwner(c)
	if err != nil {
		return nil, err
	}
	req, err := parseGeneration(raw)
	if err != nil {
		return nil, err
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	id := hex.EncodeToString(nonce[:])
	g := &m.streams
	g.Lock()
	defer g.Unlock()
	if g.closed || len(g.active) >= 16 {
		return nil, lithe.NewPluginError("ai.busy", "Try again when another generation finishes.")
	}
	if g.active == nil {
		g.active = make(map[string]*generationStream)
	}
	// The start call ends before next is invoked. Use an independent, bounded lifetime.
	ctx, cancel := context.WithTimeout(context.Background(), ai.RequestTimeout)
	s := &generationStream{owner: owner, ctx: ctx, cancel: cancel, parts: make(chan generationPart, 4)}
	g.active[id] = s
	context.AfterFunc(ctx, func() { g.Lock(); delete(g.active, id); g.Unlock() })
	go func() {
		p, err := m.resolveGenerationProvider(ctx, req.ProviderID, req.Model, false)
		if err == nil {
			err = m.streamProvider(ctx, p, req, func(text string) error { return s.send(generationPart{delta: text}) })
		}
		if s.send(generationPart{done: true, err: err}) != nil {
			cancel()
		}
	}()
	return map[string]string{"streamId": id}, nil
}
func (g *generationStreams) find(raw json.RawMessage, c *lithe.Context) (*generationStream, error) {
	owner, err := generationOwner(c)
	if err != nil {
		return nil, err
	}
	var req struct {
		StreamID string `json:"streamId"`
	}
	g.Lock()
	defer g.Unlock()
	if json.Unmarshal(raw, &req) == nil {
		if s := g.active[req.StreamID]; s != nil && s.owner == owner && s.ctx.Err() == nil {
			return s, nil
		}
	}
	return nil, lithe.NewPluginError("ai.streamNotFound", "No active stream for this caller and workspace.")
}
func (m *module) cancelGeneration(raw json.RawMessage, c *lithe.Context) (any, error) {
	s, err := m.streams.find(raw, c)
	if err != nil {
		return nil, err
	}
	s.cancel()
	return map[string]bool{"cancelled": true}, nil
}
func (m *module) nextGeneration(raw json.RawMessage, c *lithe.Context) (any, error) {
	s, err := m.streams.find(raw, c)
	if err != nil {
		return nil, err
	}
	if !s.reading.CompareAndSwap(false, true) {
		return nil, lithe.NewPluginError("ai.busy", "Read one chunk at a time.")
	}
	defer s.reading.Store(false)
	select {
	case <-c.Cancellation().Context().Done():
		s.cancel()
		return nil, context.Canceled
	case <-s.ctx.Done():
		return nil, pluginGenerationError(s.ctx.Err())
	case p := <-s.parts:
		if s.ctx.Err() != nil {
			return nil, pluginGenerationError(s.ctx.Err())
		}
		if p.done {
			s.cancel()
		}
		if p.err != nil {
			return nil, pluginGenerationError(p.err)
		}
		return map[string]any{"delta": p.delta, "done": p.done}, nil
	}
}

// Hold back only a possible credential prefix, even when it spans several events.
func guardedOutput(key string, emit func(string) error) func(string, bool) error {
	pending := ""
	return func(text string, final bool) error {
		text = pending + text
		pending = ""
		if key != "" && strings.Contains(text, key) {
			return errInvalidAnswer
		}
		if !final && key != "" {
			for n := min(len(text), len(key)-1); n > 0; n-- {
				if strings.HasSuffix(text, key[:n]) {
					pending = text[len(text)-n:]
					text = text[:len(text)-n]
					break
				}
			}
		}
		if text != "" {
			return emit(text)
		}
		return nil
	}
}
