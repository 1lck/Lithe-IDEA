//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualDebugStepIntoOpensAnotherFile captures the workbench in light/dark themes and zh/en
// languages before and after stepping into a function in another unopened file, verifying that
// the target file opens automatically and highlights the paused line.
func TestVisualDebugStepIntoOpensAnotherFile(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"dark", "zh-Hans"},
		{"light", "en"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			opt := debugFixtureOptions(t, debugFixtureManifest)
			opt.Languages = []string{look.language}
			if err := opt.Store.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, opt, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 900
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			root := t.TempDir()
			files := map[string]string{
				"debug.marker":          "debug\n",
				"tests/debug_source.go": "package tests\n\nfunc main() {\n\tformatGreeting()\n}\n",
				"tests/debug_callee.go": "func formatGreeting() string {\n\treturn \"Hello from Lithe!\"\n}\n",
			}
			for name, text := range files {
				full := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			source := filepath.Join(root, "tests", "debug_source.go")
			callee := filepath.Join(root, "tests", "debug_callee.go")
			p := openDebugPanel(t, h, root)
			h.app.openFileAtPosition(p, source, 0, 0)
			h.settle()

			h.clickNamed(h.app.text.Debug.Start)
			defer releaseLaunchedDebug(h, p)
			awaitStateWithin(t, h, 30*time.Second, "paused in debug_source.go", func() bool {
				selected := p.selectedDocument(p.docs.group)
				return p.debug.state == "paused" && len(p.debug.frames) == 2 && selected != nil && selected.path == source
			})
			h.redraw()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "debug-step-before-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}

			h.clickNamed(h.app.text.Debug.StepInto)
			awaitStateWithin(t, h, 20*time.Second, "step into opens debug_callee.go", func() bool {
				selected := p.selectedDocument(p.docs.group)
				return p.debug.state == "paused" &&
					len(p.debug.frames) == 2 &&
					p.debug.frames[0].Name == "formatGreeting" &&
					selected != nil &&
					selected.path == callee
			})
			h.redraw()
			h.settle()
			if err := session.Screenshot(filepath.Join(out, "debug-step-after-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
