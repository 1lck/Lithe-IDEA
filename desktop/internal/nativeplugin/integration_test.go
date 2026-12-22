//go:build vivahead && capi_cgo && cgo

package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func compilePanel(t testing.TB, root string, flags ...string) Options {
	t.Helper()
	return compileNative(t, root, "panel", flags...)
}

func openSession(t *testing.T, o Options) *Session {
	t.Helper()
	s, err := Open(t.Context(), o)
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

func paint(t *testing.T, s interface{ View() error }, want string) *headless.Session {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: func() {
		ui.Column().Fill().Children(func() {
			if err := s.View(); err != nil {
				t.Error(err)
			}
		})
	}})
	h, err := headless.Open(desktop.Configure(page, app.Config{Title: "Native", Width: 320, Height: 160}), nil, headless.Options{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	if !slices.Contains(h.Texts(), want) {
		t.Fatalf("want %s, got %v (Viva: %v)", want, h.Texts(), capi.LastError())
	}
	return h
}

func TestTerminalCanvasIntegration(t *testing.T) {
	o := terminalFixture(t, "terminal")
	for _, mode := range []string{"managed", "stream"} {
		t.Run(mode, func(t *testing.T) {
			runtime.LockOSThread()
			t.Cleanup(runtime.UnlockOSThread)
			opts := o
			opts.Selection.Session = mode
			plan := json.RawMessage(`{"argv":["a b"]}`)
			if mode == "stream" {
				plan = nil
				opts.Stream = &TerminalStream{
					Read:   func([]byte) (int, TerminalStatus) { return 0, TerminalLater },
					Write:  func([]byte) (int, TerminalStatus) { return 0, TerminalLater },
					Resize: func(uint32, uint32, uint32, uint32) TerminalStatus { return TerminalOK },
				}
			}
			s := openTestTerminal(t, opts)
			checkTerminal(t, s.Mount())
			checkTerminal(t, s.Viewport(testViewport(false)))
			checkTerminal(t, s.Start(plan))
			checkTerminal(t, s.Pump(TerminalTick, 2000))
			checkTerminal(t, s.Viewport(testViewport(true)))
			paint(t, s, "terminal")
		})
	}
}

func BenchmarkNativeOpen(b *testing.B) {
	// Give each run a distinct image even with deterministic linkers and -count.
	dir := b.TempDir()
	o := compilePanel(b, dir, "-DPLAIN", `-DBENCHMARK_IMAGE="`+filepath.Base(filepath.Dir(dir))+`"`)
	openClose := func() {
		s, err := Open(b.Context(), o)
		if err != nil {
			b.Fatal(err)
		}
		if err := s.Close(); err != nil {
			b.Fatal(err)
		}
	}
	before := Stats()
	start := time.Now()
	openClose()
	first := time.Since(start)
	cold := Stats()
	b.ReportAllocs()
	for b.Loop() {
		openClose()
	}
	hot := Stats()
	if cold.Snapshots != before.Snapshots+1 || cold.Mappings != before.Mappings+1 ||
		hot.Snapshots != cold.Snapshots || hot.Mappings != cold.Mappings || hot.VerifiedHits-cold.VerifiedHits != uint64(b.N) {
		b.Fatalf("unexpected loader totals: start %+v, first %+v, repeated %+v", before, cold, hot)
	}
	b.ReportMetric(float64(first.Nanoseconds()), "first-ns")
	b.ReportMetric(float64(cold.MappedFileBytes-before.MappedFileBytes), "image-B")
	b.ReportMetric(float64(hot.Snapshots-cold.Snapshots), "extra-snapshots")
	b.ReportMetric(float64(hot.Mappings-cold.Mappings), "extra-mappings")
}

func TestNativePendingLimit(t *testing.T) {
	o := compilePanel(t, t.TempDir(), "-DMULTI")
	for _, tc := range []struct {
		name, surface string
		configured    uint32
		want          int
	}{
		{"default", "toolWindow:capacity", 0, 64},
		{"one", "settingRegion:capacity", 1, 1},
		{"maximum", "settingRegion:capacity", 256, 256},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime.LockOSThread()
			t.Cleanup(runtime.UnlockOSThread)
			opts := o
			opts.Surface, opts.MaxPending = tc.surface, tc.configured
			started, stopped := make(chan struct{}, 256), make(chan struct{}, 256)
			opts.Invoke = func(ctx context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
				started <- struct{}{}
				select {
				case <-ctx.Done():
					stopped <- struct{}{}
					return nil, ctx.Err()
				case <-time.After(5 * time.Second):
					return nil, errors.New("missing close")
				}
			}
			s := openSession(t, opts)
			paint(t, s, fmt.Sprintf("full:%d", tc.want)) // C checked DUPLICATE and BUSY at the advertised limit.
			for range tc.want {
				receive(t, started)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			for range tc.want {
				receive(t, stopped)
			}
		})
	}
}

