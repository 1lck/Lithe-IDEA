//go:build cgo

package nativeplugin

import (
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
)

const terminalOps = TerminalFind | TerminalCopy | TerminalClear | TerminalRetainedText

func TestTerminalExtrasLifecycle(t *testing.T) {
	base := terminalFixture(t, "terminal")
	for _, session := range []string{"managed", "stream"} {
		t.Run(session, func(t *testing.T) {
			runtime.LockOSThread()
			t.Cleanup(runtime.UnlockOSThread)
			o := base
			o.Selection.Session, o.Selection.Variant = session, "ops-policy"
			o.SelectedFeatures, o.RequiredFeatures, o.GrantedFeatures = terminalOps, TerminalCopy, terminalOps
			var events []string
			o.Emit = func(data json.RawMessage) TerminalStatus {
				events = append(events, string(data))
				return TerminalOK
			}
			plan := json.RawMessage(`{"argv":["a b"]}`)
			var transfers int
			if session == "stream" {
				plan = nil
				transfer := func([]byte) (int, TerminalStatus) { transfers++; return 0, TerminalLater }
				o.Stream = &TerminalStream{Read: transfer, Write: transfer, Resize: func(uint32, uint32, uint32, uint32) TerminalStatus { return TerminalOK }}
			}
			s := openTestTerminal(t, o)
			if s.Features() != 0 || s.Prefill("early") == nil {
				t.Fatal("unmounted extras")
			}
			checkTerminal(t, s.Mount())
			if s.Features() != terminalOps || s.Find() == nil || s.Clear() == nil {
				t.Fatal("wrong capabilities or premature action")
			}
			if _, err := s.Snapshot(1); err == nil {
				t.Fatal("premature snapshot")
			}
			for _, text := range []string{"\xff", "\x00", "\x1b[31m", "\u009b0m", strings.Repeat("x", TerminalMaxTextBytes+1)} {
				if s.Prefill(text) == nil {
					t.Fatal("accepted invalid display text")
				}
			}
			checkTerminal(t, s.Prefill(""))
			const tail = "历史\t$ command\r\n"
			text := strings.Repeat("x", TerminalMaxTextBytes-len(tail)) + tail
			checkTerminal(t, s.Prefill(text))
			checkTerminal(t, s.Viewport(testViewport(false)))
			checkTerminal(t, s.Start(plan))
			if transfers != 0 || s.Prefill("late") == nil {
				t.Fatal("history reached transport or late prefill was accepted")
			}
			for limit, want := range map[int]string{0: "", len(tail) - 1: tail[len("历"):], TerminalMaxTextBytes: text} {
				got, err := s.Snapshot(limit)
				if err != nil || got != want {
					t.Fatalf("snapshot limit %d: %d bytes, error %v", limit, len(got), err)
				}
			}
			checkTerminal(t, s.Find())
			if got, err := s.Copy(4); err != nil || got != "tion" {
				t.Fatalf("bounded copy: %q, %v", got, err)
			}
			if _, err := s.Copy(0); err == nil {
				t.Fatal("accepted zero copy budget")
			}
			for _, limit := range []int{-1, TerminalMaxTextBytes + 1} {
				if _, err := s.Copy(limit); err == nil {
					t.Fatal("invalid copy budget")
				}
				if _, err := s.Snapshot(limit); err == nil {
					t.Fatal("invalid snapshot budget")
				}
			}
			checkTerminal(t, s.Clear())
			checkTerminal(t, s.BeginClose(7))
			if s.Features() != TerminalRetainedText || s.Find() == nil || s.Clear() == nil || s.Prefill("late") == nil {
				t.Fatal("action during drain")
			}
			if _, err := s.Copy(8); err == nil {
				t.Fatal("copy during drain")
			}
			if got, err := s.Snapshot(16); err != nil || got != "" {
				t.Fatal("clear or final capture failed")
			}
			checkTerminal(t, s.Close())
			if _, err := s.Snapshot(16); err == nil || s.Features() != 0 || s.Clear() == nil || s.Find() == nil || s.Prefill("closed") == nil {
				t.Fatal("extras survived close")
			}
			if !slices.Equal(events, []string{`{"event":"prefill"}`, `{"event":"ready"}`, `{"event":"find"}`, `{"event":"clear"}`, `{"event":"closing"}`}) {
				t.Fatalf("unexpected actions: %v", events)
			}
		})
	}
}

