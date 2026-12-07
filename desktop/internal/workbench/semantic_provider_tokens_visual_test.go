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

func TestVisualProviderSemanticHighlightDisabledDuringEdit(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en-US", "zh-Hans"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				var session *headless.Session
				f, kernel := newRegisteredProviderFixtureWithHarness(t, json.RawMessage(semanticTokenProviderRegistration), func(k *semanticTestKernel) *harness {
					var h *harness
					h, session = semanticHighlightVisualHarness(t, k, theme, language)
					return h
				})
				exerciseDisabledProviderTokensEdit(t, f, kernel, func() {
					path := filepath.Join(out, "semantic-highlight-off-"+theme+"-"+language+".png")
					if err := session.Screenshot(path); err != nil {
						t.Fatal(err)
					}
				})
			})
		}
	}
}

func TestVisualSemanticTokensAfterServerExit(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en-US", "zh-Hans"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
				h, session := semanticHighlightVisualHarness(t, kernel, theme, language)
				f := openSemanticFixture(t, h, kernel)
				exercisePreparedTokensServerExit(t, f, func() {
					path := filepath.Join(out, "semantic-lsp-exit-"+theme+"-"+language+".png")
					if err := session.Screenshot(path); err != nil {
						t.Fatal(err)
					}
				})
			})
		}
	}
}

func semanticHighlightVisualHarness(t *testing.T, kernel Kernel, theme, language string) (*harness, *headless.Session) {
	t.Helper()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, map[string]any{"theme": theme, "hideProjectColors": true}); err != nil {
		t.Fatal(err)
	}
	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1000, 640
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	return h, session
}

func TestVisualStandaloneEditorProviders(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		name, providers string
		exercise        func(*testing.T, *semanticFixture, *completionProviderKernel)
	}{
		{"hover", `{"hover":{"function":"fixture.complete"}}`, exerciseStandaloneHover},
		{"fold", `{"foldingRange":{"function":"fixture.complete"}}`, exerciseStandaloneFold},
		{"tokens", semanticTokenProviderRegistration, exerciseStandaloneTokens},
	} {
		for _, theme := range []string{"light", "dark"} {
			for _, lang := range []string{"zh-Hans", "en-US"} {
				t.Run(scenario.name+"-"+theme+"-"+lang, func(t *testing.T) {
					var session *headless.Session
					f, k := newRegisteredProviderFixtureWithHarness(t, json.RawMessage(scenario.providers), func(kernel *semanticTestKernel) *harness {
						var h *harness
						h, session = semanticHighlightVisualHarness(t, kernel, theme, lang)
						return h
					})
					scenario.exercise(t, f, k)
					if err := f.h.driver.Pump(); err != nil {
						t.Fatal(err)
					}
					if err := session.Screenshot(filepath.Join(out, scenario.name+"-"+theme+"-"+lang+".png")); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
