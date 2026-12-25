package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/gfx"
)

// This file configures the agents the installed plugins declare (API-45, matrix id
// agent-native-sessions): it hands Core their manifests, where the session records, the agent
// library and the usage data live, and gives what Core answers to the conversations (agentchat),
// the settings and the AI management window.
//
// Nothing here knows a particular agent: names, tools, forms and session directories come from
// the plugins.

// agentCacheBase is the user's cache directory, which the session record cache goes under; a
// test replaces it.
var agentCacheBase = os.UserCacheDir

// agentCatalogResult is what a configuration found, handed to the window thread. Stale
// reports that a later configuration reached Core first, so this one changed nothing.
type agentCatalogResult struct {
	configured agents.Configured
	plugins    []pluginservice.AgentPlugin
	err        error
	stale      bool
}

// agentConfigureTicket is one configuration of the agents, taken on the window thread: the
// consent it hands Core and its number among the configurations.
type agentConfigureTicket struct {
	consent    agents.Consent
	generation uint64
}

// agentConfigureTicket starts a configuration with the user's current consent.
func (a *App) agentConfigureTicket() agentConfigureTicket {
	a.agentConfigureIssued++
	return agentConfigureTicket{consent: agents.Consent(a.settings.AgentSessionConsent).Clone(), generation: a.agentConfigureIssued}
}

// configureAgents hands Core the agents of the snapshot's plugins and opens the session record
// cache for them, off the window thread. Each plugin is granted what its manifest asks for,
// with agents.sessions.read only when the user consented for it. The cache opens whenever an
// agent declares session files, consent or not, so taking a consent back can drop what an
// earlier run cached; Core reads no session file of an agent without the grant. The agent
// library opens with every configuration that succeeds.
func (a *App) configureAgents(ctx context.Context, snapshot pluginservice.InstalledSnapshot, ticket agentConfigureTicket) agentCatalogResult {
	kernel := a.agentKernel
	if kernel == nil {
		return agentCatalogResult{}
	}
	a.agentConfigureMu.Lock()
	defer a.agentConfigureMu.Unlock()
	if ticket.generation <= a.agentConfigureDone {
		return agentCatalogResult{stale: true}
	}
	a.agentConfigureDone = ticket.generation
	plugins, readErr := snapshot.AgentPlugins()
	a.readAgentIcons(ctx, plugins)
	configured, err := kernel.Configure(ctx, agentConfiguration(plugins, ticket.consent))
	result := agentCatalogResult{configured: configured, plugins: plugins, err: errors.Join(readErr, err)}
	if err == nil && slices.ContainsFunc(configured.Agents, func(agent agents.CatalogAgent) bool { return agent.ReadsSessions }) {
		config, pricesStale, configErr := a.agentRecordsConfigWithStatus(ctx, configured.Agents)
		if configErr == nil {
			_, configErr = kernel.ConfigureRecords(ctx, config)
			if configErr == nil && pricesStale {
				a.maybeRefreshAgentPrices(config)
			}
		}
		result.err = errors.Join(result.err, configErr)
	}
	// The library opens with no agent too: the user keeps its servers, hooks and instructions
	// before any agent takes them.
	if err == nil {
		config, configErr := a.agentLibraryConfig(configured.Agents)
		if configErr == nil {
			configErr = kernel.ConfigureLibrary(ctx, config)
		}
		result.err = errors.Join(result.err, configErr)
	}
	return result
}

