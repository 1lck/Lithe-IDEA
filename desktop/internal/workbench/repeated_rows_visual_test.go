//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVisualRowsOfRepeatedData(t *testing.T) {
	scenes := []struct {
		name string
		show func(t *testing.T, h *harness, shot func(string))
	}{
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
