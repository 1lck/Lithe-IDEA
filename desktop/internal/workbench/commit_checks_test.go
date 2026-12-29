package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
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

type commitChecksSpyKernel struct {
	gitKernel
	mu          sync.Mutex
	checkedRoot []string
}

func (k *commitChecksSpyKernel) GitCommitChecks(ctx context.Context, req core.GitCommitChecksRequest) (core.GitCommitChecksResult, error) {
	k.mu.Lock()
	k.checkedRoot = append(k.checkedRoot, req.Root)
	k.mu.Unlock()
	return k.gitKernel.GitCommitChecks(ctx, req)
}

func TestCommitChecksMultiRepoIncludesNestedRepos(t *testing.T) {
	parent := newWorkspaceFolder(t, "alpha", "beta")
	beta := filepath.Join(parent, "beta")
	nestedFile := filepath.Join(beta, "nested.go")
	if err := os.WriteFile(nestedFile, []byte("// TODO: nested\npackage beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, beta, "add", "nested.go")

	k := &commitChecksSpyKernel{gitKernel: gitKernel{Client: core.NewClient()}}
	h := newHarness(t, k)
	p := h.openWorkspaceFolder(parent)
	h.await("nested repos discovered and staged", func() bool {
		return len(p.nested.repos) == 2 && p.nested.groups.StagedCount > 0
	})

	diagSet := h.app.pluginDiagnosticSet("dev.lithe.test.diag")
	if err := diagSet.Replace(nestedFile, []plugindiag.Diagnostic{{
		FileKey:  nestedFile,
		Line:     0,
		Severity: plugindiag.SeverityError,
		Message:  "nested error",
	}}); err != nil {
		t.Fatal(err)
	}

	h.app.settings.SkipCommitMessageChecks = true
	h.app.settings.CommitCheckTODO = true
	h.app.settings.CommitAnalyzeCode = true

	target := p.projectCommit()
	req := target.request(false)
	req.Message = "chore: multi-repo commit"
	held := h.app.checkCommit(p, target, req, false)
	h.await("commit checks settled", func() bool { return !target.state.checking })

	wantBeta := beta
	if resolved, err := filepath.EvalSymlinks(beta); err == nil {
		wantBeta = resolved
	}
	k.mu.Lock()
	checked := slices.Clone(k.checkedRoot)
	k.mu.Unlock()
	if !held || !slices.Contains(checked, wantBeta) || target.state.checks == nil || len(target.state.checks.problems) == 0 || len(target.state.checks.todos) == 0 {
		t.Fatalf("multi-repo commit checks missed nested repo %q (held=%v, checkedRoots=%v, checks=%+v)",
			wantBeta, held, checked, target.state.checks)
	}
}
