package aiwindow

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// pageScenario puts the window on one page, tab or dialog over the synthetic data.
type pageScenario struct {
	id    string
	page  Page
	setUp func(m *Model)
	// captured scenarios are the ones the visual capture saves as screenshots.
	captured bool
	// logged scenarios make a call fail on purpose, as a save that cannot write a file does: the
	// failure is logged, and the scene shows what the window then says.
	logged bool
}

// pageScenarios are every page, tab and dialog of the window: the visual capture saves the
// captured ones, and TestEveryPagePaints paints all of them.
func pageScenarios() []pageScenario {
	cliRecovery := agents.CLIRecovery{Agent: alphaKey, Workspace: "/example/project", Path: cliPath("alpha"), Version: "1.4.0", Model: "test-model-large"}
	scenarios := []pageScenario{
		{id: "restore-partial", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.providers.restoreReport = restoreReport{open: true, agent: m.agentName(betaKey), result: skippedRestoreFixture(2)}
		}},
		{id: "restore-all-skipped", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.providers.restoreReport = restoreReport{open: true, agent: m.agentName(betaKey), result: skippedRestoreFixture(0)}
		}},
		// The folder of the latest session opens by itself.
		{id: "sessions", page: PageSessions, captured: true},
		{id: "sessions-detail", page: PageSessions, captured: true, setUp: func(m *Model) {
			m.toggleDetail(m.sessions.folderSessions(testHome + "/work/atlas")[0])
		}},
		// A session that called three models: its row names the first two and how many more, and its
		// details list each with what it used.
		{id: "sessions-models", page: PageSessions, captured: true, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			n := 0
			for i := range source.calls {
				if source.calls[i].Call.SessionID == "a-1" {
					source.calls[i].Call.Model = []string{"test-model-large", "test-model-small", "test-model-mini"}[n%3]
					n++
				}
			}
			source.mu.Unlock()
			m.refresh()
			m.wait()
			m.toggleDetail(m.sessions.folderSessions(testHome + "/work/atlas")[0])
		}},
		// The panel of a session whose CLI the host finds: the command that continues it in a
		// terminal, and the button that exports it as Markdown.
		{id: "sessions-detail-command", page: PageSessions, captured: true, setUp: func(m *Model) {
			m.opts.CLIs = newFakeCLIs()
			m.opts.SaveFile = func(string, string) (string, error) { return "", nil }
			m.toggleDetail(m.sessions.folderSessions(testHome + "/work/atlas")[0])
		}},
		// The panel of a session with two subagents: a reviewer with its title and what it used, and
		// one its plugin names nothing for.
		{id: "sessions-detail-subagents", page: PageSessions, captured: true, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.withSubagents = true
			source.mu.Unlock()
			m.toggleDetail(m.sessions.folderSessions(testHome + "/work/atlas")[0])
		}},
		{id: "sessions-agent", page: PageSessions, setUp: func(m *Model) { m.showAgent(alphaKey) }},
		// The latest sessions ran in a worktree under a hidden folder, in temporary folders and at the
		// root: they go under the projects, folded, and unfolded each says which kind of folder it is.
		{id: "sessions-other-folders", page: PageSessions, captured: true, setUp: withOtherFolders},
		{id: "sessions-other-folders-open", page: PageSessions, captured: true, setUp: func(m *Model) {
			withOtherFolders(m)
			m.toggleOthers()
			m.toggleFolder("/tmp/scratch-41")
		}},
		// A search of Alpha: its own sessions, and under them the sessions of Beta that hold the
		// words too.
		{id: "sessions-search", page: PageSessions, captured: true, setUp: func(m *Model) {
			withSearchHits(m)
			m.showAgent(alphaKey)
			m.wait()
			searchFor(m, "search index")
		}},
		{id: "sessions-search-all", page: PageSessions, setUp: func(m *Model) {
			withSearchHits(m)
			searchFor(m, "search index")
		}},
		{id: "sessions-search-none", page: PageSessions, setUp: func(m *Model) { searchFor(m, "no such words") }},
		{id: "sessions-folder-menu", page: PageSessions, captured: true, setUp: func(m *Model) {
			m.sessions.menu, m.sessions.menuOpen = testHome+"/work/atlas", true
		}},
		// Beta's plugin reads sessions but the user has not allowed it; and no agent allowed yet.
		{id: "sessions-consent", page: PageSessions, captured: true, setUp: func(m *Model) {
			withoutConsent(m, betaKey)
		}},
		{id: "sessions-consent-none", page: PageSessions, captured: true, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.sessions = nil
			source.mu.Unlock()
			withoutConsent(m, alphaKey, betaKey)
			m.refresh()
		}},
		{id: "agents", page: PageAgents, captured: true},
		{id: "providers", page: PageProviders, captured: true},
		// Alpha's disabled providers are folded; with more of them, an account to mask and Beta's
		// allowance too, the page has what the fold, the mask and the allowance strips show.
		{id: "providers-fold", page: PageProviders, captured: true, setUp: withMoreProviders},
		{id: "providers-fold-open", page: PageProviders, captured: true, setUp: func(m *Model) {
			withMoreProviders(m)
			m.providers.toggleOff(alphaKey)
		}},
		{id: "providers-search", page: PageProviders, captured: true, setUp: func(m *Model) {
			withMoreProviders(m)
			m.providers.query = "gateway"
		}},
		{id: "providers-search-none", page: PageProviders, captured: true, setUp: func(m *Model) {
			withMoreProviders(m)
			m.providers.query = "no-such-provider"
		}},
		{id: "providers-mask", page: PageProviders, captured: true, setUp: func(m *Model) {
			withMoreProviders(m)
			m.setMaskAccounts(true)
		}},
		{id: "providers-pick", page: PageProviders, captured: true, setUp: func(m *Model) {
			withMoreProviders(m)
			m.providers.toggleOff(alphaKey)
			m.providers.tick(alphaKey, "spare", true)
			m.providers.tick(alphaKey, "lab", true)
			m.providers.tick(betaKey, "backup-gateway", true)
		}},
		{id: "providers-pick-confirm", page: PageProviders, captured: true, setUp: func(m *Model) {
			withMoreProviders(m)
			m.providers.toggleOff(alphaKey)
			m.providers.tick(alphaKey, "spare", true)
			m.providers.tick(alphaKey, "lab", true)
			m.providers.tick(betaKey, "backup-gateway", true)
			m.askRemoveTicked()
		}},
		// Beta's plugin does not declare removing providers: its boxes are dimmed.
		{id: "providers-pick-unsupported", page: PageProviders, captured: true, setUp: func(m *Model) {
			withMoreProviders(m)
			withoutRemoval(m)
			m.providers.tick(alphaKey, "spare", true)
		}},
		{id: "providers-open", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			m.providers.toggleProvider(usageKey(alphaKey, "test-provider"))
			m.providers.toggleProvider(usageKey(alphaKey, "second-provider"))
		}},
		{id: "providers-provider-dialog", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			m.openProvider(alphaKey, "test-provider")
		}},
		{id: "providers-provider-new", page: PageProviders, setUp: func(m *Model) {
			m.wait()
			m.openProvider(alphaKey, "")
			m.providers.edit.id, m.providers.edit.baseURL = "gateway", "https://user@example.test"
			m.saveProvider()
		}},
		// A plugin that lists presets: a new provider starts from them.
		{id: "providers-presets", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			withProbingProviders(m)
			m.openProvider(alphaKey, "")
		}},
		// A plugin that lists only the protocols its CLI speaks: one list, no lone heading.
		{id: "providers-presets-protocols", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			withProtocolPresets(m)
			m.openProvider(alphaKey, "")
		}},
		// The preset filled the fields in; its optional header waits for a value, and the list of
		// models the user asked for came back.
		{id: "providers-preset-form", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			withProbingProviders(m)
			m.openProvider(alphaKey, "")
			m.choosePreset("vendor")
			m.probeProvider(agents.ProbeFetchModels)
		}},
		// A provider whose plugin saves request headers, after a connection test the key failed.
		{id: "providers-headers", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			withProbingProviders(m)
			m.opts.Source.(*fakeSource).answerProbes(agents.ProbeAnswer{
				Result: agents.ProbeResult{Category: agents.ProbeUnauthorized, Status: 401, Code: "invalid_api_key", DurationMs: 95},
			})
			m.openProvider(alphaKey, "test-provider")
			m.probeProvider(agents.ProbeTestConnection)
		}},
		// Lithe keeps the list: a model of the list the provider answered fills the model field.
		{id: "providers-probed-models", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			withProbingProviders(m)
			m.openProvider(betaKey, "")
			m.choosePreset("hub")
			m.probeProvider(agents.ProbeFetchModels)
		}},
		{id: "providers-model-dialog", page: PageProviders, setUp: func(m *Model) {
			m.wait()
			m.openValue(alphaKey, agents.ProviderOpSetModel)
		}},
		{id: "providers-provider-choice", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			m.openValue(alphaKey, agents.ProviderOpSetCurrent)
		}},
		{id: "providers-profile-choice", page: PageProviders, setUp: func(m *Model) {
			m.wait()
			m.openValue(alphaKey, agents.ProviderOpSetProfile)
		}},
		{id: "providers-confirm", page: PageProviders, setUp: func(m *Model) {
			m.wait()
			m.askRemoveProvider(alphaKey, "relay", "Relay")
		}},
		{id: "providers-notice", page: PageProviders, setUp: func(m *Model) {
			m.providers.notice = "agentProviders.overridden"
		}},
		{id: "providers-cli-recovery", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.opts.CLIs = newFakeCLIs()
			m.opts.Agents = cliAgents
			m.opts.cliRecovery = func(key string) (agents.CLIRecovery, bool) {
				return cliRecovery, key == cliRecovery.Agent
			}
		}},
		{id: "providers-cli-recovery-confirm", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.opts.CLIs = newFakeCLIs()
			m.opts.Agents = cliAgents
			m.askUpdateFor([]string{cliRecovery.Agent}, cliRecovery)
		}},
		{id: "providers-agent-states", page: PageProviders, captured: true, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			alpha, beta := source.providers.Agents[0], source.providers.Agents[1]
			source.providers.Agents = []agents.ProvidersAgent{
				{Agent: alpha.Agent, PluginID: alpha.PluginID, AgentID: alpha.AgentID, DisplayName: alpha.DisplayName, Files: alpha.Files, MayConfigure: true, Operations: alpha.Operations, ReadError: "agentProviders.readFailed"},
				{Agent: beta.Agent, PluginID: beta.PluginID, AgentID: beta.AgentID, DisplayName: beta.DisplayName, Operations: beta.Operations},
			}
			source.mu.Unlock()
			m.refresh()
		}},
		// Core keeps the configuration from before Lithe changed it: Alpha's as Lithe left it, Beta's
		// changed again since.
		{id: "providers-backup", page: PageProviders, captured: true, setUp: withBackups},
		{id: "providers-restore-confirm", page: PageProviders, captured: true, setUp: func(m *Model) {
			withBackups(m)
			m.wait()
			m.askRestoreConfiguration(betaKey)
		}},
		// The plans under the agents, Focus open with what it keeps; a new plan being named; the
		// dialog that asks before Focus is applied, with what it would change; and no plan yet.
		{id: "plans", page: PageAgents, captured: true, setUp: func(m *Model) { m.togglePlan(focusPlan) }},
		{id: "plans-naming", page: PageAgents, captured: true, setUp: func(m *Model) {
			m.startNaming()
			m.plans.name = "Deep work"
		}},
		{id: "plans-apply", page: PageAgents, captured: true, setUp: func(m *Model) { m.previewPlan(focusPlan) }},
		{id: "plans-empty", page: PageAgents, captured: true, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.plansFake.plans.Plans = nil
			source.mu.Unlock()
			m.loadPlans()
		}},
		{id: "agents-backup", page: PageAgents, captured: true, setUp: withBackups},
		// Gamma declares no providers, so only the library's read tells of its backup, which the
		// Agents page shows with a restore all the same.
		{id: "agents-backup-library-only", page: PageAgents, captured: true, setUp: withLibraryOnlyBackup},
		{id: "agents-restore-library-only-confirm", page: PageAgents, captured: true, setUp: func(m *Model) {
			withLibraryOnlyBackup(m)
			m.wait()
			m.askRestoreConfiguration(gammaKey)
		}},
		// The dialog of a provider with a key, and of one Lithe keeps with its model.
		{id: "providers-key-dialog", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			m.openProvider(alphaKey, "relay")
		}},
		{id: "providers-key-cleared", page: PageProviders, setUp: func(m *Model) {
			m.wait()
			m.openProvider(alphaKey, "relay")
			m.providers.edit.clearKey = true
		}},
		{id: "providers-saved-dialog", page: PageProviders, captured: true, setUp: func(m *Model) {
			m.wait()
			m.openProvider(betaKey, "backup-gateway")
		}},
		{id: "providers-none", page: PageProviders, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.providers = agents.ProvidersView{}
			source.mu.Unlock()
			m.refresh()
		}},
		// A failed read is logged, which the paint test refuses; the page shows the code it kept.
		{id: "providers-read-failed", page: PageProviders, setUp: func(m *Model) {
			m.providers.err = string(core.CodeProcessFailed)
		}},
		{id: "library-instructions", page: PageLibrary, captured: true},
		{id: "library-instructions-new-set", page: PageLibrary, setUp: func(m *Model) { m.newSet() }},
		{id: "library-confirm", page: PageLibrary, setUp: func(m *Model) {
			m.ask("Replace the file?", "It has lines Lithe did not write.", "Replace", func() {})
		}},
		{id: "library-servers", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(libraryServers) }},
		{id: "library-server-dialog", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.openServer("docs-search")
		}},
		{id: "library-server-new", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.openServer("")
		}},
		{id: "library-servers-found", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.library.foundOpen[libraryServers] = true
		}},
		{id: "library-toast", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.written("Written to Alpha Agent")
		}},
		// The first change the library makes to Gamma's files: Core backs them up, and the toast
		// says the original can be restored.
		{id: "library-backed-up", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			withLibraryOnlyAgent(m)
			m.wait()
			m.apply(gammaKey, "server:docs-search", agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"})
		}},
		{id: "library-servers-filtered", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.library.filter.query, m.library.filter.typed = "s", "s"
			m.library.filter.agent, m.library.filter.presence = alphaKey, agents.PresencePresent
			m.sortLibrary(agents.SortByName)
		}},
		{id: "library-filter-none", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(librarySkills)
			m.library.filter.query, m.library.filter.typed = "no-such-item", "no-such-item"
			m.loadLibrary()
		}},
		{id: "library-skills", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(librarySkills) }},
		// Skills copied from folders: release-notes' folder changed, triage's is gone and its copy
		// was edited; the dialog that makes a skill; the editor of a SKILL.md, then the same editor
		// once the file changed outside Lithe; and the question before an edited copy goes.
		{id: "skills-sources", page: PageLibrary, captured: true, setUp: func(m *Model) {
			withSkillSources(m)
			m.showLibraryTab(librarySkills)
			m.loadLibrary()
		}},
		{id: "skills-new", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(librarySkills)
			m.openNewSkill()
			m.library.newSkill.name, m.library.newSkill.description = "changelog", "Writes the changelog of a release from the merged changes"
			m.library.newSkill.body = "# Changelog\n\nGroup the changes by area, one line each."
		}},
		{id: "skills-edit", page: PageLibrary, captured: true, setUp: func(m *Model) {
			withSkillSources(m)
			m.showLibraryTab(librarySkills)
			m.loadLibrary()
			m.openSkill("release-notes")
		}},
		{id: "skills-edit-changed", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(librarySkills)
			m.openSkill("triage")
			m.wait()
			m.library.skillEdit.text += "Close duplicates.\n"
			m.library.skillEdit.problem = "agentLibrary.revisionChanged"
		}},
		{id: "skills-reinstall-confirm", page: PageLibrary, captured: true, setUp: func(m *Model) {
			withSkillSources(m)
			m.showLibraryTab(librarySkills)
			m.loadLibrary()
			m.askReinstallSkill("triage", true)
		}},
		// A check of a library server, one that failed, and the processes that run the servers.
		{id: "servers-check", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			withDisabledTools(m, "docs-search", "reindex", "search_v1")
			m.wait()
			m.checkServer("docs-search")
		}},
		{id: "servers-check-failed", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			withCheck(m, exitedCheck())
			m.wait()
			m.checkServer("docs-search")
		}},
		{id: "servers-processes", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.cli.probes = map[string]CLIProbe{alphaKey: {Path: cliPath("alpha")}}
			m.openServerProcesses()
		}},
		{id: "servers-process-end-confirm", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.openServerProcesses()
			m.askEndServerProcess(testServerProcesses().Processes[0])
		}},
		{id: "library-hooks", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(libraryHooks) }},
		{id: "library-hook-dialog", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryHooks)
			m.openHook("hook-1")
		}},
		{id: "library-hook-new", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryHooks)
			m.openHook("")
		}},
		// The items agents hold outside the library, one row each; their copies; and what is selected.
		{id: "library-servers-picked", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.library.setPicked(libraryServers, "docs-search", true)
			m.library.setPicked(libraryServers, "issue-tracker", true)
		}},
		{id: "library-servers-found-picked", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.library.foundOpen[libraryServers] = true
			m.library.setFoundPicked(libraryServers, "notes", true)
		}},
		{id: "library-servers-found-copies", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryServers)
			m.library.foundOpen[libraryServers] = true
			m.library.foundDetail[foundDetailKey(libraryServers, "browser")] = true
		}},
		{id: "library-skills-found", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(librarySkills)
			m.library.foundOpen[librarySkills] = true
			m.library.foundDetail[foundDetailKey(librarySkills, "local-notes")] = true
			m.library.setPicked(librarySkills, "triage", true)
		}},
		{id: "library-hooks-found", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryHooks)
			m.library.foundOpen[libraryHooks] = true
			m.library.setPicked(libraryHooks, "hook-1", true)
		}},
		// Subagents, commands and rules: each tab, a subagent's dialog, and the subagents agents hold
		// outside the library with one's copies open.
		{id: "library-subagents", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(librarySubagents) }},
		{id: "library-subagent-dialog", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(librarySubagents)
			m.openDocument(agents.CategorySubagents, "code-reviewer")
		}},
		{id: "library-subagents-found", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(librarySubagents)
			m.library.foundOpen[librarySubagents] = true
			m.library.foundDetail[foundDetailKey(librarySubagents, "db-migrator")] = true
		}},
		{id: "library-commands", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(libraryCommands) }},
		{id: "library-command-new", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryCommands)
			m.openDocument(agents.CategoryCommands, "")
		}},
		{id: "library-rules", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(libraryRules) }},
		{id: "library-rule-dialog", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryRules)
			m.openDocument(agents.CategoryRules, "go-style")
		}},
		{id: "library-environment", page: PageLibrary, captured: true, setUp: func(m *Model) { m.showLibraryTab(libraryEnvironment) }},
		{id: "library-environment-found", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryEnvironment)
			m.library.foundOpen[libraryEnvironment] = true
			m.library.foundDetail[foundDetailKey(libraryEnvironment, "GITHUB_TOKEN")] = true
		}},
		{id: "library-variable-dialog", page: PageLibrary, captured: true, setUp: func(m *Model) {
			m.showLibraryTab(libraryEnvironment)
			m.openVariable("API_TOKEN")
		}},
		{id: "library-variable-new", page: PageLibrary, setUp: func(m *Model) {
			m.showLibraryTab(libraryEnvironment)
			m.openVariable("")
		}},
		{id: "library-instructions-leave", page: PageLibrary, setUp: func(m *Model) {
			m.library.draft.sets[0].Text = "Changed"
			m.closeAsked(func() {})
		}},
		{id: "library-instructions-discard", page: PageLibrary, setUp: func(m *Model) {
			m.library.draft.sets[0].Text = "Changed"
			m.askDiscard()
		}},
		{id: "usage-overview", page: PageUsage, captured: true},
		{id: "usage-overview-reset", page: PageUsage, captured: true, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.limits = testResetLimits()
			source.mu.Unlock()
			m.refresh()
		}},
		// The chart's metrics, lines, splits and ranges, and the filters over them.
		{id: "usage-overview-speed-line", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.usage.metric, m.usage.line = metricSpeed, true
		}},
		{id: "usage-overview-cost-by-provider", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.usage.metric = metricCost
			m.setSplit(splitProvider)
		}},
		{id: "usage-overview-first-token-by-agent", page: PageUsage, setUp: func(m *Model) {
			m.usage.metric = metricFirstToken
			m.setSplit(splitAgent)
		}},
		{id: "usage-overview-requests-by-model-provider", page: PageUsage, setUp: func(m *Model) {
			m.usage.metric = metricRequests
			m.setSplit(splitModelProvider)
		}},
		{id: "usage-overview-today", page: PageUsage, captured: true, setUp: func(m *Model) { m.setPeriod(periodToday) }},
		{id: "usage-overview-all-time", page: PageUsage, setUp: func(m *Model) { m.setPeriod(periodAll) }},
		{id: "usage-overview-custom", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.setCustomRange(novDay(24), novDay(27))
		}},
		{id: "usage-overview-filtered", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.setFilter(usageFilter{providers: []string{"second-provider"}, outcome: outcomeSucceeded})
		}},
		{id: "usage-overview-filtered-empty", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.setFilter(usageFilter{models: []string{"no-such-model"}})
		}},
		{id: "usage-overview-refresh-every-minute", page: PageUsage, setUp: func(m *Model) {
			m.setRefreshInterval(time.Minute)
			m.usage.export = exportModel{phase: exportSaved, rows: 12, total: 12}
		}},
		{id: "usage-overview-export-failed", page: PageUsage, setUp: func(m *Model) {
			m.usage.export = exportModel{phase: exportFailed, code: "unknown"}
		}},
		{id: "usage-requests", page: PageUsage, captured: true, setUp: func(m *Model) { m.showUsageTab(usageRequests) }},
		{id: "usage-requests-failed", page: PageUsage, setUp: func(m *Model) {
			m.showUsageTab(usageRequests)
			m.wait()
			m.showRequests(true, nil)
		}},
		{id: "usage-request-detail", page: PageUsage, captured: true, setUp: func(m *Model) {
			m.showUsageTab(usageRequests)
			m.wait()
			picked := m.usage.requests.list.Calls[0]
			m.usage.requests.detail = &picked
		}},
		{id: "usage-sessions", page: PageUsage, captured: true, setUp: func(m *Model) { m.showUsageTab(usageSessions) }},
	}
	scenarios = append(scenarios, instructionScenes()...)
	return append(scenarios, modelScenes()...)
}

