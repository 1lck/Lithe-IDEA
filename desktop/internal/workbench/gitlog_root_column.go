package workbench

import (
	"math"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The root column of the commit list. In a folder with several repositories the left edge of each
// row is a strip in the color of the commit's repository, as IDEA marks a commit with the color of
// its root. A click on the strip widens it into a column that names the repositories, and a click on
// the column narrows it again, as a click on IDEA's root column does. Consecutive rows of one
// repository share one block of the column, which names the repository once: in the block's first
// row, or in its first row in view while the block starts above the top of the list. Which rows run
// together depends on the rows the list shows, after the filters and the order of the merged
// histories, so the view finds the runs as it paints; Core knows no more of them than the
// repository of each commit.

const (
	// logRootStripWidth is the narrow strip and its click target; the first lane's node, a HEAD
	// marker's ring included, starts past it, so a click on the node still chooses the commit.
	logRootStripWidth = 3
	// logRootPad is the room on either side of a name in the wide column, logRootGap the room between
	// the column and the graph, logRootRunGap the room between the blocks of two runs and
	// logRootRadius the rounding of a block's ends. logRootMaxWidth is the widest the column grows: a
	// longer name ends in an ellipsis and shows whole when hovered.
	logRootPad      = 8
	logRootGap      = 4
	logRootRunGap   = 2
	logRootRadius   = 4
	logRootMaxWidth = 160
	// logRootMinWidth is the narrowest the wide column gets, room for a few letters of a name, and
	// logRootSubjectMin the room it leaves a subject past the graph's six lanes: a row with less
	// keeps the narrow strip, so names never take the place of the subjects.
	logRootMinWidth   = 2*logRootPad + 24
	logRootSubjectMin = 80
	// logRootTintLight and logRootTintDark are how much of a repository's color its blocks mix into
	// the list's background in the light and the dark theme, so its name reads in the text color.
	logRootTintLight = 0.22
	logRootTintDark  = 0.34
)

// logRootColumn is what the commit list knows of its root column in the paint being drawn.
type logRootColumn struct {
	// width is the width of the wide column's blocks, 0 while the column is narrow or not shown. It
	// is the width the names ask for, fitted to the room of the rows the list painted last; want is
	// the width the names ask for and room the width of a row less its author and date columns at
	// the last paint, 0 before the first.
	width, want, room float32
	// chosen is the width a drag or a key gave the wide column, 0 while it takes the width of the
	// names (gitlog_columns.go).
	chosen float32
	// ids are the repositories the log walks, names their names and tips the tooltips of their cells,
	// narrow then wide, made for the fonts fonts and the language; nameWidth is the widest name.
	// single holds the ID of the one repository the log walks alone, so finding it allocates nothing.
	ids       []string
	names     []string
	tips      [][2]string
	nameWidth float32
	fonts     uint32
	language  i18n.Language
	single    [1]string
}

// offset is how far a row's graph starts from the row's left edge: past the column and the gap after
// it while the column is wide, at the edge otherwise, where the narrow strip lies over the graph's
// margin.
func (r *logRootColumn) offset() float32 {
	if r.width <= 0 {
		return 0
	}
	return r.width + logRootGap
}

// fit is the width of the wide column in a row whose width less its author and date columns is room:
// the width the names ask for, narrowed to leave the graph's six lanes and logRootSubjectMin to the
// subject, or 0 when even logRootMinWidth leaves them too little.
func (r *logRootColumn) fit(room float32) float32 {
	if r.want <= 0 {
		return 0
	}
	width := min(r.want, r.most(room))
	if width < logRootMinWidth {
		return 0
	}
	return width
}

// most is the widest the wide column gets in a row whose width less its author and date columns is
// room, leaving the graph's six lanes and logRootSubjectMin to the subject.
func (r *logRootColumn) most(room float32) float32 {
	graph := float32(math.Floor(float64(6*graphLaneSpacing+graphTextGap))) + 2
	return room - graph - logRootSubjectMin - logRootGap
}

// name is the name of the repository with ID and the tooltip of its cell while the column is wide or
// narrow. While the names are asked for and the rows have no room for them, the strip's tooltip is
// the repository's name.
func (r *logRootColumn) name(p *project, id string) (name, tip string) {
	i := slices.Index(r.ids, id)
	if i < 0 {
		// The log has not read the repositories it walks now yet.
		name = p.repositoryName(id)
		return name, name
	}
	switch {
	case r.width > 0:
		return r.names[i], r.tips[i][1]
	case r.want > 0:
		return r.names[i], r.names[i]
	}
	return r.names[i], r.tips[i][0]
}

// syncLogRootColumn brings the root column up to the repositories the log walks before the commit
// list is declared. It measures their names again only when they, the fonts or the language changed,
// so a paint of the list measures nothing.
func (a *App) syncLogRootColumn(canvas *gfx.Canvas, p *project) {
	r := &a.logView.root
	r.width, r.want = 0, 0
	if !rootNamesOffered(p) {
		return
	}
	ids := p.nested.chosen
	if !p.walksSeveral() {
		r.single[0] = p.logRepoID()
		ids = r.single[:]
	}
	fonts, language := canvas.FontGeneration(), a.language()
	stale := fonts != r.fonts || language != r.language || len(ids) != len(r.ids)
	for i := 0; !stale && i < len(ids); i++ {
		stale = ids[i] != r.ids[i] || p.repositoryName(ids[i]) != r.names[i]
	}
	if stale {
		r.fonts, r.language, r.nameWidth = fonts, language, 0
		r.ids, r.names, r.tips = r.ids[:0], r.names[:0], r.tips[:0]
		for _, id := range ids {
			name := p.repositoryName(id)
			r.ids, r.names = append(r.ids, id), append(r.names, name)
			r.tips = append(r.tips, [2]string{
				i18n.SharedFormat(language, "desktop.git.graph.showRootNames", map[string]string{"name": name}),
				i18n.SharedFormat(language, "desktop.git.graph.hideRootNames", map[string]string{"name": name}),
			})
			r.nameWidth = max(r.nameWidth, canvas.TextWidth(name, logFontSize))
		}
	}
	if p.log.rootNames {
		r.want = min(float32(math.Ceil(float64(r.nameWidth)))+2*logRootPad, logRootMaxWidth)
		if r.chosen > 0 {
			r.want = r.chosen
		}
		r.width = r.want
		if r.room > 0 {
			r.width = r.fit(r.room)
		}
	}
}

// rootNamesOffered reports that the commit list has a root column whose names a click or the commit
// menu shows and hides: in a folder with several repositories that the view shows in their colors.
func rootNamesOffered(p *project) bool {
	return p.workspaceMode() && p.nested.showColors
}

// drawLogRootCell declares the click target of a row's cell in the root column, whose commit is of
// the repository repo: the narrow strip, or the row's part of the wide column. A click widens or
// narrows the column; a secondary click opens the row's menu, as anywhere else on the row. The cells
// take no Tab stop: the column's state is a view setting, not a choice of each row, which the
// keyboard reaches in the commit menu instead.
func (a *App) drawLogRootCell(p *project, repo string, menu func(*ui.MenuItems)) {
	r := &a.logView.root
	if _, ok := p.repositorySlot(repo); !ok && r.width <= 0 || !p.workspaceMode() {
		return
	}
	width := float32(logRootStripWidth)
	if r.width > 0 {
		width = r.width
	}
	_, tip := r.name(p, repo)
	ui.Part("root")
	cell := ui.Slot().Absolute().Left(0).Top(0).Size(width, logRowHeight).
		HitWith(ui.ID(), tip, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, SkipTab: true}).
		Tooltip(tip)
	ui.ContextMenu(cell, menu)
	if cell.Clicked() {
		ui.After(func() {
			if a.project == p {
				p.log.rootNames = !p.log.rootNames
			}
		})
	}
}

