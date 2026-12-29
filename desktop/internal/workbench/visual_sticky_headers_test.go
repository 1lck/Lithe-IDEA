//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVisualStickyHeaders(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h, _, shot := ellipsisVisual(t, kernel, look.theme, look.language, "sticky")
			f := openStickyDocument(t, h, kernel)
			shot("top")
			showStickyDocument(t, f)
			shot("nested")
			scrollStickyDocument(t, f, 74)
			shot("class")
			scrollStickyDocument(t, f, 80)
			shot("outside")
		})
	}
}
