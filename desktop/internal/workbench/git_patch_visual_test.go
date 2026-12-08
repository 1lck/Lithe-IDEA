//go:build vivahead

package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

// TestVisualGitPatch captures ready, conflicting and pending previews in both themes.
// The long list also verifies that scrolling creates only the visible file rows.
func TestVisualGitPatch(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, scene := range []struct{ theme, language string }{{"dark", "zh-CN"}, {"light", "en-US"}} {
		for _, state := range []string{"ready", "conflict", "checking", "applying"} {
			t.Run(state+"-"+scene.theme+"-"+scene.language, func(t *testing.T) {
				h, session := visualGitAuthHarness(t, scene.theme, scene.language)
				p := h.app.project
				p.git.loaded, p.git.status.RepositoryRoot = true, p.root
				preview := checkedGitPatch("reviewed")
				preview.ByteLength = 250031
				original := "docs/old-name.md"
				preview.Files = []core.GitPatchFile{
					{Path: "docs/renamed-guide.md", OriginalPath: &original, Additions: preview.Files[0].Additions, Deletions: preview.Files[0].Deletions},
					{Path: "assets/preview.png"},
				}
				for i := range 1000 {
					preview.Files = append(preview.Files, core.GitPatchFile{Path: fmt.Sprintf("src/changes/file-%04d.go", i), Additions: preview.Files[0].Additions, Deletions: preview.Files[0].Deletions})
				}
				p.patch = gitPatchState{open: true, root: p.root, name: "feature-changes.patch", patch: "patch", preview: preview}
				switch state {
				case "conflict":
					p.patch.preview.Applicable, p.patch.preview.ExpectedState = false, nil
					p.patch.preview.Diagnostic = "error: patch failed: docs/renamed-guide.md:12\nerror: docs/renamed-guide.md: patch does not apply"
				case "checking":
					p.patch.checking = true
				case "applying":
					p.patch.applying = true
				}
				h.settle()
				name := "git-patch-" + state + "-" + scene.theme + "-" + scene.language
				if err := session.Screenshot(filepath.Join(out, name+".png")); err != nil {
					t.Fatal(err)
				}
				if state == "ready" {
					first, last := p.patch.list.Visible()
					if first != 0 || last >= len(preview.Files)/2 || h.shows("src/changes/file-0999.go") {
						t.Fatalf("preview created offscreen rows: visible=%d..%d count=%d", first, last, len(preview.Files))
					}
					at := center(h.labelBounds("docs/old-name.md → docs/renamed-guide.md"))
					for range 4 {
						if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: 50000, Precise: true}); err != nil {
							t.Fatal(err)
						}
						h.settle()
					}
					if !h.shows("src/changes/file-0999.go") {
						first, last = p.patch.list.Visible()
						t.Fatalf("preview cannot scroll to last file: visible=%d..%d", first, last)
					}
					if err := session.Screenshot(filepath.Join(out, name+"-scrolled.png")); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}
