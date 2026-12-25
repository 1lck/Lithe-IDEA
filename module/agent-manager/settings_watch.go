package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

type settingsWatchState struct {
	generation uint64
	revision   uint64
}

func (m *module) mayReadSessions() bool {
	m.settingsMu.Lock()
	defer m.settingsMu.Unlock()
	return m.readSessions
}

func (m *module) syncSettingsWatches(places map[string]*place) {
	m.settingsMu.Lock()
	for id := range m.settingsWatched {
		if _, open := places[id]; !open {
			delete(m.settingsWatched, id)
		}
	}
	m.settingsMu.Unlock()
	for _, p := range places {
		m.watchSettings(p.reference)
	}
}

// watchSettings opts the running session into live settings snapshots for ref's
// generation. Older hosts without settings/watch are ignored without error.
func (m *module) watchSettings(ref lithe.WorkspaceContext) {
	m.settingsMu.Lock()
	state, watching := m.settingsWatched[ref.ID()]
	m.settingsMu.Unlock()
	if watching && state.generation == ref.Generation() {
		return
	}
	host := m.backend.Handle().Host()
	ok, err := host.Supports("lithe/host/settings/watch")
	if err != nil {
		m.failed("settings_watch", err)
		return
	}
	if !ok {
		return
	}
	var snapshot struct {
		Revision uint64                     `json:"revision"`
		Values   map[string]json.RawMessage `json:"values"`
	}
	if err := decode(&snapshot)(host.Workspace().WatchSettings(ref)); err != nil {
		m.failed("settings_watch", err)
		return
	}
	if err := m.applySettingsSnapshot(ref, snapshot.Revision, snapshot.Values); err != nil {
		m.failed("settings_watch", err)
	}
}

func (m *module) settingsChanged(params json.RawMessage) error {
	var note struct {
		Context struct {
			ContextID  string `json:"contextID"`
			Generation uint64 `json:"generation"`
		} `json:"context"`
		Revision uint64                     `json:"revision"`
		Values   map[string]json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(params, &note); err != nil {
		return err
	}
	ref, err := lithe.NewWorkspaceContext(note.Context.ContextID, note.Context.Generation)
	if err != nil {
		return err
	}
	return m.applySettingsSnapshot(ref, note.Revision, note.Values)
}

// applySettingsSnapshot applies effective settings live without restarting the
// module or interrupting running conversations.
func (m *module) applySettingsSnapshot(ref lithe.WorkspaceContext, revision uint64, values map[string]json.RawMessage) error {
	if revision == 0 {
		return nil
	}
	m.settingsMu.Lock()
	prev := m.settingsWatched[ref.ID()]
	if prev.generation > ref.Generation() || (prev.generation == ref.Generation() && revision <= prev.revision) {
		m.settingsMu.Unlock()
		return nil
	}
	m.settingsWatched[ref.ID()] = settingsWatchState{generation: ref.Generation(), revision: revision}
	newRead := m.readSessions
	if raw, ok := values["readSessions"]; ok {
		var parsed bool
		if err := json.Unmarshal(raw, &parsed); err == nil {
			newRead = parsed
		}
	}
	changed := newRead != m.readSessions
	revoked := m.readSessions && !newRead
	m.readSessions = newRead
	m.settingsMu.Unlock()

	if !changed {
		return nil
	}
	if err := m.configure(true); err != nil {
		return err
	}
	if revoked {
		m.forgetCachedSessions()
	} else {
		m.sync()
	}
	if window := m.window.Load(); window != nil {
		if revoked {
			window.ForgetRecords()
		}
		window.Invalidate()
	}
	m.catalogChanged()
	return nil
}

func (m *module) forgetCachedSessions() {
	ctx, cancel := context.WithTimeout(context.Background(), configureTimeout)
	defer cancel()
	var failures []error
	for _, agent := range m.plugins.Load().catalog {
		if _, err := m.kernel.Forget(ctx, agent.PluginID, agent.AgentID); err != nil {
			failures = append(failures, err)
		}
	}
	m.failed("settings_forget_records", errors.Join(failures...))
}