// agentLibraryConfig is the agent library's configuration: a directory beside the preferences,
// in the platform's application data (Application Support on macOS, AppData on Windows), which
// Core owns and creates on the first save, the user's home, and the environment values the
// agents' configuration paths may name. Naming the directory writes nothing.
func (a *App) agentLibraryConfig(catalog []agents.CatalogAgent) (agents.LibraryConfig, error) {
	directory, err := a.agentDataDirectory("agent-library")
	if err != nil {
		return agents.LibraryConfig{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return agents.LibraryConfig{}, err
	}
	return agents.LibraryConfig{
		Directory:   directory,
		UserHome:    home,
		Environment: agentPathEnvironment(catalog),
	}, nil
}

// readAgentIcons reads the package icons the agents of the plugins declare, off the window
// thread, so a row draws them from memory; a broken icon is reported once and the row keeps the
// generic one.
func (a *App) readAgentIcons(ctx context.Context, plugins []pluginservice.AgentPlugin) {
	for _, plugin := range plugins {
		for _, declaration := range plugin.Icons {
			if err := a.pluginIcons.Read(plugin.PluginID, plugin.Package, declaration); err != nil {
				a.backgroundFailedIn(ctx, "plugin_icon", fmt.Errorf("%s: %w", plugin.PluginID, err))
			}
		}
	}
}

// agentConfiguration is agents.configure's plugins: each manifest with the permissions granted.
func agentConfiguration(plugins []pluginservice.AgentPlugin, consent agents.Consent) []agents.ConfiguredPlugin {
	configured := make([]agents.ConfiguredPlugin, 0, len(plugins))
	for _, plugin := range plugins {
		configured = append(configured, agents.ConfiguredPlugin{
			Manifest:           plugin.Manifest,
			GrantedPermissions: agents.GrantedPermissions(plugin.Permissions, consent.Plugin(plugin.PluginID)),
		})
	}
	return configured
}

// agentRecordsConfig is the session record cache's configuration: a directory under the user's
// cache directory, which Core owns, the user's home, the values of the environment variables the
// agents' session directories name, from the login shell first, the cached models.dev price table,
// and the usage data directory.
func (a *App) agentRecordsConfig(catalog []agents.CatalogAgent) (agents.RecordsConfig, error) {
	config, _, err := a.agentRecordsConfigWithStatus(context.Background(), catalog)
	return config, err
}

func (a *App) agentRecordsConfigWithStatus(ctx context.Context, catalog []agents.CatalogAgent) (agents.RecordsConfig, bool, error) {
	base, err := agentCacheBase()
	if err != nil {
		return agents.RecordsConfig{}, false, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return agents.RecordsConfig{}, false, err
	}
	directory := filepath.Join(base, "Lithe", "agent-sessions")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return agents.RecordsConfig{}, false, err
	}
	data, err := a.agentDataDirectory("agent-usage")
	if err != nil {
		return agents.RecordsConfig{}, false, err
	}
	pricesFile, stale, pricesErr := agents.EnsurePricesFile(directory, time.Now())
	if pricesErr != nil {
		a.backgroundFailedIn(ctx, "agent_prices", pricesErr)
	}
	return agents.RecordsConfig{
		CacheDirectory: directory,
		UserHome:       home,
		Environment:    agentPathEnvironment(catalog),
		PricesFile:     pricesFile,
		DataDirectory:  data,
	}, stale, nil
}

// maybeRefreshAgentPrices refreshes the cached models.dev price table in the background at most
// once per day per process, then asks Core to reload it when a newer table was fetched.
func (a *App) maybeRefreshAgentPrices(config agents.RecordsConfig) {
	kernel := a.agentKernel
	if kernel == nil || config.CacheDirectory == "" {
		return
	}
	now := time.Now()
	a.agentPricesMu.Lock()
	if !a.agentPricesAttempted.IsZero() && now.Sub(a.agentPricesAttempted) < 24*time.Hour {
		a.agentPricesMu.Unlock()
		return
	}
	a.agentPricesAttempted = now
	a.agentPricesMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		pricesFile, updated, err := agents.RefreshPricesFile(ctx, config.CacheDirectory, nil, time.Now())
		if err != nil {
			a.backgroundFailedIn(ctx, "agent_prices", err)
			return
		}
		if !updated {
			return
		}
		config.PricesFile = pricesFile
		a.agentConfigureMu.Lock()
		defer a.agentConfigureMu.Unlock()
		if _, err := kernel.ConfigureRecords(ctx, config); err != nil {
			a.backgroundFailedIn(ctx, "agent_prices", err)
		}
	}()
}

// agentDataDirectory is a directory of Core's beside the preferences, in the platform's application
// data (Application Support on macOS, AppData on Windows), never in the installed package. The
// usage data directory holds what the user sets for usage, prices, currency and alerts
// (usage-settings.json), and the rate-limit history Core keeps from what the agents report
// (rate-limit-history.json, 35 days at most). Core owns both files and creates the directory on
// its first write; naming it writes nothing, and they stay when the records cache is dropped.
func (a *App) agentDataDirectory(name string) (string, error) {
	if a.store != nil {
		return filepath.Join(a.store.Dir(), name), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, store.Directory, name), nil
}

