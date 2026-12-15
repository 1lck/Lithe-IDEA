//go:build vivahead && lithevisual

package workbench

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// The title-bar branch button, its tip, and the branch popup of one repository and of a folder
// holding several, each with commits to pull and to push (#3096).
func TestVisualBranchTracking(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, look.theme, look.language, "branch-tracking")
			dir := newTestRepository(t)
			divergeFromUpstream(t, dir, 1, 7)
			gitRun(t, dir, "branch", "--track", "release/recipe", "origin/main")

			resizeBranchTestWindow(t, h, 1200)
			h.open(dir)
			h.settle()
			button := h.hitLabeled(h.app.text.Title.BranchMenu)
			hoverForTip(t, h, session, center(button))
			shot("title-hover")
			h.click(center(button))
			if err := session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			shot("popup")

			h, session, shot = ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, look.theme, look.language, "branch-tracking")
			resizeBranchTestWindow(t, h, 1200)
			parent := newWorkspaceFolder(t, "recipe-pro", "recipe-ui")
			divergeFromUpstream(t, filepath.Join(parent, "recipe-pro"), 2, 3)
			divergeFromUpstream(t, filepath.Join(parent, "recipe-ui"), 0, 0)
			h.openWorkspaceFolder(parent)
			h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
			if err := session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			shot("workspace-popup")
		})
	}
}
