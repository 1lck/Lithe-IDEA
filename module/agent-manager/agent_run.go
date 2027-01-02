package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// The agent.run functions have another plugin put one prompt to an agent of the workspace, as a
// conversation the user sees. protocol/agent-run.md describes them.
const (
	runFunction = "agent.run"

	// maxRunPromptBytes leaves room for the JSON around the prompt in the 256 KiB a relayed call takes.
	maxRunPromptBytes = 200_000
	maxRunTitleBytes  = 256
	maxRunTextBytes   = 200_000
	// runWait is how long one agent.run.wait lasts at most, well within the relay's own limit.
	runWait = 25 * time.Second
	// keptRuns is how many runs are remembered; the oldest that ended goes first.
	keptRuns = 64
)

// agentRuns are the runs of other plugins.
type agentRuns struct {
	sync.Mutex
	known []*agentRun
}

type agentRun struct {
	id    string
	owner streamOwner
	of    *workspace
	// run is set and used on the windows' thread.
	run *agentchat.Run

	mu    sync.Mutex
	state agentchat.RunState
	// news is closed when state changes.
	news chan struct{}
}

func (r *agentRun) changed(state agentchat.RunState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state = state
	close(r.news)
	r.news = make(chan struct{})
}

func (r *agentRun) now() (agentchat.RunState, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state, r.news
}

func (m *module) registerRuns() error {
	return errors.Join(
		m.backend.Function(runFunction+".agents", m.runAgents),
		m.backend.Function(runFunction+".cancel", m.cancelRun),
		m.backend.Function(runFunction+".show", m.showRun),
		m.backend.Function(runFunction+".start", m.startRun),
		m.backend.Function(runFunction+".wait", m.waitRun),
	)
}

func runRefused(code, message string) error { return lithe.NewPluginError("agent."+code, message) }

// inWorkspace runs work on the windows' thread with the workspace of call, and answers its error.
func (m *module) inWorkspace(call *lithe.Context, work func(*workspace) error) error {
	if err := m.configure(false); err != nil {
		return err
	}
	reference := call.WorkspaceContext()
	done := make(chan error, 1)
	err := m.withPlaces(func(places map[string]*place) error {
		place := places[reference.ID()]
		if place == nil || place.reference != *reference {
			return runRefused("workspaceClosed", "The workspace is closed.")
		}
		m.guest.Post(func() {
			m.keep(place)
			done <- work(m.workspaces[reference.ID()])
			m.settle()
		})
		return nil
	})
	if err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-call.Cancellation().Context().Done():
		return context.Canceled
	}
}

// runOwner is the caller of an agent.run function. A call without a calling plugin is the host's
// own: Core names the plugin of every relayed call, so no plugin can pass for the host.
func runOwner(call *lithe.Context) (streamOwner, error) {
	if call != nil && call.Caller() == nil && call.WorkspaceContext() != nil {
		w := call.WorkspaceContext()
		return streamOwner{workspace: w.ID(), generation: w.Generation()}, nil
	}
	return generationOwner(call)
}

