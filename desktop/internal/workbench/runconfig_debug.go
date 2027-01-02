package workbench

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// Debugging a configuration of a kind a plugin declares. The kind says how: its build tool starts
// the program listening on a port and a registered adapter attaches (build_connection_debug.go),
// or an adapter of the same plugin starts the program from the DAP arguments Core fills with the
// configuration's values. Either way the configuration's steps before launch run first, and the
// run and the debug session end together.

// declaredDebug is how debug starts a configuration of the declared kind key, the zero value when
// the kind, or the plugin that declared it, offers none.
func (p *project) declaredDebug(key core.RunTypeKey) core.RunTypeDebug {
	kind := p.runConfigs.runTypeKind(key)
	switch {
	case kind == nil:
		return core.RunTypeDebug{}
	case kind.Launcher != nil:
		return core.RunTypeDebug{ConfigurationType: kind.Launcher.DebugConfigurationType}
	case kind.Debug != nil:
		return *kind.Debug
	}
	return core.RunTypeDebug{}
}

// debugDeclaredRun debugs configuration id of the declared kind key, first showing its settings
// when it asks for that.
func (a *App) debugDeclaredRun(p *project, id string, key core.RunTypeKey) {
	debug := p.declaredDebug(key)
	if debug.Adapter == "" {
		a.debugRunConfiguration(p, id, debug.ConfigurationType)
		return
	}
	if configuration := p.runConfigs.configuration(id); configuration != nil && configuration.ShowSettingsBeforeLaunch && !a.consumeSkipSettingsPrompt(p, id) {
		a.openRunConfigDialogForLaunch(p, id, titleActionDebug)
		return
	}
	a.debugDeclaredRunConfirmed(p, id, key)
}

func (a *App) debugDeclaredRunConfirmed(p *project, id string, key core.RunTypeKey) {
	debug := p.declaredDebug(key)
	if debug.Adapter == "" {
		a.debugRunConfigurationConfirmed(p, id, debug.ConfigurationType)
		return
	}
	a.whenDebugAdaptersLoaded(p, func() {
		if p.debug.activeSession() != nil {
			a.operationRejected("run_debug_launch", "session_running")
			a.notifyInfo(i18n.Shared(a.language(), "desktop.build.debugSessionRunning"))
			return
		}
		index := slices.IndexFunc(p.debug.adapters, func(adapter debugAdapter) bool {
			return adapter.PluginID+"/"+adapter.Declaration.ID == debug.Adapter && adapter.Declaration.Serves("launch")
		})
		if index < 0 {
			a.operationFailed("run_debug_launch", errors.New("the plugin does not install the adapter its run type names"))
			a.notifyError(i18n.Shared(a.language(), "desktop.build.noDebugAdapter"))
			return
		}
		a.startConnectionDebug(p, id, connectionDebug{adapter: p.debug.adapters[index]})
	})
}

// launchDeclaredDebug starts the debug session that launches op's program with Core's planned DAP
// arguments, and ends op once the session ended.
func (a *App) launchDeclaredDebug(p *project, op *buildOperation, key core.RunTypeKey, configuration map[string]any) {
	if !a.ownsLiveOperation(p, op) {
		a.finishBuildError(p, op, context.Canceled)
		return
	}
	// The steps before launch took their time: the adapter must still be the selected one.
	index := slices.IndexFunc(p.debug.adapters, func(adapter debugAdapter) bool { return sameDebugAdapter(adapter, op.debug.adapter) })
	if index < 0 {
		a.finishBuildError(p, op, errors.New(i18n.SharedFormat(a.language(), "desktop.build.connectionDebugAdapterGone", map[string]string{"name": op.debug.adapter.Declaration.DisplayName})))
		return
	}
	if p.debug.activeSession() != nil {
		a.finishBuildError(p, op, errors.New(i18n.Shared(a.language(), "desktop.build.debugSessionRunning")))
		return
	}
	ended, id := make(chan *int, 1), op.configuration
	a.beginDebug(p, debugStart{
		adapter: p.debug.adapters[index], request: "launch", confirmed: true, configuration: configuration, ended: ended,
		rerun: func() { a.debugDeclaredRun(p, id, key) },
	})
	session := p.debug.activeSession()
	if session == nil || session.ended != ended {
		a.finishBuildError(p, op, errors.New(i18n.Shared(a.language(), "desktop.build.noDebugAdapter")))
		return
	}
	op.debugSession = session
	a.attachProcess(p, op, debuggedProgram{app: a, project: p, session: session})
	a.background(p, 0, func(ctx context.Context) func(*App) {
		var code *int
		select {
		case code = <-ended:
		case <-ctx.Done():
			// log-exempt: 用户取消：项目关闭时会话随项目一起结束。
			return nil
		}
		return func(a *App) {
			if code != nil && *code != 0 {
				a.finishBuildRun(p, op, debuggeeExit(*code))
				return
			}
			a.finishBuildRun(p, op, nil)
		}
	})
}

// debuggedProgram is a program its debug adapter started, as the Run window stops it.
type debuggedProgram struct {
	app     *App
	project *project
	session *debugSession
}

// Stop ends the debug session, which ends the program.
func (d debuggedProgram) Stop() {
	d.app.post(func(a *App) {
		if slices.Contains(d.project.debug.sessions, d.session) {
			d.session.drainOnStop.Store(true)
			a.endDebugSession(d.project, d.session)
		}
	})
}

// Kill is Stop: the adapter owns the program, and releasing the session kills an adapter that
// does not leave.
func (d debuggedProgram) Kill() { d.Stop() }

// Pid is 0: the adapter tells the host no process to measure.
func (debuggedProgram) Pid() int { return 0 }

// debuggeeExit is the nonzero code a debugged program exited with.
type debuggeeExit int

func (e debuggeeExit) Error() string { return "the debugged program failed" }

// ExitCode is the code the program exited with.
func (e debuggeeExit) ExitCode() int { return int(e) }

// declaredDebugConfiguration is plan's DAP launch arguments with environment, the variables Run
// would start the program with, over the declared ones.
func declaredDebugConfiguration(plan core.BuildPlan, environment map[string]string) (map[string]any, error) {
	if plan.Debug == nil || plan.Debug.Adapter == "" || plan.Debug.Configuration == nil {
		return nil, errors.New("the debug plan has no launch arguments")
	}
	configuration := maps.Clone(plan.Debug.Configuration)
	merged := map[string]any{}
	if declared, ok := configuration["env"].(map[string]any); ok {
		maps.Copy(merged, declared)
	}
	for name, value := range environment {
		merged[name] = value
	}
	if len(merged) > 0 {
		configuration["env"] = merged
	}
	return configuration, nil
}
