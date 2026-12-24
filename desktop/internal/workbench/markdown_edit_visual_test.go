//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestVisualMarkdownEditing(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"dark", "light"} {
		for _, language := range []string{"en-US", "zh-Hans"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, MarkdownToolbar: true, MarkdownNativePreview: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1180, 688
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				capture := func(scene string) {
					h.settle()
					if err := session.Screenshot(filepath.Join(out, scene+"-"+theme+"-"+language+".png")); err != nil {
						t.Fatal(err)
					}
				}
				const intro = "# Field notes\n\n## Spring walk\n\n"
				const subject = "Wild cherry"
				d := openMarkdown(t, h, intro+subject+" blossoms open in early April.\n\n")
				h.click(center(editorRect(h, d)))
				d.view.SetSelection(len(intro), len(intro+subject))
				h.settle()
				h.await("floating bar", func() bool { return controlShown(h, i18n.Shared(h.app.language(), "desktop.markdown.format")) })
				capture("selection")
				end := d.view.TextSnapshot().Len()
				d.view.SetSelection(end, end)
				h.typeText("/")
				h.await("slash choices", func() bool { return controlShown(h, i18n.Shared(h.app.language(), "desktop.markdown.table")) })
				if s := h.app.markdownEditing; s == nil || s.hovered != "" || s.selected != "" {
					t.Fatal("opening the menu picked an item without pointer movement")
				}
				capture("slash")
				for _, id := range []string{"table", "code", "quote"} {
					at := center(h.hitLabeled(h.app.markdownActionLabel(id)))
					if err := h.driver.Move(at.X, at.Y); err != nil {
						t.Fatal(err)
					}
					h.await("preview "+id, func() bool {
						return h.app.markdownEditing != nil && h.app.markdownEditing.hovered == id &&
							controlShown(h, i18n.Shared(h.app.language(), "desktop.markdown.insertPreview"))
					})
					capture("slash-" + id)
				}
				if d.view.TextSnapshot().Len() != end+1 {
					t.Fatal("preview changed the source")
				}
				h.key(gfx.KeyUp)
				if s := h.app.markdownEditing; s == nil || s.selected != "code" {
					t.Fatal("arrow key did not move from the hovered quote to code")
				}
				h.key(gfx.KeyEnter)
				if !strings.HasSuffix(d.view.TextSnapshot().String(), "```\n\n```") {
					t.Fatal("confirmed block did not match the keyboard preview")
				}
				if !d.view.Undo() {
					t.Fatal("could not undo the code block")
				}
				h.key(gfx.KeyBackspace)
				h.typeText("/")
				h.await("reopened menu", func() bool { return controlShown(h, h.app.markdownActionLabel("table")) })
				for _, id := range []string{"taskList", "orderedList", "bulletList", "divider"} {
					h.key(gfx.KeyUp)
					h.await("scroll to "+id, func() bool {
						s := h.app.markdownEditing
						return s != nil && s.selected == id && controlShown(h, h.app.markdownActionLabel(id))
					})
					capture("slash-" + id)
				}
				h.key(gfx.KeyDown)
				h.key(gfx.KeyEnter)
				if !strings.HasSuffix(d.view.TextSnapshot().String(), "\n- ") {
					t.Fatal("confirmed list did not match the keyboard preview")
				}
			})
		}
	}
}
