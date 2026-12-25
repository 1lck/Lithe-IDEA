package workbench

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func logTestLocal(name string) core.GitReference {
	return core.GitReference{Kind: "local", FullName: "refs/heads/" + name, ShortName: name}
}

func TestLogRefRowsReuseAndInvalidate(t *testing.T) {
	p := &project{root: "project", log: newGitLogState()}
	a := &App{project: p, text: i18n.For(i18n.English)}
	l, v := &p.log, &a.logView
	one, two := logTestLocal("team/one"), logTestLocal("team/two")
	l.refs.References = []core.GitReference{one, two}
	var err error
	l.sections, l.current, err = buildReferenceSections(t.Context(), core.NewClient(), l.refs, nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func(query string, count int, labels ...string) {
		t.Helper()
		shown := a.buildLogRefRows(p, query)
		var got []string
		for _, r := range v.refItems {
			got = append(got, r.label)
		}
		if shown != count || !slices.Equal(got, labels) {
			t.Fatalf("query %q: shown %d, rows %q; want %d, %q", query, shown, got, count, labels)
		}
	}
	g := a.text.Git
	check("", 2, g.HeadRow, g.LocalGroup, "team", "one", "two")
	a.toggleLogRef(p, v.refItems[2], "")
	check("", 2, g.HeadRow, g.LocalGroup, "team")
	check("one", 1, g.LocalGroup, one.ShortName)
	// A filtered row on a cache hit must still reflect the live selection.
	first := v.refItems[1].ref
	v.refSel = one.FullName
	check("one", 1, g.LocalGroup, one.ShortName)
	if v.refItems[1].ref != first || !v.refNode(1).Selected {
		t.Fatal("filtered rows rebuilt or selection frozen")
	}
	check("two", 1, g.LocalGroup, two.ShortName)
	check("absent", 0)
	check("", 2, g.HeadRow, g.LocalGroup, "team")
	a.collapseLogRefs(p)
	check("", 2, g.HeadRow, g.LocalGroup)
	a.expandLogRefs(p)
	check("", 2, g.HeadRow, g.LocalGroup, "team", "one", "two")
	a.text = i18n.For(i18n.Chinese)
	g = a.text.Git
	check("", 2, g.HeadRow, g.LocalGroup, "team", "one", "two")
	root := p.logRepositoryRoot()
	org := branchOrgPrefs{favorites: map[string]bool{one.FullName: true}}
	a.applyLoadedBranchOrganization(p, root, org, nil, a.prepareBranchOrgRead(p, root))
	check("", 2, g.HeadRow, g.LocalGroup, one.ShortName, two.ShortName)
	l.favoritesOnly = true
	check("", 1, g.LocalGroup, one.ShortName)
	org.favorites = map[string]bool{two.FullName: true}
	a.storeBranchOrg(branchOrgRepoKey(p, root), org, true, false)
	check("", 1, g.LocalGroup, two.ShortName)
	org.groupByPrefix = true
	a.storeBranchOrg(branchOrgRepoKey(p, root), org, false, true)
	check("", 1, g.LocalGroup, "team", "two")
	l.favoritesOnly = false
	l.sections[0].nodes = []core.ReferenceTreeNode{{Name: "prioritized", Reference: new(1)}}
	check("", 2, g.HeadRow, g.LocalGroup, "prioritized")
	l.sections = [3]logSection{}
	check("", 0, g.HeadRow)
	for _, stale := range v.refItems[1:cap(v.refItems)] {
		if stale.ref != nil {
			t.Fatal("shrinking the result retained an obsolete reference")
		}
	}
}

func TestLogReferenceIndexReplacementMarksAndClose(t *testing.T) {
	h := perfHarness(t)
	h.open(t.TempDir())
	a, p := h.app, h.app.project
	p.log = newGitLogState()
	l, v := &p.log, &a.logView
	main, topic := logTestLocal("main"), logTestLocal("topic")
	main.IsCurrent, main.UpstreamShortName = true, "origin/main"
	remote := core.GitReference{Kind: "remote", FullName: "refs/remotes/origin/main", ShortName: "origin/main"}
	tag := core.GitReference{Kind: "tag", FullName: "refs/tags/v1", ShortName: "v1"}
	l.refs.References = []core.GitReference{tag, remote, main, topic}
	var err error
	l.sections, l.current, err = buildReferenceSections(t.Context(), core.NewClient(), l.refs, nil)
	if err != nil {
		t.Fatal(err)
	}
	v.syncLogRefMarks(p)
	v.refMarks = map[string]bool{"HEAD": true, tag.FullName: true, topic.FullName: true, remote.FullName: true, main.FullName: true}
	a.buildLogRefRows(p, "main")
	v.syncLogRefMarks(p)
	if got, head := v.markedLogRefs(p); !head || !slices.Equal(got, []core.GitReference{main, topic, remote, tag}) {
		t.Fatalf("marks lost section order or filtered rows: %v HEAD=%v", got, head)
	}
	if batch, skipped, several := a.logChosenBranches(p); !several || skipped != 3 || !slices.Equal(batch, []core.GitReference{topic, remote}) {
		t.Fatalf("delete batch=%v skipped=%d several=%v", batch, skipped, several)
	}
	if l.currentReference() != main || v.upstreams(l)["main"] != "origin/main" {
		t.Fatal("wrong initial branch or upstream")
	}
	main.UpstreamShortName, main.Ahead = "other/main", 5
	l.sections[0].refs = []core.GitReference{main, logTestLocal("next")}
	a.buildLogRefRows(p, "main")
	if v.refItems[1].ref.Ahead != 5 || v.upstreams(l)["main"] != "other/main" {
		t.Fatal("same-length section replacement left stale rows or upstream")
	}
	v.syncLogRefMarks(p)
	if _, ok := l.findReference(topic.FullName); ok || v.refMarks[topic.FullName] {
		t.Fatal("removed topic remained indexed or marked")
	}
	l.refs.References = []core.GitReference{tag, remote, topic, main}
	if l.currentReference() != main {
		t.Fatal("same-length reference replacement left stale current branch")
	}
	l.refs.References = []core.GitReference{tag, remote, topic}
	if l.currentReference() != headReference {
		t.Fatal("detached head should not use a stale local branch")
	}
	l.started = true
	a.layout.gitTab = gitTabLog
	a.reduceChrome(core.SetChromeOpen(itemGit, true))
	perfPaint(t, h)
	if v.refKey.project != p || len(v.refItems) == 0 {
		t.Fatal("missing reference rows before hiding Git Log")
	}
	a.reduceChrome(core.SetChromeOpen(itemGit, false))
	perfPaint(t, h)
	if v.refItems != nil || v.refKey.project != nil {
		t.Fatal("hidden Git Log retained reference rows")
	}
	a.reduceChrome(core.SetChromeOpen(itemGit, true))
	perfPaint(t, h)
	a.closeProject()
	h.awaitClosed(t)
	if l.refIndex != nil || v.refItems != nil || v.refKey.project != nil || v.refScope.p != nil || v.upstreamFor.first != nil {
		t.Fatal("closed project retained Git Log references")
	}
}

type nestedLogRefsKernel struct {
	*core.Client
	branch string
}

func (k *nestedLogRefsKernel) GitReferences(context.Context, string) (core.GitReferences, error) {
	return core.GitReferences{References: []core.GitReference{logTestLocal(k.branch)}}, nil
}

func TestLogRefRowsNestedPublication(t *testing.T) {
	k := &nestedLogRefsKernel{Client: core.NewClient()}
	p := &project{ctx: t.Context(), log: newGitLogState()}
	p.nested.repos = []nestedRepo{{id: "a", name: "A", root: "a"}, {id: "b", name: "B", root: "b"}}
	p.nested.logRepo = "a"
	p.nested.showColors, p.nested.slots = true, map[string]int{"b": 1}
	a := &App{project: p, kernel: k, text: i18n.For(i18n.English), now: time.Now}
	a.chat = a.newAgentChat()
	t.Cleanup(func() { waitForLogCursorLifecycle(t, a) })
	// Keep preferences unchanged while the result lands, so the only reason
	// for a rebuild is the nested reference publication, not a preference read.
	a.storeBranchOrg("b", defaultBranchOrgPrefs(), true, true)
	for _, name := range []string{"first", "second"} {
		k.branch = name
		a.loadNestedReferences(p)
		a.buildLogRefRows(p, "")
		waitForLogCursorLifecycle(t, a)
		a.drain()
		shown := a.buildLogRefRows(p, "")
		rows := a.logView.refItems
		if shown != 1 || len(rows) != 5 || rows[4].kind != logRefForeign || rows[4].repo != "b" || rows[4].label != name {
			t.Fatalf("after publishing %q: %d, %+v", name, shown, rows)
		}
	}
	a.colors.Dark = true
	a.buildLogRefRows(p, "")
	if a.logView.refItems[2].tint != repositoryColor(1, true) {
		t.Fatal("repository tint did not follow theme")
	}
	a.collapseLogRefs(p)
	if shown := a.buildLogRefRows(p, ""); shown != 1 || len(a.logView.refItems) != 3 {
		t.Fatal("collapsed repositories lost count or kept children")
	}
	if shown := a.buildLogRefRows(p, "second"); shown != 1 || len(a.logView.refItems) != 3 || a.logView.refItems[0].repo != "b" {
		t.Fatal("query failed to open only matching repository")
	}
	p.nested.logRepo = "b"
	if shown := a.buildLogRefRows(p, "second"); shown != 0 || len(a.logView.refItems) != 0 {
		t.Fatal("stale foreign result after switching active repository")
	}
}

func TestLogSelectedLabelsUseProjectedRepositoryKey(t *testing.T) {
	l := newGitLogState()
	l.setMerged([]core.GitCommit{{Hash: "same"}, {Hash: "same"}}, []logOrigin{{key: "same@a"}, {key: "same@b", walk: 1}}, nil)
	l.selected = "same@b"
	rows := []core.GraphRow{
		{CommitHash: "same@a", Labels: []core.GraphLabel{{Title: "A"}}},
		{CommitHash: "same@b", Labels: []core.GraphLabel{{Title: "B"}}},
	}
	in := logProjection{commits: l.commits, origins: l.origins}
	for _, visible := range [][]core.GraphRow{rows, rows[1:], rows[:1], nil} {
		l.setGraph(core.Graph{Rows: visible})
		l.projectedRows = in.indexProjectedRows(visible, l.byHash)
		var want []core.GraphLabel
		if len(visible) > 0 && visible[len(visible)-1].CommitHash == l.selected {
			want = rows[1].Labels
		}
		if got := l.selectedLabels(); !slices.Equal(got, want) {
			t.Fatalf("labels %v, want %v for rows %v", got, want, visible)
		}
	}
}
