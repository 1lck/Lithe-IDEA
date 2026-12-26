//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/headless"
)

// TestVisualInstalledExecution renders the Settings tab of a plugin whose native code can run
// both ways, with the list of modes open, of one that can only run inside Lithe, with the tip of
// its mark, and of either after it crashed Lithe repeatedly. Opt in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualInstalledExecution(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture where a plugin's native code runs")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	both := []core.NativeExecutionMode{core.NativeExecutionInProcess, core.NativeExecutionIsolated}
	for _, look := range []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.Chinese}, {"light", i18n.English}} {
		words := func(key string) string { return i18n.Shared(look.language, "desktop.nativeExecution."+key) }
		for _, state := range []struct {
			name    string
			modes   []core.NativeExecutionMode
			crashes bool // repeatedly
			show    func(d *windowDriver)
		}{
			{"choice", both, false, func(d *windowDriver) { d.click(words("title")) }},
			{"choice-help", both, false, func(d *windowDriver) { d.hoverLabel(i18n.Shared(look.language, "native.moreInformation")) }},
			{"in-process-only", both[:1], false, func(d *windowDriver) { d.hoverLabel(words("inProcessOnly")) }},
			{"moved", both, true, func(*windowDriver) {}},
			{"paused", both[:1], true, func(*windowDriver) {}},
		} {
			t.Run(look.theme+"-"+state.name, func(t *testing.T) {
				w, _, _ := detailFixture(look.language, func(o *Options) {
					facts := o.InstalledPlugins()
					facts[0].Execution = pluginservice.NativeExecution{
						NativeExecutionOptions: core.NativeExecutionOptions{Modes: state.modes, Automatic: core.NativeExecutionInProcess, CrashesRepeatedly: state.crashes},
						Choice:                 core.NativeExecutionAuto,
					}
					if state.crashes {
						facts[0].Execution.Automatic = core.NativeExecutionIsolated
					}
					o.InstalledPlugins = func() []PluginFacts { return facts }
					o.SetNativeExecution = func(string, core.NativeExecutionMode) {}
					o.ResumeNative = func(string) {}
				})
				w.sess.values.Theme = look.theme
				w.installed.tab = installedSettings
				config := w.config()
				config.Width, config.Height = 1100, 560
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.until("the marketplace index", func() bool { return w.market.status == marketReady })
				d.pump()
				state.show(d)
				d.pump()
				if err := session.Advance(2 * time.Second); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(out, "plugin-run-mode-"+state.name+"-"+look.language.Code()+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
		for _, modalState := range []struct {
			name string
			show func(d *windowDriver)
		}{
			{"default-choice", func(d *windowDriver) { d.click(words("title")) }},
			{"default-help", func(d *windowDriver) { d.hoverLabel(i18n.Shared(look.language, "native.moreInformation")) }},
		} {
			t.Run(look.theme+"-"+modalState.name, func(t *testing.T) {
				w, _, _ := detailFixture(look.language, func(o *Options) {
					o.NativeExecutionIsolable = true
					o.DefaultNativeExecution = func() core.NativeExecutionMode { return core.NativeExecutionAuto }
					o.SetDefaultNativeExecution = func(core.NativeExecutionMode) {}
				})
				w.sess.values.Theme = look.theme
				w.nativeExecutionOpen = true
				config := w.config()
				config.Width, config.Height = 1100, 560
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				d.until("the marketplace index", func() bool { return w.market.status == marketReady })
				d.pump()
				modalState.show(d)
				d.pump()
				if err := session.Advance(2 * time.Second); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(out, "plugin-run-mode-"+modalState.name+"-"+look.language.Code()+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
