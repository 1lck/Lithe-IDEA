package workbench

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
)

// This file is what the AI management window's Agents page asks of the host to know the agents'
// CLIs: the installation the host resolves for each agent and its version, the update command of
// an agent run in the background, and the installers a plugin declares for a CLI that is missing.
//
// The Agents page resolves tools through the global toolchain layers (root ""). An update
// offered by a failed conversation resolves the tool in that conversation's workspace. Both
// update paths run in the user's home directory after confirmation. Installers use
// settingsCommandInstalls and write to the managed prefix or the tool's directory in the user's
// storage.

const (
	// agentUpdateTimeout bounds one agent's update command. A CLI's own updater downloads a
	// package, so it gets as long as an installer does rather than a prompt's timeout.
	agentUpdateTimeout = 10 * time.Minute
	// cliProbeParallel bounds how many agents' tools resolve at once.
	cliProbeParallel = 4
)

// aiWindowCLIs is the window's aiwindow.CLIHost.
type aiWindowCLIs struct {
	app *App
	// timeout bounds one update command; zero is agentUpdateTimeout. A test shortens it.
	timeout time.Duration
}

var _ aiwindow.CLIHost = aiWindowCLIs{}

// Probe resolves each agent's tool for no project, as any run of it would outside a project, and
// keeps the version the resolution read. An agent that names no tool has no entry, and neither
// has one whose resolution ended because the window closed.
func (h aiWindowCLIs) Probe(ctx context.Context, list []aiwindow.Agent) map[string]aiwindow.CLIProbe {
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		found   = make(map[string]aiwindow.CLIProbe, len(list))
		limit   = make(chan struct{}, cliProbeParallel)
		resolve = func(agent aiwindow.Agent) {
			probe, ok := h.probe(ctx, agent)
			if !ok {
				return
			}
			mu.Lock()
			found[agent.Key] = probe
			mu.Unlock()
		}
	)
	for _, agent := range list {
		if agent.Tool == "" {
			continue
		}
		limit <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-limit; wg.Done() }()
			resolve(agent)
		}()
	}
	wg.Wait()
	return found
}

// probe resolves one agent's CLI. It is false when the answer is not worth keeping because ctx
// ended.
func (h aiWindowCLIs) probe(ctx context.Context, agent aiwindow.Agent) (aiwindow.CLIProbe, bool) {
	selection, err := h.app.resolvePluginToolSelection(ctx, "", agent.PluginID, agent.Tool)
	switch {
	case ctx.Err() != nil:
		return aiwindow.CLIProbe{}, false
	case err == nil:
		return aiwindow.CLIProbe{Path: selection.Executable, Version: selection.Version}, true
	case agentchat.ToolMissing(err):
		return aiwindow.CLIProbe{Missing: true}, true
	}
	// A CLI the user pinned that is gone, or a manifest that cannot be read: the page says the
	// CLI cannot be resolved, and the log keeps why.
	h.app.backgroundFailedIn(ctx, "ai_window_cli_probe", err)
	return aiwindow.CLIProbe{Failed: true}, true
}

// Update runs the agent's update command in the user's home directory, outside any project and
// any terminal, and reports each line it prints. The tool is resolved again when the command is
// about to run, so an update never runs a CLI that was removed since the page looked.
func (h aiWindowCLIs) Update(ctx context.Context, run aiwindow.UpdateRun, output func(line string)) error {
	root := run.Recovery.Workspace
	selection, err := h.app.resolvePluginToolSelection(ctx, root, run.Agent.PluginID, run.Agent.Tool)
	if err != nil {
		if agentchat.ToolMissing(err) {
			return &aiwindow.UpdateError{ExitCode: -1, Missing: true}
		}
		return &aiwindow.UpdateError{ExitCode: -1, Err: err}
	}
	if run.Recovery.Agent != "" && (selection.Executable != run.Recovery.Path || selection.Version != run.Recovery.Version) {
		return &aiwindow.UpdateError{ExitCode: -1, Check: aiwindow.CLISelectionChanged}
	}
	home, _ := os.UserHomeDir()
	limit := h.timeout
	if limit <= 0 {
		limit = agentUpdateTimeout
	}
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	lines := &commandOutputLines{send: output}
	process, err := buildprocess.Start(limited, buildprocess.Spec{
		Kind:             processledger.KindProcess,
		Executable:       selection.Executable,
		Arguments:        run.Arguments,
		WorkingDirectory: home,
		Environment:      applyToolchainSelection(nil, selection),
	}, lines.write)
	if err != nil {
		return &aiwindow.UpdateError{ExitCode: -1, Err: err}
	}
	waitErr := process.Wait()
	lines.flush()
	switch {
	case ctx.Err() != nil:
		// The user closed the dialog, which stops the command: the page shows it as skipped.
		return &aiwindow.UpdateError{ExitCode: -1, Err: ctx.Err()}
	case limited.Err() != nil:
		return &aiwindow.UpdateError{ExitCode: -1, TimedOut: true}
	case waitErr == nil:
		if run.Recovery.Agent != "" {
			checked, err := h.app.resolvePluginToolSelection(ctx, root, run.Agent.PluginID, run.Agent.Tool)
			if err != nil || checked.Version == "" || checked.Version == run.Recovery.Version {
				return &aiwindow.UpdateError{ExitCode: -1, Check: aiwindow.CLIVersionUnchanged, Err: err}
			}
			if err := h.app.checkUpdatedCLI(ctx, run, checked.Version); err != nil {
				return &aiwindow.UpdateError{ExitCode: -1, Check: aiwindow.CLIModelCheckFailed, Updated: true, Err: err}
			}
		}
		return nil
	}
	code := -1
	var exit *exec.ExitError
	if errors.As(waitErr, &exit) {
		code = exit.ExitCode()
	}
	return &aiwindow.UpdateError{ExitCode: code}
}

// Offer prepares the install dialog of one installer of the agent's plugin: what the settings
// window's dialog for the same installer shows.
func (h aiWindowCLIs) Offer(ctx context.Context, pluginID, installer string) (commandinstall.Offer, error) {
	return settingsCommandInstalls{app: h.app}.Offer(ctx, pluginID, installer)
}

// Install runs the installer the user confirmed, as the settings window does, and records where
// its commands landed so the plugin's later launches find them.
func (h aiWindowCLIs) Install(ctx context.Context, pluginID, installer, target string, output func(string), progress func(pluginruntime.Progress)) (string, error) {
	return settingsCommandInstalls{app: h.app}.Install(ctx, pluginID, installer, target, output, progress)
}