func (m *module) runAgents(_ json.RawMessage, call *lithe.Context) (any, error) {
	if _, err := runOwner(call); err != nil {
		return nil, err
	}
	type agent struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	listed := []agent{}
	err := m.inWorkspace(call, func(w *workspace) error {
		for _, each := range w.chat.RunnableAgents() {
			listed = append(listed, agent{each.Key(), each.DisplayName})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"agents": listed}, nil
}

func (m *module) startRun(raw json.RawMessage, call *lithe.Context) (any, error) {
	owner, err := runOwner(call)
	if err != nil {
		return nil, err
	}
	var request struct {
		Agent, Title, Prompt, Language string
		Unattended                     bool
	}
	if json.Unmarshal(raw, &request) != nil || strings.TrimSpace(request.Prompt) == "" || len(request.Prompt) > maxRunPromptBytes ||
		strings.TrimSpace(request.Title) == "" || len(request.Title) > maxRunTitleBytes || len(request.Agent) > 512 {
		return nil, runRefused("invalidRequest", "Check the title, the prompt and their limits.")
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	run := &agentRun{id: hex.EncodeToString(nonce[:]), owner: owner, state: agentchat.RunState{Phase: agentchat.RunStarting}, news: make(chan struct{})}
	err = m.inWorkspace(call, func(w *workspace) error {
		// No window of the workspace told its language yet.
		if language, ok := i18n.Parse(request.Language); ok && w.window == nil && len(w.tabs) == 0 {
			w.language = language
		}
		run.of = w
		started, err := w.chat.StartRun(w.project, agentchat.RunRequest{Agent: request.Agent, Title: request.Title, Prompt: request.Prompt, Unattended: request.Unattended, Changed: run.changed})
		run.run = started
		if err == nil {
			m.runs.keep(run)
		}
		return err
	})
	switch {
	case errors.Is(err, agentchat.ErrRunRemote):
		return nil, runRefused("remoteWorkspace", "Agents run only in workspaces on this computer.")
	case errors.Is(err, agentchat.ErrRunUntrusted):
		return nil, runRefused("untrustedWorkspace", "Trust the workspace before running an agent in it.")
	case errors.Is(err, agentchat.ErrRunNoAgent):
		return nil, runRefused("noAgent", "Install an agent plugin, or choose another agent.")
	case err != nil:
		return nil, err
	}
	return map[string]string{"runId": run.id}, nil
}

func (r *agentRuns) keep(run *agentRun) {
	r.Lock()
	defer r.Unlock()
	if len(r.known) >= keptRuns {
		for i, each := range r.known {
			if state, _ := each.now(); state.Phase.Ended() {
				r.known = append(r.known[:i:i], r.known[i+1:]...)
				break
			}
		}
	}
	r.known = append(r.known, run)
}

// find is the run raw names, if the calling plugin started it in this workspace.
func (r *agentRuns) find(raw json.RawMessage, call *lithe.Context) (*agentRun, error) {
	owner, err := runOwner(call)
	if err != nil {
		return nil, err
	}
	var request struct{ RunID string }
	if json.Unmarshal(raw, &request) == nil {
		r.Lock()
		defer r.Unlock()
		for _, run := range r.known {
			if run.id == request.RunID && run.owner == owner {
				return run, nil
			}
		}
	}
	return nil, runRefused("runNotFound", "No such run of this caller in this workspace.")
}

// waitRun answers once the state of the run is another than the one the caller knows, or after
// runWait with the same one.
func (m *module) waitRun(raw json.RawMessage, call *lithe.Context) (any, error) {
	run, err := m.runs.find(raw, call)
	if err != nil {
		return nil, err
	}
	var request struct{ State string }
	if json.Unmarshal(raw, &request) != nil {
		return nil, runRefused("invalidRequest", "The known state is a text.")
	}
	timeout := time.NewTimer(runWait)
	defer timeout.Stop()
	for {
		state, news := run.now()
		if string(state.Phase) != request.State || state.Phase.Ended() {
			return runAnswer(state), nil
		}
		select {
		case <-news:
		case <-timeout.C:
			return runAnswer(state), nil
		case <-call.Cancellation().Context().Done():
			return nil, context.Canceled
		}
	}
}

func runAnswer(state agentchat.RunState) map[string]any {
	answer := map[string]any{"state": string(state.Phase)}
	if state.Reason != "" {
		answer["reason"] = state.Reason
	}
	if state.Phase == agentchat.RunCompleted {
		text := strings.ToValidUTF8(state.Text, "")
		answer["truncated"] = len(text) > maxRunTextBytes
		if len(text) > maxRunTextBytes {
			text = strings.ToValidUTF8(text[:maxRunTextBytes], "")
		}
		answer["text"] = text
	}
	return answer
}

func (m *module) cancelRun(raw json.RawMessage, call *lithe.Context) (any, error) {
	run, err := m.runs.find(raw, call)
	if err != nil {
		return nil, err
	}
	err = m.inWorkspace(call, func(w *workspace) error {
		if w == run.of {
			w.chat.StopRun(w.project, run.run)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]bool{"cancelled": true}, nil
}

// showRun shows the conversation of the run, unless the user closed it.
func (m *module) showRun(raw json.RawMessage, call *lithe.Context) (any, error) {
	run, err := m.runs.find(raw, call)
	if err != nil {
		return nil, err
	}
	shown := false
	err = m.inWorkspace(call, func(w *workspace) error {
		shown = w == run.of && w.chat.ShowRun(w.project, run.run)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]bool{"shown": shown}, nil
}
