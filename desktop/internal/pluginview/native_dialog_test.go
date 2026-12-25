package pluginview

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func consentPageDriver(t *testing.T, v *Native, width, height int) *viewDriver {
	t.Helper()
	inv := &app.Invalidator{}
	v.opts.Wake = inv.Invalidate
	theme := ui.LightTheme()
	page := ui.NewPage(ui.PageConfig{View: func() { v.Draw(testPalette(false), true) }, Theme: &theme, Invalidator: inv})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: width, Height: height, Invalidator: inv}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return &viewDriver{t: t, driver: driver, invalidator: inv}
}

func clickConsentHit(t *testing.T, d *viewDriver, pick func(gfx.Hit) bool) {
	t.Helper()
	var chosen *gfx.Hit
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.IsLabel || hit.Backdrop || hit.ID.IsZero() || !pick(hit) {
			continue
		}
		if chosen == nil || hit.Bounds.Y < chosen.Bounds.Y {
			hit := hit
			chosen = &hit
		}
	}
	if chosen == nil {
		t.Fatal("no matching consent control")
	}
	if err := d.driver.ClickCount(chosen.Bounds.X+chosen.Bounds.Width/2, chosen.Bounds.Y+chosen.Bounds.Height/2, 1); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func consentShowsPart(d *viewDriver, part string) bool {
	for _, label := range d.driver.Snapshot().Labels {
		if strings.Contains(label.Value, part) {
			return true
		}
	}
	return false
}

func TestNativeConsentDialogAbsoluteLibraryAndCopy(t *testing.T) {
	p := &nativeProbe{}
	source := pluginservice.NativeSource{
		PluginID: "dev.lithe.test.panel", Version: "1.0.0",
		Package: filepath.Join(t.TempDir(), "lithe-plugins", "dev.lithe.test.panel", "1.0.0"),
		View:    core.PluginNativeView{Library: "lib/panel.so", SHA256: strings.Repeat("ab", 32)},
	}
	v := NewNative(NativeOptions{Host: p, Source: source, Language: i18n.English, Go: func(f func()) { f() }, Failed: func(err error) { t.Error(err) }})
	defer v.Close()
	d := consentPageDriver(t, v, 900, 620)
	d.repaint()
	library := filepath.Join(source.Package, filepath.FromSlash(source.View.Library))
	if !filepath.IsAbs(library) || !d.shows(library) || !d.shows(source.View.SHA256) {
		t.Fatalf("consent does not show the absolute library path and digest: %s", library)
	}
	if !d.shows(i18n.Shared(i18n.English, "desktop.nativeView.riskTitle")) || !d.shows(i18n.Shared(i18n.English, "desktop.nativeView.sessionNote")) {
		t.Fatal("consent does not separate the warning lead and the session footnote")
	}
	var copies []string
	previous := copyText
	copyText = func(text string) error { copies = append(copies, text); return nil }
	t.Cleanup(func() { copyText = previous })
	copyLabel := i18n.Shared(i18n.English, "desktop.nativeView.copy")
	if d.shows(copyLabel) {
		t.Fatal("the copy buttons showed text beside their icon")
	}
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.Label == copyLabel && hit.Bounds.Width > 30 {
			t.Fatalf("the copy button is wider than an icon button: %v", hit.Bounds)
		}
	}
	clickConsentHit(t, d, func(hit gfx.Hit) bool { return hit.Label == copyLabel })
	d.repaint()
	clickConsentHit(t, d, func(hit gfx.Hit) bool { return hit.Label == copyLabel })
	d.repaint()
	if len(copies) != 2 || copies[0] != library || copies[1] != source.View.SHA256 {
		t.Fatalf("copy buttons copied %q, want the full library path then the digest", copies)
	}
	copiedLabel := i18n.Shared(i18n.English, "desktop.nativeView.copied")
	if d.shows(copiedLabel) {
		t.Fatal("the copied button showed text beside its icon")
	}
	confirmed := false
	for _, hit := range d.driver.Snapshot().Hits {
		confirmed = confirmed || hit.Label == copiedLabel
	}
	if !confirmed {
		t.Fatal("the copied button did not confirm")
	}
}

