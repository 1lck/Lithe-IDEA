//go:build vivahead

package settingswindow

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

// What Lithe did about a plugin that crashed it repeatedly is said on every tab of its page. One
// that moved to a process of its own goes back with the run mode, also when in-process was the
// choice before; a paused one has a button.
func TestInstalledPluginSaysWhatLitheDidAboutRepeatedCrashes(t *testing.T) {
	const inside, isolated, auto = core.NativeExecutionInProcess, core.NativeExecutionIsolated, core.NativeExecutionAuto
	words := func(key string) string { return i18n.Shared(i18n.English, "desktop."+key) }
	both := []core.NativeExecutionMode{inside, isolated}
	for _, tc := range []struct {
		name          string
		execution     pluginservice.NativeExecution
		moved, paused bool
	}{
		{"moved", pluginservice.NativeExecution{NativeExecutionOptions: core.NativeExecutionOptions{Modes: both, Automatic: isolated, CrashesRepeatedly: true}, Choice: auto}, true, false},
		{"moved against an older choice", pluginservice.NativeExecution{NativeExecutionOptions: core.NativeExecutionOptions{Modes: both, Automatic: isolated, CrashesRepeatedly: true}, Choice: inside}, true, false},
		{"isolated by the user", pluginservice.NativeExecution{NativeExecutionOptions: core.NativeExecutionOptions{Modes: both, Automatic: isolated, CrashesRepeatedly: true}, Choice: isolated}, false, false},
		{"paused", pluginservice.NativeExecution{NativeExecutionOptions: core.NativeExecutionOptions{Modes: both[:1], Automatic: core.NativeExecutionPaused, CrashesRepeatedly: true}, Choice: auto}, false, true},
		{"no crashes", pluginservice.NativeExecution{NativeExecutionOptions: core.NativeExecutionOptions{Modes: both[:1], Automatic: inside}, Choice: auto}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var chosen []core.NativeExecutionMode
			var resumed []string
			w, _, _ := detailFixture(i18n.English, func(o *Options) {
				facts := o.InstalledPlugins()
				facts[0].Execution = tc.execution
				o.InstalledPlugins = func() []PluginFacts { return facts }
				o.SetNativeExecution = func(_ string, mode core.NativeExecutionMode) { chosen = append(chosen, mode) }
				o.ResumeNative = func(id string) { resumed = append(resumed, id) }
			})
			if tc.moved {
				w.installed.tab = installedSettings
			}
			d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1400, 800 })
			d.until("the marketplace index", func() bool { return w.market.status == marketReady })
			d.pump()
			if d.wrapped(words("nativeCrash.moved")) != tc.moved || d.wrapped(words("nativeCrash.paused")) != tc.paused {
				t.Fatalf("the page does not say it: moved %v, paused %v", !tc.moved, !tc.paused)
			}
			if d.has(words("nativeCrash.resume")) != tc.paused || d.text(words("nativeExecution.paused")) != tc.paused {
				t.Errorf("the mark and the button of a paused plugin: %v", !tc.paused)
			}
			if tc.paused {
				d.click(words("nativeCrash.resume"))
				d.pump()
				if want := w.ctrl.opts.InstalledPlugins()[0].ID; !slices.Equal(resumed, []string{want}) {
					t.Errorf("resumed %v, want %s", resumed, want)
				}
			}
			if !tc.moved {
				return
			}
			automatic := i18n.SharedFormat(i18n.English, "desktop.nativeExecution.automatic", map[string]string{"mode": words("nativeExecution.isolated")})
			if !d.text(automatic) {
				t.Fatalf("the run mode does not show %q", automatic)
			}
			d.click(words("nativeExecution.title"))
			d.pump()
			d.click(words("nativeExecution.inProcess"))
			d.pump()
			if !slices.Equal(chosen, []core.NativeExecutionMode{inside}) {
				t.Errorf("choosing in-process recorded %v", chosen)
			}
		})
	}
}

// A plugin that can run both ways offers the choice on its Settings tab, one that can only run
// inside Lithe is marked instead, and one without native code shows neither.
func TestInstalledPluginOffersOrMarksWhereItsNativeCodeRuns(t *testing.T) {
	const inside, isolated, auto = core.NativeExecutionInProcess, core.NativeExecutionIsolated, core.NativeExecutionAuto
	words := func(key string) string { return i18n.Shared(i18n.English, "desktop.nativeExecution."+key) }
	automatic := func(mode string) string {
		return i18n.SharedFormat(i18n.English, "desktop.nativeExecution.automatic", map[string]string{"mode": words(mode)})
	}
	both := []core.NativeExecutionMode{inside, isolated}
	for _, tc := range []struct {
		name      string
		modes     []core.NativeExecutionMode
		automatic core.NativeExecutionMode
		choice    core.NativeExecutionMode
		shown     string // the choice the Settings tab shows; empty for none
		marked    bool
	}{
		{"both ways, automatic", both, inside, auto, automatic("inProcess"), false},
		{"both ways, automatic isolates", both, isolated, auto, automatic("isolated"), false},
		{"both ways, libraries differ", both, "", auto, words("automaticMixed"), false},
		{"both ways, isolated", both, inside, isolated, words("isolated"), false},
		{"only inside Lithe", both[:1], inside, auto, "", true},
		{"lost the chosen mode", both[:1], inside, isolated, words("isolated"), true},
		{"no native code", nil, "", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var chosen []core.NativeExecutionMode
			w, _, _ := detailFixture(i18n.English, func(o *Options) {
				facts := o.InstalledPlugins()
				facts[0].Execution = pluginservice.NativeExecution{
					NativeExecutionOptions: core.NativeExecutionOptions{Modes: tc.modes, Automatic: tc.automatic}, Choice: tc.choice,
				}
				o.InstalledPlugins = func() []PluginFacts { return facts }
				o.SetNativeExecution = func(id string, mode core.NativeExecutionMode) {
					chosen = append(chosen, mode)
					facts = slices.Clone(facts)
					facts[0].Execution.Choice = mode
				}
			})
			w.installed.tab = installedSettings
			d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1400, 800 })
			d.until("the marketplace index", func() bool { return w.market.status == marketReady })
			d.pump()
			if d.has(words("inProcessOnly")) != tc.marked || d.text(words("inProcessOnly")) != tc.marked {
				t.Errorf("marked = %v, want %v", !tc.marked, tc.marked)
			}
			if d.has(words("title")) != (tc.shown != "") || (tc.shown != "" && !d.text(tc.shown)) {
				t.Fatalf("the Settings tab does not show the choice %q", tc.shown)
			}
			if empty := i18n.Shared(i18n.English, "desktop.pluginSettings.empty"); d.wrapped(empty) != (tc.shown == "") {
				t.Errorf("the empty page's words with the choice %q", tc.shown)
			}
			if tc.shown == "" {
				return
			}
			d.click(words("title"))
			d.pump()
			d.click(words("inProcess"))
			d.pump()
			if !slices.Equal(chosen, []core.NativeExecutionMode{inside}) {
				t.Errorf("choosing in-process recorded %v", chosen)
			}
			// Without the lost mode there is nothing left to choose.
			if d.text(words("inProcess")) != (len(tc.modes) > 1) {
				t.Errorf("the page after choosing in-process shows the choice: %v", len(tc.modes) == 1)
			}
		})
	}
}
