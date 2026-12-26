package pluginview

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

type nativeProbe struct{ resolves, opens, frames, closes, records int }

func (p *nativeProbe) NativeCandidate(pluginservice.NativeSource) bool { return false }
func (p *nativeProbe) ResolveNative(context.Context, pluginservice.NativeSource, pluginservice.NativeConsent) (pluginservice.NativeAdmission, error) {
	p.resolves++
	return pluginservice.NativeAdmission{}, nil
}
func (p *nativeProbe) RecordOperation(context.Context, core.PluginOperation) { p.records++ }
func (p *nativeProbe) View() error                                           { p.frames++; return nil }
func (p *nativeProbe) Find() bool                                            { return false }
func (p *nativeProbe) Notify(string, []byte) bool                            { return false }
func (p *nativeProbe) Close() error                                          { p.closes++; return nil }

func TestNativeConsentRenderAndClose(t *testing.T) {
	p := &nativeProbe{}
	inv := &app.Invalidator{}
	source := pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", View: core.PluginNativeView{Library: "lib/panel.so", SHA256: strings.Repeat("ab", 32)}}
	v := NewNative(NativeOptions{Host: p, Source: source, Language: i18n.English, Go: func(f func()) { f() }, Wake: inv.Invalidate, Failed: func(err error) { t.Error(err) }})
	defer v.Close()
	v.open = func(_ context.Context, opts nativeplugin.Options) (nativeplugin.OpenedView, error) {
		p.opens++
		if opts.PluginID != source.PluginID || opts.Library != source.View.Library || opts.SHA256 != source.View.SHA256 {
			t.Fatal("opened a different library than the one displayed")
		}
		return p, nil
	}
	theme := ui.LightTheme()
	page := ui.NewPage(ui.PageConfig{View: func() { v.Draw(testPalette(false), true) }, Theme: &theme, Invalidator: inv})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 800, Height: 500, Invalidator: inv}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	d := &viewDriver{t: t, driver: driver, invalidator: inv}
	d.repaint()
	// Consent shows the native path. The loader still receives the manifest path.
	displayPath := filepath.FromSlash(source.View.Library)
	if !d.shows(source.PluginID) || !d.shows(displayPath) || !d.shows(source.View.SHA256) || *p != (nativeProbe{}) {
		t.Fatalf("expected consent without loading: %+v", p)
	}
	d.click(i18n.Shared(i18n.English, "desktop.nativeView.allow"))
	d.repaint()
	before := p.frames
	d.repaint()
	if before == 0 || p.frames <= before || p.resolves != 1 || p.opens != 1 || p.records != 1 || p.closes != 0 {
		t.Fatalf("unexpected mounted session: %+v", p)
	}
	frames := p.frames
	v.Close()
	v.Close()
	d.repaint()
	if p.closes != 1 || p.frames != frames {
		t.Fatalf("unexpected retired session: %+v", p)
	}
}

type failedNativeProbe struct {
	nativeProbe
	viewErr error
	result  core.PluginOperation
}

func (p *failedNativeProbe) View() error { return p.viewErr }
func (p *failedNativeProbe) RecordOperation(_ context.Context, result core.PluginOperation) {
	p.records++
	p.result = result
}

func TestNativeInitializeDiagnostic(t *testing.T) {
	private := errors.New("private/path: sensitive title and backend data")
	for _, tc := range []struct {
		name             string
		openErr, viewErr error
		want             string
	}{
		{"entry", errors.Join(nativeplugin.ErrEntry, private), nil, "native editor: entry"},
		{"unknown", nil, private, "native editor: initialize"},
		{"cancel", nil, context.Canceled, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &failedNativeProbe{viewErr: tc.viewErr}
			var reports []error
			v := NewNative(NativeOptions{
				Host: p, EditorTitle: "sensitive title", Go: func(work func()) { work() }, Wake: func() {},
				Source: pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", Package: "private/path"},
				Failed: func(err error) { reports = append(reports, err) },
			})
			defer v.Close()
			v.open = func(context.Context, nativeplugin.Options) (nativeplugin.OpenedView, error) {
				if tc.openErr != nil {
					return nil, tc.openErr
				}
				return p, nil
			}
			v.authorize(pluginservice.NativeOnce)
			v.frame()
			if tc.want == "" {
				if p.records != 0 || len(reports) != 0 {
					t.Fatal("cancelled attempt was logged")
				}
				return
			}
			if p.records != 1 || p.result.Stage != core.StageInitialize || p.result.Outcome != "failed" || p.result.OperationID == "" {
				t.Fatalf("wrong attempt result: %+v", p.result)
			}
			if len(reports) != 1 || reports[0].Error() != tc.want || errors.Is(reports[0], private) {
				t.Fatalf("expected one redacted %q diagnostic, got %v", tc.want, reports)
			}
			if op := core.OriginOf(NativeFailureContext(t.Context(), reports[0])).Operation; op != p.result.OperationID {
				t.Fatalf("diagnostic op %q, want %q", op, p.result.OperationID)
			}
		})
	}
}

