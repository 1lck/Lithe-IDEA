//go:build vivahead && lithevisual

package aiwindow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// librarySceneTest is one state of the Library page the visual capture saves: the page's tab, what
// sets the model up once it has read the library, and, when it is not nil, what the pointer does
// before the shot.
type librarySceneTest struct {
	id    string
	tab   libraryTab
	setUp func(m *Model)
	point func(t *testing.T, session *headless.Session, language i18n.Language, w *window)
}

// librarySceneTests are the states of the Library page that show the item rows, the add-server
// dialog, the items found in agents and the batch bar, over a library of three agents.
func librarySceneTests() []librarySceneTest {
	return []librarySceneTest{
		{id: "servers", tab: libraryServers},
		{id: "servers-hover", tab: libraryServers, point: func(t *testing.T, session *headless.Session, language i18n.Language, w *window) {
			// The pointer rests on the stack of the first server's switches, which fans out.
			tip := i18n.SharedFormat(language, "desktop.aiWindow.library.chip.on", map[string]string{"agent": "Alpha Agent"})
			hit, ok := session.Hit(tip)
			if !ok {
				t.Fatalf("no switch named %q", tip)
			}
			if err := session.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
		}},
		// Check All once every server was checked, and while one of the last two is.
		{id: "servers-checked-all", tab: libraryServers, setUp: func(m *Model) {
			withServersToCheck(m)
			m.wait()
			m.checkAllServers()
		}},
		{id: "servers-checking-all", tab: libraryServers, setUp: func(m *Model) {
			withServersToCheck(m)
			m.wait()
			m.checkAllServers()
			m.wait()
			m.library.checkingAll, m.library.checks["notes"].running = true, true
			delete(m.library.checks, "files")
		}},
		{id: "server-dialog", tab: libraryServers, setUp: func(m *Model) {
			m.openServer("")
			d := &m.library.server
			d.name, d.command, d.args = "memory", "memory-mcp", "--store\n~/work/.memory"
			d.give = map[string]bool{alphaKey: true, gammaKey: true}
		}},
		{id: "servers-fields", tab: libraryServers, setUp: func(m *Model) {
			addServerFields(m.opts.Source.(*fakeSource))
			m.refresh()
		}},
		{id: "server-fields-dialog", tab: libraryServers, setUp: func(m *Model) {
			addServerFields(m.opts.Source.(*fakeSource))
			m.refresh()
			m.wait()
			m.openServer("docs-search")
			d := &m.library.server
			d.environment = append(d.environment, variableDraft{name: "DOCS_REGION", value: "eu-west"})
			d.callTimeout = "60"
		}},
		{id: "server-fields-dialog-end", tab: libraryServers, setUp: func(m *Model) {
			addServerFields(m.opts.Source.(*fakeSource))
			m.refresh()
			m.wait()
			m.openServer("docs-search")
		}, point: func(t *testing.T, session *headless.Session, language i18n.Language, w *window) {
			// The wheel over the dialog's fields brings the note, the tools and the timeouts into view.
			for range 4 {
				if err := session.Scroll(gfx.ScrollEvent{X: windowWidth / 2, Y: windowHeight / 2, DeltaY: 200}); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{id: "server-paste", tab: libraryServers, setUp: func(m *Model) {
			m.openServer("")
			d := &m.library.server
			d.showPaste(true)
			d.pasted = visualPastedText
		}},
		{id: "server-paste-found", tab: libraryServers, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			token := "example-token"
			source.parsed = agents.ParsedServers{
				Servers: []agents.LibraryServer{
					{Name: "memory", Transport: "stdio", Command: "npx", Args: []string{"-y", "@example/memory-mcp"},
						Environment: []agents.ServerVariable{{Name: "MEMORY_DIR", Value: &token}}},
					{Name: "wiki", Transport: "http", URL: "https://wiki.example.test/mcp",
						Headers: []agents.ServerVariable{{Name: "Authorization", Value: &token}}},
					{Name: "docs-search", Transport: "stdio", Command: "docs"},
				},
				Problems: []agents.ParseProblem{{Reason: "noCommandOrUrl", Path: "/mcpServers/broken"}},
			}
			m.openServer("")
			d := &m.library.server
			d.showPaste(true)
			d.pasted = visualPastedText
			m.readPasted()
			m.wait()
			d.give = map[string]bool{alphaKey: true}
		}, point: func(t *testing.T, session *headless.Session, language i18n.Language, w *window) {
			// The wheel over the dialog brings the servers read into view under the text.
			for range 2 {
				if err := session.Scroll(gfx.ScrollEvent{X: windowWidth / 2, Y: windowHeight / 2, DeltaY: 200}); err != nil {
					t.Fatal(err)
				}
				if err := session.Frame(); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{id: "server-paste-filled", tab: libraryServers, setUp: func(m *Model) {
			source := m.opts.Source.(*fakeSource)
			token := "example-token"
			source.parsed = agents.ParsedServers{Servers: []agents.LibraryServer{{
				Name: "memory", Transport: "stdio", Command: "npx", Args: []string{"-y", "@example/memory-mcp"},
				Environment: []agents.ServerVariable{{Name: "MEMORY_DIR", Value: &token}},
			}}}
			m.openServer("")
			d := &m.library.server
			d.showPaste(true)
			d.pasted = visualPastedText
			m.readPasted()
			m.wait()
		}},
		{id: "servers-found", tab: libraryServers, setUp: func(m *Model) {
			m.library.foundOpen[libraryServers] = true
			m.library.foundDetail[foundDetailKey(libraryServers, "browser")] = true
		}},
		{id: "servers-picked", tab: libraryServers, setUp: func(m *Model) {
			m.library.setPicked(libraryServers, "docs-search", true)
			m.library.setPicked(libraryServers, "web-fetch", true)
		}},
		{id: "servers-found-picked", tab: libraryServers, setUp: func(m *Model) {
			m.library.foundOpen[libraryServers] = true
			m.library.setFoundPicked(libraryServers, "files", true)
			m.library.setFoundPicked(libraryServers, "notes", true)
		}},
		{id: "servers-scope", tab: libraryServers, setUp: func(m *Model) {
			m.library.setPicked(libraryServers, "docs-search", true)
			m.library.setPicked(libraryServers, "web-fetch", true)
		}, point: func(t *testing.T, session *headless.Session, language i18n.Language, w *window) {
			// The batch bar's menu of agents is open over the rows.
			w.controls.menu = menuLibraryScope
		}},
		{id: "skills", tab: librarySkills},
		{id: "hooks", tab: libraryHooks},
		{id: "hooks-portable", tab: libraryHooks, setUp: func(m *Model) {
			addPortableHook(m.opts.Source.(*fakeSource))
			m.refresh()
		}},
		{id: "hook-dialog", tab: libraryHooks, setUp: func(m *Model) {
			m.openHook("")
			d := &m.library.hook
			d.name, d.description = "Format edits", "Formats each file an edit writes"
			d.event, d.matcher, d.command, d.timeout = "after-tool", "edit", "make fmt", "30"
		}},
	}
}

// TestVisualLibrary renders the Library page's item rows and what goes with them over the synthetic
// data of three agents, in both palettes and both languages. Opt in with -tags 'vivahead lithevisual'
// and LITHE_VISUAL_OUTPUT_DIR.
func TestVisualLibrary(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture the Library page")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []i18n.Language{i18n.Chinese, i18n.English} {
		for _, theme := range []string{"dark", "light"} {
			for _, scene := range librarySceneTests() {
				t.Run(scene.id+"-"+theme+"-"+language.Code(), func(t *testing.T) {
					w, log := openScenario(t, language, theme == "dark", PageLibrary)
					withThreeAgents(w.model)
					w.model.showLibraryTab(scene.tab)
					session, err := headless.Open(w.config(), nil, headless.Options{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(session.Close)
					settle(t, w.model)
					if scene.setUp != nil {
						scene.setUp(w.model)
						settle(t, w.model)
					}
					if err := session.Frame(); err != nil {
						t.Fatal(err)
					}
					if scene.point != nil {
						scene.point(t, session, language, w)
						if err := session.Frame(); err != nil {
							t.Fatal(err)
						}
					}
					if err := session.Rest(); err != nil {
						t.Fatal(err)
					}
					if len(log.failures) != 0 {
						t.Fatalf("calls failed: %v", log.failures)
					}
					name := scene.id + "-" + theme + "-" + language.Code() + ".png"
					if err := session.Screenshot(filepath.Join(out, name)); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

var _ = agents.ItemOn

// visualPastedText is a configuration as a user copies it from an agent's settings.
const visualPastedText = `{
  "mcpServers": {
    "memory": {
      "command": "npx",
      "args": ["-y", "@example/memory-mcp"],
      "env": { "MEMORY_DIR": "~/work/.memory" }
    },
    "wiki": {
      "url": "https://wiki.example.test/mcp",
      "headers": { "Authorization": "Bearer example-token" }
    }
  }
}`
