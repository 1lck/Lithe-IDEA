//go:build cgo

package nativeplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/capi"
)

func terminalFixture(t *testing.T, fixture string, flags ...string) TerminalOptions {
	t.Helper()
	o := compileNative(t, t.TempDir(), fixture, flags...)
	return TerminalOptions{
		Package: o.Package, Library: o.Library, SHA256: o.SHA256, PluginID: o.PluginID, Execution: o.Execution,
		Selection: TerminalSelection{Provider: "test", Variant: "prefix", Session: "managed", Surface: "canvas"},
		Wake:      func() {}, Emit: func(json.RawMessage) TerminalStatus { return TerminalOK },
	}
}

func openTestTerminal(t *testing.T, o TerminalOptions) *Terminal {
	t.Helper()
	s, err := OpenTerminal(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func checkTerminal(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testViewport(visible bool) TerminalViewport {
	return TerminalViewport{Width: 640, Height: 240, WidthPX: 1280, HeightPX: 480, Scale: 2, OriginX: 12, OriginY: 34, Visible: visible, Focused: visible}
}

// Whoever explains a crash later has to know every library in this process and whose it is.
func TestMappingHearsWhoseLibraryIsMapped(t *testing.T) {
	o := terminalFixture(t, "terminal")
	o.Version = "1.2.0"
	var asked, mapped []string
	previous := Mapping
	Mapping = func(o Options) func(string) {
		asked = append(asked, o.PluginID+" "+o.Version+" "+o.Library)
		return func(file string) { mapped = append(mapped, file) }
	}
	t.Cleanup(func() { Mapping = previous })
	before := Stats()
	var last string
	for range 2 {
		last = openTestTerminal(t, o).module.snapshot
	}
	// The image stays mapped, so only its first load in this process is one.
	if n := int(Stats().Mappings - before.Mappings); len(asked) != n || len(mapped) != n {
		t.Fatalf("%d mappings, asked %q, mapped %q", n, asked, mapped)
	}
	for i := range asked {
		if asked[i] != o.PluginID+" 1.2.0 "+o.Library || mapped[i] == "" || mapped[i] != last {
			t.Errorf("asked %q, mapped %q, want %q", asked[i], mapped[i], last)
		}
	}
}

func TestTerminalAdmission(t *testing.T) {
	o := terminalFixture(t, "panel", "-DPLAIN")
	before := Stats()
	for _, change := range []func(*TerminalOptions){
		func(o *TerminalOptions) { o.PluginID = "" },
		func(o *TerminalOptions) { o.Selection.Provider = "\x00" },
		func(o *TerminalOptions) { o.Selection.Variant = "\xff" },
		func(o *TerminalOptions) { o.Selection.Surface = "child" },
		func(o *TerminalOptions) { o.Selection.Surface = "bitmap" },
		func(o *TerminalOptions) { o.Selection.Surface = "texture" },
		func(o *TerminalOptions) { o.Selection.Session = "unknown" },
		func(o *TerminalOptions) { o.SelectedFeatures, o.RequiredFeatures = TerminalCopy, TerminalCopy },
		func(o *TerminalOptions) { o.GrantedFeatures, o.RequiredFeatures = TerminalCopy, TerminalCopy },
		func(o *TerminalOptions) {
			const unknown TerminalFeatures = 1 << 31
			o.SelectedFeatures, o.GrantedFeatures, o.RequiredFeatures = unknown, unknown, unknown
		},
		func(o *TerminalOptions) { o.Selection.Session = "stream" },
		func(o *TerminalOptions) { o.Stream = &TerminalStream{} },
		func(o *TerminalOptions) { o.Wake = nil },
		func(o *TerminalOptions) { o.Emit = nil },
	} {
		bad := o
		change(&bad)
		if s, err := OpenTerminal(t.Context(), bad); s != nil || err == nil {
			t.Fatal("invalid selection reached loader")
		}
	}
	plain := Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256, PluginID: o.PluginID, Surface: "terminal:test", Execution: o.Execution}
	if _, err := Open(t.Context(), plain); err == nil || Stats() != before {
		t.Fatal("ordinary Open allowed terminal or rejected admission loaded code")
	}
	if _, err := OpenTerminal(t.Context(), o); !errors.Is(err, ErrTerminalEntry) {
		t.Fatalf("missing terminal entry: %v", err)
	}
	plain.Surface = "toolWindow:test"
	s, err := Open(t.Context(), plain)
	checkTerminal(t, err)
	checkTerminal(t, s.Close())
	o.SHA256 = strings.Repeat("0", 64)
	if _, err := OpenTerminal(t.Context(), o); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("bypassed verified loader: %v", err)
	}
}

func TestTerminalVivaPreflight(t *testing.T) {
	for _, tc := range []struct{ name, flag string }{
		{"missing", "-DNO_DESCRIPTOR"},
		{"other-header", "-DBAD_HEADER"},
		{"build-1", "-DOLD_BUILD"},
		{"major", "-DBAD_MAJOR"},
		{"minor", "-DBAD_MINOR"},
		{"short", "-DTEST_VIVA_SIZE=16"},
		{"other-layout", "-DTEST_VIVA_SIZE=56"},
		{"features", "-DTEST_VIVA_FEATURES=0x8000"},
		{"missing-draw", "-DTEST_VIVA_DRAW=NULL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := terminalFixture(t, "terminal", tc.flag)
			before := capi.Stats()
			// Loading the same image as an ordinary view must neither require
			// the private terminal export nor confer terminal compatibility.
			view, err := Open(t.Context(), Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256,
				PluginID: o.PluginID, Surface: "toolWindow:test", Execution: o.Execution})
			checkTerminal(t, err)
			checkTerminal(t, view.Close())
			cached := Stats()
			if term, err := OpenTerminal(t.Context(), o); term != nil || !errors.Is(err, ErrTerminalViva) {
				t.Fatalf("incompatible image passed preflight: %v", err)
			}
			if Stats().VerifiedHits != cached.VerifiedHits+1 {
				t.Fatal("expected preflight on the reverified cached image")
			}
			if after := capi.Stats(); after.PluginOpen != before.PluginOpen || after.ActiveInstances != before.ActiveInstances {
				t.Fatal("incompatible image reached Viva")
			}
		})
	}
}

