//go:build vivahead && lithevisual

package workbench

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestDiffTabVisualContextMenuAndFind(t *testing.T) {
	outDir := os.Getenv("LITHE_DIFF_VISUAL_DIR")
	if outDir == "" {
		outDir = t.TempDir()
	} else if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, theme, language string
	}{
		{"dark-en", "dark", "en-US"},
		{"dark-zh-Hans", "dark", "zh-Hans"},
		{"light-en", "light", "en-US"},
		{"light-zh-Hans", "light", "zh-Hans"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newTestRepository(t)
			base := newGitJavaLongFile(30)
			base[14] = "    TargetItem oldField = null;"
			if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(base, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, dir, "add", "Main.java")
			gitRun(t, dir, "commit", "-m", "initial")

			work := append([]string(nil), base...)
			work[14] = "    TargetItem activeField = null;"
			if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(work, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			var session *headless.Session
			kernel := &gitSemanticTestKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": tc.theme}); err != nil {
				t.Fatal(err)
			}
			h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{tc.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			service, err := pluginservice.Open(kernel, h.store, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			h.app.plugins = service

			p := h.openCommit(dir)
			d := openDiffTab(t, h, p, "Main.java")
			h.await("diff rendered", func() bool { return d.after != nil && d.languageID == "java" })
			h.app.setDiffMode(p, d, true, false)
			h.redraw()
			h.settle()

			// Open Diff find bar and type to show match count UI cleanly.
			h.clickShared("desktop.diffFind.open")
			h.settle()
			if err := h.driver.Type("active"); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			h.await("diff find matches shown", func() bool { return !d.find.pending && len(d.find.matches) > 0 })

			// Open context menu on the added working-file line.
			line := findDiffPaneLine(t, d.after, "activeField")
			d.after.view.GoToNavigation(line, 18, false)
			h.settle()
			rect, ok := d.after.view.CaretRect()
			if !ok {
				t.Fatal("caret rect unavailable")
			}
			if err := h.driver.ClickButton(rect.X+1, rect.Y+rect.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			h.settle()

			img, err := session.Image()
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
				t.Fatalf("empty visual image bounds: %v", img.Bounds())
			}
			outFile := filepath.Join(outDir, "diff-find-and-menu-"+tc.name+".png")
			f, err := os.Create(outFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, img); err != nil {
				_ = f.Close()
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
