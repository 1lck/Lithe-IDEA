package workbench

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func changePaths(changes []core.GitChange) []string {
	paths := make([]string, len(changes))
	for i, change := range changes {
		paths[i] = change.Path
	}
	return paths
}

// "a.go" sorts between "a" and "a/b", so what a deleted path takes is not one run of the sorted
// changes. The answer keeps the order of the status.
func TestStagedChangesUnderADeletedPath(t *testing.T) {
	staged := func(path string) core.GitChange { return core.GitChange{Path: path, Status: "M ", Staged: true} }
	index := indexStagedChanges([]core.GitChange{
		staged("a/z"), staged("a.go"), staged("ab/c"), staged("a"), {Path: "a/unstaged", Status: " M"}, staged("a/b"),
	})
	if got := changePaths(index.under("a")); !slices.Equal(got, []string{"a/z", "a", "a/b"}) {
		t.Fatalf("under a = %v", got)
	}
	if got := index.under("missing"); len(got) != 0 {
		t.Fatalf("under missing = %v", got)
	}
}

// The Commit tool window reads the active list from a summary, which must follow a staging
// write, another active list and a new assignment.
func TestActiveSummaryFollowsTheChanges(t *testing.T) {
	p := &project{root: "/work", standalone: true}
	p.git = gitState{loaded: true, status: core.GitStatus{RepositoryRoot: "/work", Changes: []core.GitChange{
		{Path: "one", Worktree: true, CanToggleStaging: true}, {Path: "two", Staged: true, CanToggleStaging: true},
	}}}
	expect := func(when string, paths []string, staged int, other bool) {
		t.Helper()
		if got := changePaths(p.activeChanges()); !slices.Equal(got, paths) || p.activeStagedCount() != staged || p.otherStaged() != other {
			t.Fatalf("%s: changes %v, staged %d, other staged %v; want %v, %d, %v", when, got, p.activeStagedCount(), p.otherStaged(), paths, staged, other)
		}
	}
	expect("one list", []string{"one", "two"}, 1, false)
	p.lists.state = core.ChangeListState{ActiveID: changeListDefaultID, Lists: []core.ChangeList{{ID: changeListDefaultID}, {ID: "second"}}}
	p.lists.members = map[string]string{"two": "second"}
	expect("two lists", []string{"one"}, 0, true)
	p.applyOptimisticStaging(stagingOp{root: "/work", stage: true, paths: []string{"one"}})
	p.commit.files.invalidate()
	expect("after staging", []string{"one"}, 1, true)
	p.lists.state.ActiveID = "second"
	expect("after activating the second list", []string{"two"}, 1, true)
	p.lists.members = map[string]string{"one": "second", "two": "second"}
	p.commit.files.invalidate()
	expect("after moving a change", []string{"one", "two"}, 2, false)
}
