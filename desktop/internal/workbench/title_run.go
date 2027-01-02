package workbench

import (
	"context"
	"errors"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// titleAction is a press on the title bar's Run or Debug button that waits for the project's
// run configurations to be read.
type titleAction uint8

const (
	titleActionNone titleAction = iota
	titleActionRun
	titleActionDebug
)

// titleConfiguration returns the saved selection, or nil for a temporary
// plugin target, Current File, or a project with no saved configuration.
func (p *project) titleConfiguration() *core.RunConfiguration {
	if p == nil || p.runConfigs.currentFile || p.runConfigs.temporary != nil {
		return nil
	}
	return p.runConfigs.configuration(p.runConfigs.selected)
}

// titleRunLabel is what the title bar's run configuration button reads: the chosen
// configuration, or Current File.
func (a *App) titleRunLabel() string {
	if p := a.project; p != nil && p.runConfigs.temporary != nil {
		return p.runConfigs.temporary.name
	}
	if configuration := a.project.titleConfiguration(); configuration != nil {
		return configuration.Name
	}
	return a.text.Title.CurrentFile
}

// runConfigsSettled reports whether the configurations the project can offer are read: build
// detection answered, no model is on its way and Core resolved the configurations since.
func (p *project) runConfigsSettled() bool {
	if !p.build.loaded || p.build.loading || p.runConfigs.loading {
		return false
	}
	// On reopen Core can resolve a saved selection before its plugin's
	// launcher descriptors arrive. Keep a press for that selection queued
	// instead of interpreting it as a missing build system.
	if p.runConfigs.typesLoading {
		if cfg := p.titleConfiguration(); cfg != nil {
			if _, declared := cfg.RunTypeReference(); declared {
				return false
			}
		}
	}
	for index := range p.build.instances {
		if p.build.instances[index].modelLoading {
			return false
		}
	}
	return true
}

// hiddenRunConfigurations says how many saved configurations the list leaves out because no
// build plugin starts them.
func hiddenRunConfigurations(language i18n.Language, count int) string {
	return i18n.SharedFormat(language, "desktop.title.hiddenRunConfigurations", map[string]string{"count": strconv.Itoa(count)})
}

// loadTitleRunConfigs reads what the title bar lists. Detection runs once; after it every
// detected instance loads its model, since each offers its own runs. The project calls it as
// soon as it opens, so the title bar lists them without a press first.
func (a *App) loadTitleRunConfigs(p *project) {
	if p == nil {
		return
	}
	if !p.build.loaded {
		a.loadBuildSystems(p)
		return
	}
	for index := range p.build.instances {
		if p.build.instances[index].modelError == "" {
			a.loadBuildModel(p, index)
		}
	}
}

// openRunConfigMenu opens the run configuration menu, closes the other menus of the title bar
// and starts reading the configurations the menu lists.
func (a *App) openRunConfigMenu() {
	a.closeRemoteHostMenu()
	a.title.runConfigOpen = true
	a.title.projectOpen, a.title.gearOpen = false, false
	a.closeBranches()
	a.loadTitleRunConfigs(a.project)
}

// chooseTitleConfiguration makes configuration id what the title bar runs; the empty id is
// Current File.
func (a *App) chooseTitleConfiguration(p *project, id string) {
	if p == nil {
		return
	}
	if id == "" {
		p.runConfigs.reveal = ""
		p.runConfigs.temporary = nil
		p.runConfigs.currentFile = true
		return
	}
	if p.runConfigs.configuration(id) == nil {
		return
	}
	p.runConfigs.reveal = ""
	p.runConfigs.temporary = nil
	p.runConfigs.currentFile = false
	p.runConfigs.selected = id
}

// editRunConfigurations opens the Run/Debug Configurations dialog with the configuration the
// title bar runs selected, or nothing selected when it runs Current File, so the user can
// create one there.
func (a *App) editRunConfigurations(p *project) {
	if p == nil {
		return
	}
	id := ""
	if configuration := p.titleConfiguration(); configuration != nil {
		id = configuration.ID
	}
	a.openRunConfigDialog(p, id)
}

// openToolWindow shows tool window id, leaving it open when it already is.
func (a *App) openToolWindow(id string) {
	if index, found := a.chrome.index[id]; found && !a.chrome.isOpen(index) {
		a.togglePanel(id)
	}
}

// titleRun is a press on the title bar's Run button: it opens the Run window for a saved
// configuration and starts the chosen configuration or the current file's entrypoint/test.
// When acting on the current file, the tool window opens once the target starts so a test
// action opens Tests directly without flashing an empty Run window.
func (a *App) titleRun(p *project) {
	if p == nil {
		return
	}
	a.performed("title.run", surfaceToolbar)
	a.launchSelection(p, titleActionRun)
}

// The command palette, keymap and title controls must launch the same target.
func (a *App) launchSelection(p *project, action titleAction) {
	if !p.runConfigs.currentFile && !p.runConfigsSettled() && p.titleConfiguration() == nil {
		if action == titleActionDebug {
			a.openToolWindow(itemDebug)
		} else {
			a.openToolWindow(itemRun)
		}
	}
	a.titleStart(p, action)
}

// titleDebug is a press on the Debug button, in the title bar or on the stripe the user moved
// it to: it opens the Debug window and debugs the chosen configuration, or the current file
// under the selected adapter.
func (a *App) titleDebug(p *project) {
	if p == nil {
		return
	}
	a.performed("title.debug", a.chromeSurface(catalogIndex[itemTitleDebug]))
	a.launchSelection(p, titleActionDebug)
}

// titleStart is a press on Run or Debug. Unless the user chose Current File, the press waits
// while the configurations are read, and an answer that settles them while they are asked for
// performs it; otherwise Core decides what the press does now.
func (a *App) titleStart(p *project, action titleAction) {
	// A remote workspace's project runs on its host, where Run starts a built-in configuration
	// (remote_run.go); Debug and the current file's run do not reach it yet.
	if (action == titleActionDebug || p.runConfigs.currentFile) && a.refuseRemote(p, "title_run") {
		return
	}
	if launch := p.runConfigs.temporary; launch != nil {
		a.repeatPluginLaunch(p, launch.request(action))
		return
	}
	if !p.runConfigs.currentFile {
		p.runConfigs.pending = action
		a.loadTitleRunConfigs(p)
		if p.runConfigs.pending != action {
			return
		}
	}
	a.decideTitleAction(p, action, "press")
}

// settleTitleAction asks again for the press that waited, after every answer that can settle
// the configurations, including a late response with their available launchers.
func (a *App) settleTitleAction(p *project) {
	if p == nil || a.project != p {
		return
	}
	if p.runConfigs.pending != titleActionNone {
		p.runConfigs.pendingCurrentFile = titleActionNone
		a.decideTitleAction(p, p.runConfigs.pending, "settled")
		return
	}
	if pending := p.runConfigs.pendingCurrentFile; pending != titleActionNone && p.runConfigsSettled() {
		p.runConfigs.pendingCurrentFile = titleActionNone
		if !p.safeMode() && p.runConfigs.pendingTarget.matches(p) {
			a.performCurrentFileAction(p, pending)
		}
	}
}

// decideTitleAction reports the facts a press depends on to Core and does what Core decides:
// keep the press until the configurations are read, load the configuration's model first, start
// it, or end with a notice. A model that failed before is loaded again only on a press, so an
// answer that fails again ends instead of looping.
func (a *App) decideTitleAction(p *project, action titleAction, trigger string) {
	facts := core.TitleActionFacts{
		Action: "run", Trigger: trigger,
		CurrentFileChosen: p.runConfigs.currentFile, Settled: p.runConfigsSettled(),
	}
	if action == titleActionDebug {
		facts.Action = "debug"
	}
	configuration := p.titleConfiguration()
	if p.remote != nil && configuration != nil && !configuration.IsProcess() && !configuration.Unavailable() {
		// A remote workspace detects no build system and runs no plugin, so only a built-in
		// configuration starts there; the others say why instead of a missing target.
		p.runConfigs.pending, p.runConfigs.skipSettingsPrompt = titleActionNone, ""
		a.operationRejected("title_run", "remote_workspace")
		a.notifyError(i18n.Shared(a.language(), "desktop.run.remote.unsupported"))
		return
	}
	var reference core.RunProviderReference
	index := -1
	if configuration != nil {
		facts.Configuration = &core.TitleConfiguration{Kind: "unsupported"}
		var ok bool
		switch {
		case configuration.Unavailable():
			facts.Configuration = &core.TitleConfiguration{Kind: "unavailable"}
		case configuration.IsProcess():
			facts.Configuration = &core.TitleConfiguration{Kind: "process"}
		default:
			// A kind a plugin declares starts like a built-in run once its build system is
			// detected, without a model.
			if key, declared := configuration.RunTypeReference(); declared {
				if launcher := p.applicationLauncher(key); launcher != nil {
					debuggable := launcher.DebugConfigurationType != ""
					facts.Configuration = &core.TitleConfiguration{Kind: "application", Debuggable: &debuggable}
					break
				}
				facts.Configuration = &core.TitleConfiguration{Kind: "process"}
				if p.declaredDebug(key).Offered() {
					debuggable := true
					facts.Configuration = &core.TitleConfiguration{Kind: "application", Debuggable: &debuggable}
				}
				if !p.hasRunTypeInstance(key) {
					facts.Configuration = &core.TitleConfiguration{Kind: "instanceMissing"}
				}
				break
			}
			if reference, ok = configuration.BuildReference(); ok {
				index = p.buildInstanceIndex(reference)
				facts.Configuration = p.titleConfigurationFacts(index, reference)
			}
		}
	}
	ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
	decision, err := a.kernel.DecideTitleAction(ctx, facts)
	cancel()
	p.runConfigs.pending = titleActionNone
	if err != nil {
		p.runConfigs.skipSettingsPrompt = ""
		a.operationFailed("title_run", err)
		a.notifyError(err.Error())
		return
	}
	switch decision {
	case "wait":
		p.runConfigs.pending = action
	case "loadModel":
		p.runConfigs.pending = action
		a.loadBuildModel(p, index)
	case "currentFile":
		p.runConfigs.skipSettingsPrompt = ""
		// Core also selects Current File when the project has no saved configuration.
		if action == titleActionDebug {
			a.openToolWindow(itemDebug)
		}
		a.performCurrentFileAction(p, action)
	case "unavailable":
		p.runConfigs.skipSettingsPrompt = ""
		a.operationRejected("title_run", "unavailable")
		a.notifyError(a.runConfigUnavailableText(*configuration))
	case "unsupported":
		p.runConfigs.skipSettingsPrompt = ""
		a.notifyInfo(i18n.SharedFormat(a.language(), "desktop.title.configurationNotStartable", map[string]string{"name": configuration.Name}))
	case "targetMissing":
		p.runConfigs.skipSettingsPrompt = ""
		a.operationFailed("title_run", errors.New("the configuration's build instance was not detected"))
		a.notifyError(a.text.Build.TargetMissing)
	case "modelFailed":
		p.runConfigs.skipSettingsPrompt = ""
		failure := p.build.instances[index].modelError
		a.operationFailed("title_run", errors.New(failure))
		a.notifyError(failure)
	case "run":
		a.runConfiguration(p, configuration.ID)
	case "debug":
		skipPrompt := a.consumeSkipSettingsPrompt(p, configuration.ID)
		if configuration.ShowSettingsBeforeLaunch && !skipPrompt {
			a.openRunConfigDialogForLaunch(p, configuration.ID, titleActionDebug)
			return
		}
		if key, ok := configuration.RunTypeReference(); ok {
			a.debugDeclaredRunConfirmed(p, configuration.ID, key)
			return
		}
		// A run that names a public debug type starts suspended so the registered
		// adapter can attach. A run that names a native adapter prepares a launch.
		if run, ok := buildRunDeclaration(p.build.instances[index].System, reference.Run); ok && run.DebugAdapter == "" && run.DebugConfigurationType != "" {
			a.debugRunConfigurationConfirmed(p, configuration.ID, run.DebugConfigurationType)
			return
		}
		a.activateLaunchToolWindow(p, configuration, titleActionDebug)
		a.debugProviderTarget(p, index, reference.ProjectID, reference.TargetID, reference.Run)
	case "notDebuggable":
		p.runConfigs.skipSettingsPrompt = ""
		a.notifyInfo(i18n.SharedFormat(a.language(), "desktop.title.notDebuggable", map[string]string{"name": configuration.Name}))
	}
}

// titleConfigurationFacts describes a build provider configuration for Core's decision: whether
// its instance was detected, and whether that instance's model is loaded, failed its last load,
// or declares a debug adapter for the configuration's run.
func (p *project) titleConfigurationFacts(index int, reference core.RunProviderReference) *core.TitleConfiguration {
	if index < 0 {
		return &core.TitleConfiguration{Kind: "instanceMissing"}
	}
	instance := &p.build.instances[index]
	if !instance.modelLoaded {
		failed := instance.modelError != ""
		return &core.TitleConfiguration{Kind: "modelNotLoaded", Failed: &failed}
	}
	run, ok := buildRunDeclaration(instance.System, reference.Run)
	debuggable := ok && run.Debuggable()
	return &core.TitleConfiguration{Kind: "modelLoaded", Debuggable: &debuggable}
}
