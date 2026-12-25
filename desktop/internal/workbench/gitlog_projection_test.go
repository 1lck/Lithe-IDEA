package workbench

import (
	"context"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestLogProjectionSameWindowMatchesCore(t *testing.T) {
	client := core.NewClient()
	commits := graphCommits(logAppendHistory(64))
	commits[15].Decorations = "refs/heads/feature, tag: v1"
	commits[25].ParentHashes = append(commits[25].ParentHashes, "missing")
	for _, test := range []struct {
		name string
		req  core.GraphRequest
	}{
		{"compact", core.GraphRequest{Commits: commits, CurrentBranch: "main", RemoteNames: []string{"origin/main"}}},
		{"expanded", core.GraphRequest{Commits: commits, Expanded: true, CurrentBranch: "feature"}},
		{"filtered", core.GraphRequest{Commits: commits, CurrentBranch: "main", VisibleHashes: []string{commits[0].Hash, commits[15].Hash, commits[62].Hash}}},
		{"empty-filter", core.GraphRequest{Commits: commits, VisibleHashes: []string{}}},
		{"merged", core.GraphRequest{CheckedOutHeads: true, Commits: []core.GraphCommit{
			{Hash: "tip@b", Decorations: "HEAD -> main", ParentHashes: []string{"root@b"}},
			{Hash: "tip@a", Decorations: "HEAD -> main", ParentHashes: []string{"root@a"}},
			{Hash: "root@a", ParentHashes: []string{}}, {Hash: "root@b", ParentHashes: []string{}},
		}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := test.req
			got, err := client.GitGraph(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			req.RepositoryCommits = req.Commits
			want, err := client.GitGraph(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("omitting the duplicate repository window changed Core's projection")
			}
			hasArrow := slices.ContainsFunc(got.Rows, func(row core.GraphRow) bool {
				return slices.ContainsFunc(row.PrintElements, func(e core.GraphElement) bool { return e.HasArrow && e.TargetHash == commits[62].Hash })
			})
			if test.name == "compact" && (!got.HasMissingParents || len(got.Rows[0].Labels) < 2 || !hasArrow) {
				t.Fatal("fixture must exercise missing parents, labels and a compact long edge")
			}
		})
	}
}

type logWindowKernel struct {
	logAppendKernel
	calls, contextSize atomic.Int32
}

func (k *logWindowKernel) GitGraph(ctx context.Context, request core.GraphRequest) (core.Graph, error) {
	k.calls.Add(1)
	k.contextSize.Store(int32(len(request.RepositoryCommits)))
	return k.Client.GitGraph(ctx, request)
}

func TestLogProjectionAppendAcrossWindow(t *testing.T) {
	all := logAppendHistory(6)
	all[1].Subject, all[4].Subject, all[5].Subject = "keep", "keep", "keep"
	k := &logWindowKernel{logAppendKernel: logAppendKernel{gitKernel{core.NewClient()}, all[3:5]}}
	p := &project{ctx: t.Context(), root: "/repo"}
	a := &App{project: p, kernel: k}
	a.chat = a.newAgentChat()
	t.Cleanup(func() { waitForLogCursorLifecycle(t, a) })
	l := &p.log
	l.commits, l.byHash, l.current = all[:3:3], indexCommits(all[:3]), "main"
	l.window, l.text, l.selected = graphCommits(all[:5]), "keep", all[1].Hash
	for i := 0; i < 2; i++ {
		l.hasMore, l.cursor = true, "next"
		a.loadMoreLog(p)
		for range 2 {
			waitForLogCursorLifecycle(t, a)
			a.drain()
		}
		if k.calls.Load() != int32(i+1) || k.contextSize.Load() != 0 || l.visibleRow(l.selected) != 0 || l.visibleRow(all[3].Hash) >= 0 || l.visibleRow(all[4+i].Hash) != 1+i || !l.currentRows[all[4+i].Hash] {
			t.Fatalf("page %d: context=%d, rows=%v, ancestry=%v", i, k.contextSize.Load(), l.graph.Rows, l.graph.CurrentBranchHashes)
		}
		k.page = all[5:]
	}
}

func TestLogProjectionIndependentWindow(t *testing.T) {
	main := core.GitCommit{Hash: "main", ParentHashes: []string{"root"}, Decorations: "origin/main"}
	side := core.GitCommit{Hash: "side", ParentHashes: []string{"root"}, Decorations: "HEAD -> feature"}
	root := core.GitCommit{Hash: "root", ParentHashes: []string{}}
	for _, test := range []struct {
		name    string
		window  []core.GitCommit
		first   string
		project bool
	}{
		{"shorter", []core.GitCommit{main}, "side", false},
		{"identical", []core.GitCommit{side, main, root}, "side", false},
		{"reordered", []core.GitCommit{main, side, root}, "main", true},
		{"wider", []core.GitCommit{{Hash: "tip", ParentHashes: []string{"main"}, Decorations: "HEAD -> main"}, main, side, root}, "main", true},
		{"different-label", []core.GitCommit{{Hash: "side", Decorations: "release", ParentHashes: side.ParentHashes}, main, root}, "side", true},
		{"different-parents", []core.GitCommit{{Hash: "side", Decorations: side.Decorations, ParentHashes: []string{}}, main, root}, "side", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			k := &logWindowKernel{logAppendKernel: logAppendKernel{gitKernel{core.NewClient()}, test.window}}
			p := &project{ctx: t.Context(), root: "/repo"}
			a := &App{project: p, kernel: k}
			a.chat = a.newAgentChat()
			t.Cleanup(func() { waitForLogCursorLifecycle(t, a) })
			l := &p.log
			l.commits = []core.GitCommit{side, main, root}
			l.byHash, l.current = indexCommits(l.commits), "main"
			a.reproject(p, 0)
			waitForLogCursorLifecycle(t, a)
			a.drain()
			if k.contextSize.Load() != 0 || l.visibleRow("side") != 0 {
				t.Error("unscoped projection must send only the loaded commits in their own order")
			}
			a.loadLogWindow(p, l.gen)
			for range 2 {
				waitForLogCursorLifecycle(t, a)
				a.drain()
			}
			want := int32(1)
			if test.project {
				want++
				if int(k.contextSize.Load()) != len(test.window) {
					t.Error("lost the independent repository context")
				}
			}
			if k.calls.Load() != want || l.visibleRow(test.first) != 0 || l.currentRows["tip"] != (test.name == "wider") {
				t.Fatalf("got %d projections, first row of %s = %d, ancestry %v", k.calls.Load(), test.first, l.visibleRow(test.first), l.graph.CurrentBranchHashes)
			}
		})
	}
}