// withBackups has Core keep a backup of both agents' configurations, Beta's changed again since.
func withBackups(m *Model) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.setBackup(alphaKey, func(backup **agents.ConfigBackup) {
		*backup = &agents.ConfigBackup{SavedAtMs: ago(26 * time.Hour)}
	})
	source.setBackup(betaKey, func(backup **agents.ConfigBackup) {
		*backup = &agents.ConfigBackup{SavedAtMs: ago(3 * time.Hour), ModifiedSince: true}
	})
	source.mu.Unlock()
	m.refresh()
}

// withLibraryOnlyBackup is withBackups with Gamma, an agent without providers, whose files the
// library changed a few hours ago.
func withLibraryOnlyBackup(m *Model) {
	withBackups(m)
	m.wait()
	withLibraryOnlyAgent(m)
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.setBackup(gammaKey, func(backup **agents.ConfigBackup) {
		*backup = &agents.ConfigBackup{SavedAtMs: ago(5 * time.Hour)}
	})
	source.mu.Unlock()
	m.refresh()
}

// openScenario builds the production window for one scenario in a language and appearance and
// starts its model; the caller opens a driver over its config and settles the scenario.
func openScenario(t *testing.T, language i18n.Language, dark bool, page Page) (*window, *hostLog) {
	t.Helper()
	return openScenarioOver(t, newFakeSource(), language, dark, page)
}

