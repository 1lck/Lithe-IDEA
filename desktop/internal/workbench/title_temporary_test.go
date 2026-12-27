package workbench

import (
	"fmt"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestTemporaryTitleUsesAcceptedLaunchAndHonorsExplicitChoice(t *testing.T) {
	h, p := titleRunHarness(t, &testKernel{Client: core.NewClient()}, pluginservice.BuildRunDeclaration{ID: "application", Name: "Run", Tags: []string{"app"}})
	a := h.app
	saved := p.titleConfiguration()
	launch := pluginservice.RunRerun{PluginID: "example.actions", Function: "example.start", Workspace: p.root, Data: []byte(`{"target":"app"}`)}
	ev := pluginservice.RunEvent{Type: pluginservice.RunStarted, PluginID: launch.PluginID, Workspace: p.root, Label: "Example.main()", Rerun: &launch, RunID: "one"}
	a.applyRunEvent(ev)
	if p.titleConfiguration() != saved {
		t.Fatal("ordinary rerun changed the selection")
	}
	a.applyRunEvent(pluginservice.RunEvent{Type: pluginservice.RunExited, RunID: "one"})
	ev.RunID = "two"
	launch.AlternateData = []byte(`{"target":"app","debug":true}`)
	ev.Workspace = p.root + "-other"
	a.applyRunEvent(ev)
	if p.titleConfiguration() != saved {
		t.Fatal("unrelated launch changed the selection")
	}
	ev.Workspace = p.root
	a.applyRunEvent(ev)
	a.applyRunEvent(pluginservice.RunEvent{Type: pluginservice.RunExited, RunID: "two"})
	if p.titleConfiguration() != nil || a.titleRunLabel() != ev.Label {
		t.Fatalf("title after launch = %q, want %q", a.titleRunLabel(), ev.Label)
	}
	h.click(center(h.button(itemRunConfig)))
	h.clickNamed(a.text.Title.CurrentFile)
	if a.titleRunLabel() != a.text.Title.CurrentFile {
		t.Fatal("could not switch to the current file")
	}
	h.click(center(h.button(itemRunConfig)))
	if !h.hasPopupItem(ev.Label) {
		t.Fatal("temporary launch disappeared after switching to Current File")
	}
	h.clickNamed(ev.Label)
	if a.titleRunLabel() != ev.Label {
		t.Fatal("could not switch back to the temporary launch")
	}
	a.chooseTitleConfiguration(p, saved.ID)
	if p.titleConfiguration() != saved || a.titleRunLabel() != saved.Name {
		t.Fatal("could not switch back to the saved configuration")
	}
}

func TestTemporaryTitleKeepsModesDistinctAndExpiresWithPlugin(t *testing.T) {
	var s runConfigState
	normal := pluginservice.RunRerun{PluginID: "example.actions", Function: "example.launch", Data: []byte(`{"action":1}`), AlternateData: []byte(`{"action":1,"kind":"debug"}`)}
	s.rememberLaunch("Example", &normal)
	debug := s.temporary.request(titleActionDebug)
	if !debug.Debug || string(debug.Data) != string(normal.AlternateData) || string(normal.Data) == string(debug.Data) {
		t.Fatalf("debug = %+v", debug)
	}
	s.rememberLaunch("Example", &debug)
	again := s.temporary.request(titleActionRun)
	if len(s.recent) != 1 || again.Debug || string(again.Data) != string(normal.Data) {
		t.Fatalf("run = %+v", again)
	}
	for i := range maxTemporaryLaunches + 2 {
		another := normal
		another.Data = []byte(fmt.Sprintf(`{"n":%d}`, i))
		s.rememberLaunch("Example", &another)
	}
	if len(s.recent) != maxTemporaryLaunches || s.recent[0] != s.temporary || s.recent[0].matches(normal) {
		t.Fatalf("launch history = %+v", s.recent)
	}
	enabled := pluginmanager.Entry{Installed: pluginpkg.Installed{ID: normal.PluginID}, Enabled: true}
	s.pruneLaunches([]pluginmanager.Entry{enabled})
	if s.temporary == nil {
		t.Fatal("active plugin lost its target")
	}
	enabled.Enabled = false
	s.pruneLaunches([]pluginmanager.Entry{enabled})
	if !s.currentFile || len(s.recent) != 0 || s.temporary != nil {
		t.Fatal("disabled plugin kept its targets")
	}
}

func TestTemporaryTitleAloneDoesNotShowEmptyConfigurationMessage(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	a, p := h.app, h.app.project
	a.post(func(a *App) {
		p.runConfigs.rememberLaunch("Example", &pluginservice.RunRerun{PluginID: "example.actions", Function: "example.launch", Data: []byte("{}"), AlternateData: []byte("{}")})
	})
	h.settleChain()
	h.click(center(h.button(itemRunConfig)))
	if !h.hasPopupItem("Example") || h.hasPopupItem(h.shared("desktop.title.noRunConfigurations")) {
		t.Fatal("temporary targets alone should not show the no-configurations message")
	}
}
