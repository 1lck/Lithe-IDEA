package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

// The batch benchmarks measure the window's own work for one action on many rows or many
// changes: 2000 selected files of a repository with 10000 changes. The answer of each is
// checked, so a benchmark cannot pass by finding nothing.

const (
	batchSelected = 2000
	batchChanges  = 10000
)

func batchChangePath(i int) string { return fmt.Sprintf("src/pkg%03d/inner/file%05d.go", i/50, i) }

// batchProject is a trusted project of batchChanges staged changes, and its first batchSelected
// files as tree nodes.
func batchProject() (*project, []*treeNode, []string) {
	p := &project{root: filepath.FromSlash("/work/lithe"), standalone: true}
	changes := make([]core.GitChange, batchChanges)
	for i := range changes {
		changes[i] = core.GitChange{Path: batchChangePath(i), Status: "M ", Staged: true, CanToggleStaging: true}
	}
	p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: p.root, Changes: changes}}
	nodes := make([]*treeNode, batchSelected)
	paths := make([]string, batchSelected)
	for i := range nodes {
		// Every fifth change, so the selection is spread over the whole list.
		paths[i] = batchChangePath(i * batchChanges / batchSelected)
		nodes[i] = &treeNode{path: paths[i]}
	}
	return p, nodes, paths
}

func BenchmarkTreeBatch(b *testing.B) {
	p, nodes, paths := batchProject()
	full := make([]string, len(paths))
	for i, at := range paths {
		full[i] = filepath.Join(p.root, filepath.FromSlash(at))
	}
	b.Run("MenuChanges/2000of10000", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if got := len(changesUnderNodes(p, nodes)); got != batchSelected {
				b.Fatalf("%d changes, want %d", got, batchSelected)
			}
		}
	})
	b.Run("DeletedSelection/2000of10000", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if got := p.captureDeletedGitSelection(full); len(got) != 1 || len(got[0].changes) != batchSelected {
				b.Fatalf("%d groups, want one of %d changes", len(got), batchSelected)
			}
		}
	})
	b.Run("OpenRemoval/10000paths", func(b *testing.B) {
		all := make([]string, batchChanges)
		for i := range all {
			all[i] = batchChangePath(i)
		}
		a := &App{}
		b.ReportAllocs()
		for b.Loop() {
			a.openTreeRemoval(p, all)
			if got := len(p.tree.removal.paths); got != batchChanges {
				b.Fatalf("%d paths, want %d", got, batchChanges)
			}
		}
	})
	b.Run("Parents/10000folders", func(b *testing.B) {
		all := make([]string, batchChanges)
		for i := range all {
			all[i] = fmt.Sprintf("src/module%05d/go.mod", i)
		}
		b.ReportAllocs()
		for b.Loop() {
			if got := len(treeParents(all)); got != batchChanges {
				b.Fatalf("%d folders, want %d", got, batchChanges)
			}
		}
	})
	b.Run("WriteConflict/2000paths", func(b *testing.B) {
		p.tree.beginRemoval(paths)
		defer p.tree.endRemoval(paths)
		other := make([]string, batchSelected)
		for i := range other {
			other[i] = fmt.Sprintf("docs/page%05d.md", i)
		}
		b.ReportAllocs()
		for b.Loop() {
			if p.tree.writeConflict(true, other...) != treeWriteClear {
				b.Fatal("unrelated paths conflict")
			}
		}
	})
}

// BenchmarkStatusPathFocus is the lookup a click in a tree of 20000 rows makes to say whether
// the focus went to one of them.
func BenchmarkStatusPathFocus(b *testing.B) {
	h := perfHarness(b)
	p, _ := perfOpenTree(b, h, 20000)
	perfPaint(b, h)
	row := p.tree.view.RowID(len(p.tree.rows) - 1)
	if row.IsZero() {
		b.Fatal("the last row has no identity")
	}
	for _, c := range []struct {
		name string
		id   gfx.ID
		want bool
	}{{"row", row, true}, {"other", gfx.Item(7), false}} {
		b.Run(c.name+"/20000rows", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if p.tree.rowFocused(c.id) != c.want {
					b.Fatal("wrong answer")
				}
			}
		})
	}
}

// BenchmarkCommitChangeLists is a frame of the Commit tool window over 10000 changes in two
// change lists, one of them active.
func BenchmarkCommitChangeLists(b *testing.B) {
	h := newHarnessWithLanguages(b, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	p := h.openCommit(perfChangedRepository(b))
	changes := make([]core.GitChange, batchChanges)
	members := make(map[string]string, len(changes))
	for i := range changes {
		staged := i%2 == 0
		changes[i] = core.GitChange{Path: batchChangePath(i), Status: " M", Staged: staged, Worktree: !staged, CanToggleStaging: true}
		members[changes[i].Path] = []string{changeListDefaultID, "second"}[i%2]
	}
	p.git.status.Changes = changes
	p.lists.state = core.ChangeListState{ActiveID: changeListDefaultID, Lists: []core.ChangeList{{ID: changeListDefaultID, Name: "Changes"}, {ID: "second", Name: "Second"}}}
	p.lists.members, p.lists.projected = members, p.lists.statusGen
	p.commit.files.invalidate()
	for range 3 {
		perfPaint(b, h)
		h.settle()
	}
	if !p.lists.inUse() || p.activeStagedCount() != batchChanges/2 {
		b.Fatalf("the active list has %d staged changes, want %d", p.activeStagedCount(), batchChanges/2)
	}
	b.Run("Paint/10000changes", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			perfPaint(b, h)
		}
	})
}

// BenchmarkWatchedOpenDocuments drops the changes of 200 open documents from a burst of 5000.
func BenchmarkWatchedOpenDocuments(b *testing.B) {
	changes := make([]core.PluginWorkspaceFileChange, 5000)
	for i := range changes {
		changes[i].Path = filepath.Join("/work/lithe", filepath.FromSlash(batchChangePath(i)))
	}
	open := make([]string, 200)
	for i := range open {
		open[i] = changes[i*25].Path
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := len(filterChangesForOpenDocs(changes, open)); got != len(changes)-len(open) {
			b.Fatalf("%d changes, want %d", got, len(changes)-len(open))
		}
	}
}

// BenchmarkPrepareRename plans and computes a rename with 10000 edits in one closed file, as a
// language server answers for a generated source: Core's plan and the new text included.
func BenchmarkPrepareRename(b *testing.B) {
	root := realPath(b.TempDir())
	file := filepath.Join(root, "generated.go")
	var text []byte
	edits := make([]core.PluginTextEdit, 10000)
	for i := range edits {
		text = fmt.Appendf(text, "oldName(%d)\n", i)
		at := func(column int) core.PluginDocumentPosition {
			return core.PluginDocumentPosition{Line: i, UTF16Column: column}
		}
		edits[i] = core.PluginTextEdit{Range: core.PluginDocumentRange{Start: at(0), End: at(7)}, NewText: "newName"}
	}
	if err := os.WriteFile(file, text, 0o600); err != nil {
		b.Fatal(err)
	}
	a := &App{kernel: &testKernel{Client: core.NewClient()}}
	b.ReportAllocs()
	for b.Loop() {
		writes, _, err := a.prepareWorkspaceEdit(b.Context(), root, map[string][]core.PluginTextEdit{file: edits}, nil)
		if err != nil || len(writes) != 1 || len(writes[0].after) != len(text) {
			b.Fatalf("%d writes: %v", len(writes), err)
		}
	}
}
