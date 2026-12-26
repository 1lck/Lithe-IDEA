//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualPluginGearMenuAndStripeIcon captures the settings gear menu with a plugin-contributed
// menu command and a right-stripe plugin tool window using a stroked template SVG icon.
func TestVisualPluginGearMenuAndStripeIcon(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	iconDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(iconDir, "icons"), 0o700); err != nil {
		t.Fatal(err)
	}
	botSVG := `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 8V4H8"/><rect width="16" height="12" x="4" y="8" rx="2"/><path d="M2 14h2"/><path d="M20 14h2"/><path d="M15 13v2"/><path d="M9 13v2"/></svg>`
	if err := os.WriteFile(filepath.Join(iconDir, "icons", "sample-bot.svg"), []byte(botSVG), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"light", "zh-Hans"}, {"dark", "zh-Hans"}, {"light", "en"}, {"dark", "en"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			prefDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(prefDir, settingsFile), []byte(`{"theme":"`+look.theme+`"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:    &testKernel{Client: core.NewClient()},
				Store:     store.At(prefDir),
				Languages: []string{look.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1100, 680
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.open(t.TempDir())
			const (
				pluginID    = "dev.lithe.test.menu-visual"
				toolID      = pluginID + ".panel"
				appWindowID = pluginID + ".manager"
			)
			decl := pluginicons.Declaration{Path: "icons/sample-bot.svg", Mode: pluginicons.ModeTemplate}
			if err := h.app.pluginIcons.Read(pluginID, iconDir, decl); err != nil {
				t.Fatal(err)
			}
			h.app.setPluginTools([]pluginservice.ToolWindow{{
				PluginID: pluginID, ID: toolID, Title: "Sample Agents", Placement: "right", Package: iconDir, Icon: decl, Text: "Sample plugin tool window",
			}}, nil)
			h.app.setPluginWindows([]pluginservice.ApplicationWindow{{
				PluginID: pluginID, ID: appWindowID, Title: "Sample Manager",
			}})
			h.app.pluginCommands = []pluginservice.ToolCommand{{
				PluginID: pluginID, ID: "open-manager", Title: "AI Management (Sample Plugin)", WindowID: appWindowID, Placements: []string{"commandPalette", "menu"},
			}}
			h.chromeAction(core.SetChromeOpen(pluginItemPrefix+toolID, true))
			if err := session.Screenshot(filepath.Join(out, "plugin-stripe-icon-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
			h.openGearMenu()
			if err := session.Screenshot(filepath.Join(out, "plugin-gear-menu-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