func TestNativeConsentDialogValueScrollsByDragAndWheel(t *testing.T) {
	p := &nativeProbe{}
	source := pluginservice.NativeSource{
		PluginID: "dev.lithe.test.panel", Version: "1.0.0",
		Package: filepath.Join(t.TempDir(), "lithe-plugins", "dev.lithe.test.panel", "1.0.0"),
		View:    core.PluginNativeView{Library: "lib/panel.so", SHA256: strings.Repeat("ab", 32)},
	}
	v := NewNative(NativeOptions{Host: p, Source: source, Language: i18n.English, Go: func(f func()) { f() }, Failed: func(err error) { t.Error(err) }})
	defer v.Close()
	d := consentPageDriver(t, v, 900, 620)
	d.repaint()
	library := filepath.Join(source.Package, filepath.FromSlash(source.View.Library))
	var bounds gfx.Rect
	found := false
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.Label == library && !hit.ID.IsZero() {
			bounds, found = hit.Bounds, true
			break
		}
	}
	if !found {
		t.Fatal("no draggable control over the library value")
	}
	state := v.consentScrolls[consentLibrary].state
	if state == nil || state.MaxX() <= 0 {
		t.Fatalf("library value does not overflow its line: %+v", state)
	}
	x, y := bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2
	if err := d.driver.Move(x, y); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Move(x-48, y); err != nil {
		t.Fatal(err)
	}
	d.repaint()
	if !v.consentScrolls[consentLibrary].dragging || state.OffsetX != 48 {
		t.Fatalf("dragging the value did not pan it: offset=%v dragging=%v", state.OffsetX, v.consentScrolls[consentLibrary].dragging)
	}
	if err := d.driver.Release(x-48, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	d.repaint()
	if v.consentScrolls[consentLibrary].dragging {
		t.Fatal("the drag stayed held after the release")
	}
	before := state.OffsetX
	if err := d.driver.Move(x-100, y); err != nil {
		t.Fatal(err)
	}
	d.repaint()
	if state.OffsetX != before {
		t.Fatalf("hovering after the drag moved the value: %v to %v", before, state.OffsetX)
	}
	if err := d.driver.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaX: -20, Precise: true}); err != nil {
		t.Fatal(err)
	}
	d.repaint()
	if state.OffsetX != before-20 {
		t.Fatalf("the sideways wheel did not pan the value: offset=%v want %v", state.OffsetX, before-20)
	}
	if err := d.driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := d.driver.Release(x, y, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	d.repaint()
	before = state.OffsetX
	if err := d.driver.Key(gfx.KeyRight, 0); err != nil {
		t.Fatal(err)
	}
	d.repaint()
	if state.OffsetX != before+consentScrollStep {
		t.Fatalf("the arrow key did not pan the focused value: offset=%v want %v", state.OffsetX, before+consentScrollStep)
	}
}

func TestNativeConsentDialogCancelShowsPlaceholderAndReopens(t *testing.T) {
	v := NewNative(NativeOptions{Host: &nativeProbe{}, Source: pluginservice.NativeSource{PluginID: "dev.lithe.test.panel"}, Language: i18n.English, Go: func(f func()) { f() }})
	defer v.Close()
	d := consentPageDriver(t, v, 800, 560)
	d.repaint()
	if !d.shows(i18n.Shared(i18n.English, "desktop.nativeView.allow")) {
		t.Fatal("consent dialog did not open")
	}
	clickConsentHit(t, d, func(hit gfx.Hit) bool { return hit.Label == i18n.Shared(i18n.English, "ui.cancel") })
	d.repaint()
	if d.shows(i18n.Shared(i18n.English, "desktop.nativeView.allow")) || !consentShowsPart(d, "Native code was not allowed") {
		t.Fatal("cancel left the dialog open or did not show the placeholder")
	}
	clickConsentHit(t, d, func(hit gfx.Hit) bool { return hit.Label == i18n.Shared(i18n.English, "desktop.nativeView.authorize") })
	d.repaint()
	if !d.shows(i18n.Shared(i18n.English, "desktop.nativeView.allow")) {
		t.Fatal("the authorize placeholder action did not reopen consent")
	}
}

func TestNativeConsentDialogFailedStateKeepsActions(t *testing.T) {
	p := &nativeProbe{}
	source := pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", Version: "1.0.0", View: core.PluginNativeView{Library: "lib/panel.so", SHA256: strings.Repeat("ab", 32)}}
	v := NewNative(NativeOptions{Host: p, Source: source, Language: i18n.English, Go: func(f func()) { f() }})
	defer v.Close()
	v.checked, v.failed = true, "desktop.nativeView.failed"
	d := consentPageDriver(t, v, 900, 620)
	d.repaint()
	labels := d.driver.Snapshot().Labels
	failed, risk, allow := false, false, d.shows(i18n.Shared(i18n.English, "desktop.nativeView.allow"))
	for _, label := range labels {
		failed = failed || strings.Contains(label.Value, "The native view could not run")
		risk = risk || strings.Contains(label.Value, i18n.Shared(i18n.English, "desktop.nativeView.riskTitle"))
	}
	if !failed || !risk || !allow {
		t.Fatalf("failed consent missing error=%v risk=%v allow=%v", failed, risk, allow)
	}
}