func TestTerminalVivaReturnedTableMismatch(t *testing.T) {
	o := terminalFixture(t, "terminal", "-DBAD_RETURNED_TABLE")
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	term := openTestTerminal(t, o)
	before := capi.Stats()
	if err := term.Mount(); err == nil || !strings.Contains(err.Error(), "plugin build id") {
		t.Fatalf("expected capi to reject the returned build: %v", err)
	}
	after := capi.Stats()
	if after.PluginOpen != before.PluginOpen+1 || after.ActiveInstances != before.ActiveInstances ||
		after.PluginStop != before.PluginStop || after.PluginDestroy != before.PluginDestroy {
		t.Fatal("activated or called an unvalidated table")
	}
}

func TestTerminalRejectTable(t *testing.T) {
	o := terminalFixture(t, "terminal")
	for _, variant := range []string{
		"reject", "short", "truncated", "oversize", "abi", "mixed", "unknown", "wrong", "extras", "start", "viewport", "pump", "close",
		"unadvertised-required", "ops-short", "ops-long", "ops-abi", "ops-prefix", "ops-null", "ops-no-find", "ops-no-copy",
		"ops-no-clear", "ops-no-snapshot", "ops-no-prefill", "ops-undeclared",
	} {
		t.Run(variant, func(t *testing.T) {
			runtime.LockOSThread()
			t.Cleanup(runtime.UnlockOSThread)
			o.Selection.Variant = variant
			s := openTestTerminal(t, o)
			before := capi.Stats()
			if err := s.Mount(); err == nil || s.Start(json.RawMessage(`{}`)) == nil || s.Mount() == nil {
				t.Fatalf("accepted %s table or remounted", variant)
			}
			checkTerminal(t, s.Close())
			after := capi.Stats()
			if after.PluginStop != before.PluginStop+1 || after.PluginDestroy != before.PluginDestroy+1 ||
				after.PluginErrors != before.PluginErrors || after.ActiveInstances != before.ActiveInstances {
				t.Fatal("invalid table invoked or instance leaked")
			}
		})
	}
}

