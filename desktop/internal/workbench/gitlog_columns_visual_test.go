//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestVisualGitLogColumns(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out != "" {
		if err := os.MkdirAll(out, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, language := range []string{"en", "zh-Hans"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(language+"-"+theme, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				const wide, narrow, height = 1800, 900, 760
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: gitKernel{core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = wide, height
					var err error
					session, err = headless.Open(config, nil, headless.Options{Scale: 1})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				dir := newTestRepository(t)
				gitRun(t, dir, "commit", "-am", "Update workspace layout", "--author=Alexandra Thompson <alex@example.com>")
				h.openLog(t, dir)
				capture := func(scene string) {
					if out != "" {
						if err := session.Screenshot(filepath.Join(out, language+"-"+theme+"-"+scene+".png")); err != nil {
							t.Fatal(err)
						}
					}
				}
				resize := func(width int) {
					if err := session.Resize(width, height); err != nil {
						t.Fatal(err)
					}
					h.settle()
				}
				author := i18n.Shared(h.app.language(), "desktop.git.graph.resizeAuthorColumn")
				date := i18n.Shared(h.app.language(), "desktop.git.graph.resizeDateColumn")
				drag := func(label string, dx float32) {
					from := center(h.pageHit(label).Bounds)
					h.drag(from, gfx.Point{X: from.X + dx, Y: from.Y})
					h.settle()
				}
				drag(author, -300)
				drag(date, -160)
				c := &h.app.logView.columns
				aw, dw := c.author, c.date
				if aw != logAuthorWidth+300 || dw <= 160 {
					t.Fatalf("dragged widths %v, %v", aw, dw)
				}
				capture("wide")
				resize(narrow)
				capture("narrow")
				if c.authorGrip.shown+c.dateGrip.shown+2*logDatePad+logSubjectKeep > c.rowWidth {
					t.Errorf("author %v and date %v overflow row %v", c.authorGrip.shown, c.dateGrip.shown, c.rowWidth)
				}
				resize(wide)
				capture("restored")
				if c.authorGrip.shown != aw || c.dateGrip.shown != dw || c.author != aw || c.date != dw {
					t.Fatalf("restored widths %v, %v, want %v, %v", c.authorGrip.shown, c.dateGrip.shown, aw, dw)
				}
				resize(narrow)
				for _, label := range []string{author, date} {
					x := center(h.pageHit(label).Bounds).X
					drag(label, 16)
					if got := center(h.pageHit(label).Bounds).X; got != x+16 {
						t.Errorf("%s moved from %v to %v, want %v", label, x, got, x+16)
					}
				}
				capture("redrag")
			})
		}
	}
}