// agentPathEnvironment is the values of the environment variables the agents' session and
// configuration directories name, from the login shell first.
func agentPathEnvironment(catalog []agents.CatalogAgent) map[string]string {
	login := loginenv.Environment()
	environment := map[string]string{}
	for _, agent := range catalog {
		for _, name := range agent.SessionRootVariables {
			value := login[name]
			if value == "" {
				value = os.Getenv(name)
			}
			if value != "" {
				environment[name] = value
			}
		}
	}
	return environment
}

// applyAgentCatalog keeps what a configuration found. A plugin Core refused is announced once,
// not on every configuration that refuses it again.
func (a *App) applyAgentCatalog(result agentCatalogResult) {
	if a.agentKernel == nil || result.stale {
		return
	}
	previous := a.agentsRejected
	if result.err != nil {
		a.backgroundFailed("agents_configure", result.err)
	}
	known := result.err == nil || len(result.configured.Agents) > 0
	if known {
		a.agentPlugins, a.agentsRejected = result.plugins, result.configured.Rejected
	}
	for _, rejected := range result.configured.Rejected {
		if slices.Contains(previous, rejected) {
			continue
		}
		a.operationRejected("agents_configure", "plugin_rejected")
		a.notify(i18n.SharedFormat(a.language(), "desktop.agents.pluginRejected", map[string]string{"plugin": rejected.PluginID, "reason": rejected.Message}))
	}
	a.chat.SetCatalog(result.configured.Agents, known)
	a.publishAgentSettings()
	a.publishAIWindowAgents()
	a.refreshIDEAPISessionTools()
	if a.project != nil {
		a.resumePendingAgent(a.project)
	}
}

// agentIcons is an agent's icon on the light and on the dark palette: the one its plugin's
// package holds, else the host's icon the plugin names, else the generic one. A package icon's
// colors stay; the tint paints only what has none.
func (a *App) agentIcons(agent agents.CatalogAgent) (light, dark gfx.Icon) {
	for _, plugin := range a.agentPlugins {
		if plugin.PluginID != agent.PluginID {
			continue
		}
		if declaration, ok := plugin.Icons[agent.AgentID]; ok {
			if found, ok := a.pluginIcons.Lookup(plugin.PluginID, declaration); ok {
				return found.For(false), found.For(true)
			}
		}
	}
	if agent.Icon != nil && agent.Icon.Host != "" {
		icon := *pluginToolIcon(agent.Icon.Host)
		return icon, icon
	}
	return icons.Bot, icons.Bot
}

// openCLIRecovery opens the AI management window at the update that gets an agent's CLI to run
// again. A window cannot open while this one paints, so it opens from the queue.
func (a *App) openCLIRecovery(recovery agents.CLIRecovery) {
	a.post(func(a *App) {
		if a.application == nil {
			return
		}
		if err := a.aiWindow.OpenCLIRecovery(a.application, recovery); err != nil {
			a.operationFailed("ai_window_open", err)
			a.notifyError(i18n.SharedFormat(a.language(), "desktop.agents.manageFailed", map[string]string{"error": err.Error()}))
		}
	})
}

// checkUpdatedCLI has the conversations start the updated CLI once, which needs a workspace the
// user trusts.
func (a *App) checkUpdatedCLI(ctx context.Context, run aiwindow.UpdateRun, version string) error {
	root := run.Recovery.Workspace
	if !a.trustEveryWorkspace {
		trust, err := toolchain.ReadWorkspaceTrust(ctx, a.kernel, a.globalToolchainRoot(), root)
		if err != nil {
			return err
		}
		if trust.State != core.WorkspaceTrusted {
			return errors.New("agent CLI model check requires a trusted workspace")
		}
	}
	return a.chat.CheckCLI(ctx, agents.CatalogAgent{PluginID: run.Agent.PluginID, AgentID: run.Agent.AgentID, Tool: run.Agent.Tool}, root, version)
}
