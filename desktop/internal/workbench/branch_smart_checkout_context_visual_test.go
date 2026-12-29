//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualSmartCheckoutRestore captures the Smart Checkout restore failure dialog and the
// standalone unresolved conflicts banner in dark and light themes in Chinese and English.
func TestVisualSmartCheckoutRestore(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, look.theme, look.language, "smart-checkout-restore")
			dir := makeConflictingSmartCheckoutRepo(t, "other")
			resizeBranchTestWindow(t, h, 1200)

			p := h.openBranches(dir)
			h.click(center(h.branchRow("other")))
			h.clickNamed(h.app.text.Branch.Checkout)
			if h.app.branch.dialog != branchDialogConflict {
				t.Fatalf("dialog = %v, want conflict dialog", h.app.branch.dialog)
			}
			h.clickNamed(h.app.text.Branch.SmartCheckout)
			h.await("restore failure dialog opened", func() bool {
				return p.git.branch() == "other" && h.app.branch.dialog == branchDialogRestoreFailure
			})
			h.settle()
			shot("restore-failure-dialog")

			h.clickNamed(h.shared("desktop.branch.restoreFailure.openCommit"))
			h.await("standalone conflicts banner shown", func() bool {
				return h.app.branch.dialog == branchDialogNone && p.historyOperationShown()
			})
			h.settle()
			shot("unresolved-conflicts-banner")
		})
	}
}
