//go:build vivahead && lithevisual

package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

// These captures use the real editor and Core search, with a controlled active Git
// operation. They cover the compact entry, dedicated dialog and editor navigation.
func TestVisualGitConflictBanners(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			root := t.TempDir()
			paths := []string{"conflict.txt", "src/very-long-directory-name/another-long-component/SomeConflictedSourceFile.go", "staged.txt", "tests/fixture.txt", "docs/guide.md", "last.txt"}
			for index := range 40 {
				paths = append(paths, fmt.Sprintf("src/remaining/conflict-%02d.txt", index))
			}
			if err := os.WriteFile(filepath.Join(root, paths[0]), []byte(twoGitConflicts), 0600); err != nil {
				t.Fatal(err)
			}
			oursFull := "heading\nleft\nbetween\na\n"
			theirsFull := "heading\nright\nbetween\nc\n"
			baseFull := "heading\norig\nbetween\nb\n"
			kernel := &operationConflictKernel{
				testKernel: conflictTestKernel(root),
				operation:  core.GitOperation{Kind: "merge", ConflictedPaths: paths},
				markers:    []string{paths[0]},
				versions: map[string]core.GitConflictVersions{
					paths[0]: {Base: strPtr(baseFull), Ours: strPtr(oursFull), Theirs: strPtr(theirsFull)},
				},
			}
			h, _, shot := ellipsisVisual(t, kernel, look.theme, look.language, "git-conflicts")
			p := h.openCommit(root)
			h.await("operation conflict list", func() bool { return len(p.gitHistory.operation.ConflictedPaths) == len(paths) })
			h.settleChain()
			shot("entry")
			h.clickNamed(h.shared("desktop.gitConflicts.resolve"))
			shot("dialog")
			first := h.pageHit(paths[0]).Bounds
			if h.shows(paths[len(paths)-1]) {
				t.Fatal("conflict list created offscreen rows")
			}
			if err := h.driver.Scroll(gfx.ScrollEvent{X: first.X + 20, Y: first.Y + 10, DeltaY: 20000, Precise: true}); err != nil {
				t.Fatal(err)
			}
			h.pageHit(paths[len(paths)-1])
			shot("list-bottom")
			if err := h.driver.Scroll(gfx.ScrollEvent{X: first.X + 20, Y: first.Y + 10, DeltaY: -20000, Precise: true}); err != nil {
				t.Fatal(err)
			}
			h.clickNamed(paths[0])
			h.await("editor conflict banner", func() bool {
				d := p.docs.byPath(filepath.Join(root, paths[0]))
				s := p.gitHistory.conflicts.selection
				return d != nil && s != nil && s.merge.loaded && s.merge.fresh(d) && !d.gitConflicts.pending && len(d.gitConflicts.lines) == 2
			})
			h.settleChain()
			left := h.pageHit(h.shared("desktop.gitMerge.acceptAllOurs")).Bounds
			right := h.pageHit(h.shared("desktop.gitMerge.acceptAllTheirs")).Bounds
			if left.X+left.Width >= right.X {
				t.Fatal("merge actions overlap or are reversed")
			}
			shot("dialog-editor")
			h.clickNamed(h.shared("desktop.gitConflicts.next"))
			h.settleChain()
			shot("merge-diff3")
			if err := h.driver.Resize(800, 682); err != nil {
				t.Fatal(err)
			}
			if err := h.driver.Move(0, 0); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			shot("narrow")
			h.clickNamed(h.shared("desktop.gitConflicts.openEditor"))
			h.settleChain()
			shot("editor")
		})
	}
}

// The provider and status are synthetic; ownership still crosses the real Core
// boundary. Both working copies are already read so this capture starts no backend.
func TestVisualVcsOwnerOf(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, "nested"), 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "nested", "file.txt")
			if err := os.WriteFile(path, []byte("current file\n"), 0600); err != nil {
				t.Fatal(err)
			}
			h, session, shot := ellipsisVisual(t, &testKernel{Client: core.NewClient()}, look.theme, look.language, "vcs-owner")
			h.open(root)
			p := h.app.project
			openVisualDocument(t, h, p, path)
			window := vcsWindow{PluginID: "dev.lithe.test.owner-visual", Vcs: "fakevcs", DisplayName: "Test VCS"}
			h.app.setPluginTools(nil, []vcsWindow{window})
			p.vcs.detected = true
			p.vcs.detection.Roots = []core.VcsRoot{
				{ID: "", Vcs: window.Vcs, Path: root},
				{ID: "nested", Vcs: window.Vcs, Path: filepath.Join(root, "nested")},
			}
			id := vcsItemID(&window)
			view := p.vcs.view(id)
			for _, id := range []string{"", "nested"} {
				view.rootView(id).status = &core.VcsStatusReply{}
			}
			h.chromeAction(core.SetChromeOpen(id, true))
			h.settleChain()
			h.clickNamed(h.shared("desktop.vcsOwner.locate"))
			h.await("current file working copy", func() bool { return !view.locating && view.root == "nested" })
			h.settleChain()
			hit := h.pageHit(h.shared("desktop.vcsOwner.locate"))
			hoverForTip(t, h, session, center(hit.Bounds))
			shot("located")
		})
	}
}
