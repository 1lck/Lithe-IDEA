package workbench

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// rootColumnLog is a log that walks the repositories alpha and beta together, its rows of the
// repositories walk, in order, and a page that paints the commit list as drawLogList does.
func rootColumnLog(t *testing.T, walk ...int) (*App, *ui.Page) {
	t.Helper()
	theme, colors := lightLook()
	p := &project{log: newGitLogState()}
	p.nested = nestedState{
		repos:      []nestedRepo{{id: "a", name: "alpha"}, {id: "b", name: "beta"}},
		showColors: true, slots: map[string]int{"a": 0, "b": 1}, logRepo: "a", chosen: []string{"a", "b"},
	}
	l := &p.log
	l.walks = []logWalk{{id: "a"}, {id: "b"}}
	var commits []core.GitCommit
	var origins []logOrigin
	for i, w := range walk {
		key := fmt.Sprintf("commit-%d", i)
		commits = append(commits, core.GitCommit{Hash: key, Subject: key})
		origins = append(origins, logOrigin{walk: w, key: key})
		l.graph.Rows = append(l.graph.Rows, core.GraphRow{CommitHash: key, ColorID: 1, PrintElements: []core.GraphElement{{Position: 0, ColorID: 1, Direction: "down"}}})
	}
	l.setMerged(commits, origins, nil)
	a := &App{theme: theme, colors: colors, project: p, sessions: &windowSessions{}, systemLanguage: i18n.English}
	v := &a.logView
	rows := l.graph.Rows
	page := ui.NewPage(ui.PageConfig{Theme: &a.theme, View: func(c ui.C) {
		a.syncLogRootColumn(c.Canvas(), p)
		v.graphHover.rows = v.graphHover.rows[:0]
		ui.List(c, &v.commits, len(rows), func(row ui.ListRow) {
			row.Element.Height(logRowHeight).FillWidth().Draw(v.rowPainter(a, row.Index))
			a.drawLogRootCell(row.C, p, p.logCommitRepo(rows[row.Index].CommitHash), func(*ui.MenuItems) {})
		}).Fill()
	}})
	return a, page
}

// rootNameRows are the rows of the commit list whose cell of the root column shows a text among
// texts, with the text, found by the rows the last paint laid out.
func rootNameRows(v *logView, texts []gfx.Text) map[int]string {
	named := map[int]string{}
	for _, text := range texts {
		middle := text.Bounds.Y + text.Bounds.Height/2
		for _, row := range v.graphHover.rows {
			left := row.rect.X - v.root.offset()
			if middle >= row.rect.Y && middle < row.rect.Y+logRowHeight && text.Bounds.X >= left && text.Bounds.X < row.rect.X {
				named[row.index] = text.Value
			}
		}
	}
	return named
}

