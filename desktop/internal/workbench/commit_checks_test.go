package workbench

import (
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

func TestCommitChecksEmptyListDoesNotScanWholeIndex(t *testing.T) {
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openCommit(newTestRepository(t))
	p.lists.state = core.ChangeListState{ActiveID: "empty", Lists: []core.ChangeList{{ID: "default"}, {ID: "empty"}}}
	h.app.settings.SkipCommitMessageChecks = true
	h.app.settings.CommitCheckTODO = true
	target := p.projectCommit()
	if h.app.checkCommit(p, target, target.request(false), false) {
		t.Fatal("started an unrestricted TODO scan for an empty list")
	}
}

func TestCommitChecksOnlyStagedDiagnostics(t *testing.T) {
	root := t.TempDir()
	set := plugindiag.NewSet()
	for _, name := range []string{"staged.go", "other.go"} {
		path := filepath.Join(root, name)
		if err := set.Replace(path, []plugindiag.Diagnostic{{FileKey: path, Line: 1, Severity: plugindiag.SeverityWarning, Message: "warning"}, {FileKey: path, Line: 5, Severity: plugindiag.SeverityError, Message: "error"}}); err != nil {
			t.Fatal(err)
		}
	}
	got := commitProblems([]*plugindiag.Set{set}, root, []string{"staged.go"})
	if len(got) != 1 || got[0].name != "staged.go" || got[0].line != 6 || got[0].errors != 1 || got[0].warnings != 1 {
		t.Fatalf("problems = %+v", got)
	}
}
