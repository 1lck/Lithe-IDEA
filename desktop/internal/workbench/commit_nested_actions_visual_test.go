//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVisualCommitNestedFileActions(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				h, _, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, theme, language, "commit-nested")
				checkCommitNestedFileActions(t, h, func(scene string) {
					if scene == "selection" {
						// Move off the hit so the hover background cannot mask the selection.
						if err := h.driver.Move(600, 300); err != nil {
							t.Fatal(err)
						}
						h.settle()
					}
					shot(scene)
				})
			})
		}
	}
}