func TestNativeMultiIntegration(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := compilePanel(t, t.TempDir(), "-DMULTI") // exports v1 as well
	o.MaxPending = 2
	before := Stats()
	bad := o
	bad.Surface = "settingRegion:test" // v1 would accept this
	if err := openSession(t, bad).View(); err == nil || !strings.Contains(err.Error(), "bind_v2") {
		t.Fatalf("unexpected v2 fallback: %v", err)
	}
	loaded := Stats()
	for _, mode := range []string{"test", "cancel", "close"} {
		wake := make(chan struct{}, 1)
		o.Wake = func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		started := make(chan string, 2)
		cancelled := make(chan string, 2)
		first, second := make(chan struct{}), make(chan struct{})
		o.Invoke = func(ctx context.Context, fn string, data json.RawMessage) (json.RawMessage, error) {
			if fn != "test" || (string(data) != "1" && string(data) != "2") {
				return nil, errors.New("unexpected request")
			}
			gate := first
			if string(data) == "2" {
				gate = second
			}
			started <- string(data)
			select {
			case <-gate:
				return data, nil
			case <-ctx.Done():
				cancelled <- string(data)
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return nil, errors.New("missing release or cancellation")
			}
		}
		o.Surface = "toolWindow:test"
		if mode == "cancel" {
			o.Surface = "toolWindow:cancel"
		}
		s := openSession(t, o)
		h := paint(t, s, "parallel")
		if receive(t, started) == receive(t, started) {
			t.Fatal("expected two distinct concurrent calls")
		}
		owner := s.slot.Owner()
		if mode == "close" {
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if receive(t, cancelled) == receive(t, cancelled) || cancelRequest(owner, 1) != unavailable {
				t.Fatal("close failed to retire both calls")
			}
			continue
		}
		frame := func(text string) {
			t.Helper()
			receive(t, wake)
			if err := h.Frame(); err != nil || !slices.Contains(h.Texts(), text) {
				t.Fatalf("want %s: %v, %v", text, err, h.Texts())
			}
		}
		close(second)
		if mode == "cancel" {
			frame("cancelled")
			if receive(t, cancelled) != "1" {
				t.Fatal("C cancelled the wrong request")
			}
		} else {
			frame("second")
			// Discard any coalesced redraw from the previous frame.
			select {
			case <-wake:
			default:
			}
			close(first)
			frame("both")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	after := Stats()
	t.Logf("first open: snapshots=%d mappings=%d file bytes=%d; three more opens and six calls: checks=%d extra snapshots=%d extra mappings=%d",
		loaded.Snapshots-before.Snapshots, loaded.Mappings-before.Mappings, loaded.MappedFileBytes-before.MappedFileBytes,
		after.Checks-loaded.Checks, after.Snapshots-loaded.Snapshots, after.Mappings-loaded.Mappings)
	if after.Checks-loaded.Checks != 3 || after.VerifiedHits-loaded.VerifiedHits != 3 || after.Snapshots != loaded.Snapshots ||
		after.Mappings != loaded.Mappings || after.MappedFileBytes != loaded.MappedFileBytes {
		t.Fatal("backend traffic or reopens duplicated the mapped image")
	}
}

func TestNativeIntegration(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	if capi.BackendName() != "cgo" {
		t.Fatal("expected cgo backend")
	}
	root := t.TempDir()
	o := compilePanel(t, root)
	o.MaxPending = 256 // The v1 panel must still see BUSY on its second request.
	unmounted := openSession(t, o)
	if err := unmounted.Close(); err != nil || unmounted.View() == nil {
		t.Fatalf("unmounted close: %v", err)
	}
	bad := o
	bad.Surface = "toolWindow:other"
	if err := openSession(t, bad).View(); err == nil || !strings.Contains(err.Error(), "bind_v1") {
		t.Fatalf("bind rejection: %v", err)
	}
	wake := make(chan struct{}, 1)
	o.Wake = func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	release := make(chan struct{})
	o.Invoke = func(ctx context.Context, fn string, data json.RawMessage) (json.RawMessage, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
			return nil, errors.New("first frame did not finish")
		}
		if fn != "test" || string(data) != "{}" {
			return nil, errors.New("wrong request")
		}
		return json.RawMessage("true"), nil
	}
	s := openSession(t, o)
	h := paint(t, s, "waiting")
	close(release) // C has already overwritten its borrowed request buffers.
	receive(t, wake)
	if err := h.Frame(); err != nil || !slices.Contains(h.Texts(), "delivered") {
		t.Fatalf("completion: %v, %v", err, h.Texts())
	}
	settings := o
	settings.Surface, settings.Invoke = "settingRegion:test", nil
	other := openSession(t, settings)
	paint(t, other, "settings")
	if s.slot.Owner() == other.slot.Owner() || s.module.open != other.module.open {
		t.Fatal("expected independent instances sharing one mapping")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil || s.View() == nil || !other.slot.Active() {
		t.Fatalf("session isolation: %v", err)
	}
	// Same package name, different approved bytes. The old digest must be
	// rechecked even though its image is resident and still in use.
	plain := compilePanel(t, root, "-DPLAIN")
	if _, err := Open(t.Context(), o); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("accepted changed package: %v", err)
	}
	paint(t, openSession(t, plain), "plain")
	if err := os.Remove(filepath.Join(root, plain.Library)); err != nil {
		t.Fatal(err)
	}
}

func TestNativeEntryAndABI(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	dir := t.TempDir()
	missing := compilePanel(t, dir, "-Dviva_plugin_open=other_entry")
	info, err := os.Stat(filepath.Join(dir, missing.Library))
	if err != nil {
		t.Fatal(err)
	}
	before := Stats()
	for range 2 {
		if _, err := Open(t.Context(), missing); !errors.Is(err, ErrEntry) {
			t.Fatalf("missing entry: %v", err)
		}
	}
	after := Stats()
	// Tests may repeat in the same process with a byte-identical fixture.
	newImages := after.Mappings - before.Mappings
	if newImages > 1 || after.Checks-before.Checks != 2 || after.VerifiedHits-before.VerifiedHits != uint64(2-newImages) ||
		after.MappedFileBytes-before.MappedFileBytes != int64(newImages)*info.Size() || after.Snapshots-before.Snapshots != uint64(newImages) {
		t.Fatalf("missing entry accounting: %+v -> %+v", before, after)
	}
	s := openSession(t, compilePanel(t, dir, "-DBAD_ABI"))
	if err := s.View(); err == nil || !strings.Contains(err.Error(), "ABI major") {
		t.Fatalf("incompatible ABI: %v", err)
	}
	if err := s.View(); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("remounted rejected instance: %v", err)
	}
}

func TestNativeCloseCancelsBackend(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	o := compilePanel(t, t.TempDir())
	started, cancelled := make(chan struct{}), make(chan struct{})
	o.Invoke = func(ctx context.Context, fn string, data json.RawMessage) (json.RawMessage, error) {
		close(started)
		select {
		case <-ctx.Done():
			close(cancelled)
		case <-time.After(5 * time.Second):
			return nil, errors.New("expected cancellation")
		}
		return json.RawMessage("true"), nil
	}
	s := openSession(t, o)
	paint(t, s, "waiting")
	receive(t, started)
	owner := s.slot.Owner()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	receive(t, cancelled)
	if request(owner, 42, nil, 0, nil, 0, 0) != unavailable || s.View() == nil {
		t.Fatal("retired owner was reused")
	}
}