func TestTerminalRetainedTextAcrossOwners(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalFixture(t, "terminal")
	o.Selection.Variant = "ops"
	o.SelectedFeatures, o.RequiredFeatures, o.GrantedFeatures = TerminalRetainedText, TerminalRetainedText, TerminalRetainedText
	plan := json.RawMessage(`{"argv":["a b"]}`)
	old := openTestTerminal(t, o)
	checkTerminal(t, old.Mount())
	checkTerminal(t, old.Prefill("earlier\nlast line"))
	checkTerminal(t, old.Start(plan))
	checkTerminal(t, old.BeginClose(7))
	checkTerminal(t, old.Pump(TerminalTick, 2000))
	tail, err := old.Snapshot(9)
	checkTerminal(t, err)
	checkTerminal(t, old.Close())
	if tail != "last line" {
		t.Fatal("final budget did not override snapshot length")
	}
	next := openTestTerminal(t, o)
	checkTerminal(t, next.Mount())
	checkTerminal(t, next.Prefill(tail))
	checkTerminal(t, next.Start(plan))
	if got, err := next.Snapshot(16384); err != nil || got != tail {
		t.Fatal("new owner did not restore the captured tail")
	}
	cancelled := openTestTerminal(t, o)
	checkTerminal(t, cancelled.Mount())
	checkTerminal(t, cancelled.BeginClose(7))
	if cancelled.Prefill(tail) == nil || cancelled.Features() != 0 {
		t.Fatal("prefill during cancellation")
	}
}

func TestTerminalTextFailures(t *testing.T) {
	o := terminalFixture(t, "terminal")
	o.SelectedFeatures, o.GrantedFeatures = terminalOps, terminalOps
	for _, variant := range []string{"ops-long-text", "ops-invalid-text", "ops-control", "ops-refuse"} {
		t.Run(variant, func(t *testing.T) {
			runtime.LockOSThread()
			t.Cleanup(runtime.UnlockOSThread)
			o.Selection.Variant = variant
			s := openTestTerminal(t, o)
			checkTerminal(t, s.Mount())
			checkTerminal(t, s.Prefill("private"))
			checkTerminal(t, s.Start([]byte(`{"argv":["a b"]}`)))
			for _, read := range []func(int) (string, error){s.Copy, s.Snapshot} {
				got, err := read(16)
				if got != "" || err == nil || strings.Contains(err.Error(), "private") {
					t.Fatal("returned invalid or refused text")
				}
				var failure *TerminalCallError
				if variant == "ops-refuse" && (!errors.As(err, &failure) || failure.Status != TerminalLater) {
					t.Fatal("lost native refusal")
				}
			}
		})
	}
}

func TestTerminalRuntimeFeatures(t *testing.T) {
	o := terminalFixture(t, "terminal")
	o.SelectedFeatures, o.GrantedFeatures = terminalOps, terminalOps
	for _, tc := range []struct {
		variant               string
		grant, required, want TerminalFeatures
		reject                bool
	}{
		{"unknown-optional", terminalOps, 0, 0, false},
		{"prefix", terminalOps, TerminalCopy, 0, true},
		{"ops-needs-copy", TerminalFind, 0, 0, true},
		{"ops-needs-copy", TerminalCopy, 0, TerminalCopy, false},
		{"ops", 0, 0, 0, false},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			runtime.LockOSThread()
			t.Cleanup(runtime.UnlockOSThread)
			o.Selection.Variant, o.GrantedFeatures, o.RequiredFeatures = tc.variant, tc.grant, tc.required
			before := capi.Stats()
			s := openTestTerminal(t, o)
			err := s.Mount()
			if (err != nil) != tc.reject || s.Features() != tc.want {
				t.Fatalf("mount: %v, features: %v", err, s.Features())
			}
			if !tc.reject && !errors.Is(s.Prefill("private"), ErrTerminalFeature) {
				t.Fatal("unauthorized prefill")
			}
			err = s.Start([]byte(`{"argv":["a b"]}`))
			if (err != nil) != tc.reject {
				t.Fatalf("unexpected start result: %v", err)
			}
			if !tc.reject {
				_, snapErr := s.Snapshot(10)
				_, copyErr := s.Copy(10)
				if !errors.Is(snapErr, ErrTerminalFeature) || !errors.Is(s.Find(), ErrTerminalFeature) || !errors.Is(s.Clear(), ErrTerminalFeature) || (copyErr == nil) != (tc.want == TerminalCopy) {
					t.Fatal("extra escaped capability mask")
				}
			}
			checkTerminal(t, s.Close())
			after := capi.Stats()
			if after.PluginErrors != before.PluginErrors || after.PluginStop != before.PluginStop+1 || after.PluginDestroy != before.PluginDestroy+1 {
				t.Fatal("invalid retirement after negotiation")
			}
		})
	}
}

