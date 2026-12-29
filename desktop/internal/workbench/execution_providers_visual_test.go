//go:build vivahead && lithevisual

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualExecutionProvidersTestsWindow(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	looks := []struct {
		theme    string
		language string
		suffix   string
	}{
		{"light", "en", "light-en"},
		{"dark", "en", "dark-en"},
		{"light", "zh-Hans", "light-zh"},
		{"dark", "zh-Hans", "dark-zh"},
	}
	scenes := []string{"discovered", "passed", "failed", "empty-results"}
	for _, look := range looks {
		for _, scene := range scenes {
			t.Run(scene+"-"+look.suffix, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{
					Kernel:    &testKernel{Client: core.NewClient()},
					Store:     prefs,
					Languages: []string{look.language},
				}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 820
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				root := filepath.Join(t.TempDir(), "ScriptApp")
				if err := os.MkdirAll(root, 0o700); err != nil {
					t.Fatal(err)
				}
				h.open(root)
				h.settleChain()
				p := h.app.project
				h.app.post(func(a *App) {
					a.reduceChrome(core.ToggleChrome(itemTests))
					s := &p.tests
					p.build.loaded = true
					s.declarativeLoaded = true
					s.declarativeItems = []declarativeTestItem{
						{
							PluginID: "dev.lithe.test.exec-provider", LanguageID: "script", FrameworkID: "script-test",
							Manifest: json.RawMessage(`{}`),
							Item:     core.DeclarativeDiscoveredTest{ID: "script:workspace", Label: "All Script Tests", Kind: "workspace"},
						},
						{
							PluginID: "dev.lithe.test.exec-provider", LanguageID: "script", FrameworkID: "script-test",
							Manifest: json.RawMessage(`{}`),
							Item:     core.DeclarativeDiscoveredTest{ID: "script:file:tests/alpha_test.sc", Label: "tests/alpha_test.sc", Kind: "file", RelativeFilePath: "tests/alpha_test.sc"},
						},
						{
							PluginID: "dev.lithe.test.exec-provider", LanguageID: "script", FrameworkID: "script-test",
							Manifest: json.RawMessage(`{}`),
							Item:     core.DeclarativeDiscoveredTest{ID: "script:file:tests/beta_test.sc", Label: "tests/beta_test.sc", Kind: "file", RelativeFilePath: "tests/beta_test.sc"},
						},
					}
					switch scene {
					case "passed":
						code := 0
						s.last = &testSelection{declarative: &declarativeTestSelection{scope: core.DeclarativeTestScope{Kind: "workspace"}}}
						s.hasResults = true
						s.verdict = core.BuildTestVerdict{Outcome: "passed", Success: true, ExitCode: &code}
						s.status = a.testVerdictStatus(s.verdict, core.BuildTestSummary{})
						s.output = newOutputBuffer(testOutputMaxLines, testOutputBytes)
						s.output.apply(outputChunk{lines: []styledLine{
							{text: "Running tests/alpha_test.sc ... ok"},
							{text: "Running tests/beta_test.sc ... ok"},
						}})
					case "failed":
						code := 1
						s.last = &testSelection{declarative: &declarativeTestSelection{scope: core.DeclarativeTestScope{Kind: "file", RelativeFilePath: "tests/beta_test.sc"}}}
						s.hasResults = true
						s.verdict = core.BuildTestVerdict{Outcome: "exitedWithError", Success: false, ExitCode: &code}
						s.status = a.testVerdictStatus(s.verdict, core.BuildTestSummary{})
						s.output = newOutputBuffer(testOutputMaxLines, testOutputBytes)
						s.output.apply(outputChunk{lines: []styledLine{
							{text: "Running tests/beta_test.sc ... FAIL"},
							{text: "AssertionError: expected 2, got 3"},
						}})
					case "empty-results":
						s.last = &testSelection{declarative: &declarativeTestSelection{scope: core.DeclarativeTestScope{Kind: "workspace"}}}
						s.hasResults = true
						s.verdict = core.BuildTestVerdict{Outcome: "noTestsFound", Success: false}
						s.status = a.testVerdictStatus(s.verdict, core.BuildTestSummary{})
						s.output = newOutputBuffer(testOutputMaxLines, testOutputBytes)
					}
				})
				h.settleChain()
				name := "execution-providers-" + scene + "-" + look.suffix + ".png"
				if err := session.Screenshot(filepath.Join(out, name)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