// A library that starts again in its own process keeps the view: only the log hears of it. What
// ends the view is logged as far as it is about the process.
func TestNativeRestartIsNoFailure(t *testing.T) {
	restarted := &nativeplugin.RestartedError{Err: errors.New("signal")}
	p := &failedNativeProbe{viewErr: restarted}
	var reports []error
	v := NewNative(NativeOptions{
		Host: p, Go: func(work func()) { work() }, Wake: func() {}, Failed: func(err error) { reports = append(reports, err) },
		Source: pluginservice.NativeSource{PluginID: "dev.lithe.test.panel"},
	})
	defer v.Close()
	v.open = func(context.Context, nativeplugin.Options) (nativeplugin.OpenedView, error) { return p, nil }
	v.authorize(pluginservice.NativeOnce)
	v.frame()
	v.frame()
	if p.records != 1 || p.result.Outcome != "finished" || v.failed != "" || v.session == nil || !slices.Equal(reports, []error{restarted, restarted}) {
		t.Fatalf("restarted: %+v, %q, %v", p.result, v.failed, reports)
	}
	unsupported := &nativeplugin.UnsupportedError{Operation: 161}
	p.viewErr = errors.Join(unsupported, errors.New("private/path"))
	v.frame()
	if v.failed != "desktop.nativeView.unsupported" || v.session != nil || !errors.Is(reports[2], unsupported) || strings.Contains(reports[2].Error(), "private") {
		t.Fatalf("unsupported: %q, %v", v.failed, reports[2])
	}
}

func TestNativeForwardsDeclaredDependencies(t *testing.T) {
	p := &nativeProbe{}
	source := pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", View: core.PluginNativeView{
		Library: "lib/panel.dll", SHA256: strings.Repeat("ab", 32),
		Dependencies: []core.PluginNativeLibrary{{Library: "lib/helper.dll", SHA256: strings.Repeat("cd", 32)}},
	}}
	v := NewNative(NativeOptions{Host: p, Source: source, Language: i18n.English, Go: func(f func()) { f() },
		Wake: func() {}, Failed: func(err error) { t.Error(err) }})
	defer v.Close()
	// A later edit to the catalog must not change this showing.
	source.View.Dependencies[0].SHA256 = strings.Repeat("ef", 32)
	var forwarded []nativeplugin.Dependency
	v.open = func(_ context.Context, opts nativeplugin.Options) (nativeplugin.OpenedView, error) {
		p.opens++
		forwarded = opts.Dependencies
		return p, nil
	}
	v.authorize(pluginservice.NativeOnce)
	want := []nativeplugin.Dependency{{Library: "lib/helper.dll", SHA256: strings.Repeat("cd", 32)}}
	if p.opens != 1 || !slices.Equal(forwarded, want) {
		t.Fatalf("loader received %v, want %v", forwarded, want)
	}
}

func TestNativeLateOpenAfterRevocation(t *testing.T) {
	p := &nativeProbe{}
	v := NewNative(NativeOptions{Host: p, Go: func(f func()) { f() }, Wake: func() { t.Fatal("late wake") }})
	v.open = func(ctx context.Context, _ nativeplugin.Options) (nativeplugin.OpenedView, error) {
		p.opens++
		v.Close()
		if ctx.Err() == nil {
			t.Fatal("load not cancelled")
		}
		return p, nil
	}
	v.authorize(pluginservice.NativeOnce)
	v.authorize(pluginservice.NativeOnce)
	v.Close()
	if *p != (nativeProbe{resolves: 1, opens: 1, closes: 1}) {
		t.Fatalf("late result was mounted or leaked: %+v", p)
	}
}

type watchingProbe struct {
	nativeProbe
	registered func(string, []byte) bool
	unwatched  int
	gotTopic   string
	gotPayload string
}

func (p *watchingProbe) ResolveNative(context.Context, pluginservice.NativeSource, pluginservice.NativeConsent) (pluginservice.NativeAdmission, error) {
	p.resolves++
	return pluginservice.NativeAdmission{
		Watch: func(notify func(string, []byte) bool) func() {
			p.registered = notify
			return func() { p.unwatched++ }
		},
	}, nil
}

func (p *watchingProbe) Notify(topic string, payload []byte) bool {
	p.gotTopic, p.gotPayload = topic, string(payload)
	return true
}

func TestNativeViewWatchRegistersAndUnwatches(t *testing.T) {
	p := &watchingProbe{}
	inv := &app.Invalidator{}
	source := pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", View: core.PluginNativeView{Library: "lib/panel.so", SHA256: strings.Repeat("ab", 32)}}
	v := NewNative(NativeOptions{Host: p, Source: source, Language: i18n.English, Go: func(f func()) { f() }, Wake: inv.Invalidate, Failed: func(err error) { t.Error(err) }})
	v.open = func(context.Context, nativeplugin.Options) (nativeplugin.OpenedView, error) { return p, nil }
	v.authorize(pluginservice.NativeOnce)

	v.frame()
	if p.registered == nil {
		t.Fatal("expected mounted native view to register notification watch")
	}
	if !p.registered("account.changed", []byte(`{"rev":3}`)) {
		t.Fatal("registered notify callback returned false")
	}
	if p.gotTopic != "account.changed" || p.gotPayload != `{"rev":3}` {
		t.Fatalf("forwarded (%q, %q)", p.gotTopic, p.gotPayload)
	}
	v.Close()
	if p.unwatched != 1 {
		t.Fatalf("unwatched = %d, want 1", p.unwatched)
	}
}
