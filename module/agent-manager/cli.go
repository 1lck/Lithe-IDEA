package main

import (
	"context"
	"errors"
	"os"
	"regexp"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

const (
	cliFunction   = "agentAdapter.cli"
	leaseVariable = "LITHE_AGENT_SESSION_LEASE"
)

type cliStatus struct {
	Version int    `json:"version"`
	State   string `json:"state"`
	Current string `json:"current,omitempty"`
	Latest  string `json:"latest,omitempty"`
}

var cliVersion = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+_-]{0,63}$`)

func (s cliStatus) valid() bool {
	if s.Version != 1 || (s.Latest != "" && !cliVersion.MatchString(s.Latest)) {
		return false
	}
	switch s.State {
	case "missing":
		return s.Current == ""
	case "ready":
		return cliVersion.MatchString(s.Current)
	case "outdated":
		return cliVersion.MatchString(s.Current) && s.Latest != "" && s.Latest != s.Current
	}
	return false
}

var errCLI = errors.New("CLI unavailable or workspace changed")

// Only a positive user response supplies confirmed. Never interpret plugin text as a command.
func (w *workspace) requestCLI(ctx context.Context, set *pluginSet, p *place, a agents.CatalogAgent, confirmed *cliStatus) (cliStatus, error) {
	var status cliStatus
	contract := set.managed[a.PluginID]
	if contract == nil || !a.MayRun || !p.trusted || !p.matchesFolder(w.project.Root) || ctx.Err() != nil {
		return status, errCLI
	}
	params := map[string]any{"version": 1, "method": "cli/status", "agentID": a.AgentID, "context": p.reference}
	timeout := hostTimeout
	if confirmed != nil {
		if !contract.Update || !confirmed.valid() || confirmed.State != "outdated" {
			return status, errCLI
		}
		params["method"], params["current"], params["target"] = "cli/update", confirmed.Current, confirmed.Latest
		timeout = 2 * time.Minute
	}
	places, err := w.m.places()
	current := places[p.reference.ID()]
	if err != nil || current == nil || *current != *p || w.m.plugins.Load() != set || ctx.Err() != nil {
		return status, errCLI
	}
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
	}
	if timeout < time.Millisecond {
		return status, context.DeadlineExceeded
	}
	if err := w.m.channels.Call(a.PluginID, cliFunction, params, &status, timeout); err != nil {
		return status, err
	}
	if !status.valid() || ctx.Err() != nil || w.m.plugins.Load() != set || *w.place.Load() != *p ||
		(confirmed != nil && (status.State != "ready" || status.Current != confirmed.Latest)) {
		return cliStatus{}, errCLI
	}
	return status, nil
}

func (w *workspace) cliLease(ctx context.Context, set *pluginSet, root, plugin, tool string) (agentchat.Tool, error) {
	p := w.place.Load()
	for _, a := range set.catalog {
		if a.PluginID != plugin || a.Tool != tool || !p.matchesFolder(root) {
			continue
		}
		status, err := w.requestCLI(ctx, set, p, a, nil)
		if err != nil {
			return agentchat.Tool{}, err
		}
		if status.State == "missing" {
			return agentchat.Tool{}, &coreapi.ToolUnavailableError{Tool: tool, Code: toolNotFound}
		}
		path, err := os.Executable()
		return agentchat.Tool{Path: path, Environment: map[string]string{leaseVariable: "1"}}, err
	}
	return agentchat.Tool{}, errCLI
}

func (w *workspace) resetCLIStates() {
	w.cliGeneration++
	w.cliStates = nil
	w.cliAutoChecked = false
}

func (w *workspace) AgentCLIStatus(a agents.CatalogAgent) agentchat.AgentCLIStatus {
	set, p := w.m.plugins.Load(), w.place.Load()
	contract := set.managed[a.PluginID]
	if contract == nil || !a.MayRun || !p.trusted || p.remote {
		return agentchat.AgentCLIStatus{}
	}
	st := w.cliStates[a.Key()]
	st.Managed = true
	st.CanUpdate = contract.Update
	return st
}

func (w *workspace) AutoCheckAgentCLIs() {
	if w.cliAutoChecked {
		return
	}
	set, p := w.m.plugins.Load(), w.place.Load()
	if !p.trusted || p.remote || len(set.managed) == 0 {
		return
	}
	w.cliAutoChecked = true
	w.checkAllManagedCLIs(set, p, true)
}

func (w *workspace) CheckAllAgentCLIs() {
	set, p := w.m.plugins.Load(), w.place.Load()
	if !p.trusted || p.remote || len(set.managed) == 0 {
		return
	}
	w.cliAutoChecked = true
	w.checkAllManagedCLIs(set, p, false)
}

func (w *workspace) checkAllManagedCLIs(set *pluginSet, p *place, silent bool) {
	for _, a := range set.catalog {
		if set.managed[a.PluginID] != nil && a.MayRun {
			w.checkCLILauncher(set, p, a, nil, silent)
		}
	}
}

func (w *workspace) CheckAgentCLI(a agents.CatalogAgent) {
	set, p := w.m.plugins.Load(), w.place.Load()
	w.checkCLILauncher(set, p, a, nil, false)
}

func (w *workspace) UpdateAgentCLI(a agents.CatalogAgent) {
	set, p := w.m.plugins.Load(), w.place.Load()
	if !w.canRequestCLI(set, p, a, nil) || !set.managed[a.PluginID].Update {
		return
	}
	st := w.cliStates[a.Key()]
	if st.State == "outdated" && st.Current != "" && st.Latest != "" {
		confirmed := cliStatus{Version: 1, State: "outdated", Current: st.Current, Latest: st.Latest}
		w.promptCLIUpdate(set, p, a, confirmed)
		return
	}
	w.checkCLILauncher(set, p, a, nil, false)
}

func (w *workspace) setCLIState(key string, update func(*agentchat.AgentCLIStatus)) {
	if w.cliStates == nil {
		w.cliStates = map[string]agentchat.AgentCLIStatus{}
	}
	st := w.cliStates[key]
	update(&st)
	w.cliStates[key] = st
	w.Invalidate()
}

func (s cliStatus) notice(lang i18n.Language, agent string) string {
	switch s.State {
	case "missing":
		return i18n.SharedFormat(lang, "desktop.agents.launcher.missingNotice", map[string]string{"agent": agent})
	case "outdated":
		return i18n.SharedFormat(lang, "desktop.agents.launcher.outdatedNotice", map[string]string{"agent": agent, "version": s.Current})
	default:
		return i18n.SharedFormat(lang, "desktop.agents.launcher.readyNotice", map[string]string{"agent": agent, "version": s.Current})
	}
}

func (w *workspace) confirmCLIUpdate(generation uint64, set *pluginSet, p *place, a agents.CatalogAgent, s cliStatus) {
	if generation == w.cliGeneration {
		w.checkCLILauncher(set, p, a, &s, false)
	}
}

func (w *workspace) promptCLIUpdate(set *pluginSet, p *place, a agents.CatalogAgent, s cliStatus) {
	generation := w.cliGeneration
	w.NotifyActions(agentchat.Notice{
		Title:   s.notice(w.language, a.DisplayName),
		Kind:    ui.ToastWarning,
		Action:  i18n.SharedFormat(w.language, "desktop.agents.launcher.updateAction", map[string]string{"version": s.Latest}),
		Dismiss: i18n.Shared(w.language, "desktop.agents.updateCancel"),
		Act: func() {
			w.confirmCLIUpdate(generation, set, p, a, s)
		},
	})
}

// Checks and updates share a single slot per agent. A confirmation applies
// only to the versions that the user saw and the current workspace.
func (w *workspace) canRequestCLI(set *pluginSet, p *place, a agents.CatalogAgent, confirmed *cliStatus) bool {
	if w.m.plugins.Load() != set || *w.place.Load() != *p || !p.trusted || p.remote || !a.MayRun {
		return false
	}
	contract := set.managed[a.PluginID]
	if contract == nil || !slices.ContainsFunc(set.catalog, func(current agents.CatalogAgent) bool {
		return current.PluginID == a.PluginID && current.AgentID == a.AgentID && current.MayRun
	}) {
		return false
	}
	st := w.cliStates[a.Key()]
	if st.Checking || st.Updating {
		return false
	}
	if confirmed == nil {
		return true
	}
	return contract.Update && confirmed.valid() && confirmed.State == "outdated" &&
		st.State == "outdated" && st.Current == confirmed.Current && st.Latest == confirmed.Latest
}

func (w *workspace) applyCLILauncherResult(generation uint64, set *pluginSet, p *place, a agents.CatalogAgent, confirmed *cliStatus, silent bool, s cliStatus, err error) {
	if generation != w.cliGeneration || w.project.Context.Err() != nil || *w.place.Load() != *p || w.m.plugins.Load() != set {
		return
	}
	w.setCLIState(a.Key(), func(st *agentchat.AgentCLIStatus) {
		st.Checking = false
		st.Updating = false
		if err != nil {
			st.State, st.Latest = "error", ""
			return
		}
		st.State = s.State
		st.Current = s.Current
		st.Latest = s.Latest
	})
	if silent {
		return
	}
	if err != nil {
		w.NotifyError(i18n.SharedFormat(w.language, "desktop.agents.launcher.requestFailed", map[string]string{"agent": a.DisplayName}))
		return
	}
	if s.State == "outdated" && set.managed[a.PluginID].Update && confirmed == nil {
		w.promptCLIUpdate(set, p, a, s)
		return
	}
	w.NotifyActions(agentchat.Notice{Title: s.notice(w.language, a.DisplayName), Kind: ui.ToastInfo})
}

func (w *workspace) checkCLILauncher(set *pluginSet, p *place, a agents.CatalogAgent, confirmed *cliStatus, silent bool) {
	if !w.canRequestCLI(set, p, a, confirmed) {
		return
	}
	generation := w.cliGeneration
	key := a.Key()
	w.setCLIState(key, func(st *agentchat.AgentCLIStatus) {
		if confirmed != nil {
			st.Updating = true
		} else {
			st.Checking = true
		}
	})
	w.Background(w.project.Context, 0, func(ctx context.Context) func() {
		s, err := w.requestCLI(ctx, set, p, a, confirmed)
		return func() {
			w.applyCLILauncherResult(generation, set, p, a, confirmed, silent, s, err)
		}
	})
}