// openScenarioOver is openScenario over a source of the test's own.
func openScenarioOver(t *testing.T, source Source, language i18n.Language, dark bool, page Page) (*window, *hostLog) {
	t.Helper()
	log := &hostLog{}
	opts := testOptions(source, log)
	opts.Language = func() i18n.Language { return language }
	opts.Dark = func() bool { return dark }
	w := &window{ctrl: NewController(opts)}
	w.model = newModel(opts, page, func() { w.inv.Invalidate() })
	t.Cleanup(func() {
		w.model.close()
		w.model.running.Wait()
	})
	return w, log
}

// Every page, tab and dialog paints in both appearances. Run with -tags dev (scripts/desktop/check.sh
// does), Viva's attribute checks stop the paint at an attribute an element does not support, which
// is a panic in a development build of the app.
func TestEveryPagePaints(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scenario := range pageScenarios() {
			name := scenario.id + "-light"
			if dark {
				name = scenario.id + "-dark"
			}
			t.Run(name, func(t *testing.T) {
				w, log := openScenario(t, i18n.English, dark, scenario.page)
				driver, err := app.NewDriver(w.config(), nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(driver.Close)
				settle(t, w.model)
				if scenario.setUp != nil {
					scenario.setUp(w.model)
					settle(t, w.model)
				}
				if err := driver.Paint(); err != nil {
					t.Fatal(err)
				}
				if len(log.failures) != 0 && !scenario.logged {
					t.Fatalf("calls failed: %v", log.failures)
				}
			})
		}
	}
}
