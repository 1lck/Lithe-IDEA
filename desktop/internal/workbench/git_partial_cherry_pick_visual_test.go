//go:build vivahead && lithevisual

package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualPartialCherryPick captures the Git Log commit menu, changed-files row menu, and
// partial cherry-pick modal in ready (virtualized list with rename/binary rows) and conflict
// states across dark/zh-Hans and light/en themes.
func TestVisualPartialCherryPick(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []struct {
			id   string
			show func(t *testing.T, h *harness, p *project, dir, featureHash string)
		}{
			{"commit-menu", func(t *testing.T, h *harness, p *project, _, _ string) {
				h.logRowMenu("feature multi-change")
			}},
			{"files-menu", func(t *testing.T, h *harness, p *project, _, featureHash string) {
				h.app.selectCommit(p, featureHash)
				h.await("changed files loaded", func() bool {
					return p.log.filesState == logFilesReady && len(p.log.files) > 0
				})
				h.settle()
				fileHit, ok := h.logFileHit("keep.txt")
				if !ok {
					t.Fatal("missing changed file hit keep.txt")
				}
				if err := h.driver.ClickButton(center(fileHit.Bounds).X, center(fileHit.Bounds).Y, gfx.PointerButtonSecondary); err != nil {
					t.Fatal(err)
				}
				h.settle()
			}},
			{"dialog-ready", func(t *testing.T, h *harness, p *project, dir, featureHash string) {
				additions, deletions := uint64(4), uint64(2)
				original := "docs/old-guide.md"
				files := []core.GitPatchFile{
					{Path: "keep.txt", Additions: &additions, Deletions: &deletions},
					{Path: "docs/new-guide.md", OriginalPath: &original, Additions: &additions, Deletions: &deletions},
					{Path: "assets/logo.png"},
				}
				for i := range 220 {
					files = append(files, core.GitPatchFile{
						Path:      fmt.Sprintf("src/module/file-%03d.go", i),
						Additions: &additions,
						Deletions: &deletions,
					})
				}
				selected := map[string]bool{
					partialCherryPickFileKey(files[0]): true,
					partialCherryPickFileKey(files[1]): true,
				}
				token := "reviewed"
				p.gitHistory.partialCherryPick = partialCherryPickState{
					open:     true,
					root:     dir,
					revision: featureHash,
					parent:   "base000",
					subject:  "feature multi-change",
					files:    files,
					selected: selected,
					preview: core.GitPatchPreviewResponse{
						Applicable:    true,
						ExpectedState: &token,
						ByteLength:    1842,
						Files:         files[:2],
					},
				}
				h.redraw()
				h.settle()
				first, last := p.gitHistory.partialCherryPick.list.Visible()
				if first != 0 || last >= len(files)/2 {
					t.Fatalf("partial cherry-pick list created offscreen rows: visible=%d..%d count=%d", first, last, len(files))
				}
			}},
			{"dialog-conflict", func(t *testing.T, h *harness, p *project, dir, featureHash string) {
				if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("conflicting local line\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				gitRun(t, dir, "add", "keep.txt")
				gitRun(t, dir, "commit", "-m", "conflict keep")
				h.logRowMenu("feature multi-change")
				h.click(center(h.popupHit(h.shared("desktop.gitHistory.partialCherryPickMenu"))))
				h.await("conflict preview settled", func() bool {
					s := &p.gitHistory.partialCherryPick
					return s.open && !s.loading && !s.checking
				})
				h.settle()
			}},
		} {
			t.Run(scene.id+"-"+look.theme, func(t *testing.T) {
				dir, featureHash := newPartialCherryPickRepository(t)
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: gitKernel{core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1200, 760
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				p := h.openLog(t, dir)
				scene.show(t, h, p, dir, featureHash)
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, scene.id+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
