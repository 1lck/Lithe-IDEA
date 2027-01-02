package workbench

import (
	"context"
	"errors"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// Note: 每种语言运行哪个语言服务器由用户配置决定，见 .agents/notes/implemented/architecture/2027-01-02-language-server-configuration-and-tuning-scripts.md

// serverSelection is what enabling or installing a plugin changed: the user's choice of language
// server moved to it for languages another enabled plugin serves too.
type serverSelection struct {
	languageIDs []string
	plugin      string
	languages   map[string]string
	// err is why the names could not be read; the notice then shows IDs.
	err error
}

// describeSelection reads the names the notice shows. It reads the installed manifests, so it runs
// off the window thread, and only when a choice moved.
func (a *App) describeSelection(ctx context.Context, pluginID string, languageIDs []string) serverSelection {
	s := serverSelection{languageIDs: languageIDs, plugin: pluginID}
	if len(languageIDs) == 0 {
		return s
	}
	entries, err := a.plugins.CurrentInstalled(ctx)
	facts, factsErr := installedPluginFacts(ctx, a.plugins, entries, nil)
	s.err = errors.Join(err, factsErr)
	s.languages = make(map[string]string)
	for _, item := range facts {
		if item.ID == pluginID && item.Name != "" {
			s.plugin = item.Name
		}
		for _, capability := range item.Capabilities {
			if capability.Kind == settingswindow.CapabilityLanguageServer && capability.Title != "" {
				s.languages[capability.ID] = capability.Title
			}
		}
	}
	return s
}

// applySelection moves every open project to the newly chosen servers and tells the user, who can
// change the choice back in settings.
func (a *App) applySelection(s serverSelection) {
	if len(s.languageIDs) == 0 {
		return
	}
	if s.err != nil {
		a.backgroundFailed("plugin_list", s.err)
	}
	a.languageServersChanged(s.languageIDs)
	names := make([]string, len(s.languageIDs))
	for i, id := range s.languageIDs {
		names[i] = id
		if name := s.languages[id]; name != "" {
			names[i] = name
		}
	}
	a.notifyInfo(i18n.SharedFormat(a.language(), "desktop.languageServers.selectedByPlugin", map[string]string{
		"plugin": s.plugin, "languages": strings.Join(names, ", "),
	}))
}

// languageServersChanged restarts the servers of languageIDs in every open project after the
// user's configuration changed.
func (a *App) languageServersChanged(languageIDs []string) {
	for _, tab := range a.openTabs() {
		for _, id := range languageIDs {
			tab.restartLanguage(id)
		}
	}
}

// refreshServerTrust cancels launches that captured the old trust decision and reevaluates
// running servers whose project files may now be effective or must be withdrawn.
func (a *App) refreshServerTrust(p *project, trusted bool) {
	if a.project != p || a.plugins == nil || p.remote != nil {
		return
	}
	a.pluginServerMu.Lock()
	languages := make(map[string]bool)
	for language, attempt := range a.pluginServerPreparations {
		if attempt.project == p {
			languages[language] = true
		}
	}
	for _, server := range a.pluginServers {
		if server.project == p && server.session != nil && (trusted || server.session.Configured) {
			languages[server.session.LanguageID] = true
		}
	}
	a.pluginServerMu.Unlock()
	for language := range languages {
		a.restartLanguage(language)
	}
}

// restartLanguage ends the server that serves languageID, if one runs or starts, and starts the
// one the configuration now chooses when the project has a document of the language.
func (a *App) restartLanguage(languageID string) {
	p := a.project
	if p == nil || a.plugins == nil {
		return
	}
	a.pluginServerMu.Lock()
	running := a.pluginServers[a.pluginServerLanguages[languageID]]
	preparation := a.pluginServerPreparations[languageID]
	a.pluginServerMu.Unlock()
	if running != nil && running.session != nil && running.project == p {
		a.restartSettingsPlugin(running.session.PluginID, running.session.Version, "global", "")
		return
	}
	if preparation != nil {
		preparation.stop()
		a.pluginServerMu.Lock()
		if a.pluginServerPreparations[languageID] == preparation {
			delete(a.pluginServerPreparations, languageID)
			delete(a.pluginServerStarting, languageID)
		}
		a.pluginServerMu.Unlock()
		a.dismissRuntimePreparationNotice(preparation)
	}
	a.pluginServerMu.Lock()
	failed := a.pluginServerFailed[languageID]
	if failed != nil {
		a.clearFailedPluginServerLocked(failed.pluginID, languageID)
	}
	a.pluginServerMu.Unlock()
	if p.hasDocumentOf(languageID) {
		a.startPluginServerExplicit(languageID)
	}
}

// hasDocumentOf reports whether a document of languageID is open in the project.
func (p *project) hasDocumentOf(languageID string) bool {
	for _, d := range p.docs.list {
		if d.languageID == languageID {
			return true
		}
	}
	return false
}

// notifyServerConfiguration tells the user what of their configuration a started server could not
// apply. The server runs without it, so nothing else would show the mistake.
func (a *App) notifyServerConfiguration(session *pluginservice.LanguageSession) {
	if session.ConfigurationIssue == nil {
		return
	}
	a.backgroundFailed("language_server_configuration", session.ConfigurationIssue)
	message := i18n.SharedFormat(a.language(), "desktop.languageServers.configurationIgnored", map[string]string{"server": session.PluginName})
	var script *pluginservice.ScriptError
	if errors.As(session.ConfigurationIssue, &script) {
		message = i18n.SharedFormat(a.language(), "desktop.languageServers.scriptFailed", map[string]string{"server": session.PluginName})
	}
	a.notifyError(message)
}

// otherServer is the running server of languageID when it is not pluginID's, for a feature that
// needs pluginID's own.
func (a *App) otherServer(pluginID, languageID string) *pluginServer {
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	provider := a.pluginServerLanguages[languageID]
	if provider == "" || provider == pluginID {
		return nil
	}
	return a.pluginServers[provider]
}

// serverNotSelected is the message for a feature that needs a plugin's own server while another
// one runs.
func (a *App) serverNotSelected(running string) string {
	return i18n.SharedFormat(a.language(), "desktop.languageServers.notSelected", map[string]string{"server": running})
}
