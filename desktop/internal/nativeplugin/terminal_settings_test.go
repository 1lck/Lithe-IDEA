//go:build cgo

package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/vivaui/viva/capi"
)

func terminalSettingsFixture(t *testing.T, fixture string, flags ...string) TerminalSettingsOptions {
	t.Helper()
	o := compileNative(t, t.TempDir(), fixture, flags...)
	return TerminalSettingsOptions{
		Package:  o.Package,
		Library:  o.Library,
		SHA256:   o.SHA256,
		PluginID: o.PluginID, Execution: o.Execution,
		Update: func(json.RawMessage) TerminalStatus { return TerminalOK },
	}
}

func TestTerminalSettingsAdmission(t *testing.T) {
	o := terminalSettingsFixture(t, "terminal", "-DNO_SETTINGS")
	before := Stats()
	for _, change := range []func(*TerminalSettingsOptions){
		func(o *TerminalSettingsOptions) { o.PluginID = "" },
		func(o *TerminalSettingsOptions) { o.PluginID = "bad\x00id" },
		func(o *TerminalSettingsOptions) { o.Update = nil },
	} {
		bad := o
		change(&bad)
		if s, err := OpenTerminalSettings(t.Context(), bad); s != nil || err == nil {
			t.Fatal("invalid terminal settings options reached loader")
		}
	}
	if Stats() != before {
		t.Fatal("rejected admission loaded library")
	}
	if s, err := OpenTerminalSettings(t.Context(), o); s != nil || !errors.Is(err, ErrTerminalSettingsEntry) {
		t.Fatalf("missing settings entry: %v", err)
	}
	badViva := terminalSettingsFixture(t, "terminal", "-DOLD_BUILD")
	if s, err := OpenTerminalSettings(t.Context(), badViva); s != nil || !errors.Is(err, ErrTerminalViva) {
		t.Fatalf("incompatible viva passed settings preflight: %v", err)
	}
}

func TestTerminalSettingsRejectTable(t *testing.T) {
	for _, tc := range []struct{ name, flag string }{
		{"reject", "-DREJECT_SETTINGS_BIND"},
		{"size", "-DBAD_SETTINGS_SIZE"},
		{"abi", "-DBAD_SETTINGS_ABI"},
		{"configure", "-DBAD_SETTINGS_CONFIGURE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime.LockOSThread()
			t.Cleanup(runtime.UnlockOSThread)
			o := terminalSettingsFixture(t, "terminal", tc.flag)
			s, err := OpenTerminalSettings(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			})
			before := capi.Stats()
			if err := s.Mount(); err == nil || s.Configure(json.RawMessage(`{}`)) == nil || s.Mount() == nil {
				t.Fatalf("accepted invalid settings table %s", tc.name)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			after := capi.Stats()
			if after.PluginStop != before.PluginStop+1 || after.PluginDestroy != before.PluginDestroy+1 ||
				after.ActiveInstances != before.ActiveInstances {
				t.Fatal("invalid settings table leaked Viva instance")
			}
		})
	}
}

func TestTerminalSettingsLifecycle(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalSettingsFixture(t, "terminal")
	var patches []string
	wakes := 0
	o.Update = func(patch json.RawMessage) TerminalStatus {
		patches = append(patches, string(patch))
		return TerminalOK
	}
	o.Wake = func() { wakes++ }
	s, err := OpenTerminalSettings(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if s.Configure(json.RawMessage(`{}`)) == nil || s.View() == nil {
		t.Fatal("allowed Configure or View before Mount")
	}
	if err := s.Mount(); err != nil {
		t.Fatal(err)
	}
	if s.Mount() == nil {
		t.Fatal("mounted twice")
	}
	if s.Configure(nil) == nil || s.Configure(json.RawMessage(`[]`)) == nil {
		t.Fatal("accepted non-object config")
	}
	if err := s.Configure(json.RawMessage(`{"title":"Terminal","trigger":true}`)); err != nil {
		t.Fatal(err)
	}
	if len(patches) != 1 || patches[0] != `{"scrollback":2000}` {
		t.Fatalf("patches = %v, want [{\"scrollback\":2000}]", patches)
	}
	if wakes == 0 {
		t.Fatal("expected Configure to invalidate slot")
	}
	var failure *TerminalCallError
	if err := s.Configure(json.RawMessage(`{"reject":true}`)); !errors.As(err, &failure) || failure.Operation != "configure" || failure.Status != TerminalFailed {
		t.Fatalf("expected configure failure, got %v", err)
	}
	owner := s.(*TerminalSettings).slot.Owner()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if terminalSettingsUpdate(owner, nil, 0) != TerminalGone.word() {
		t.Fatal("stale settings owner accepted update")
	}
	if s.Configure(json.RawMessage(`{}`)) == nil || s.View() == nil {
		t.Fatal("reused closed settings session")
	}
}

func TestTerminalSettingsCancelBeforeMount(t *testing.T) {
	o := terminalSettingsFixture(t, "terminal")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, err := OpenTerminalSettings(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := s.Mount(); !errors.Is(err, context.Canceled) {
		t.Fatalf("mounted cancelled settings session: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ErrTerminalSettingsEntry.Error(), "lithe_native_terminal_bind_v1") {
		t.Fatal("unexpected error text")
	}
}
