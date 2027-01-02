//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/headless"
)

// TestVisualLanguageServersPage renders the Language Servers page over real files and the real
// Core: the choices, a script with its editor, the form of a new server and an invalid text. Opt
// in with -tags 'vivahead lithevisual' and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualLanguageServersPage(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the Language Servers page")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	const document = `{
  "server": "basedpyright",
  "servers": {
    "basedpyright": {
      "command": "basedpyright-langserver",
      "arguments": ["--stdio"],
      "initializationOptions": {
        "indexing": true
      },
      "workspaceConfiguration": {
        "python": {
          "analysis": {
            "extraPaths": ["src", "示例"],
            "userFileIndexingLimit": 2000,
            "typeCheckingMode": "standard"
          }
        }
      },
      "script": {
        "path": "scripts/tune.py",
        "command": ["python3"]
      }
    }
  }
}
`
	for _, look := range []struct {
		name, theme string
		language    i18n.Language
		prepare     func(*languageServersState)
	}{
		{"language-servers-dark", "dark", i18n.Chinese, nil},
		{"language-servers-light", "light", i18n.English, nil},
		{"language-servers-light-zh", "light", i18n.Chinese, nil},
		{"language-servers-narrow", "dark", i18n.English, nil},
		{"language-servers-file-dark", "dark", i18n.Chinese, func(l *languageServersState) { l.tab = serverTabFile }},
		{"language-servers-file-light", "light", i18n.Chinese, func(l *languageServersState) { l.tab = serverTabFile }},
		{"language-servers-script-dark", "dark", i18n.Chinese, func(l *languageServersState) { l.tab, l.script = serverTabFile, "scripts/tune.py" }},
		{"language-servers-download-light", "light", i18n.Chinese, func(l *languageServersState) { l.show("typescript") }},
		{"language-servers-progress-light", "light", i18n.Chinese, func(l *languageServersState) { l.show("typescript") }},
		{"language-servers-install-dark", "dark", i18n.Chinese, func(l *languageServersState) { l.show("go") }},
		{"language-servers-add-dark", "dark", i18n.Chinese, func(l *languageServersState) {
			l.show("typescript")
			l.add.open = true
		}},
		{"language-servers-problem-dark", "dark", i18n.Chinese, func(l *languageServersState) {
			l.tab = serverTabFile
			l.shown().field.SetText("{\n  \"sever\": \"basedpyright\"\n}\n")
			l.preview("python")
		}},
	} {
		t.Run(look.name, func(t *testing.T) {
			source := newServerSource(t)
			source.files.Languages = ServerLanguages(syntax.NewRegistry(), map[string]string{})
			source.candidates = map[string]string{"python": "Pyrefly", "go": "gopls", "rust": "rust-analyzer", "java": "Java Language Server"}
			for path, text := range map[string]string{
				source.path(core.ServerLayerProject, "python.json"):     document,
				source.path(core.ServerLayerProject, "scripts/tune.py"): "import json, sys\n\nstart = json.load(sys.stdin)\nprint(json.dumps({\"workspaceConfiguration\": {\"root\": start[\"workspace\"]}}))\n",
			} {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			listing := serverListing("dev.example.typescript", "TypeScript & JavaScript")
			listing.Description = "Language support for TypeScript and JavaScript."
			listing.LocalizedDescriptions = map[string]string{"zh-Hans": "为 TypeScript 和 JavaScript 提供补全、跳转和诊断。"}
			listing.Availability.Version = "0.1.0"
			listing.Versions[0].Version = "0.1.0"
			w := newWindow(NewController(Options{
				Marketplace: func(context.Context) (marketplace.Snapshot, error) {
					return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{listing}}}, nil
				},
				InstallPlugin: func(_ core.MarketplacePlugin, feedback PluginInstallFeedback) {
					feedback.Progress(marketplace.ArchiveProgress{Received: 24 << 20, Total: 64 << 20})
				},
				CommandInstalls: visualServerCommands{newFakeCommandInstaller()},
				Text:            func() *i18n.Messages { return i18n.For(look.language) }, Language: func() i18n.Language { return look.language },
				SystemLanguage: look.language, SystemDark: func() bool { return look.theme == "dark" }, LanguageServers: source,
			}), Values{Theme: look.theme, Language: look.language.Code()})
			w.sess.page = pageLanguageServers
			w.sess.open[pageLanguages] = true
			config := w.config()
			config.Width, config.Height = 1280, 960
			if look.name == "language-servers-narrow" {
				config.Width, config.Height = windowMinWidth, windowMinHeight
			}
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			l := w.languageServers
			d.until("the language servers", func() bool { return l.viewed })
			l.show("python")
			l.showLayer(core.ServerLayerProject)
			d.until("the project's choice", func() bool { return l.rows["python"].Script != nil && len(l.stale) == 0 })
			if look.prepare != nil {
				look.prepare(l)
				d.until("the prepared page", func() bool {
					switch look.name {
					case "language-servers-download-light", "language-servers-progress-light":
						return l.downloads.status == marketReady
					case "language-servers-install-dark":
						return len(w.commands.results["dev.example.go"].missing) != 0
					case "language-servers-problem-dark":
						return len(l.rows["python"].Problems) == 1
					}
					return true
				})
			}
			d.pump()
			switch look.name {
			case "language-servers-light-zh", "language-servers-light", "language-servers-dark":
				d.until("highlighted form", func() bool {
					return serverJSONColored(d, `"indexing": true`) && serverJSONColored(d, `"python": {`)
				})
			case "language-servers-file-light", "language-servers-file-dark":
				d.until("highlighted JSON", func() bool { return serverJSONColored(d, `"server": "basedpyright"`) })
			}
			if look.name == "language-servers-progress-light" {
				download := i18n.Shared(look.language, "native.download")
				d.click(download)
				d.until("download confirmation", func() bool { return d.text(i18n.Shared(look.language, "desktop.marketplace.downloadTitle")) })
				d.click(download)
				progress := i18n.SharedFormat(look.language, "desktop.marketplace.downloadProgress", map[string]string{"received": "24.0", "total": "64.0"})
				d.until("download progress", func() bool { return d.text(progress) })
				settleVisualTransitions(t, d)
			}
			if err := session.Screenshot(filepath.Join(out, look.name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type visualServerCommands struct{ *fakeCommandInstaller }

func (visualServerCommands) Missing(_ context.Context, pluginID string) ([]MissingCommand, error) {
	if pluginID != "dev.example.go" {
		return nil, nil
	}
	return []MissingCommand{{Kind: CapabilityLanguageServer, ID: "go", Commands: []string{"gopls"}, Installer: "gopls"}}, nil
}
