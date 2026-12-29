package pluginservice

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// BlockedPlugin is an enabled plugin that lost a plugin it depends on.
type BlockedPlugin struct {
	ID, Name string
	Unmet    []core.UnmetDependency
}

// DependencyChanges are the plugins a lifecycle change of another plugin affects.
type DependencyChanges struct {
	// Blocked lack a dependency now; the caller stops their programs.
	Blocked []BlockedPlugin
	// Restored have every dependency again; the caller lets them start.
	Restored []string
}

// DependencyChanges reports which enabled plugins lost a plugin they depend on, or got it back,
// since the last call. Each change is reported once in this process, however many tabs and
// windows share the plugin root.
func (s *Service) DependencyChanges(ctx context.Context) (DependencyChanges, error) {
	entries, err := s.CurrentInstalled(ctx)
	if entries == nil {
		return DependencyChanges{}, err
	}
	var changes DependencyChanges
	lifecycleCoordinator.mu.Lock()
	defer lifecycleCoordinator.mu.Unlock()
	for _, entry := range entries {
		key := s.preparationKey(entry.Installed.ID)
		_, was := lifecycleCoordinator.blocked[key]
		switch {
		case entry.Enabled && !entry.Runs() && !was:
			lifecycleCoordinator.blocked[key] = struct{}{}
			name := entry.Installed.ID
			if declared, err := entry.Contributions(); err == nil {
				name = declared.Identity.DisplayName
			}
			changes.Blocked = append(changes.Blocked, BlockedPlugin{ID: entry.Installed.ID, Name: name, Unmet: entry.Unmet})
		case entry.Runs() && was:
			delete(lifecycleCoordinator.blocked, key)
			changes.Restored = append(changes.Restored, entry.Installed.ID)
		case !entry.Enabled:
			// Enabling it again admits its programs.
			delete(lifecycleCoordinator.blocked, key)
		}
	}
	return changes, err
}

// RestoreLifecycle reserves a transaction that admits the programs of plugin id again, for the
// caller to publish. The plugin was stopped because it lacked a plugin it depends on.
func (s *Service) RestoreLifecycle(id string) *LifecycleTicket {
	ticket := s.ReserveLifecycle(id)
	ticket.recordOutcome(true, true)
	ticket.Release()
	return ticket
}
