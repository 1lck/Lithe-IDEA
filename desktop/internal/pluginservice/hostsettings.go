package pluginservice

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

const (
	methodSettingsWatch     = pluginhost.MethodPrefix + "settings/watch"
	notifySettingsDidChange = pluginhost.MethodPrefix + "settings/didChange"
)

type settingsWatchKey struct {
	sessionID string
	contextID string
}

type settingsWatch struct {
	pluginID   string
	version    string
	sessionID  string
	contextID  string
	generation uint64
	revision   uint64
	disposed   bool
	// sendMu serializes notification reads and wire sends for one watch so
	// revisions never overtake each other across rapid saves.
	sendMu sync.Mutex
}

type settingsWatchRegistry struct {
	mu      sync.Mutex
	watches map[settingsWatchKey]*settingsWatch
}

func newSettingsWatchRegistry() *settingsWatchRegistry {
	return &settingsWatchRegistry{watches: make(map[settingsWatchKey]*settingsWatch)}
}

func (r *settingsWatchRegistry) watch(caller pluginhost.Caller, version string, workspace WorkspaceContext, resources *hostResources) uint64 {
	key := settingsWatchKey{sessionID: caller.SessionID, contextID: workspace.ContextID}
	r.mu.Lock()
	existing := r.watches[key]
	if existing != nil && !existing.disposed {
		existing.generation = workspace.Generation
		existing.revision++
		rev := existing.revision
		r.mu.Unlock()
		return rev
	}
	entry := &settingsWatch{
		pluginID:   caller.PluginID,
		version:    version,
		sessionID:  caller.SessionID,
		contextID:  workspace.ContextID,
		generation: workspace.Generation,
		revision:   1,
	}
	r.watches[key] = entry
	r.mu.Unlock()
	if resources != nil {
		// Passive lease: watching settings must not keep an idle backend alive,
		// and ending either the session or the workspace context drops the watch.
		resources.register(caller, workspace.ContextRef, func() {
			r.remove(key, entry)
		}, 0, "", true)
	}
	return 1
}

func (r *settingsWatchRegistry) remove(key settingsWatchKey, entry *settingsWatch) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry.disposed = true
	if r.watches[key] == entry {
		delete(r.watches, key)
	}
}

func (r *settingsWatchRegistry) active(sessionID, contextID string, generation uint64) *settingsWatch {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.watches[settingsWatchKey{sessionID: sessionID, contextID: contextID}]
	if entry == nil || entry.disposed || entry.generation != generation {
		return nil
	}
	return entry
}

func (r *settingsWatchRegistry) nextRevision(entry *settingsWatch, generation uint64) (uint64, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := settingsWatchKey{sessionID: entry.sessionID, contextID: entry.contextID}
	if r.watches[key] != entry || entry.disposed || entry.generation != generation {
		return 0, false
	}
	entry.revision++
	return entry.revision, true
}

func effectiveSettingValues(rows []core.PluginSettingRow) map[string]json.RawMessage {
	values := make(map[string]json.RawMessage, len(rows))
	for _, row := range rows {
		if row.Declaration.ID == "" || len(row.Effective.Value) == 0 {
			continue
		}
		values[row.Declaration.ID] = append(json.RawMessage(nil), row.Effective.Value...)
	}
	return values
}

func (s *Service) handleSettingsWatch(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	var request contextParams
	if err := decodeStrict(params, &request); err != nil {
		return nil, invalidParams(err)
	}
	caller, session, refusal := s.backendCaller(ctx)
	if refusal != nil {
		return nil, refusal
	}
	workspace, err := s.Contexts.Lookup(request.Context)
	if err != nil {
		return nil, contextFailure(err)
	}
	if s.Settings == nil {
		return nil, failure(pluginhost.CodeHostFailure, "Plugin settings are unavailable.")
	}
	snapshot, err := s.Settings.Load(ctx, session.manifest, workspace.Path)
	if err != nil {
		return nil, failure(pluginhost.CodeHostFailure, "Plugin settings could not be read.")
	}
	if _, err := s.Contexts.Lookup(request.Context); err != nil {
		return nil, contextFailure(err)
	}
	if session.isEnded() {
		return nil, failure(pluginhost.CodeCancelled, "The requesting backend session ended.")
	}
	if s.settingsWatches == nil {
		return nil, failure(pluginhost.CodeHostFailure, "Plugin settings watch registry is unavailable.")
	}
	revision := s.settingsWatches.watch(caller, session.Version, workspace, s.resources)
	return marshalResult(map[string]any{
		"revision": revision,
		"values":   effectiveSettingValues(snapshot.State.Rows),
	})
}

// isBackendWatchingSettings reports whether the running backend session of
// pluginID@version has an active settings/watch for workspace's live context generation.
func (s *Service) isBackendWatchingSettings(pluginID, version, workspace string) bool {
	if s == nil || s.Host == nil || s.Contexts == nil || s.settingsWatches == nil || workspace == "" {
		return false
	}
	session := s.Host.Running(pluginID)
	if session == nil || session.isEnded() || session.Version != version {
		return false
	}
	ctx, ok := s.Contexts.ByPath(workspace)
	if !ok {
		return false
	}
	return s.settingsWatches.active(session.Session.ID, ctx.ContextID, ctx.Generation) != nil
}

// NotifyBackendSettings delivers the latest effective settings snapshot to a
// backend that opted into settings/watch for workspace's live context generation.
func (s *Service) NotifyBackendSettings(ctx context.Context, owner core.PluginSettingsOwner, workspacePath string) (bool, error) {
	if s == nil || s.Host == nil || s.Contexts == nil || s.Settings == nil || s.settingsWatches == nil || workspacePath == "" {
		return false, nil
	}
	session := s.Host.Running(owner.PluginID)
	if session == nil || session.isEnded() || session.Version != owner.Version {
		return false, nil
	}
	workspace, ok := s.Contexts.ByPath(workspacePath)
	if !ok {
		return false, nil
	}
	watch := s.settingsWatches.active(session.Session.ID, workspace.ContextID, workspace.Generation)
	if watch == nil {
		return false, nil
	}
	watch.sendMu.Lock()
	defer watch.sendMu.Unlock()
	if session.isEnded() || s.settingsWatches.active(session.Session.ID, workspace.ContextID, workspace.Generation) != watch {
		return false, nil
	}
	snapshot, err := s.Settings.Load(ctx, session.manifest, workspace.Path)
	if err != nil {
		return false, err
	}
	ref := ContextRef{ContextID: workspace.ContextID, Generation: workspace.Generation}
	if _, err := s.Contexts.Lookup(ref); err != nil {
		return false, nil
	}
	if session.isEnded() {
		return false, nil
	}
	revision, ok := s.settingsWatches.nextRevision(watch, workspace.Generation)
	if !ok {
		return false, nil
	}
	params, err := json.Marshal(map[string]any{
		"context":  ref,
		"revision": revision,
		"values":   effectiveSettingValues(snapshot.State.Rows),
	})
	if err != nil {
		return false, err
	}
	return s.kernel.SendPluginHostNotification(ctx, session.Session.ID, notifySettingsDidChange, params)
}
