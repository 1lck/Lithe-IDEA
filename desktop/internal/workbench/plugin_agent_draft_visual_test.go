//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualPluginAgentDraft(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en", "zh-Hans"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				var session *headless.Session
				open := func(t testing.TB, options Options) *harness {
					options.Languages = []string{language}
					if err := options.Store.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language}); err != nil {
						t.Fatal(err)
					}
					return newHarnessWithDriver(t, options, func(config app.Config) (*app.Driver, func(), error) {
						config.Width, config.Height = 1280, 840
						var err error
						session, err = headless.Open(config, nil, headless.Options{})
						if err != nil {
							return nil, nil, err
						}
						return session.Driver(), session.Close, nil
					})
				}
				shot := func(h *harness, name string) {
					t.Helper()
					h.redraw()
					if err := session.Screenshot(filepath.Join(out, "plugin-agent-"+name+"-"+theme+"-"+language+".png")); err != nil {
						t.Fatal(err)
					}
				}
				exercisePluginDraft(t, open, shot)
				exercisePluginPicker(t, open, shot)
			})
		}
	}
}
