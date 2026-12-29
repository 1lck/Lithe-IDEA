package workbench

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// LoadConsumerPreferences reads the open project's build-system toolchain
// overrides from .lithe/run/local.yaml (or legacy local.json) without writing
// any file or probing tool executables.
func (s settingsToolchains) LoadConsumerPreferences(ctx context.Context) (snapshot toolchain.ConsumerPreferencesSnapshot, err error) {
	defer func() { s.recordFailure(ctx, "toolchain_consumer_preferences_load", err) }()
	root := s.app.toolchainRoot.Load()
	if root == nil || *root == "" {
		return toolchain.ConsumerPreferencesSnapshot{}, nil
	}
	return s.loadConsumerPreferencesAt(ctx, *root)
}

func (s settingsToolchains) loadConsumerPreferencesAt(ctx context.Context, root string) (toolchain.ConsumerPreferencesSnapshot, error) {
	if s.app.kernel == nil {
		return toolchain.ConsumerPreferencesSnapshot{}, errors.New("toolchain consumer preferences kernel is unavailable")
	}
	manifests, _, err := s.app.usableToolchainManifests(ctx, "toolchain_consumer_preferences_discovery")
	if err != nil {
		return toolchain.ConsumerPreferencesSnapshot{}, err
	}
	registryRequest, err := toolchain.RegistryInput(manifests)
	if err != nil {
		return toolchain.ConsumerPreferencesSnapshot{}, err
	}
	plan, err := s.app.kernel.ToolchainDiscoveryPlanOf(ctx, registryRequest, buildPlatform())
	if err != nil {
		return toolchain.ConsumerPreferencesSnapshot{}, err
	}
	tools := make([]toolchain.Tool, 0, len(plan.Tools))
	for _, planned := range plan.Tools {
		tools = append(tools, toolchain.Tool{
			ID:        planned.Tool,
			PluginID:  planned.PluginID,
			PluginIDs: planned.PluginIDs,
		})
	}
	return toolchain.LoadConsumerPreferences(ctx, s.app.kernel, root, manifests, tools)
}

// SaveConsumerPreferences validates and applies consumer override drafts to
// the captured project's .lithe/run/local.yaml via Core
// toolchains.editConsumerPreferences and runConfig.updateToolPreferences, then
// refreshes open build options dialogs and re-reads the saved snapshot.
func (s settingsToolchains) SaveConsumerPreferences(ctx context.Context, snapshot toolchain.ConsumerPreferencesSnapshot, edits []toolchain.ConsumerPreferenceEdit) (updated toolchain.ConsumerPreferencesSnapshot, err error) {
	ctx = s.app.performedIn(ctx, "toolchain.consumerPreferences.save", surfaceButton)
	defer func() { s.recordFailure(ctx, "toolchain_consumer_preferences_save", err) }()
	root := s.app.toolchainRoot.Load()
	if root == nil || *root == "" || snapshot.Root == "" {
		return snapshot, toolchain.ErrConsumerPreferencesConflict
	}
	if err := snapshot.CheckWorkspace(ctx, *root); err != nil {
		return snapshot, err
	}
	changed, changes, err := toolchain.PlanConsumerPreferencesUpdate(ctx, s.app.kernel, snapshot, edits)
	if err != nil {
		return snapshot, err
	}
	if changed {
		current := s.app.toolchainRoot.Load()
		if current == nil || *current == "" {
			return snapshot, toolchain.ErrConsumerPreferencesConflict
		}
		if err := snapshot.CheckWorkspace(ctx, *current); err != nil {
			return snapshot, err
		}
		if err := applyRunConfigChanges(ctx, snapshot.Root, changes); err != nil {
			if errors.Is(err, configfile.ErrConflict) {
				return snapshot, errors.Join(toolchain.ErrConsumerPreferencesConflict, err)
			}
			return snapshot, err
		}
		s.app.post(func(a *App) {
			a.refreshOpenBuildOptionsRuntimes(snapshot.Root)
		})
	}
	updated, err = s.loadConsumerPreferencesAt(ctx, snapshot.Root)
	if err != nil {
		if changed {
			return snapshot, errors.Join(toolchain.ErrPinCommitted, err)
		}
		return snapshot, err
	}
	return updated, nil
}
