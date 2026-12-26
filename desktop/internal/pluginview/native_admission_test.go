package pluginview

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

type admissionProbe struct {
	nativeProbe
	trusted   bool
	mode      pluginservice.NativeConsent
	resolve   func()
	err       error
	persists  int
	persisted int
}

func (p *admissionProbe) NativeCandidate(pluginservice.NativeSource) bool { return p.trusted }
func (p *admissionProbe) ResolveNative(_ context.Context, _ pluginservice.NativeSource, mode pluginservice.NativeConsent) (pluginservice.NativeAdmission, error) {
	p.resolves++
	p.mode = mode
	if p.resolve != nil {
		p.resolve()
	}
	return pluginservice.NativeAdmission{Remember: func() { p.trusted = true }, Persist: func() error {
		p.persists++
		return nil
	}}, p.err
}

func TestNativeSessionButtonAndAutomaticReopen(t *testing.T) {
	p := &admissionProbe{}
	inv := &app.Invalidator{}
	var v *Native
	show := func() {
		v = NewNative(NativeOptions{Host: p, Language: i18n.English, Source: pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", Version: "1.0.0"}, Go: func(f func()) { f() }, Wake: inv.Invalidate})
		v.open = func(context.Context, nativeplugin.Options) (nativeplugin.OpenedView, error) {
			p.opens++
			return p, nil
		}
	}
	show()
	defer func() { v.Close() }()
	theme := ui.LightTheme()
	page := ui.NewPage(ui.PageConfig{View: func() { v.Draw(testPalette(false), true) }, Theme: &theme, Invalidator: inv})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 800, Height: 520, Invalidator: inv}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	d := &viewDriver{t: t, driver: driver, invalidator: inv}
	d.repaint()
	if !d.shows("1.0.0") || p.resolves != 0 {
		t.Fatal("missing version or premature resolution")
	}
	d.click(i18n.Shared(i18n.English, "desktop.nativeView.session"))
	d.repaint()
	if p.mode != pluginservice.NativeSession || !p.trusted || p.opens != 1 || p.frames == 0 {
		t.Fatal("session action did not mount and remember")
	}
	v.Close()
	show()
	d.repaint()
	d.repaint()
	if p.mode != pluginservice.NativeCheck || p.opens != 2 || p.resolves != 2 || p.records != 2 || d.shows(i18n.Shared(i18n.English, "desktop.nativeView.allow")) {
		t.Fatal("reopening did not automatically recheck exactly once")
	}
	v.Close()
	p.err = pluginservice.ErrNativeConsent
	show()
	d.repaint()
	d.repaint()
	if p.opens != 2 || p.resolves != 3 || p.records != 2 || !d.shows(i18n.Shared(i18n.English, "desktop.nativeView.allow")) {
		t.Fatal("expired grant did not restore normal consent")
	}
}

func TestNativeCloseDuringAutomaticVerification(t *testing.T) {
	p := &admissionProbe{trusted: true}
	var queued func()
	v := NewNative(NativeOptions{Host: p, Go: func(work func()) { queued = work }, Wake: func() { t.Error("late wake") }})
	p.resolve = v.Close
	v.open = func(context.Context, nativeplugin.Options) (nativeplugin.OpenedView, error) {
		p.opens++
		return p, nil
	}
	v.authorize(pluginservice.NativeCheck)
	if queued == nil || p.resolves != 0 {
		t.Fatal("verification not dispatched to worker")
	}
	queued()
	if !v.closed || p.resolves != 1 || p.opens != 0 || p.records != 0 {
		t.Fatal("late verification opened a retired view")
	}
}

func TestNativeAlwaysButtonPersistsAfterMounting(t *testing.T) {
	p := &admissionProbe{}
	inv := &app.Invalidator{}
	v := NewNative(NativeOptions{Host: p, Language: i18n.English, Source: pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", Version: "1.0.0"}, Go: func(f func()) { f() }, Wake: inv.Invalidate, Persisted: func() { p.persisted++ }})
	v.open = func(context.Context, nativeplugin.Options) (nativeplugin.OpenedView, error) {
		p.opens++
		if p.persists != 0 {
			t.Error("trust saved before the view mounted")
		}
		return p, nil
	}
	defer v.Close()
	theme := ui.LightTheme()
	page := ui.NewPage(ui.PageConfig{View: func() { v.Draw(testPalette(false), true) }, Theme: &theme, Invalidator: inv})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 800, Height: 520, Invalidator: inv}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	d := &viewDriver{t: t, driver: driver, invalidator: inv}
	d.repaint()
	d.click(i18n.Shared(i18n.English, "desktop.nativeView.always"))
	d.repaint()
	if p.mode != pluginservice.NativeAlways || p.opens != 1 || p.persists != 1 || p.persisted != 1 || !p.trusted {
		t.Fatalf("always consent: opens %d persists %d persisted %d", p.opens, p.persists, p.persisted)
	}
	d.repaint()
	if p.persists != 1 || p.persisted != 1 {
		t.Fatal("trust saved again on a later frame")
	}
}
