//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualRowsOfRepeatedData captures the two lists that hold their rows in a column of their
// own so that a repeated key no longer stops the window: a pull request's checks and review
// threads, and one commit waiting in two repositories of the Push Commits dialog.
func TestVisualRowsOfRepeatedData(t *testing.T) {
	scenes := []struct {
		name string
		show func(h *harness)
	}{
		{"pull-request", showFixturePullRequest},
		{"push", func(h *harness) { showSharedCommitPush(h) }},
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range scenes {
			t.Run(scene.name+"-"+look.theme+"-"+look.language, func(t *testing.T) {
				h, _, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, look.theme, look.language, "repeated-rows")
				h.app.openProject(t.TempDir())
				h.settle()
				scene.show(h)
				shot(scene.name)
			})
		}
	}
}
