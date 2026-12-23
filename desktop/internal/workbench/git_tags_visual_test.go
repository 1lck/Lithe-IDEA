//go:build vivahead && lithevisual

package workbench

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVisualGitTags(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, look.theme, look.language, "git-tags")
			dir := newTestRepository(t)
			gitRun(t, dir, "-c", "tag.gpgSign=false", "tag", "-a", "v2.0.0", "-m", "Release 2.0 stability")
			gitRun(t, dir, "tag", "v1.9.0")

			if err := h.driver.Resize(1280, 900); err != nil {
				t.Fatal(err)
			}
			h.openBranches(dir)
			h.await("branch popup loaded tag metadata", func() bool {
				return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading && len(h.app.branch.tags) == 2
			})
			if err := session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			shot("popup-tags")

			h.click(center(h.branchRow("v2.0.0")))
			h.click(center(h.popupHit(h.app.text.Branch.Delete)))
			if err := session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			shot("delete-dialog")
		})
	}
}
