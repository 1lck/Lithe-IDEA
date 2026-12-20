package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// The cache of the consented agents' session records serves the AI management window and the
// Agent History surfaces, and Core never syncs on its own. Syncs run asynchronously only when
// one of those surfaces is open (or explicitly refreshed): the IDE startup and ordinary main
// window focus switches neither scan session directories nor launch agent plugin backends.
//
// Core skips already-indexed files whose (size, mtime) stamp has not changed without requiring a
// running plugin backend. Only when Core reports that new or changed files require the plugin
// backend to parse or convert them does sync start that specific agent's backend.

// agentRecordSyncInterval is the shortest time between two automatic syncs triggered by opening
// or activating a surface that reads recorded sessions.
const agentRecordSyncInterval = time.Minute

// agentRecordSync is the state of the window's background sync of the session records.
type agentRecordSync struct {
	// running is set while a sync is on its way; again asks for one more when it ends, because
	// the agents or the consent changed while it ran.
	running bool
	again   bool
	// requested keeps a manual AI window refresh pending across configuration changes.
	requested bool
	// last is when the last sync started.
	last time.Time
}

// agentRecordSyncConsumerOpen reports whether any surface that reads recorded sessions or usage
// is currently open: the AI management window, the Agent sidebar's History tab, or an Agent
// editor tab showing its History panel.
func (a *App) agentRecordSyncConsumerOpen() bool {
	if a.aiWindow != nil && a.aiWindow.IsOpen() {
		return true
	}
	if a.chrome.isOpen(catalogIndex[itemAgents]) && a.agentsView.tab == agentsTabHistory {
		return true
	}
	if a.project != nil {
		for _, c := range a.agentsView.conversations {
			if c.tab != 0 && c.historyOpen {
				return true
			}
		}
	}
	return false
}

// syncAgentRecords syncs the readable agents asynchronously in the background. A sync asked for
// by a configuration or manual refresh (configured) always runs, after the one running ends; an
// automatic open/activation sync runs only when the last one started at least
// agentRecordSyncInterval ago. It runs on the window thread.
func (a *App) syncAgentRecords(configured bool) {
	v := &a.agentsView
	s := &v.recordSync
	catalog := v.readableCatalog()
	if a.agentKernel == nil || len(catalog) == 0 {
		if s.requested && a.aiWindow != nil {
			a.aiWindow.RecordsSynced(true, false, nil)
		}
		s.requested = false
		return
	}
	if s.running {
		s.again = s.again || configured
		return
	}
	if !configured && v.history.refreshing {
		return
	}
	now := a.now()
	if !configured && !s.last.IsZero() && now.Sub(s.last) < agentRecordSyncInterval {
		return
	}
	s.running, s.again, s.last = true, false, now
	kernel, service := a.agentKernel, a.plugins
	a.background(nil, agentSyncTimeout, func(ctx context.Context) func(*App) {
		changed, failures := syncSessionSources(ctx, kernel, service, catalog)
		failure := errors.Join(failures...)
		return func(a *App) {
			s := &a.agentsView.recordSync
			s.running = false
			if failure != nil {
				a.backgroundFailed("agents_records_sync", failure)
			}
			requested := s.requested && !s.again
			if a.aiWindow != nil && (changed || requested) {
				a.aiWindow.RecordsSynced(requested, changed, failure)
			}
			if changed && a.project != nil {
				a.reloadAgentHistoryViews(a.project)
			}
			if s.again {
				a.syncAgentRecords(true)
			} else {
				s.requested = false
			}
		}
	})
}

// readableCatalog snapshots consent on the workbench thread before starting any backend.
func (v *agentsState) readableCatalog() []agents.CatalogAgent {
	keys := v.readableAgents()
	var catalog []agents.CatalogAgent
	for _, agent := range v.catalog {
		if slices.Contains(keys, agent.Key()) {
			catalog = append(catalog, agent)
		}
	}
	return catalog
}

type agentBackendEnsurer interface {
	EnsureAgentBackend(ctx context.Context, pluginID, agentID string) error
}

func asAgentBackendEnsurer(service *pluginservice.Service) agentBackendEnsurer {
	if service == nil {
		return nil
	}
	return service
}

func isAgentBackendUnavailable(err error) bool {
	var coreErr *core.Error
	return errors.As(err, &coreErr) && coreErr.Details == "agentSessions.backendUnavailable"
}

// ensureAgentBackendByKey starts the plugin backend for a "pluginID/agentID" agent key when
// Core reports that a read or page needs the plugin backend to parse the session file.
func ensureAgentBackendByKey(ctx context.Context, ensurer agentBackendEnsurer, agentKey string) error {
	if ensurer == nil {
		return nil
	}
	pluginID, agentID, ok := strings.Cut(agentKey, "/")
	if !ok || pluginID == "" || agentID == "" {
		return nil
	}
	return ensurer.EnsureAgentBackend(ctx, pluginID, agentID)
}

// syncAgentSource syncs one agent's session files without starting its plugin backend unless
// Core reports that new or changed files require the backend to scan or convert them.
func syncAgentSource(ctx context.Context, kernel *agents.Client, ensurer agentBackendEnsurer, pluginID, agentID string) (agents.SyncReport, error) {
	report, err := kernel.Sync(ctx, pluginID, agentID)
	if err == nil || ensurer == nil || !isAgentBackendUnavailable(err) {
		return report, err
	}
	if ensureErr := ensurer.EnsureAgentBackend(ctx, pluginID, agentID); ensureErr != nil {
		return agents.SyncReport{}, ensureErr
	}
	return kernel.Sync(ctx, pluginID, agentID)
}

// syncSessionSources lets Core handle conversion, compressed files and precedence.
// Keep failures aligned with the catalog for History's per-agent feedback.
func syncSessionSources(ctx context.Context, kernel *agents.Client, service *pluginservice.Service, catalog []agents.CatalogAgent) (bool, []error) {
	return syncSessionSourcesWithEnsurer(ctx, kernel, asAgentBackendEnsurer(service), catalog)
}

func syncSessionSourcesWithEnsurer(ctx context.Context, kernel *agents.Client, ensurer agentBackendEnsurer, catalog []agents.CatalogAgent) (bool, []error) {
	failures := make([]error, len(catalog))
	changed := false
	for i, agent := range catalog {
		report, err := syncAgentSource(ctx, kernel, ensurer, agent.PluginID, agent.AgentID)
		failures[i] = err
		changed = changed || report.FilesRead > 0 || report.FilesRemoved > 0
	}
	return changed, failures
}

// resumeAgentRecordSync syncs the session records when an interested surface (the AI management
// window or an open Agent History view) is active, at most once per agentRecordSyncInterval.
func (a *App) resumeAgentRecordSync() {
	if !a.agentRecordSyncConsumerOpen() {
		return
	}
	a.syncAgentRecords(false)
}