// A plugin that Lithe paused after it crashed repeatedly asks for no consent, which would not
// change it. Its button lifts the pause and then opens the view.
func TestPausedNativeViewOffersToResume(t *testing.T) {
	paused, resume := i18n.Shared(i18n.English, "desktop.nativeCrash.paused"), i18n.Shared(i18n.English, "desktop.nativeCrash.resume")
	host := &failingConsentHost{err: pluginservice.ErrNativePaused}
	var results []error // of resuming, in order
	v := NewNative(NativeOptions{
		Host: host, Language: i18n.English,
		Source: pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", Version: "1.0.0", View: core.PluginNativeView{Library: "lib/panel.so", SHA256: strings.Repeat("ab", 32)}},
		Go:     func(f func()) { f() }, Failed: func(error) {},
		Resume: func() error {
			result := results[0]
			if results = results[1:]; result == nil {
				host.err = errors.New("opened, which this host cannot")
			}
			return result
		},
	})
	defer v.Close()
	d := consentPageDriver(t, v, 900, 620)
	d.repaint()
	press := func(label string) {
		t.Helper()
		clickConsentHit(t, d, func(hit gfx.Hit) bool { return hit.Label == label })
		d.repaint()
		d.repaint()
	}
	press(i18n.Shared(i18n.English, "desktop.nativeView.allow"))
	shows := func(when string, stays bool) {
		t.Helper()
		if consentShowsPart(d, paused[:40]) != stays || d.shows(resume) != stays || d.shows(i18n.Shared(i18n.English, "desktop.nativeView.allow")) == stays {
			t.Fatalf("%s: paused = %v", when, !stays)
		}
	}
	shows("refused", true)
	results = []error{errors.New("disk full"), nil}
	press(resume)
	shows("the pause could not be lifted", true)
	if host.resolves != 1 {
		t.Errorf("opened although the pause was not lifted")
	}
	press(resume)
	shows("resumed", false)
	if host.resolves != 2 {
		t.Errorf("asked the host %d times, want 2", host.resolves)
	}
}

type failingConsentHost struct {
	resolves int
	err      error
}

func (h *failingConsentHost) NativeCandidate(pluginservice.NativeSource) bool { return false }
func (h *failingConsentHost) ResolveNative(context.Context, pluginservice.NativeSource, pluginservice.NativeConsent) (pluginservice.NativeAdmission, error) {
	h.resolves++
	return pluginservice.NativeAdmission{}, h.err
}
func (h *failingConsentHost) RecordOperation(context.Context, core.PluginOperation) {}

func TestNativeConsentDialogReopensOnFailure(t *testing.T) {
	const failed, isolated = "The native view could not run", "This library has to run in a separate process"
	for _, tc := range []struct {
		name          string
		err           error
		shows, absent string
	}{
		{"failed", errors.New("resolver unavailable"), failed, isolated},
		{"isolated", errors.Join(nativeplugin.ErrIsolated, errors.New("refused")), isolated, failed},
		{"unsupported", errors.Join(&nativeplugin.UnsupportedError{Operation: 161}), "set the plugin’s run mode to “In-process”", failed},
		{"crashing", errors.Join(nativeplugin.ErrCrashing, errors.New("signal")), "crashed or hung several times", failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := &failingConsentHost{err: tc.err}
			v := NewNative(NativeOptions{
				Host: host, Language: i18n.English,
				Source: pluginservice.NativeSource{PluginID: "dev.lithe.test.panel", Version: "1.0.0", View: core.PluginNativeView{Library: "lib/panel.so", SHA256: strings.Repeat("ab", 32)}},
				Go:     func(f func()) { f() }, Failed: func(error) {},
			})
			defer v.Close()
			d := consentPageDriver(t, v, 900, 620)
			d.repaint()
			clickConsentHit(t, d, func(hit gfx.Hit) bool { return hit.Label == i18n.Shared(i18n.English, "desktop.nativeView.allow") })
			d.repaint()
			d.repaint()
			if host.resolves != 1 || !consentShowsPart(d, tc.shows) || consentShowsPart(d, tc.absent) || !d.shows(i18n.Shared(i18n.English, "desktop.nativeView.allow")) {
				t.Fatalf("failed run did not return to a consent dialog that says why: resolves=%d", host.resolves)
			}
		})
	}
}
