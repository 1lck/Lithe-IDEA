package runtime

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"strings"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/pty"
)

const owner = "alma-herdr"

// The daemon supplies the base environment. Do not copy the host editor's
// entire environment into a persistent terminal or its labels.
func (b *LiveBackend) runHeld(ctx context.Context, id string, spec core.LaunchSpec, path string) (pty.Driver, error) {
	cfg := pty.LaunchConfigFromSpec(id, spec)
	cfg.InheritEnv = new(bool)
	binary, args, env := pty.BuildCommand(cfg)
	if resolved, err := exec.LookPath(binary); err == nil {
		binary = resolved
	}
	vars := map[string]string{"PATH": os.Getenv("PATH")}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	labels := map[string]string{"app": owner, "agent": string(spec.Agent), "folder": spec.Cwd}
	for k, v := range map[string]string{
		"project": b.cfg.Project, "conversation": spec.SessionID, "transcript": path, "model": spec.Model,
		"effort": spec.Effort, "permission": spec.PermissionMode,
	} {
		if v != "" {
			labels[k] = v
		}
	}
	if spec.ResumeID != "" {
		labels["conversation"] = spec.ResumeID
	}
	return b.held.Run(ctx, spec.Agent, hc.Spec{
		Argv: append([]string{binary}, args...), Env: vars, Cwd: spec.Cwd,
		Labels: labels, Cols: spec.Cols, Rows: spec.Rows, Colors: spec.Colors,
	})
}

// Restore before scanning disk so even a CLI still waiting at its first trust
// prompt has a session, and Claude's process registry won't mark it external.
func (b *LiveBackend) restoreHeld(ctx context.Context, records []hc.Record) {
	for _, r := range records {
		l := r.Labels
		agent := core.AgentKind(l["agent"])
		cwd := l["folder"]
		if !r.Live() || l["app"] != owner || !agent.Valid() || cwd == "" {
			continue
		}
		if project := b.cfg.Project; project != "" && !sameDir(project, cmp.Or(l["project"], cwd)) {
			continue
		}
		id := "hc:" + r.Address
		b.mu.RLock()
		colors, existing := b.colors, b.sessions[id]
		b.mu.RUnlock()
		if existing != nil {
			continue
		}
		term := b.held.Attach(ctx, agent, r, colors, 120, 36)
		st := newSessionState(core.Session{
			ID: id, SessionID: l["conversation"], Agent: agent, Cwd: cwd,
			WorkspaceID: b.ensureWorkspace(cwd, ""), LastActive: r.Created(),
			Attached: true, Status: core.StatusIdle,
		}, nil, term)
		st.live.launchedAt = r.Created()
		st.live.choice = launchChoice{model: l["model"], effort: l["effort"], permission: l["permission"], at: r.Created()}
		st.showChoice()
		b.mu.Lock()
		b.sessions[id] = st
		b.mu.Unlock()
		if path := l["transcript"]; path != "" {
			b.bindTranscript(id, l["conversation"], path)
		}
	}
}

// Retry label updates after connection loss. Never wait for RPC under b.mu.
func (b *LiveBackend) syncHeld(ctx context.Context, records []hc.Record) {
	byAddress := make(map[string]hc.Record, len(records))
	for _, r := range records {
		byAddress[r.Address] = r
	}
	b.mu.RLock()
	pending := make(map[string]map[string]string)
	for _, st := range b.sessions {
		t, ok := st.driver.(*hc.Terminal)
		if !ok || st.session.TranscriptPath == "" {
			continue
		}
		r := byAddress[t.Address()]
		if r.Live() && (r.Labels["conversation"] != st.session.SessionID || r.Labels["transcript"] != st.session.TranscriptPath) {
			pending[r.Address] = map[string]string{"conversation": st.session.SessionID, "transcript": st.session.TranscriptPath}
		}
	}
	b.mu.RUnlock()
	for addr, labels := range pending {
		_ = b.held.SetLabels(ctx, addr, labels)
	}
}
