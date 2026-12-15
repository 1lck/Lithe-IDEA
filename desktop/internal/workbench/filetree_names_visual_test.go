//go:build vivahead && lithevisual

package workbench

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVisualSidebarBranchNames(t *testing.T) {
	const branch = "feature-sidebar-hover-preview-long-branch-name"
	dir := newTestRepository(t)
	gitRun(t, dir, "branch", branch)
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, _, shot := ellipsisVisual(t, gitKernel{core.NewClient()}, look.theme, look.language, "branch-name")
			h.openLog(t, dir)
			v := &h.app.logView
			for i, ref := range v.refItems {
				if ref.short == branch {
					shot("idle")
					checkGitNamePreview(t, h, h.topHit(v.refs.RowID(i)), branch)
					shot("hover")
					return
				}
			}
			t.Fatal("missing branch in Git reference tree")
		})
	}
}

func TestVisualProjectTreeNames(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session, shot := ellipsisVisual(t, &testKernel{Client: core.NewClient()}, look.theme, look.language, "tree-name")
			root := filepath.Join(t.TempDir(), "Workspace")
			const first = "01-跨平台项目工作台编辑器设置保存与重新加载交互验证用例示例文件.go"
			const second = "02-WWWWorkspaceWideWindowManagerImplementation.tsx"
			writeTreeFiles(t, root, first, second, "main.go")
			h.openTree(t, root)
			if err := h.driver.Resize(1120, 720); err != nil {
				t.Fatal(err)
			}
			move := func(name string) {
				t.Helper()
				r := h.treeRowHit(name).Bounds
				if err := session.Move(r.X+82, r.Y+r.Height/2); err != nil {
					t.Fatal(err)
				}
			}
			advance := func(d time.Duration) {
				t.Helper()
				if err := session.Advance(d); err != nil {
					t.Fatal(err)
				}
			}
			shot("idle")
			move(first)
			advance(80 * time.Millisecond)
			shot("unrolling")
			advance(180 * time.Millisecond)
			shot("hover")
			move(second)
			advance(250 * time.Millisecond)
			shot("sweep")
			r := h.treeRowHit(first).Bounds
			if err := h.driver.Click(r.X+82, r.Y+r.Height/2); err != nil {
				t.Fatal(err)
			}
			h.settle()
			move("main.go")
			shot("short")
			move(first)
			advance(250 * time.Millisecond)
			shot("selected")
		})
	}
}