// paintLogRootCell paints a row's part of the root column at the left of rect, the row index of the
// list whose commit is of the repository repo. The column keeps the list's background under a
// selected or current row. The repository's block takes its color, mixed into that background, or
// the hover color for a repository the view shows in no color; it is rounded and set apart from the
// next block where the run of the repository's rows starts and ends, and names the repository in the
// run's first row, or in its first row in view while the run starts above top, the top of the list.
func (a *App) paintLogRootCell(canvas *gfx.Canvas, rect gfx.Rect, top float32, index int, repo string) {
	p, r := a.project, &a.logView.root
	rows := p.log.graph.Rows
	dark := a.colors.Dark
	canvas.Fill(gfx.Rect{X: rect.X, Y: rect.Y, Width: min(r.offset(), rect.Width), Height: rect.Height}, a.colors.Ground)
	first := index == 0 || p.logCommitRepo(rows[index-1].CommitHash) != repo
	last := index+1 >= len(rows) || p.logCommitRepo(rows[index+1].CommitHash) != repo
	// Past the row's clip a block's corners are cut off, so it only rounds where its run ends.
	y0, y1 := rect.Y-logRootRadius, rect.Bottom()+logRootRadius
	if first {
		y0 = rect.Y + logRootRunGap/2
	}
	if last {
		y1 = rect.Bottom() - logRootRunGap/2
	}
	color := a.colors.Hover
	if slot, ok := p.repositorySlot(repo); ok {
		tint := float32(logRootTintLight)
		if dark {
			tint = logRootTintDark
		}
		color = repositoryColor(slot, dark).WithAlpha(tint).Over(a.colors.Ground)
	}
	block := gfx.Rect{X: rect.X, Y: y0, Width: min(r.width, rect.Width), Height: y1 - y0}
	canvas.Rounded(block, logRootRadius, color)
	if center := rect.Y + rect.Height/2; center >= top && (first || center-logRowHeight < top) {
		name, _ := r.name(p, repo)
		text := gfx.Rect{X: rect.X + logRootPad, Y: rect.Y, Width: block.Width - 2*logRootPad, Height: rect.Height}
		a.paintText(canvas, name, text, logFontSize, a.colors.Text, gfx.AlignStart)
	}
}

// listTop is the top of the region the canvas paints into now, the list's viewport for a row of the
// commit list: the lowest top of the open clips, or minus infinity without one.
func listTop(canvas *gfx.Canvas) float32 {
	top := float32(math.Inf(-1))
	for _, clip := range canvas.Clips() {
		top = max(top, clip.Bounds.Y)
	}
	return top
}