func TestLogRootColumnNamesEachRunOfARepositoryOnce(t *testing.T) {
	a, page := rootColumnLog(t, 0, 0, 1, 1, 1, 0)
	v, l := &a.logView, &a.project.log
	var canvas gfx.Canvas
	canvas.SetPixelScale(2)
	size := gfx.Size{Width: 480, Height: 6 * logRowHeight}
	page.Paint(&canvas, size)
	if v.root.width != 0 || len(rootNameRows(v, canvas.Texts())) != 0 {
		t.Fatalf("the narrow strip names repositories: width %g, names %v", v.root.width, rootNameRows(v, canvas.Texts()))
	}
	narrow := v.graphHover.rows[0].rect.X
	if v.graphHover.rows[0].inset == 0 {
		t.Fatal("the narrow strip leaves the graph's hover no inset")
	}

	l.rootNames = true
	canvas.Reset()
	page.Paint(&canvas, size)
	if v.root.width <= 2*logRootPad || v.root.width > logRootMaxWidth {
		t.Fatalf("the wide column is %g wide", v.root.width)
	}
	if len(v.graphHover.rows) != 6 {
		t.Fatalf("painted %d rows, want 6", len(v.graphHover.rows))
	}
	for _, row := range v.graphHover.rows {
		if row.rect.X != narrow+v.root.offset() || row.inset != 0 {
			t.Fatalf("row %d's graph starts at %g with inset %g, want %g past the column", row.index, row.rect.X, row.inset, narrow+v.root.offset())
		}
	}
	want := map[int]string{0: "alpha", 2: "beta", 5: "alpha"}
	if got := rootNameRows(v, canvas.Texts()); !maps.Equal(got, want) {
		t.Fatalf("the column names rows %v, want each run named once at its start: %v", got, want)
	}
	// Each run is one block: its rows' parts join, rounded and set apart only where the run ends.
	blocks := map[gfx.Color]int{}
	for _, rect := range canvas.Rectangles() {
		if rect.Radius == logRootRadius && rect.Bounds.Width <= v.root.width+1 {
			blocks[rect.Color]++
		}
	}
	alpha := repositoryColor(0, false).WithAlpha(logRootTintLight).Over(a.colors.Ground)
	beta := repositoryColor(1, false).WithAlpha(logRootTintLight).Over(a.colors.Ground)
	if blocks[alpha] != 3 || blocks[beta] != 3 {
		t.Fatalf("block parts by color %v, want three of alpha and three of beta", blocks)
	}
	for _, rect := range canvas.Rectangles() {
		if rect.Color != beta || rect.Radius != logRootRadius {
			continue
		}
		top := v.graphHover.rows[2].rect.Y
		if rect.Bounds.Y < top-logRootRadius-1 || rect.Bounds.Y > top+logRowHeight {
			continue
		}
		if !rect.HasClip || rect.ClipOf.X > v.graphHover.rows[2].rect.X-v.root.offset()+.5 {
			t.Fatalf("beta's block is not clipped to its row: %+v", rect)
		}
	}

	// Scrolled to the middle of beta's run, the first row in view names it. The list is painted at the
	// shorter height first, so the scroll it is asked for fits the viewport it measured.
	short := gfx.Size{Width: size.Width, Height: 2 * logRowHeight}
	canvas.Reset()
	page.Paint(&canvas, short)
	v.commits.ScrollTo(3, ui.ListStart)
	for range 2 {
		canvas.Reset()
		page.Paint(&canvas, short)
	}
	// The list also paints two rows past either end of its viewport, clipped out of view: beta's first
	// row above it goes unnamed, and alpha's next run below it starts with its name as ever.
	if i := slices.IndexFunc(v.graphHover.rows, func(row logGraphRowBounds) bool { return row.index == 3 }); i < 0 || v.graphHover.rows[i].rect.Y != 0 {
		t.Fatalf("row 3 is not at the top of the list: %+v", v.graphHover.rows)
	}
	if got := rootNameRows(v, canvas.Texts()); !maps.Equal(got, map[int]string{3: "beta", 5: "alpha"}) {
		t.Fatalf("scrolled into beta's run the column names rows %v, want row 3 named beta and row 5 alpha", got)
	}
}

func TestLogRootColumnTipsFollowTheLanguage(t *testing.T) {
	a, page := rootColumnLog(t, 0, 1)
	var canvas gfx.Canvas
	page.Paint(&canvas, gfx.Size{Width: 480, Height: 2 * logRowHeight})
	labeled := func(label string) bool {
		return slices.ContainsFunc(canvas.Hits(), func(hit gfx.Hit) bool { return hit.Label == label })
	}
	show := i18n.SharedFormat(i18n.English, "desktop.git.graph.showRootNames", map[string]string{"name": "beta"})
	if !labeled(show) {
		t.Fatalf("beta's strip is not labeled %q", show)
	}
	a.settings.Language = "zh-Hans"
	a.project.log.rootNames = true
	canvas.Reset()
	page.Paint(&canvas, gfx.Size{Width: 480, Height: 2 * logRowHeight})
	hide := i18n.SharedFormat(i18n.Chinese, "desktop.git.graph.hideRootNames", map[string]string{"name": "beta"})
	if !labeled(hide) {
		t.Fatalf("beta's cell is not labeled %q after switching to Chinese", hide)
	}
}

