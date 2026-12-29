package workbench

import (
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// BenchmarkGitLogSteady measures redraws, not repository I/O, projection or first paint.
// Keep the selection at the end of both lists and the viewport at the start.
func BenchmarkGitLogSteady(b *testing.B) {
	const branches, commits = 10000, 50000
	refs := core.GitReferences{References: make([]core.GitReference, branches)}
	for i := range refs.References {
		name := fmt.Sprintf("team%03d/topic%05d", i/100, i)
		refs.References[i] = core.GitReference{Kind: "local", ShortName: name, FullName: "refs/heads/" + name, IsCurrent: i == branches-1}
	}
	sections, current, err := buildReferenceSections(b.Context(), core.NewClient(), refs, nil)
	if err != nil {
		b.Fatal(err)
	}
	setup := func(a *App, p *project) {
		l, v := &p.log, &a.logView
		l.started, l.refs, l.sections, l.current = true, refs, sections, current
		l.refSelected = refs.References[branches-2].FullName
		v.syncLogRefMarks(p)
		v.refMarks = map[string]bool{l.refSelected: true, refs.References[branches-3].FullName: true}
	}
	for _, query := range []string{"", "topic09"} {
		b.Run("Rows10k/query="+query, func(b *testing.B) {
			a, p := &App{text: i18n.For(i18n.English)}, &project{log: newGitLogState()}
			setup(a, p)
			want := branches
			if query != "" {
				want = 1000
			}
			if got := a.buildLogRefRows(p, query); got != want {
				b.Fatalf("shown = %d, want %d", got, want)
			}
			for b.Loop() {
				a.buildLogRefRows(p, query)
			}
		})
	}
	b.Run("Selection10k", func(b *testing.B) {
		a, p := &App{text: i18n.For(i18n.English)}, &project{log: newGitLogState()}
		setup(a, p)
		if marked, _ := a.logView.markedLogRefs(p); len(marked) != 2 {
			b.Fatalf("marked = %d, want 2", len(marked))
		}
		for b.Loop() {
			a.logView.syncLogRefMarks(p)
			a.logView.markedLogRefs(p)
			p.log.primaryComparison()
		}
	})
	b.Run("Paint10kRefs50kCommits", func(b *testing.B) {
		h := perfHarness(b)
		h.open(b.TempDir())
		h.settleChain()
		a, p := h.app, h.app.project
		p.git.loaded, p.git.status.RepositoryRoot = true, p.root
		a.reduceChrome(core.SetChromeOpen(itemGit, true))
		a.layout.gitTab = gitTabLog
		setup(a, p)
		l := &p.log
		l.commits = make([]core.GitCommit, commits)
		l.byHash = make(map[string]int, commits)
		l.graph.Rows = make([]core.GraphRow, commits)
		for i := range commits {
			hash := fmt.Sprintf("%040x", i+1)
			l.commits[i] = core.GitCommit{Hash: hash, ShortHash: hash[:8], Subject: "Topic"}
			l.byHash[hash] = i
			l.graph.Rows[i] = core.GraphRow{CommitHash: hash, LaneCount: 1}
		}
		l.selected = l.commits[commits-1].Hash
		l.graph.Rows[commits-1].Labels = []core.GraphLabel{{Kind: "tag", Title: "release"}}
		l.detail, l.filesState = &core.GitCommitDetail{Commit: l.commits[commits-1]}, logFilesReady
		perfPaint(b, h)
		perfPaint(b, h)
		if len(a.logView.refItems) < branches || a.logView.detailHash != l.selected || len(a.logView.refMarks) != 2 {
			b.Fatalf("painted rows=%d marks=%d detail=%q, want all branches, two marks and last commit", len(a.logView.refItems), len(a.logView.refMarks), a.logView.detailHash)
		}
		for b.Loop() {
			perfPaint(b, h)
		}
	})
}
