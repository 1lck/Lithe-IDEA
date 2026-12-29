package workbench

import (
	"bytes"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// Paired plugin launches stay in the current project for the lifetime of
// this window. Their function arguments never enter the settings file, the
// recent-project list or a command line reconstructed by the workbench.
const maxTemporaryLaunches = 5

type temporaryLaunch struct {
	name string
	// Store the two invocations in the same order even when Debug came first.
	normal pluginservice.RunRerun
}

func (l *temporaryLaunch) request(mode titleAction) pluginservice.RunRerun {
	req := l.normal
	if mode == titleActionDebug {
		req.Data, req.AlternateData = req.AlternateData, req.Data
		req.Debug = true
	}
	return req
}

// A pair identifies one entry across Run and Debug. Labels alone collide
// when two modules have the same entrypoint name.
func (l *temporaryLaunch) matches(r pluginservice.RunRerun) bool {
	return l.normal.PluginID == r.PluginID && l.normal.Function == r.Function && bytes.Equal(l.normal.Data, r.Data)
}

// rememberLaunch is called at RunStarted. A rejected invocation, a plain
// one-mode rerun or a background model refresh cannot change the selection.
func (s *runConfigState) rememberLaunch(name string, rerun *pluginservice.RunRerun) {
	if rerun == nil || len(rerun.AlternateData) == 0 {
		return
	}
	normal := *rerun
	if normal.Debug {
		normal.Data, normal.AlternateData = normal.AlternateData, normal.Data
		normal.Debug = false
	}
	l := &temporaryLaunch{name: name, normal: normal}
	s.recent = slices.DeleteFunc(s.recent, func(old *temporaryLaunch) bool { return old.matches(normal) })
	if len(s.recent) == maxTemporaryLaunches {
		s.recent = slices.Delete(s.recent, maxTemporaryLaunches-1, len(s.recent))
	}
	s.recent = slices.Insert(s.recent, 0, l)
	s.temporary = l
	s.currentFile = false
}

// A removed launch must not silently redirect the next press to a different
// saved configuration. Fall back to Current File instead.
func (s *runConfigState) pruneLaunches(entries []pluginmanager.Entry) {
	s.recent = slices.DeleteFunc(s.recent, func(l *temporaryLaunch) bool {
		return !slices.ContainsFunc(entries, func(e pluginmanager.Entry) bool { return e.Runs() && e.Installed.ID == l.normal.PluginID })
	})
	if s.temporary != nil && !slices.Contains(s.recent, s.temporary) {
		s.temporary = nil
		s.currentFile = true
	}
}

func (a *App) chooseTemporaryLaunch(p *project, launch *temporaryLaunch) {
	if p == nil || p != a.project || !slices.Contains(p.runConfigs.recent, launch) {
		return
	}
	p.runConfigs.reveal = ""
	p.runConfigs.temporary = launch
	p.runConfigs.currentFile = false
}
