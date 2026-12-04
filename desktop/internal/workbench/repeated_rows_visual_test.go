//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

// TestVisualRowsOfRepeatedData captures the two lists that hold their rows in a column of their
// own so that a repeated key no longer stops the window: a pull request's checks and, scrolled
// below them, its review threads; and one commit waiting in two repositories of the Push Commits
// dialog.
func TestVisualRowsOfRepeatedData(t *testing.T) {
	scenes := []struct {
		name string
		show func(t *testing.T, h *harness, shot func(string))
	}{
		{"pull-request", func(t *testing.T, h *harness, shot func(string)) {
			showFixturePullRequest(h)
			shot("pull-request-checks")
			at := center(h.labelBounds("first.go"))
			if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: 2000, Precise: true}); err != nil {
				t.Fatal(err)
			}
			h.settle()
			shot("pull-request-threads")
		}},
		{"push", func(t *testing.T, h *harness, shot func(string)) {
			showSharedCommitPush(h)
			shot("push")
		}},
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range scenes {
			t.Run(scene.name+"-"+look.theme+"-"+look.language, func(t *testing.T) {
				h, _, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, look.theme, look.language, "repeated-rows")
				h.app.openProject(t.TempDir())
				h.settle()
				scene.show(t, h, shot)
			})
		}
	}
}
