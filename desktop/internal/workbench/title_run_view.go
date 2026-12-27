package workbench

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

// Widths of the run configuration menu: wide enough for Edit Configuration…, and no wider
// than a long configuration name needs.
const (
	runConfigMenuMin = 224
	runConfigMenuMax = 360
)

// titleRunConfigMenu declares the menu under the title bar's run configuration button: Current
// File, the project's configurations while they are read or once they are, and the entry
// that edits them. Choosing one is what Run and Debug start next.
func (a *App) titleRunConfigMenu(anchor ui.Box) {
	p := a.project
	if p == nil {
		a.title.runConfigOpen = false
		return
	}
	lang := a.language()
	open := true
	ui.Menu(anchor, &open, func(menu *ui.MenuItems) {
		menu.WidthRange(runConfigMenuMin, runConfigMenuMax)
		chosen := p.titleConfiguration()
		if menu.Item(a.text.Title.CurrentFile).Icon(icons.FileCode).Chosen(chosen == nil && p.runConfigs.temporary == nil).Clicked() {
			ui.After(func() { a.chooseTitleConfiguration(p, "") })
		}
		if doc := a.selectedEditorDocument(); doc != nil && p.remote == nil && !p.standalone {
			for _, action := range []titleAction{titleActionRun, titleActionDebug} {
				label, icon := i18n.SharedFormat(lang, "desktop.contextMenu.runFile", map[string]string{"name": doc.name}), icons.Play
				if action == titleActionDebug {
					label, icon = i18n.SharedFormat(lang, "desktop.contextMenu.debugFile", map[string]string{"name": doc.name}), icons.Bug
				}
				if menu.Item(label).Icon(icon).Clicked() {
					ui.After(func() {
						if a.project == p && a.selectedEditorDocument() == doc {
							if action == titleActionDebug {
								a.openToolWindow(itemDebug)
							}
							a.performCurrentFileAction(p, action)
						}
					})
				}
			}
		}
		s := &p.runConfigs
		if len(s.recent) > 0 {
			menu.Separator()
			menu.Label(i18n.Shared(lang, "desktop.launch.temporary"))
			for _, launch := range s.recent {
				if menu.Item(launch.name).Icon(icons.Play).Chosen(launch == s.temporary).Clicked() {
					ui.After(func() { a.chooseTemporaryLaunch(p, launch) })
				}
			}
		}
		if len(s.list) != 0 || len(s.recent) == 0 {
			menu.Separator()
			menu.Label(i18n.Shared(lang, "native.runConfigurations"))
		}
		for index := range s.list {
			configuration := &s.list[index]
			id := configuration.ID
			item := menu.Item(configuration.Name).Icon(a.configurationIcon(p, configuration)).Chosen(chosen != nil && chosen.ID == id)
			// A configuration that cannot run here stays choosable, so it can be edited from the
			// title bar, and says why Run will not start it.
			if configuration.Unavailable() {
				item.Icon(icons.CircleAlert).Description(a.runConfigMenuNote(*configuration))
			}
			if item.Clicked() {
				ui.After(func() { a.chooseTitleConfiguration(p, id) })
			}
		}
		switch {
		case !p.runConfigsSettled():
			menu.Item(i18n.Shared(lang, "native.loading")).Disabled(true)
		case s.failure != "":
			menu.Item(i18n.SharedFormat(lang, "desktop.runConfig.loadFailed", map[string]string{"reason": s.failure})).Disabled(true)
		case p.build.failed != "":
			menu.Item(p.build.failed).Disabled(true)
		default:
			hasModelIssue := false
			for i := range p.build.instances {
				instance := &p.build.instances[i]
				if !instance.modelUntrusted && instance.modelError == "" {
					continue
				}
				hasModelIssue = true
				instanceName := titleBuildInstanceName(instance)
				var label string
				if instance.modelUntrusted {
					label = i18n.SharedFormat(lang, "desktop.title.buildModelSafeMode", map[string]string{"name": instanceName})
				} else {
					label = i18n.SharedFormat(lang, "desktop.title.buildModelFailed", map[string]string{"name": instanceName})
				}
				item := menu.Item(label).Icon(icons.CircleAlert)
				if desc := firstNonEmptyLine(instance.modelError); desc != "" {
					item.Description(desc)
				}
				if item.Clicked() {
					instanceID, instanceIndex, untrusted := instance.ID, i, instance.modelUntrusted
					ui.After(func() {
						if untrusted {
							a.askToTrustProject(p, nil)
							return
						}
						if session := p.buildSyncSession(instanceID); session != nil {
							a.showBuildSync(p, session.id)
							return
						}
						p.build.selected = instanceIndex
						a.openToolWindow(itemBuild)
					})
				}
			}
			if len(s.list) == 0 {
				if !hasModelIssue && len(s.recent) == 0 {
					menu.Item(i18n.Shared(lang, "desktop.title.noRunConfigurations")).Disabled(true)
				}
				if s.hidden > 0 {
					menu.Item(hiddenRunConfigurations(lang, s.hidden)).Disabled(true)
				}
			}
		}
		// A saved file Core did not read is named by its file name, which fits the menu, and
		// opens in the editor so it can be fixed; a directory has nothing to open.
		for _, ignored := range s.ignored {
			label := i18n.SharedFormat(lang, "desktop.runConfig.documentIgnored", map[string]string{"file": path.Base(ignored)})
			item := menu.Item(label).Icon(icons.CircleAlert)
			if path.Ext(ignored) == "" {
				item.Disabled(true)
			} else if item.Clicked() {
				file := filepath.Join(p.root, filepath.FromSlash(ignored))
				ui.After(func() { a.openFile(p, file) })
			}
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "desktop.runConfig.newConfigurationEllipsis")).Icon(icons.Plus).Clicked() {
			ui.After(func() {
				a.performed("run.configuration.dialog", surfaceToolbar)
				a.openRunConfigDialog(p, "")
			})
		}
		if menu.Item(i18n.Shared(lang, "native.editConfiguration")).Icon(icons.Pencil).Clicked() {
			ui.After(func() { a.editRunConfigurations(p) })
		}
	})
	if !open {
		a.title.runConfigOpen = false
	}
}

// runConfigMenuNote is the line under a configuration the menu cannot run: the short platform
// note of the dialog's + menu when this system cannot run its kind, which fits the menu's
// width, or the reason Run would give.
func (a *App) runConfigMenuNote(configuration core.RunConfiguration) string {
	if availability := configuration.Availability; availability != nil && availability.Code == "unsupportedPlatform" {
		return runConfigTypeNote(a.language(), core.RunConfigurationType{Provider: configuration.Provider, Availability: availability})
	}
	return a.runConfigUnavailableText(configuration)
}

// titleBuildInstanceName names a build instance concisely for the title run menu, appending
// its root only when it lives in a subdirectory.
func titleBuildInstanceName(instance *buildInstance) string {
	name := buildSystemName(instance)
	if detail := buildRootDetail(instance); detail != "" {
		return name + " (" + detail + ")"
	}
	return name
}

// firstNonEmptyLine returns the first non-blank line of text for menu descriptions.
func firstNonEmptyLine(text string) string {
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
