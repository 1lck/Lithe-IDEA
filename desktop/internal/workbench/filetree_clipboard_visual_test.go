//go:build vivahead && lithevisual

package workbench

import (
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestVisualProjectTreeClipboardAndDelete(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, _, shot := ellipsisVisual(t, &testKernel{Client: core.NewClient()}, look.theme, look.language, "tree-clipboard")
			root, source := t.TempDir(), t.TempDir()
			writeTreeFiles(t, root, "notes.txt", "src/main.txt")
			writeTreeFiles(t, source, "external.txt")
			p := h.openTree(t, root)
			h.driver.SetClipboardFiles([]string{filepath.Join(source, "external.txt")})
			h.rightClickNamed("notes.txt")
			if !h.hasPopupItem(h.shared("desktop.files.paste")) {
				t.Fatal("external clipboard has no Paste action")
			}
			shot("external-paste-menu")
			h.key(gfx.KeyEscape)
			h.click(center(h.treeRowHit("notes.txt").Bounds))
			h.key(gfx.KeyDelete)
			if !p.tree.removal.open {
				t.Fatal("Delete did not show its confirmation")
			}
			shot("delete-confirmation")
		})
	}
}
