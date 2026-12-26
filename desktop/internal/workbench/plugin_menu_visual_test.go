//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualPluginGearMenuAndStripeIcon captures the settings gear menu with a plugin-contributed
// menu command (localized via l10n/zh-Hans.json in Chinese) and a right-stripe plugin tool window
// using a stroked template SVG icon.
func TestVisualPluginGearMenuAndStripeIcon(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const (
		pluginID    = "dev.lithe.test.menu-visual"
		toolID      = pluginID + ".panel"
		appWindowID = pluginID + ".manager"
		openCmdID   = pluginID + ".open"
	)
	botSVG := `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 8V4H8"/><rect width="16" height="12" x="4" y="8" rx="2"/><path d="M2 14h2"/><path d="M20 14h2"/><path d="M15 13v2"/><path d="M9 13v2"/></svg>`
	manifest := `{
  "schemaVersion": 0,
  "id": "` + pluginID + `",
  "displayName": "Sample Plugin",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": { "ui": 0, "backend": 0 },
  "vendor": { "id": "dev.lithe", "displayName": "Lithe", "signatureRequirement": "publisherPackage" },
  "permissions": ["ui.contribute", "backend.launch"],
  "activationEvents": ["onView:` + toolID + `", "onView:` + appWindowID + `", "onCommand:` + openCmdID + `"],
  "ui": {
    "toolWindows": [{
      "id": "` + toolID + `",
      "title": "Agents (Sample Plugin)",
      "placement": "right",
      "icon": { "path": "icons/sample-bot.svg", "mode": "template" },
      "text": "Sample plugin tool window"
    }],
    "windows": [{
      "id": "` + appWindowID + `",
      "title": "AI Management",
      "processView": { "function": "window.open", "protocol": 1 }
    }],
    "commands": [{
      "id": "` + openCmdID + `",
      "title": "AI Management (Sample Plugin)",
      "windowID": "` + appWindowID + `",
      "placements": ["commandPalette", "menu"]
    }]
  },
  "backend": { "launch": { "kind": "packaged", "path": "bin/backend" } }
}`
	zhL10n := `{
  "ui": {
    "toolWindows": { "` + toolID + `": { "title": "Agents（示例插件）" } },
    "windows": { "` + appWindowID + `": { "title": "AI 管理" } },
    "commands": { "` + openCmdID + `": { "title": "AI 管理（示例插件）" } }
  }
}`
	for _, look := range []struct{ theme, language string }{
		{"light", "zh-Hans"}, {"dark", "zh-Hans"}, {"light", "en"}, {"dark", "en"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			prefDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(prefDir, settingsFile), []byte(`{"theme":"`+look.theme+`"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			pluginRoot := t.TempDir()
			installed := filepath.Join(pluginRoot, pluginID, "1.0.0")
			for _, sub := range []string{"icons", "l10n"} {
				if err := os.MkdirAll(filepath.Join(installed, sub), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for rel, body := range map[string]string{
				"plugin.json":          manifest,
				"icons/sample-bot.svg": botSVG,
				"l10n/zh-Hans.json":    zhL10n,
			} {
				if err := os.WriteFile(filepath.Join(installed, filepath.FromSlash(rel)), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			preferences := store.At(prefDir)
			if err := pluginstate.New(preferences).SetEnabled(pluginID, true); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:       &testKernel{Client: core.NewClient()},
				PluginKernel: &testKernel{Client: core.NewClient()},
				PluginRoot:   pluginRoot,
				Store:        preferences,
				Languages:    []string{look.language},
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
			h.app.reloadPluginLanguages()
			h.settle()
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
