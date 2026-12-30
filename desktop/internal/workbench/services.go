package workbench

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolicons"
)

// servicePanel is local to one project. Opening the panel does not select a
// new title-bar target, nor does filtering the Build tree hide a service.
type servicePanel struct {
	browser      runConfigBrowser
	selected     string
	logID        string
	log          runConsoleState
	focusConsole bool
}

func (s *servicePanel) showLog(id string) {
	if s.logID == id {
		return
	}
	s.log.find.dispose()
	s.logID, s.log = id, runConsoleState{}
}

// reconcileServiceTool uses only resolved configurations. Installing a
// provider in a project that has no services must not add an empty tool.
// Keep the dynamic build tools together at the end of the catalog.
func (a *App) reconcileServiceTool(p *project) {
	if a.chrome == nil || p != nil && a.project != p {
		return
	}
	at, visible := a.chrome.index[itemServices]
	available := p != nil && !p.standalone && p.remote == nil && p.runConfigs.scopeCount("service") != 0
	if visible == available {
		return
	}
	items := slices.Clone(a.chrome.catalog)
	if !available {
		if p != nil {
			p.panels.services.showLog("")
		}
		a.setToolCatalog(slices.Delete(items, at, at+1))
		return
	}
	at = len(items)
	for at > len(catalog) && items[at-1].build != nil {
		at--
	}
	a.setToolCatalog(slices.Insert(items, at, item{
		id: itemServices, zone: zoneBottomLeft, icon: &toolicons.Services,
		label: func(m *i18n.Messages) string { return m.Tools.Services }, shortcut: "tool.services",
		panel: true, local: true,
	}))
}

func (p *project) serviceConfiguration() *core.RunConfiguration {
	panel := &p.panels.services
	if cfg := p.runConfigs.configuration(panel.selected); cfg != nil && cfg.Execution == "service" {
		return cfg
	}
	if cfg := p.titleConfiguration(); cfg != nil && cfg.Execution == "service" {
		panel.selected = cfg.ID
		return cfg
	}
	for i := range p.runConfigs.list {
		cfg := &p.runConfigs.list[i]
		if cfg.Execution == "service" {
			panel.selected = cfg.ID
			return cfg
		}
	}
	panel.selected = ""
	return nil
}

// serviceRun looks up the live process first and then its last retained
// output. Two modules can use the same display name.
func (p *project) serviceRun(id string) *runEntry {
	if op := p.build.runOf(configurationRunKey(id)); op != nil {
		return op.session
	}
	for i := len(p.build.runs) - 1; i >= 0; i-- {
		if entry := p.build.runs[i]; entry.configuration == id {
			return entry
		}
	}
	return nil
}

// showService selects the configuration launched by the title or the tree.
// Specialized services share the existing runner, trust prompt and stop path.
func (a *App) showService(p *project, cfg *core.RunConfiguration) bool {
	if cfg == nil || cfg.Execution != "service" || a.project != p || a.chrome == nil {
		return false
	}
	if _, ok := a.chrome.index[itemServices]; !ok {
		return false
	}
	a.chooseTitleConfiguration(p, cfg.ID)
	panel := &p.panels.services
	panel.selected = cfg.ID
	panel.browser.group = ""
	if key := p.runConfigs.treeGroup(cfg); panel.browser.closed[key] {
		panel.browser.toggleRunConfigGroup("", key)
	}
	a.openToolWindow(itemServices)
	return true
}

func (p *project) debuggableRun(cfg *core.RunConfiguration) bool {
	if key, ok := cfg.RunTypeReference(); ok {
		launcher := p.applicationLauncher(key)
		return launcher != nil && launcher.DebugConfigurationType != ""
	}
	if cfg.Execution != "service" {
		return false
	}
	ref, ok := cfg.BuildReference()
	if !ok {
		return false
	}
	index := p.buildInstanceIndex(ref)
	if index < 0 {
		return false
	}
	run, ok := buildRunDeclaration(p.build.instances[index].System, ref.Run)
	return ok && run.Debuggable()
}

// debugService focuses an existing session or starts the selected configuration.
// A delayed menu action must not restart a session that ended under the pointer.
func (a *App) debugService(p *project, id string, op *buildOperation) {
	if a.project != p || p.build.runOf(configurationRunKey(id)) != op {
		return
	}
	if op != nil && op.debugSession != nil {
		if index := slices.Index(p.debug.sessions, op.debugSession); index >= 0 {
			a.selectDebugSession(p, index)
			a.openToolWindow(itemDebug)
		}
		return
	}
	a.launchService(p, id, titleActionDebug)
}

func (a *App) launchService(p *project, id string, action titleAction) {
	if a.project != p {
		return
	}
	cfg := p.runConfigs.configuration(id)
	if cfg == nil || (cfg.Execution != "service" && !p.debuggableRun(cfg)) || !p.runConfigurationReady(*cfg) {
		return
	}
	if action == titleActionDebug && (!p.debuggableRun(cfg) || p.debug.preparing) {
		return
	}
	a.chooseTitleConfiguration(p, id)
	a.launchSelection(p, action)
}
