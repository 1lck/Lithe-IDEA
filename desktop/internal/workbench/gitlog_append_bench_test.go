package workbench

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Only page I/O is synthetic. The graph still goes through the Core bridge.
type logAppendKernel struct {
	gitKernel
	page []core.GitCommit
}

func (k logAppendKernel) GitHistoryPage(context.Context, string, string, string, int, int, ...string) (core.GitHistoryPage, error) {
	return core.GitHistoryPage{Commits: k.page}, nil
}

func logAppendHistory(n int) []core.GitCommit {
	commits := make([]core.GitCommit, n)
	for i := range commits {
		commits[i] = core.GitCommit{Hash: fmt.Sprintf("%040x", i+1), ParentHashes: []string{fmt.Sprintf("%040x", i+2)}}
	}
	commits[0].Decorations = "HEAD -> main, origin/main"
	commits[0].ParentHashes = append(commits[0].ParentHashes, commits[n-2].Hash)
	commits[n-2].Decorations = "tag: release"
	return commits
}

func BenchmarkGitLogAppend100(b *testing.B) {
	for _, depth := range []int{1000, 5000, 10000} {
		all := logAppendHistory(depth + 100)
		k := logAppendKernel{gitKernel{core.NewClient()}, all[depth:]}
		b.Run(fmt.Sprintf("Projection/%d", depth), func(b *testing.B) {
			in := logProjection{commits: all, current: "main"}
			for b.Loop() {
				graph, _, err := in.run(b.Context(), k, "", false)
				if err != nil || len(graph.Rows) != len(all) {
					b.Fatalf("projected %d rows: %v", len(graph.Rows), err)
				}
			}
		})
		b.Run(fmt.Sprintf("Page/%d", depth), func(b *testing.B) {
			ctx, cancel := context.WithCancel(b.Context())
			p := &project{ctx: ctx}
			a := &App{kernel: k, project: p}
			a.chat = a.newAgentChat()
			// The default limit is 5,000 commits, where the log stops growing.
			a.settings.GitLogLimit = len(all)
			wait := func() {
				deadline, stop := context.WithTimeout(context.Background(), 10*time.Second)
				defer stop()
				if err := a.tasks.running.WaitContext(deadline); err != nil {
					b.Fatal(err)
				}
			}
			defer wait()
			defer cancel()
			var publish time.Duration
			for b.Loop() {
				b.StopTimer()
				loaded := all[:depth:depth]
				p.log = gitLogState{started: true, commits: loaded, byHash: indexCommits(loaded), current: "main", hasMore: true, cursor: "next"}
				b.StartTimer()
				a.loadMoreLog(p)
				for range 2 { // history read, then projection
					wait()
					start := time.Now()
					a.drain()
					publish += time.Since(start)
				}
				if p.log.visibleRow(all[len(all)-1].Hash) != len(all)-1 || !p.log.currentRows[all[depth].Hash] {
					b.Fatal("appended page or branch highlights not published")
				}
			}
			b.ReportMetric(float64(publish.Nanoseconds())/float64(b.N), "publish-ns/op")
		})
	}
}