// A click on the strip of a repository's commit widens it into the column of names and a click on the
// column narrows it again, in the log of a folder whose repositories it walks together.
func TestWorkspaceLogRootColumnWidensOnClick(t *testing.T) {
	// Fixed dates: beta's two later commits are the newest rows of the merged list and run together.
	at := func(date string) {
		t.Setenv("GIT_AUTHOR_DATE", date)
		t.Setenv("GIT_COMMITTER_DATE", date)
	}
	at("2026-11-09T09:00:00")
	parent := newWorkspaceFolder(t, "alpha", "beta")
	for _, date := range []string{"2026-11-10T09:00:00", "2026-11-11T09:00:00"} {
		at(date)
		gitRun(t, filepath.Join(parent, "beta"), "commit", "--allow-empty", "-m", "beta on "+date)
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openWorkspaceFolder(parent)
	h.app.layout.gitTab = gitTabLog
	if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
		h.click(center(h.button(itemGit)))
	}
	alphaID := repositoryID(t, p, "alpha")
	h.settleUntil("alpha's history", func() bool { return p.logRepoID() == alphaID && !p.log.loading && len(p.log.graph.Rows) == 1 })
	lang, choose := h.app.language(), h.app.text.Git.Repositories.Choose
	h.click(center(h.hitLabeled(choose)))
	h.click(center(h.hitLabeled(i18n.SharedFormat(lang, "desktop.nested.rootToggle", map[string]string{"name": "beta"}))))
	h.settleUntil("both histories in one list", func() bool { return p.walksSeveral() && !p.log.loading && len(p.log.graph.Rows) == 4 })
	h.click(center(h.hitLabeled(choose)))
	h.settle()

	v := &h.app.logView
	narrow := v.graphHover.rows[0].rect.X
	strip := h.hitLabeled(i18n.SharedFormat(lang, "desktop.git.graph.showRootNames", map[string]string{"name": "beta"}))
	if strip.Width > logRootStripWidth+.5 {
		t.Fatalf("the narrow strip's target is %g wide", strip.Width)
	}
	h.click(center(strip))
	h.settle()
	if !p.log.rootNames || v.root.width == 0 {
		t.Fatal("a click on the strip does not widen the root column")
	}
	if got := v.graphHover.rows[0].rect.X; got != narrow+v.root.offset() {
		t.Fatalf("the graph starts at %g after widening, want %g", got, narrow+v.root.offset())
	}
	// Each run of one repository's rows is named once, at its start.
	want := map[int]string{}
	rows := p.log.graph.Rows
	for i, row := range rows {
		if id := p.logCommitRepo(row.CommitHash); i == 0 || id != p.logCommitRepo(rows[i-1].CommitHash) {
			want[i] = p.repositoryName(id)
		}
	}
	if len(want) >= len(rows) || want[0] != "beta" {
		t.Fatalf("the merged rows start runs %v, want beta's newest commits to run together", want)
	}
	if got := rootNameRows(v, h.driver.Snapshot().Texts); !maps.Equal(got, want) {
		t.Fatalf("the wide column names rows %v, want %v", got, want)
	}
	h.click(center(h.hitLabeled(i18n.SharedFormat(lang, "desktop.git.graph.hideRootNames", map[string]string{"name": "alpha"}))))
	h.settle()
	if p.log.rootNames || v.root.width != 0 || v.graphHover.rows[0].rect.X != narrow {
		t.Fatal("a click on the wide column does not narrow it back to the strip")
	}
	// The keyboard reaches the column in the commit menu, as the strip takes no Tab stop.
	item := i18n.Shared(lang, "desktop.git.graph.rootNames")
	for _, want := range []bool{true, false} {
		h.rightClickAt(v.graphHover.rows[0].rect)
		h.click(center(h.menuItemHit(item)))
		h.settle()
		if p.log.rootNames != want || (v.root.width > 0) != want {
			t.Fatalf("the commit menu's %q leaves the names shown %v, want %v", item, p.log.rootNames, want)
		}
	}
}

// subjectWidth is the width of the rectangle the subject of the commit list's row index was painted
// in, found by its text, 0 when the row painted no subject.
func subjectWidth(canvas *gfx.Canvas, index int) float32 {
	for _, text := range canvas.Texts() {
		if text.Value == fmt.Sprintf("commit-%d", index) {
			return text.Bounds.Width
		}
	}
	return 0
}

// A list too narrow for names and subjects both keeps the narrow strip, which names the repository in
// its tooltip, and widens into the column once it is wide enough again.
func TestLogRootColumnLeavesTheSubjectsRoom(t *testing.T) {
	a, page := rootColumnLog(t, 0, 1)
	v := &a.logView
	a.project.log.rootNames = true
	var canvas gfx.Canvas
	paint := func(width float32) {
		canvas.Reset()
		page.Paint(&canvas, gfx.Size{Width: width, Height: 2 * logRowHeight})
	}
	// 420 points leave a subject some room past the graph, short of the room the column also needs.
	const narrow = 420
	paint(narrow)
	paint(narrow)
	if v.root.width != 0 || v.root.offset() != 0 {
		t.Fatalf("a list %d wide gives the column %g", narrow, v.root.width)
	}
	if subjectWidth(&canvas, 1) <= 0 {
		t.Fatal("the narrow list paints no subject with the names asked for")
	}
	if v.graphHover.rows[0].inset == 0 {
		t.Fatal("the narrow list paints no strip with the names asked for")
	}
	if !slices.ContainsFunc(canvas.Hits(), func(hit gfx.Hit) bool { return hit.Label == "beta" }) {
		t.Fatal("the strip's tooltip does not name beta while the names have no room")
	}

	paint(720)
	paint(720)
	if v.root.width <= 0 {
		t.Fatal("a list 720 wide does not widen the column")
	}
	if w := subjectWidth(&canvas, 1); w <= 0 {
		t.Fatal("the wide column takes the subject's place")
	}
	// Narrowed again in one step, the paint fits the column at once, before the list is declared anew.
	canvas.Reset()
	page.Paint(&canvas, gfx.Size{Width: narrow, Height: 2 * logRowHeight})
	if v.root.width != 0 || subjectWidth(&canvas, 1) <= 0 {
		t.Fatalf("narrowed in one step the column is %g wide and the subject %g", v.root.width, subjectWidth(&canvas, 1))
	}
}