func TestTerminalStreamIntegration(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalFixture(t, "terminal")
	o.Selection.Session, o.Selection.Variant = "stream", "full"
	var events []json.RawMessage
	var written []byte
	var reads, writes, wakes int
	var size [4]uint32
	o.Stream = &TerminalStream{
		Read: func(b []byte) (int, TerminalStatus) {
			reads++
			if reads == 1 {
				return copy(b, []byte{0xff, 0}), TerminalOK
			}
			return 0, TerminalEOF
		},
		Write: func(b []byte) (int, TerminalStatus) {
			writes++
			if writes == 1 {
				return 0, TerminalLater
			}
			written = append(written, b[0])
			return 1, TerminalOK
		},
		Resize: func(cols, rows, w, h uint32) TerminalStatus {
			size = [4]uint32{cols, rows, w, h}
			return TerminalOK
		},
	}
	o.Wake = func() { wakes++ }
	o.Emit = func(data json.RawMessage) TerminalStatus {
		events = append(events, data)
		return TerminalOK
	}
	before := capi.Stats()
	s := openTestTerminal(t, o)
	if s.Start(nil) == nil || s.View() == nil || s.Pump(TerminalTick, 1) == nil || capi.Stats().PluginOpen != before.PluginOpen {
		t.Fatal("implicit mount or launch")
	}
	checkTerminal(t, s.Mount())
	if s.Mount() == nil || s.Start(json.RawMessage(`{"argv":["private"]}`)) == nil || s.Pump(TerminalTick, 1) == nil {
		t.Fatal("duplicate mount, plan disclosure or pre-start pump")
	}
	checkTerminal(t, s.Viewport(testViewport(false)))
	checkTerminal(t, s.Start(nil))
	checkTerminal(t, s.View()) // hidden: no page required
	if s.Start(nil) == nil || s.Pump(8, 2000) == nil || s.Pump(TerminalTick, 0) == nil {
		t.Fatal("accepted duplicate start or invalid pump")
	}
	checkTerminal(t, s.Pump(TerminalReadable, 2000))
	if writes != 1 || len(written) != 0 {
		t.Fatal("did not preserve blocked suffix")
	}
	for range 4 {
		checkTerminal(t, s.Pump(TerminalWritable, 2000))
	}
	checkTerminal(t, s.BeginClose(7))
	checkTerminal(t, s.BeginClose(7))
	if s.Viewport(testViewport(true)) == nil || s.Start(nil) == nil {
		t.Fatal("input still admitted while draining")
	}
	checkTerminal(t, s.Pump(TerminalReadable, 2000))
	checkTerminal(t, s.Close())
	checkTerminal(t, s.Close())
	if s.Pump(TerminalTick, 2000) == nil || s.View() == nil || s.Mount() == nil {
		t.Fatal("reused closed instance")
	}
	if reads != 2 || writes != 5 || !bytes.Equal(written, []byte{0x1b, 0, 0xff, 'R'}) || size != [4]uint32{80, 12, 1280, 480} {
		t.Fatalf("stream accounting: reads %d writes %d data %x size %v", reads, writes, written, size)
	}
	if wakes != 1 || len(events) != 3 || string(events[0]) != `{"event":"ready"}` ||
		string(events[1]) != `{"event":"closing"}` || string(events[2]) != `{"event":"drained"}` {
		t.Fatalf("wakes %d events %s", wakes, events)
	}
	after := capi.Stats()
	if after.PluginDraw != before.PluginDraw || after.PluginStop != before.PluginStop+1 || after.PluginDestroy != before.PluginDestroy+1 {
		t.Fatal("hidden draw or incorrect teardown")
	}
}

