//go:build vivahead && lithevisual

package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVisualThemeReload(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session, shot := ellipsisVisual(t, &testKernel{Client: core.NewClient()}, look.theme, look.language, "theme")
			root := filepath.Join(t.TempDir(), "Theme Studio")
			if err := os.MkdirAll(root, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "palette.json")
			theme := map[string]string{"dark": "midnight", "light": "mist"}[look.theme]
			definition := "{\n  \"version\": 1,\n  \"id\": \"palette\",\n  \"name\": \"Studio\",\n  \"type\": \"" + look.theme + "\",\n  \"extends\": \"" + theme + "\",\n  \"colors\": {\n    \"ui.primary\": \"#7765CF\"\n  }\n}\n"
			if err := os.WriteFile(path, []byte(definition), 0600); err != nil {
				t.Fatal(err)
			}
			h.open(root)
			h.app.openFile(h.app.project, path)
			h.settleChain()
			if runtime.GOOS != "windows" {
				// The harness owns the PTY and stops the shell on teardown.
				term := busyTerminal(t, h, "printf 'ANSI palette\\n\\033[32m  mist\\033[0m   \\033[34m  midnight\\033[0m\\n$ '; read line")
				h.await("colored terminal output", func() bool { return strings.Contains(term.view.RetainedText(4096), "midnight") })
				if !h.app.chrome.isOpen(catalogIndex[itemTerminal]) {
					h.app.reduceChrome(core.SetChromeOpen(itemTerminal, true))
				}
				h.app.focusTerminal(term.id)
				h.settleChain()
			}
			h.await("initial palette", func() bool { return h.app.themes.rendered != nil })
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			shot("before")
			h.app.editTheme(appearance.Edit{Command: core.ThemeCommand{Operation: "set", Slot: look.theme, ID: theme}}, "")
			h.await("preview project theme", func() bool { return h.app.themes.rendered.Slot.ID == theme })
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			shot("after")

			// Keep the open document and the terminal on screen. A user
			// theme then changes just a few IDs without changing the mode.
			if err := os.MkdirAll(filepath.Join(h.store.Dir(), "themes"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := h.store.WriteFile("themes/palette.json", []byte(definition)); err != nil {
				t.Fatal(err)
			}
			h.await("discovered a locally created palette", func() bool {
				for _, choice := range h.app.themes.published.Load().Catalog.Choices {
					if choice.ID == "custom:palette" {
						return true
					}
				}
				return false
			})
			h.app.editTheme(appearance.Edit{Command: core.ThemeCommand{Operation: "set", Slot: look.theme, ID: "custom:palette"}}, "")
			h.await("selected Studio", func() bool { return h.app.themes.rendered.Slot.ID == "custom:palette" })
			ink := map[string]string{"dark": "#FFD083", "light": "#922466"}[look.theme]
			patch := fmt.Sprintf(`{"[custom:palette]":{"terminal.ansi4":"%s","syntax.string":"%s"}}`, ink, ink)
			if err := h.store.WriteFile("theme.overrides.json", []byte(patch)); err != nil {
				t.Fatal(err)
			}
			h.await("same-mode syntax and terminal reload", func() bool {
				slot := h.app.themes.rendered.Slot
				return slot.Colors["syntax.string"] == ink && slot.Colors["terminal.ansi4"] == ink
			})
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			shot("override")

			image, _ := writeBackgroundPNG(t, t.TempDir(), "gradient.png", 256, 256)
			h.chooseBackground(image)
			h.await("workbench wallpaper", h.app.backdropShown)
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			shot("wallpaper")
			background := map[string]string{"light": "#FFF3DB", "dark": "#281A30"}[look.theme]
			h.app.editTheme(appearance.Edit{Command: core.ThemeCommand{
				Operation: "override", Slot: look.theme, Key: "editor.background", Value: background,
			}}, "")
			h.await("saved background above the wallpaper", func() bool {
				s := h.app.themes.rendered
				return s != nil && s.Slot.Colors["editor.background"] == background &&
					h.app.editorLook().Background == s.Color("editor.background", h.app.colors.Editor)
			})
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			shot("wallpaper-picker")
		})
	}
}
