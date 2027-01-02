//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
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
		{"language-servers-help", "light", i18n.Chinese, nil},
		{"language-servers-workspace", "dark", i18n.English, func(l *languageServersState) { l.optionsTab = "workspace" }},
		{"language-servers-dark", "dark", i18n.Chinese, nil},
		{"language-servers-light", "light", i18n.English, nil},
		{"language-servers-light-zh", "light", i18n.Chinese, nil},
		{"language-servers-narrow", "dark", i18n.English, nil},
		{"language-servers-alternatives", "light", i18n.Chinese, nil},
		{"language-servers-alternatives-narrow", "dark", i18n.English, nil},
		{"language-servers-file-dark", "dark", i18n.Chinese, func(l *languageServersState) { l.tab = serverTabFile }},
		{"language-servers-file-light", "light", i18n.Chinese, func(l *languageServersState) { l.tab = serverTabFile }},
		{"language-servers-script-dark", "dark", i18n.Chinese, func(l *languageServersState) { l.tab, l.script = serverTabFile, "scripts/tune.py" }},
		{"language-servers-compatible", "light", i18n.Chinese, func(l *languageServersState) { l.show("zig") }},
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
			source.files.Languages = ServerLanguages(syntax.NewRegistry(), map[string]string{"zig": "Zig"})
			source.files.Optional = map[string]bool{"zig": true}
			source.files.ProjectLanguages = map[string]bool{"python": true}
			if look.name == "language-servers-compatible" {
				source.files.ProjectLanguages = map[string]bool{"zig": true}
			}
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
			listing.Availability.Version = "0.1.0"
			listing.Versions[0].Version = "0.1.0"
			w := newWindow(NewController(Options{
				ServerReleases: func(context.Context) (marketplace.ServerCatalog, error) {
					server := marketplace.ServerOffer{ID: "typescript", Name: "TypeScript Native", Releases: []marketplace.ServerRelease{{Version: "7.1.2"}, {Version: "7.0.2"}}}
					server.Plugin.ID, server.Plugin.Version, server.Plugin.ServerVersion = listing.ID, "0.1.0", "7.1.1-rc"
					return marketplace.ServerCatalog{
						"typescript": {server,
							{ID: "vtsls", Name: "vtsls", Requires: "Node.js 18+ · npm", Releases: []marketplace.ServerRelease{{Version: "0.3.0"}}},
							{ID: "tsls", Name: "TypeScript Language Server", Requires: "Node.js 22.22.2+ · npm", Releases: []marketplace.ServerRelease{{Version: "6.1.0"}}},
							{ID: "deno", Name: "Deno LSP", Releases: []marketplace.ServerRelease{{Version: "2.9.10"}}},
						},
						"python": {
							{ID: "pyrefly", Name: "Pyrefly", Releases: []marketplace.ServerRelease{{Version: "1.5.3"}}},
							{ID: "ty", Name: "ty", Releases: []marketplace.ServerRelease{{Version: "1.5.0"}}},
							{ID: "basedpyright", Name: "basedpyright", Requires: "Node.js · npm", Releases: []marketplace.ServerRelease{{Version: "1.40.3"}}},
							{ID: "pyright", Name: "Pyright", Requires: "Node.js · npm", Releases: []marketplace.ServerRelease{{Version: "1.1.414"}}},
							{ID: "jedi", Name: "Jedi Language Server", Requires: "Python 3.10+ · venv · pip", Releases: []marketplace.ServerRelease{{Version: "0.47.0"}}},
							{ID: "pylsp", Name: "Python LSP Server (pylsp)", Requires: "Python 3.9+ · venv · pip", Releases: []marketplace.ServerRelease{{Version: "1.15.0"}}},
							{ID: "ruff", Name: "Ruff", Focus: "lint-format", Releases: []marketplace.ServerRelease{{Version: "0.17.8"}}},
						},
						"zig": {{ID: "zls", Name: "ZLS", Probe: []string{"zig", "version"}, ToolVersion: "0.16.0", Requires: "Zig", Releases: []marketplace.ServerRelease{{Version: "0.17.1", Compatible: "0.17"}, {Version: "0.16.1", Compatible: "0.16"}}}},
					}, nil
				},
				DownloadServer: func(context.Context, marketplace.ServerRelease, func(commandinstall.Progress)) (string, error) {
					return "", context.Canceled
				},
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
			if look.name == "language-servers-narrow" || look.name == "language-servers-alternatives-narrow" {
				config.Width, config.Height = windowMinWidth, windowMinHeight
			}
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			l := w.languageServers
			d.until("the language servers", func() bool { return l.viewed && l.downloads.upstream.status == marketReady })
			l.show("python")
			l.showLayer(core.ServerLayerProject)
			d.until("the project's choice", func() bool { return l.rows["python"].Script != nil && len(l.stale) == 0 })
			if look.prepare != nil {
				look.prepare(l)
				d.until("the prepared page", func() bool {
					switch look.name {
					case "language-servers-compatible", "language-servers-download-light", "language-servers-progress-light":
						return l.downloads.status == marketReady && l.downloads.upstream.status == marketReady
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
					return serverJSONColored(d, `"indexing": true`)
				})
			case "language-servers-alternatives", "language-servers-alternatives-narrow":
				d.click(i18n.Shared(look.language, "desktop.languageServers.more"))
				d.until("available alternatives", func() bool { return l.downloads.status == marketReady && d.text("Pyrefly") })
				settleVisualTransitions(t, d)
			case "language-servers-help":
				d.until("highlighted options", func() bool { return serverJSONColored(d, `"indexing": true`) })
				d.showServerHelp(look.language)
				settleVisualTransitions(t, d)
			case "language-servers-workspace":
				d.until("highlighted workspace configuration", func() bool { return serverJSONColored(d, `"python": {`) })
			case "language-servers-file-light", "language-servers-file-dark":
				d.until("highlighted JSON", func() bool { return serverJSONColored(d, `"server": "basedpyright"`) })
			}
			if look.name == "language-servers-progress-light" {
				download := i18n.Shared(look.language, "native.download")
				d.click(i18n.Shared(look.language, "desktop.languageServers.installPlugin"))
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
