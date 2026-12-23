//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualTerminalWordWrapAndFind captures the terminal top-right word-wrap
// button, the bottom horizontal scrollbar with wrap off, and the find bar
// options across dark/light themes and zh-Hans/en-US languages. Set
// LITHE_VISUAL_OUTPUT_DIR to run.
func TestVisualTerminalWordWrapAndFind(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("abcdefghij ", 16)
	for _, theme := range []string{"dark", "light"} {
		for _, language := range []string{"zh-Hans", "en-US"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1100, 680
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(t.TempDir())
				script := "printf '$ echo hello world\\nhello world\\n$ " + long + "\\n" + long + "\\n$ '; read line"
				term := busyTerminal(t, h, script)
				h.await("terminal output", func() bool {
					return strings.Contains(term.view.RetainedText(4096), "hello world")
				})
				if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
					h.app.reduceChrome(core.SetChromeOpen(itemTerminal, true))
				}
				h.app.focusTerminal(term.id)
				h.settleChain()
				awaitDocumentState(t, h, func() bool { return term.view.Owns(h.driver.Snapshot().Focused) })

				suffix := theme + "-" + language + ".png"
				if err := session.Screenshot(filepath.Join(out, "terminal-wrap-on-"+suffix)); err != nil {
					t.Fatal(err)
				}

				label := h.shared("desktop.settings.terminal.wordWrap")
				h.clickNamed(label)
				h.await("word wrap off", func() bool { return h.app.settings.TerminalBehavior.DisableWordWrap })
				h.app.focusTerminal(term.id)
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "terminal-wrap-off-"+suffix)); err != nil {
					t.Fatal(err)
				}

				term.find.show("hello")
				h.settleChain()
				h.settle()
				if err := session.Screenshot(filepath.Join(out, "terminal-find-"+suffix)); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// TestVisualTerminalPluginChoice captures the new-terminal menu and the tabs with two terminal
// plugins enabled.
func TestVisualTerminalPluginChoice(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"dark", "light"} {
		for _, language := range []string{"zh-Hans", "en-US"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1100, 680
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				a := h.app
				a.listShells = func() []localshell.Choice {
					return []localshell.Choice{{Name: "zsh", Path: "/bin/zsh"}, {Name: "bash", Path: "/bin/bash"}}
				}
				first := core.TerminalProviderPreference{PluginID: "org.example.first", ProviderID: "org.example.first.main"}
				second := core.TerminalProviderPreference{PluginID: "org.example.second", ProviderID: "org.example.second.main"}
				pack := t.TempDir()
				if err := os.WriteFile(filepath.Join(pack, "icon.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path fill="#d9622b" d="M8 1l7 13H1z"/></svg>`), 0o600); err != nil {
					t.Fatal(err)
				}
				icon := pluginicons.Declaration{Path: "icon.svg", Mode: pluginicons.ModeOriginal}
				if err := a.pluginIcons.Read(first.PluginID, pack, icon); err != nil {
					t.Fatal(err)
				}
				a.terminalPlugins.set(a.terminalPlugins.ticket(), []pluginservice.TerminalProviderInfo{
					{PluginID: first.PluginID, ProviderID: first.ProviderID, Title: "Aurora", Icon: icon},
					{PluginID: second.PluginID, ProviderID: second.ProviderID, Title: "Borealis"},
				}, nil)
				a.settings.TerminalProvider = &first
				h.open(t.TempDir())
				a.newTerminal(a.project, "")
				if !a.chrome.isOpen(catalogIndex[itemTerminal]) {
					a.reduceChrome(core.SetChromeOpen(itemTerminal, true))
				}
				list := a.project.terms.list
				list[0].using, list[len(list)-1].using = &first, &second
				a.invalidator.Invalidate()
				h.settleUntil("tabs name their plugins", func() bool { return h.shows(a.terminalTabTitle(list[1])) })
				h.clickNamed(a.text.Terminal.ShellMenu)
				h.settleUntil("menu", func() bool { return h.shows("zsh") && h.shows("Borealis") })
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "terminal-plugins-"+theme+"-"+language+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
