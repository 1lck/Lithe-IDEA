//go:build vivahead && lithevisual

package workbench

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestDiffTabVisualCurrentDifferenceFocus captures the deeper tint, band and ruler mark of the
// difference the user stepped to (#3371), side by side and unified.
func TestDiffTabVisualCurrentDifferenceFocus(t *testing.T) {
	outDir := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if outDir == "" {
		outDir = t.TempDir()
	} else if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, theme, language string }{
		{"dark-zh-Hans", "dark", "zh-Hans"},
		{"light-en", "light", "en-US"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newTestRepository(t)
			base := newGitJavaLongFile(60)
			base[12] = "    TargetItem firstOld = null;"
			base[44] = "    TargetItem secondOld = null;"
			if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(base, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, dir, "add", "Main.java")
			gitRun(t, dir, "commit", "-m", "initial")
			work := append([]string(nil), base...)
			work[12] = "    TargetItem firstNew = null;"
			work[44] = "    TargetItem secondNew = null;"
			if err := os.WriteFile(filepath.Join(dir, "Main.java"), []byte(strings.Join(work, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			var session *headless.Session
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": tc.theme}); err != nil {
				t.Fatal(err)
			}
			h := newHarnessWithDriver(t, Options{Kernel: &gitKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{tc.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			p := h.openCommit(dir)
			d := openDiffTab(t, h, p, "Main.java")
			h.await("diff rendered", func() bool { return d.after != nil && d.languageID == "java" })

			shot := func(scene string) {
				t.Helper()
				h.redraw()
				h.settle()
				img, err := session.Image()
				if err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(outDir, "diff-focus-"+scene+"-"+tc.name+".png"))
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
			}

			h.app.setDiffMode(p, d, true, false)
			d.step(1)
			shot("split")
			h.app.setDiffMode(p, d, false, false)
			d.step(0)
			shot("unified")
		})
	}
}
