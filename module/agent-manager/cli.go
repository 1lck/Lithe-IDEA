package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

const (
	cliLaunch     = "agentAdapter.lease"
	cliFunction   = "agentAdapter.cli"
	leaseVariable = "LITHE_AGENT_SESSION_LEASE"
)

type cliContract struct {
	Version int  `json:"version"`
	Update  bool `json:"update"`
}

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
	if err := callPlugin(a.PluginID, cliFunction, params, &status, timeout); err != nil {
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
			return agentchat.Tool{}, &toolchain.UnavailableError{Tool: tool, Code: toolNotFound}
		}
		path, err := os.Executable()
		return agentchat.Tool{Path: path, Environment: map[string]string{leaseVariable: "1"}}, err
	}
	return agentchat.Tool{}, errCLI
}

func (c *chatWindow) cliActions() {
	w := c.of
	set, p := w.m.plugins.Load(), w.place.Load()
	if !p.trusted || p.remote || len(set.managed) == 0 {
		return
	}
	for _, a := range set.catalog {
		if set.managed[a.PluginID] != nil && a.MayRun && ui.Button("CLI · "+a.DisplayName).Clicked() {
			w.checkCLI(set, p, a, nil)
		}
	}
}

func (w *workspace) checkCLI(set *pluginSet, p *place, a agents.CatalogAgent, confirmed *cliStatus) {
	w.Background(w.project.Context, 0, func(ctx context.Context) func() {
		s, err := w.requestCLI(ctx, set, p, a, confirmed)
		return func() {
			if w.project.Context.Err() != nil || *w.place.Load() != *p || w.m.plugins.Load() != set {
				return
			}
			failure, state, update, dismiss := "CLI request failed: ", s.State, "Update to ", "Cancel"
			if strings.HasPrefix(w.language.Code(), "zh") {
				failure, update, dismiss = "CLI 请求失败：", "更新至 ", "取消"
				state = map[string]string{"ready": "已就绪", "missing": "未安装", "outdated": "可更新"}[s.State]
			}
			if err != nil {
				w.NotifyError(failure + a.Key())
				return
			}
			n := agentchat.Notice{Title: fmt.Sprintf("%s CLI: %s %s", a.Key(), state, s.Current), Kind: ui.ToastInfo}
			if s.State == "outdated" && set.managed[a.PluginID].Update && confirmed == nil {
				n.Action, n.Dismiss = update+s.Latest, dismiss
				n.Kind = ui.ToastWarning
				n.Act = func() { w.checkCLI(set, p, a, &s) }
			}
			w.NotifyActions(n)
		}
	})
}
