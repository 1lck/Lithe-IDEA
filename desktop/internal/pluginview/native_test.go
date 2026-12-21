package pluginview

import (
	"context"
	"path/filepath"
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
func (p *nativeProbe) Close() error                                          { p.closes++; return nil }

func TestNativeConsentRenderAndClose(t *testing.T) {
	p := &nativeProbe{}
	inv := &app.Invalidator{}
	source := pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", View: core.PluginNativeView{Library: "lib/panel.so", SHA256: strings.Repeat("ab", 32)}}
	v := NewNative(NativeOptions{Host: p, Source: source, Language: i18n.English, Go: func(f func()) { f() }, Wake: inv.Invalidate, Failed: func(err error) { t.Error(err) }})
	defer v.Close()
	v.open = func(_ context.Context, opts nativeplugin.Options) (nativeSession, error) {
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

func TestNativeLateOpenAfterRevocation(t *testing.T) {
	p := &nativeProbe{}
	v := NewNative(NativeOptions{Host: p, Go: func(f func()) { f() }, Wake: func() { t.Fatal("late wake") }})
	v.open = func(ctx context.Context, _ nativeplugin.Options) (nativeSession, error) {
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
