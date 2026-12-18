//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualToolStripes captures the workbench with both tool window bars shown and hidden
// by the General settings switch, in every theme and language pair.
func TestVisualToolStripes(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, _, shot := ellipsisVisual(t, &testKernel{Client: core.NewClient()}, look.theme, look.language, "tool-stripes")
			root := t.TempDir()
			writeTreeFiles(t, root, "src/main.go", "README.md")
			h.openTree(t, root)
			shot("shown")
			h.app.setHideToolStripes(true)
			h.redraw()
			shot("hidden")
		})
	}
}