func TestTerminalFindSingleDispatch(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalFixture(t, "terminal", "-DLEGACY_FIND")
	o.SelectedFeatures, o.GrantedFeatures = TerminalFind, TerminalFind
	var legacy, extra int
	o.Emit = func(data json.RawMessage) TerminalStatus {
		switch string(data) {
		case `{"event":"legacy"}`:
			legacy++
		case `{"event":"find"}`:
			extra++
		}
		return TerminalOK
	}
	for _, variant := range []string{"ops", "ops-refuse", "prefix"} {
		o.Selection.Variant = variant
		s := openTestTerminal(t, o)
		checkTerminal(t, s.Mount())
		checkTerminal(t, s.Start([]byte(`{"argv":["a b"]}`)))
		if err := s.Find(); (err == nil) != (variant == "ops") {
			t.Fatalf("unexpected find response: %v", err)
		}
		checkTerminal(t, s.Close())
	}
	if legacy != 2 || extra != 0 {
		t.Fatalf("legacy: %d, extra: %d", legacy, extra)
	}
}

func TestTerminalConfigure(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	base := terminalFixture(t, "terminal")
	plan, look := json.RawMessage(`{"argv":["a b"]}`), json.RawMessage(`{"scrollback":9}`)

	o := base
	o.Selection.Variant = "full"
	var events []string
	o.Emit = func(data json.RawMessage) TerminalStatus {
		events = append(events, string(data))
		return TerminalOK
	}
	s := openTestTerminal(t, o)
	if s.Configure(look) == nil {
		t.Fatal("configured before the mount")
	}
	checkTerminal(t, s.Mount())
	checkTerminal(t, s.Configure(look))
	for _, bad := range []string{"", "[]", "{", "{\"a\":\"\xff\"}", `{"a":"` + strings.Repeat("x", maxParams) + `"}`} {
		if s.Configure(json.RawMessage(bad)) == nil {
			t.Fatalf("accepted configuration %.20q", bad)
		}
	}
	checkTerminal(t, s.Viewport(testViewport(false)))
	checkTerminal(t, s.Start(plan))
	checkTerminal(t, s.Configure(look))
	// A refused object leaves the terminal running with the values it had.
	var failure *TerminalCallError
	if err := s.Configure(json.RawMessage(`{"reject":true}`)); !errors.As(err, &failure) || failure.Operation != "configure" || failure.Status != TerminalFailed {
		t.Fatalf("expected a configure failure, got %v", err)
	}
	checkTerminal(t, s.Configure(look))
	checkTerminal(t, s.BeginClose(7))
	if s.Configure(look) == nil {
		t.Fatal("configured while draining")
	}
	want := []string{`{"event":"configure"}`, `{"event":"ready"}`, `{"event":"reconfigure"}`, `{"event":"reconfigure"}`, `{"event":"closing"}`}
	if !slices.Equal(events, want) {
		t.Fatalf("configure events: %v", events)
	}

	// The slot is optional, and a table that ends before it is never read past.
	for _, variant := range []string{"no-configure", "extras-prefix", "prefix"} {
		o := base
		o.Selection.Variant = variant
		s := openTestTerminal(t, o)
		checkTerminal(t, s.Mount())
		if err := s.Configure(look); !errors.As(err, &failure) || failure.Status != TerminalUnsupported {
			t.Fatalf("%s: expected an unsupported configure, got %v", variant, err)
		}
		checkTerminal(t, s.Viewport(testViewport(false)))
		checkTerminal(t, s.Start(plan))
	}
}

func TestTerminalCaret(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	base := terminalFixture(t, "terminal")
	plan := json.RawMessage(`{"argv":["a b"]}`)
	var failure *TerminalCallError
	for variant, want := range map[string]TerminalStatus{
		"full": TerminalOK, "bad-caret": TerminalOK,
		"no-caret": TerminalUnsupported, "extras-prefix": TerminalUnsupported, "prefix": TerminalUnsupported,
	} {
		t.Run(variant, func(t *testing.T) {
			o := base
			o.Selection.Variant = variant
			s := openTestTerminal(t, o)
			if _, err := s.Caret(); err == nil {
				t.Fatal("asked before the mount")
			}
			checkTerminal(t, s.Mount())
			checkTerminal(t, s.Viewport(testViewport(false)))
			early := want
			if want == TerminalOK {
				early = TerminalLater
			}
			if _, err := s.Caret(); !errors.As(err, &failure) || failure.Operation != "caret" || failure.Status != early {
				t.Fatalf("before the start: %v", err)
			}
			checkTerminal(t, s.Start(plan))
			got, err := s.Caret()
			switch {
			case want != TerminalOK:
				if !errors.As(err, &failure) || failure.Status != want {
					t.Fatalf("got %v, want status %d", err, want)
				}
			case variant == "bad-caret":
				if err == nil {
					t.Fatalf("accepted %v", got)
				}
			case err != nil || got != gfx.Rect{X: 24.5, Y: 44, Width: 21, Height: 22}:
				t.Fatalf("caret %v, %v", got, err)
			}
			checkTerminal(t, s.BeginClose(7))
			if _, err := s.Caret(); err == nil {
				t.Fatal("asked while draining")
			}
		})
	}
}
