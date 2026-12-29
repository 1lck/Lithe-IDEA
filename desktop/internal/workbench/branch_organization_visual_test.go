//go:build vivahead && lithevisual

package workbench

import (
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestVisualBranchOrganization(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, look.theme, look.language, "branch-organization")
			dir := branchOrganizationTestRepo(t)
			seedBranchOrgForTest(t, h.app.store, dir, []string{
				"refs/heads/zebra/task-2",
				"refs/tags/release/v2.0",
			}, true, h.app.now())

			if err := h.driver.Resize(1280, 900); err != nil {
				t.Fatal(err)
			}
			p := h.openLog(t, dir)
			h.await("log references loaded", func() bool {
				return !p.log.loading && len(p.log.sections[0].nodes) > 0
			})
			h.settle()

			// 1. Branch popup with Favorites section, Pin indicators, and prioritized folder.
			h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
			h.await("branch popup loaded", func() bool {
				return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading
			})
			if err := session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			shot("popup-favorites")

			// 2. Toggle Group by Prefix off and Show Only Favorites on inside Branch Popup.
			lang := h.app.language()
			groupLabel := i18n.Shared(lang, "desktop.branch.groupByPrefix")
			favOnlyLabel := i18n.Shared(lang, "desktop.branch.favoritesOnly")
			h.click(center(h.popupHit(groupLabel)))
			h.click(center(h.popupHit(favOnlyLabel)))
			h.settle()
			if err := session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			shot("popup-flat-favorites-only")

			// 3. Close Branch Popup and capture Git Log Branches pane + open Branch Settings menu.
			h.key(gfx.KeyEscape)
			h.click(center(h.hitLabeled(h.app.text.Git.BranchSettings)))
			if err := session.Advance(300 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			shot("log-settings-menu")
		})
	}
}
