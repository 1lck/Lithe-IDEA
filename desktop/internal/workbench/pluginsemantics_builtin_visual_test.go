//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualBuiltinCompletion captures the manual Ctrl+Space current-file completion
// fallback popup in light and dark themes across English and Simplified Chinese.
func TestVisualBuiltinCompletion(t *testing.T) {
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
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1000, 640
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(t.TempDir())
				const source = "struct RocketShip {}\nfunc RocketBoost() {}\nlet RocketFuel = 1\nlet next = Rock\n"
				_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
				d.languageID = "swift"
				d.view.GoToNavigation(3, 15, false)
				h.redraw()
				if err := h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
					t.Fatalf("press Ctrl+Space: %v", err)
				}
				awaitStateWithin(t, h, 3*time.Second, "built-in completion popup", func() bool {
					return h.app.semantics.completion.open && h.shows("RocketShip")
				})
				h.redraw()
				if err := session.Screenshot(filepath.Join(out, "builtin-completion-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// TestVisualBuiltinHover captures the manual F1 Quick Documentation current-file
// symbol hover fallback popup in light and dark themes across English and Simplified Chinese.
func TestVisualBuiltinHover(t *testing.T) {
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
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1000, 640
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(t.TempDir())
				const source = "struct RocketShip {}\nfunc launch(ship: RocketShip) {}\n"
				_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
				d.languageID = "swift"
				d.view.GoToNavigation(1, 22, false)
				h.redraw()
				if err := h.driver.Key(gfx.KeyF1, 0); err != nil {
					t.Fatalf("press F1: %v", err)
				}
				awaitStateWithin(t, h, 3*time.Second, "built-in hover popup", func() bool {
					hover := h.app.semantics.hover
					return hover.open && hover.page != nil && strings.Contains(hover.page.label, "RocketShip")
				})
				h.redraw()
				if err := session.Screenshot(filepath.Join(out, "builtin-hover-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// TestVisualBuiltinNavigation captures the built-in current-file definition chooser
// (F12) and References tool window fallback (Shift+F12) in light and dark themes
// across English and Simplified Chinese.
func TestVisualBuiltinNavigation(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"en-US", "zh-Hans"} {
			t.Run("definition-"+theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1000, 640
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(t.TempDir())
				const source = "let rocketFuel = 1\nlet rocketFuel = 2\nlet total = rocketFuel\n"
				_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
				d.languageID = "swift"
				d.view.GoToNavigation(2, 15, false)
				h.redraw()
				if err := h.driver.Key(gfx.KeyF12, 0); err != nil {
					t.Fatalf("press F12: %v", err)
				}
				awaitStateWithin(t, h, 3*time.Second, "built-in definition chooser", func() bool {
					return h.app.semantics.definition.open && len(h.app.semantics.definition.targets) == 2 && h.shows("main.swift:1:5")
				})
				h.redraw()
				if err := session.Screenshot(filepath.Join(out, "builtin-navigation-definition-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})

			t.Run("references-"+theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1000, 640
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(t.TempDir())
				const source = "let rocketFuel = 1\nlet reserve = rocketFuel\nreturn rocketFuel\n"
				_, d := openSyncDocumentText(t, h, h.app.project.root, "main.swift", source)
				d.languageID = "swift"
				d.view.GoToNavigation(1, 17, false)
				h.redraw()
				if err := h.driver.Key(gfx.KeyF12, gfx.ModifierShift); err != nil {
					t.Fatalf("press Shift+F12: %v", err)
				}
				awaitStateWithin(t, h, 3*time.Second, "built-in references tool window", func() bool {
					return h.app.chrome.isOpen(catalogIndex[itemReferences]) &&
						h.app.editor.refs.linesLoaded &&
						len(h.app.editor.refs.targets) == 3
				})
				h.redraw()
				if err := session.Screenshot(filepath.Join(out, "builtin-navigation-references-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
