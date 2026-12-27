package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

// A service builds and starts its process before the debugger has a session.
// The newest run can be unrelated, so follow the actual attachment request.
func (p *project) pendingDebugOperation() *buildOperation {
	if p.debug.activeSession() != nil {
		return nil
	}
	for i := len(p.build.running) - 1; i >= 0; i-- {
		op := p.build.running[i]
		if op.debug != nil && op.debugSession == nil && op.session != nil {
			return op
		}
	}
	return nil
}

func (p *project) waitingForDebug() bool {
	d := &p.debug
	if d.activeSession() != nil {
		return false
	}
	s := &p.runConfigs
	return d.preparing || len(d.afterLoad) > 0 || s.pending == titleActionDebug || s.pendingCurrentFile == titleActionDebug || p.pendingDebugOperation() != nil
}

func (a *App) debugPreparationView(p *project) {
	op := p.pendingDebugOperation()
	var stage string
	switch {
	case op != nil && op.cancelled:
		stage = a.text.Build.Stopping
	case op != nil && op.session.processRunning:
		stage = i18n.SharedFormat(a.language(), "desktop.launch.attachDebug", map[string]string{"name": op.session.label})
	default:
		name := a.titleRunLabel()
		if op != nil {
			name = op.session.label
		}
		stage = i18n.SharedFormat(a.language(), "desktop.launch.preparingDebug", map[string]string{"name": name})
	}
	ui.Part("prepare")
	ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(shellContentPad).PadY(8).Children(func() {
		ui.Spinner().Size(14, 14).Shrink(0)
		ui.Text(stage).Ellipsis()
	})
	if op == nil || op.session.output.empty() {
		return
	}
	run := op.session
	panel := &p.panels
	if panel.debugLaunchID != run.id {
		panel.debugLaunchID, panel.debugLaunchLog = run.id, textview.View{}
	}
	ui.Part("launch-log")
	a.outputList(p, &panel.debugLaunchLog, outputScopeRun, a.text.Build.Output, &run.output, 0, a.runWrap, nil).Grow(1).Shrink(1).MinHeight(0)
}
