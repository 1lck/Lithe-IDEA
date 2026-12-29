//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualBuildTestOutcomes(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				root := t.TempDir()
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				client := &testKernel{Client: core.NewClient()}
				h := newHarnessWithDriver(t, Options{Kernel: client, PluginKernel: client, PluginRoot: t.TempDir(), Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1440, 900
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(root)
				p := h.app.project
				instance := commandDiscoveryTestInstance(t, contractfixture.Path("fixtures/build-systems/build-command-test-discovery.json"))
				instance.System.DisplayName = "Sample Build"
				instance.modelLoaded = true
				projectSel := &core.BuildSelection{Name: "app", Path: "."}
				discovered := []core.BuildDiscoveredTest{
					{ID: "t1", Suite: "OutcomeSuite", Case: "passedCase", Project: projectSel},
					{ID: "t2", Suite: "OutcomeSuite", Case: "failedCase", Project: projectSel},
					{ID: "t3", Suite: "OutcomeSuite", Case: "errorCase", Project: projectSel},
					{ID: "t4", Suite: "OutcomeSuite", Case: "skippedCase", Project: projectSel},
					{ID: "t5", Suite: "OutcomeSuite", Case: "notRunYet", Project: projectSel},
				}

				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				run1 := core.BuildTestResults{
					Tests: []core.BuildTestCase{
						{Project: ".", Suite: "OutcomeSuite", Case: "passedCase", Status: "failed"},
						{Project: ".", Suite: "OutcomeSuite", Case: "failedCase", Status: "failed"},
						{Project: ".", Suite: "OutcomeSuite", Case: "errorCase", Status: "error"},
						{Project: ".", Suite: "OutcomeSuite", Case: "skippedCase", Status: "skipped"},
					},
					Coverage: []core.BuildTestCoverage{{Project: ".", Suite: "OutcomeSuite"}},
				}
				merged, err := h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, nil, run1)
				if err != nil {
					t.Fatalf("run 1 merge: %v", err)
				}
				// Partial rerun turns passedCase green while leaving sibling statuses merged.
				run2 := core.BuildTestResults{
					Tests: []core.BuildTestCase{
						{Project: ".", Suite: "OutcomeSuite", Case: "passedCase", Status: "passed"},
					},
					Coverage: []core.BuildTestCoverage{{Project: ".", Suite: "OutcomeSuite", Case: "passedCase"}},
				}
				merged, err = h.app.mergeBuildTestOutcomes(ctx, instance.PluginID, merged.records, run2)
				if err != nil {
					t.Fatalf("run 2 merge: %v", err)
				}

				h.app.post(func(a *App) {
					p.build.instances, p.build.loaded, p.build.selected = []buildInstance{instance}, true, 0
					p.setBuildGroupOpen(0, true)
					state := p.discoveredTestsOf(&instance)
					state.loaded = true
					setDiscoveredTests(state, discovered)
					p.setBuildTestOutcomes(instance.ID, merged)
					a.reduceChrome(core.SetChromeOpen(itemBuild, true))
				})
				h.settleChain()
				setBuildNodeOpen(t, p, laidOutBuildRows(t, h, p), true, i18n.Shared(h.app.language(), "native.discoveredTests"))
				h.app.invalidator.Invalidate()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "build-test-outcomes-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
