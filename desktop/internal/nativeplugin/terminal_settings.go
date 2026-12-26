package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/vivaui/viva/capi"
)

// TerminalSettingsOptions identifies one approved terminal provider library
// whose native Viva settings view will be hosted in the Settings window.
type TerminalSettingsOptions struct {
	Package, Library, SHA256, PluginID string
	Version                            string // of the plugin, for Mapping
	// Check revalidates admission in memory before UI calls and callback delivery.
	Check  func() error
	Update func(json.RawMessage) TerminalStatus
	Wake   func()
	// Execution decides which page OpenTerminalSettings opens. Wake has to be
	// worker-safe for an Isolated one.
	Execution Execution
}

// OpenedTerminalSettings is a settings page wherever its library runs. After opening,
// all methods belong to the UI thread, except Close before Mount. View returns a
// RestartedError once after its library crashed; the page goes on.
type OpenedTerminalSettings interface {
	Mount() error
	Configure(json.RawMessage) error
	View() error
	Check() error
	Close() error
}

var (
	ErrTerminalSettingsEntry = errors.New("nativeplugin: missing lithe_native_terminal_settings_bind_v1")
)

// TerminalSettings owns one Viva instance bound via lithe_native_terminal_settings_bind_v1.
// After OpenTerminalSettings, Mount, Configure, View and Close run on the UI thread,
// except closing an unmounted instance which is safe from any thread. Never copy it.
type TerminalSettings struct {
	mu        sync.Mutex
	module    module
	callbacks *terminalSettingsCallbacks
	check     func() error
	wake      func()
	slot      *capi.Instance
	plugin    terminalSettingsPlugin
	closed    bool
}

// OpenTerminalSettings verifies the approved terminal provider library and maps it, here
// or in a process of its own, off the UI thread. Call Close even if the settings view
// is discarded before Mount.
func OpenTerminalSettings(ctx context.Context, o TerminalSettingsOptions) (OpenedTerminalSettings, error) {
	if len(o.PluginID) > maxParams || !utf8.ValidString(o.PluginID) || strings.TrimSpace(o.PluginID) == "" || strings.ContainsRune(o.PluginID, 0) {
		return nil, errors.New("nativeplugin: invalid terminal settings plugin identity")
	}
	if o.Update == nil {
		return nil, errors.New("nativeplugin: missing terminal settings update callback")
	}
	if o.Execution.Mode == Isolated {
		return openTerminalSettingsProcess(ctx, o)
	}
	// Core refuses a terminal provider that declares native dependencies, so its settings page
	// never stages any: the entry library is the only verified image it loads.
	m, err := load(ctx, Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256, PluginID: o.PluginID, Version: o.Version, Execution: o.Execution})
	if err != nil {
		return nil, fmt.Errorf("nativeplugin: %s: %w", o.PluginID, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.terminalSettingsBind == 0 {
		return nil, ErrTerminalSettingsEntry
	}
	if err := m.checkTerminalVivaWith(m.terminalSettingsBind); err != nil {
		return nil, err
	}
	cb := &terminalSettingsCallbacks{ctx: ctx, update: o.Update}
	if check, update := o.Check, o.Update; check != nil {
		cb.update = func(raw json.RawMessage) TerminalStatus {
			if check() != nil {
				return TerminalGone
			}
			return update(raw)
		}
	}
	return &TerminalSettings{module: m, callbacks: cb, wake: o.Wake, check: o.Check}, nil
}

// Check also guards edits queued just before a lifecycle change.
func (s *TerminalSettings) Check() error {
	if s.check != nil {
		return s.check()
	}
	return nil
}

// Mount opens the Viva instance and binds the terminal settings ABI on the UI thread.
func (s *TerminalSettings) Mount() error {
	if !s.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer s.mu.Unlock()
	if s.closed || s.slot != nil || s.callbacks == nil {
		return errTerminalState
	}
	cb := s.callbacks
	if err := errors.Join(cb.ctx.Err(), s.Check()); err != nil {
		return errors.Join(err, s.closeLocked())
	}
	slot, err := mount(s.module.open)
	if err != nil {
		return errors.Join(err, s.closeLocked())
	}
	s.slot = slot
	cb.slot = slot
	if s.wake != nil {
		slot.Wake = s.wake
	}
	plugin, err := s.bindTerminalSettings(slot)
	if err != nil {
		return errors.Join(err, s.closeLocked())
	}
	s.plugin = plugin
	terminalSettingsOwners.Store(slot.Owner(), cb)
	if err := errors.Join(cb.ctx.Err(), s.Check()); err != nil {
		return errors.Join(err, s.closeLocked())
	}
	return nil
}

func (s *TerminalSettings) enter() error {
	if !s.mu.TryLock() {
		return ErrTerminalBusy
	}
	if s.closed || s.slot == nil || !s.slot.Active() {
		s.mu.Unlock()
		return errTerminalState
	}
	if err := errors.Join(s.callbacks.ctx.Err(), s.Check()); err != nil {
		s.mu.Unlock()
		return err
	}
	return nil
}

// Configure pushes a UTF-8 JSON object describing the current terminal settings,
// localized labels, theme colors, and detected shells into the plugin.
func (s *TerminalSettings) Configure(config json.RawMessage) error {
	if err := s.enter(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if !terminalObject(config) {
		return errors.New("nativeplugin: invalid terminal settings configuration")
	}
	if err := terminalConfigure(s.plugin.configure, s.slot.InstancePointer(), config); err != nil {
		return err
	}
	s.slot.Invalidate()
	return nil
}

// View declares the plugin-drawn Viva settings controls inside the current UI page.
func (s *TerminalSettings) View() error {
	if err := s.enter(); err != nil {
		return err
	}
	defer s.mu.Unlock()
	s.slot.View()
	if !s.slot.Active() {
		return errors.Join(errors.New("nativeplugin: terminal settings draw failed"), s.closeLocked())
	}
	return nil
}

// Close revokes callbacks and tears down the Viva instance. Safe to call more than once.
func (s *TerminalSettings) Close() error {
	if !s.mu.TryLock() {
		return ErrTerminalBusy
	}
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *TerminalSettings) closeLocked() error {
	s.closed = true
	if s.slot == nil {
		s.callbacks = nil
		return nil
	}
	terminalSettingsOwners.Delete(s.slot.Owner())
	if s.callbacks != nil && !s.callbacks.revoke() {
		return ErrTerminalBusy
	}
	err := s.slot.Close()
	if err != nil {
		return err
	}
	s.slot, s.callbacks = nil, nil
	return nil
}