func TestTerminalManagedOwners(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalFixture(t, "terminal")
	var wakes []int
	mount := func(id int) *Terminal {
		o.Wake = func() { wakes = append(wakes, id) }
		s := openTestTerminal(t, o)
		checkTerminal(t, s.Mount())
		return s
	}
	a, b := mount(1), mount(2)
	owner := a.slot.Owner()
	checkTerminal(t, a.Close()) // cancelled before launch
	c := mount(3)
	var n uint32 = 9
	if terminalWake(owner) != TerminalGone.word() || terminalEmit(owner, nil, 0) != TerminalGone.word() ||
		terminalWrite(owner, nil, 1, &n) != TerminalGone.word() || n != 0 || terminalResize(owner, 1, 1, 1, 1) != TerminalGone.word() {
		t.Fatal("stale owner reached reopened terminal")
	}
	for _, s := range []*Terminal{b, c} {
		if s.Start(nil) == nil || s.Start(json.RawMessage(`[]`)) == nil || s.Start(make([]byte, maxParams+1)) == nil {
			t.Fatal("invalid plan reached plugin")
		}
		checkTerminal(t, s.Viewport(testViewport(false)))
		checkTerminal(t, s.Start(json.RawMessage(`{"argv":["a b"]}`)))
		if s.Pump(TerminalReadable, 2000) == nil || terminalRead(s.slot.Owner(), nil, 0, &n) != TerminalUnsupported.word() {
			t.Fatal("managed provider gained a stream")
		}
	}
	checkTerminal(t, c.Close())
	checkTerminal(t, b.Pump(TerminalTick, 2000))
	if !slices.Equal(wakes, []int{2, 3, 2}) {
		t.Fatalf("crossed owners: %v", wakes)
	}
	o.Selection.Variant = "fail-start"
	failed := mount(4)
	var failure *TerminalCallError
	err := failed.Start(json.RawMessage(`{"argv":["a b"]}`))
	if !errors.As(err, &failure) || failure.Operation != "start" || failure.Status != TerminalFailed ||
		failed.Mount() == nil || failed.Start(json.RawMessage(`{}`)) == nil {
		t.Fatal("failed launch was retried")
	}
}

func TestTerminalWakeContinuation(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalFixture(t, "terminal")
	wakes := 0
	o.Wake = func() { wakes++ }
	s := openTestTerminal(t, o)
	checkTerminal(t, s.Mount())
	checkTerminal(t, s.Start(json.RawMessage(`{"argv":["a b"]}`)))
	// Start wakes once. Each tick requests another turn from inside the
	// native call, even when no frame can consume the pending wake.
	for _, draining := range []bool{false, true} {
		if draining {
			checkTerminal(t, s.BeginClose(7))
		}
		before := wakes
		if terminalWake(s.slot.Owner()) != TerminalOK.word() || wakes != before {
			t.Fatalf("draining=%t: duplicate wake not coalesced", draining)
		}
		checkTerminal(t, s.Pump(TerminalTick, 2000))
		if wakes != before+1 {
			t.Fatalf("draining=%t: lost continuation wake", draining)
		}
	}
}

func TestTerminalCallbackDrain(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := terminalFixture(t, "terminal")
	entered, release := make(chan struct{}), make(chan struct{})
	o.Wake = func() {
		close(entered)
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			t.Error("callback release timed out")
		}
	}
	s := openTestTerminal(t, o)
	checkTerminal(t, s.Mount())
	owner := s.slot.Owner()
	done := make(chan uintptr, 1)
	go func() { done <- terminalWake(owner) }()
	defer func() {
		close(release)
		if receive(t, done) != TerminalOK.word() {
			t.Error("callback failed")
		}
		checkTerminal(t, s.Close())
	}()
	receive(t, entered)
	before := capi.Stats()
	if !errors.Is(s.Close(), ErrTerminalBusy) || terminalWake(owner) != TerminalGone.word() || capi.Stats().PluginDestroy != before.PluginDestroy {
		t.Fatal("destroyed in-flight instance or allowed late wake")
	}
}

func TestTerminalCancelBeforeMount(t *testing.T) {
	o := terminalFixture(t, "terminal")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, err := OpenTerminal(ctx, o)
	checkTerminal(t, err)
	cancel()
	if err := s.Mount(); !errors.Is(err, context.Canceled) {
		t.Fatalf("mounted cancelled session: %v", err)
	}
	checkTerminal(t, s.Close())
}
