package workbench

import (
	"math"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file draws the three-pane merge of the conflict dialog, as IDEA lays it out: the whole
// ours version on the left, the working document in the centre and the whole theirs version on
// the right. Bands join each difference across the gaps; a conflict is red, one Core can resolve
// on its own green, and a change the result already took from one side blue. The gaps carry the
// controls of each conflict: take the side, take both with that side first, or take what Core
// resolved. The centre's scroll drives the sides, and a side scrolled by the user drives the rest.

const (
	// gitMergeGap is the width of a gap between two panes: room for two controls and the band.
	gitMergeGap = 56
	// gitMergeHeader is the height of the title above each pane.
	gitMergeHeader = 32
)

// gitMergePane is one read-only side of the merge.
type gitMergePane struct {
	view  *editorview.View
	label string
	ours  bool
	hit   gfx.ID
	input ui.Handlers
	draw  func(*ui.DrawContext)
	// x and y are the scroll the merge last saw the pane at: a scroll that differs is the
	// user's, and the rest follows it.
	x, y float32
	// decorated and palette are what the tints were last set from.
	decorated *core.MergeLayout
	palette   diffPalette
}

// gitMergeGapState is one gap's input: its clicks name a control of a conflict.
type gitMergeGapState struct {
	handlers ui.Handlers
	draw     func(*ui.DrawContext)
}

// gitMergePane makes the editor of one side of s; a side Git has no version of, because that
// side deleted the file, is shown empty.
func (a *App) gitMergePane(s *gitConflictSelection, text *string, ours bool) *gitMergePane {
	lang := a.language()
	label := i18n.Shared(lang, "desktop.gitMerge.theirs") + " " + s.path
	if ours {
		label = i18n.Shared(lang, "desktop.gitMerge.ours") + " " + s.path
	}
	grammar := a.gitMergeGrammar(s)
	pane := &gitMergePane{label: label, ours: ours}
	pane.view = editorview.New(editorview.Config{Label: label, Content: editorview.Prepare([]byte(deref(text))), Syntax: grammar, Notify: a.invalidator.Invalidate})
	pane.view.SetReadOnly(true)
	pane.view.SetWrap(false)
	pane.view.SetMinimap(false)
	v := pane.view
	pane.input = ui.Handlers{
		Role: gfx.RoleTerminal,
		Key: func(event gfx.KeyEvent) gfx.EventResult {
			result, _ := v.Key(event)
			return result
		},
		Pointer: func(event gfx.PointerEvent) gfx.EventResult {
			result, _ := v.Pointer(event)
			return result
		},
		Scroll: func(event gfx.ScrollEvent) gfx.EventResult {
			result, _ := v.Scroll(event)
			return result
		},
		Text: v.TextInput,
	}
	return pane
}

// gitMergeGrammar is the grammar of the selected file's document, so the sides are colored as
// the result is.
func (a *App) gitMergeGrammar(s *gitConflictSelection) *syntax.Syntax {
	if p := a.project; p != nil {
		if d := p.docs.find(s.document); d != nil {
			return d.grammar
		}
	}
	return nil
}

// gitMergeShortcut gives the editor chords pressed in a side of the merge, such as copy and
// select all, to that side.
func (a *App) gitMergeShortcut(event gfx.KeyEvent) (gfx.EventResult, bool) {
	p := a.project
	if p == nil || p.gitHistory.conflicts.selection == nil {
		return gfx.EventResult{}, false
	}
	m := &p.gitHistory.conflicts.selection.merge
	for _, pane := range []*gitMergePane{m.ours, m.theirs} {
		if pane != nil && pane.view.Owns(event.Target) {
			return pane.view.Shortcut(event)
		}
	}
	return gfx.EventResult{}, false
}

// gitMergeView declares the merge of the selected file d: the toolbar, then the three panes with
// the gaps between them. Until the index versions arrive, or when they cannot be read, the
// result is shown alone.
func (a *App) gitMergeView(p *project, d *document, s *gitConflictSelection) {
	m := &s.merge
	root := p.gitHistory.conflicts.root
	if !m.requested {
		a.requestGitMergeVersions(p, root, s)
	} else if m.loaded && !m.pending && (m.version != d.view.Revision() || m.laidOutWhitespace != m.ignoreWhitespace || m.layout == nil && !m.layoutFailed) {
		a.scheduleGitMergeLayout(p, d, s)
	}
	a.tintGitMergeResult(d, m)
	sides := m.loaded && m.ours != nil && m.theirs != nil
	ui.Column().Fill().MinWidth(0).Children(func() {
		if sides {
			a.gitMergeToolbar(p, d, s)
			ui.Divider()
		}
		// The centre keeps the same widget path whether the sides are shown or not.
		ui.Row().Fill().Children(func() {
			if sides {
				a.gitMergeSideColumn(p, d, s, m.ours)
				a.gitMergeGapColumn(p, d, s, true)
			}
			ui.Part("result")
			ui.Column().FillHeight().Grow(1).Basis(0).MinWidth(0).Background(a.colors.Editor).Children(func() {
				a.gitMergeHeaderRow(i18n.Shared(a.language(), "desktop.gitMerge.result"), "", func() {
					ui.Button(i18n.Shared(a.language(), "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
						Tooltip(i18n.Shared(a.language(), "desktop.gitMerge.help"))
				})
				a.documentView(d.group, d)
			})
			if sides {
				a.gitMergeGapColumn(p, d, s, false)
				a.gitMergeSideColumn(p, d, s, m.theirs)
			}
		})
	})
}

// gitMergeHeaderRow declares the title above a pane: its name, a subtle detail such as the
// branch, and trailing controls.
func (a *App) gitMergeHeaderRow(title, detail string, trailing func()) {
	ui.Row().FillWidth().Height(gitMergeHeader).Shrink(0).PadX(10).Gap(6).Items(ui.Center).Background(a.colors.Panel).Children(func() {
		ui.Text(title).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Shrink(0)
		if detail != "" {
			ui.Text(detail).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().MinWidth(0)
		}
		ui.Spacer()
		if trailing != nil {
			trailing()
		}
	})
}

// gitMergeToolbar declares the actions on every conflict of the file and the whitespace toggle.
func (a *App) gitMergeToolbar(p *project, d *document, s *gitConflictSelection) {
	m, lang := &s.merge, a.language()
	can := a.canAcceptGitMerge(p, d, s)
	conflicts := 0
	if m.layout != nil {
		conflicts = len(m.layout.Blocks)
	}
	resolvable := m.resolvable()
	ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).PadX(10).PadY(6).Background(a.colors.Panel).Children(func() {
		simple := i18n.SharedFormat(lang, "desktop.gitMerge.resolveSimple", map[string]string{"count": strconv.Itoa(resolvable)})
		ui.Part("resolveSimple")
		if ui.Button(simple).Icon(icons.Sparkles).Small().Primary().Disabled(!can || resolvable == 0).
			Tooltip(i18n.Shared(lang, "desktop.gitMerge.resolveSimpleHint")).Clicked() {
			ui.After(func() { a.acceptGitMerge(p, d, s, gitMergeBlocks(m.layout, gitMergeResolved), gitMergeResolved) })
		}
		ui.Part("acceptAllOurs")
		if ui.Button(i18n.Shared(lang, "desktop.gitMerge.acceptAllOurs")).Icon(icons.ChevronRight).Small().Outline().Disabled(!can || conflicts == 0).Clicked() {
			ui.After(func() { a.acceptGitMerge(p, d, s, gitMergeBlocks(m.layout, gitMergeOurs), gitMergeOurs) })
		}
		ui.Part("acceptAllTheirs")
		if ui.Button(i18n.Shared(lang, "desktop.gitMerge.acceptAllTheirs")).Icon(icons.ChevronLeft).Small().Outline().Disabled(!can || conflicts == 0).Clicked() {
			ui.After(func() { a.acceptGitMerge(p, d, s, gitMergeBlocks(m.layout, gitMergeTheirs), gitMergeTheirs) })
		}
		ui.Part("whitespace")
		if ui.Checkbox(&m.ignoreWhitespace, i18n.Shared(lang, "desktop.gitMerge.ignoreWhitespace")).Changed() {
			a.invalidator.Invalidate()
		}
		ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
			Tooltip(i18n.Shared(lang, "desktop.gitMerge.ignoreWhitespaceHint"))
		ui.Spacer()
		switch {
		case m.layoutFailed:
			ui.Text(i18n.Shared(lang, "desktop.gitMerge.layoutFailed")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Warning).Ellipsis().MinWidth(0)
		case m.layout != nil && conflicts == 0:
			ui.Icon(icons.CircleCheck).Size(14, 14).Color(a.colors.Success).Shrink(0)
			ui.Text(i18n.Shared(lang, "desktop.gitMerge.allResolved")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().MinWidth(0)
		case m.layout != nil:
			legend := i18n.SharedFormat(lang, "desktop.gitMerge.summary", map[string]string{"conflicts": strconv.Itoa(conflicts), "resolvable": strconv.Itoa(resolvable)})
			ui.Text(legend).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().MinWidth(0)
		}
	})
}

// gitMergeSideColumn declares one side: its title, with the label Git gave the side, and its
// editor.
func (a *App) gitMergeSideColumn(p *project, d *document, s *gitConflictSelection, pane *gitMergePane) {
	m, lang := &s.merge, a.language()
	title, name := i18n.Shared(lang, "desktop.gitMerge.theirs"), "mergetheirs"
	if pane.ours {
		title, name = i18n.Shared(lang, "desktop.gitMerge.ours"), "mergeours"
	}
	detail := ""
	if m.layout != nil && len(m.layout.Blocks) > 0 {
		detail = m.layout.Blocks[0].TheirsLabel
		if pane.ours {
			detail = m.layout.Blocks[0].OursLabel
		}
	}
	ui.Key(name)
	ui.Column().FillHeight().Grow(1).Basis(0).MinWidth(0).Background(a.colors.Editor).Children(func() {
		a.gitMergeHeaderRow(title, detail, nil)
		if pane.draw == nil {
			pane.draw = func(dc *ui.DrawContext) { a.drawGitMergePane(dc, d, s, pane) }
		}
		ui.Part(name)
		pane.hit = ui.ID()
		ui.Part(name)
		ui.Control(pane.label, &pane.input).Grow(1).Basis(0).FillWidth().Draw(pane.draw)
	})
}

// gitMergeGapColumn declares the gap between the result and the ours side, when ours, else the
// theirs side.
func (a *App) gitMergeGapColumn(p *project, d *document, s *gitConflictSelection, ours bool) {
	gap, name := &s.mergeGaps[1], "mergegaptheirs"
	if ours {
		gap, name = &s.mergeGaps[0], "mergegapours"
	}
	if gap.draw == nil {
		gap.handlers = ui.Handlers{
			Role: gfx.RoleGroup,
			// The wheel over a gap scrolls the result, and the sides follow it.
			Scroll: func(event gfx.ScrollEvent) gfx.EventResult {
				result, _ := d.view.Scroll(event)
				return result
			},
		}
		gap.draw = func(dc *ui.DrawContext) { a.drawGitMergeGap(dc, p, d, s, gap, ours) }
	}
	ui.Key(name)
	ui.Column().Width(gitMergeGap).FillHeight().Shrink(0).Background(a.colors.Editor).Children(func() {
		ui.Row().FillWidth().Height(gitMergeHeader).Shrink(0).Background(a.colors.Panel)
		ui.Part(name)
		ui.Control(i18n.Shared(a.language(), "desktop.gitMerge.gap"), &gap.handlers).Grow(1).FillWidth().Clip().Draw(gap.draw)
	})
}

// drawGitMergePane paints one side: its tints follow the layout, its scroll follows the rest.
func (a *App) drawGitMergePane(dc *ui.DrawContext, d *document, s *gitConflictSelection, pane *gitMergePane) {
	v := pane.view
	v.BindWithoutMinimap(pane.hit, pane.input.Parts())
	v.SetFont(a.editorFont())
	v.SetWrap(false)
	v.SetMessages(a.editorMessages())
	a.decorateGitMergePane(s, pane)
	a.syncGitMergeScroll(d, s, dc.Rect.Height)
	x, y := v.ScrollOffset()
	v.Paint(dc.Canvas, dc.Rect, a.editorLook())
	if nx, ny := v.ScrollOffset(); nx != x || ny != y {
		a.invalidator.Invalidate()
	}
}

// decorateGitMergePane tints what the side changed against the common ancestor: its added,
// modified and removed lines, and the words that differ inside them.
func (a *App) decorateGitMergePane(s *gitConflictSelection, pane *gitMergePane) {
	layout, palette := s.merge.layout, a.diffPalette()
	if layout == nil || (pane.decorated == layout && pane.palette == palette) {
		return
	}
	pane.decorated, pane.palette = layout, palette
	side := layout.Theirs
	if pane.ours {
		side = layout.Ours
	}
	highlights := make([]editorview.LineHighlight, 0, len(side.Changes))
	for _, c := range side.Changes {
		switch c.Kind {
		case "removed":
			highlights = append(highlights, editorview.LineHighlight{StartLine: c.Lines[0], Color: palette.removed, Boundary: true})
		case "added":
			highlights = append(highlights, editorview.LineHighlight{StartLine: c.Lines[0], EndLine: c.Lines[1] - 1, Color: palette.added.WithAlpha(diffTint)})
		default:
			highlights = append(highlights, editorview.LineHighlight{StartLine: c.Lines[0], EndLine: c.Lines[1] - 1, Color: palette.modified.WithAlpha(diffTint)})
		}
	}
	pane.view.SetLineHighlights(highlights)
	words := make([]editorview.InlineHighlight, 0, len(side.Words))
	for _, w := range side.Words {
		words = append(words, editorview.InlineHighlight{Line: w.Line, Start: w.Columns[0], End: w.Columns[1], Color: palette.modified.WithAlpha(diffWordTint)})
	}
	pane.view.SetInlineHighlights(words)
}

// gitMergeBlockColor is the color of conflict block i: green when Core can resolve it, red
// when the user has to choose.
func (a *App) gitMergeBlockColor(layout *core.MergeLayout, i int) gfx.Color {
	if i >= 0 && i < len(layout.Blocks) && layout.Blocks[i].Resolution != nil {
		return a.colors.Success
	}
	return a.theme.Danger
}

// tintGitMergeResult tints the conflict blocks of the result, markers included, once per layout.
func (a *App) tintGitMergeResult(d *document, m *gitMergeState) {
	if m.layout == nil || m.highlighted == m.layout {
		return
	}
	m.highlighted = m.layout
	highlights := make([]editorview.LineHighlight, 0, len(m.layout.Blocks))
	for i, b := range m.layout.Blocks {
		highlights = append(highlights, editorview.LineHighlight{StartLine: b.Whole.Lines[0], EndLine: b.Whole.Lines[1] - 1, Color: a.gitMergeBlockColor(m.layout, i).WithAlpha(diffTint)})
	}
	d.view.SetLineHighlights(highlights)
}

// syncGitMergeScroll keeps the three panes in step. A side the user scrolled moves the result
// to the matching place and the result moves the other side; otherwise a scrolled result moves
// both sides. height is the height of the editors.
func (a *App) syncGitMergeScroll(d *document, s *gitConflictSelection, height float32) {
	m := &s.merge
	if m.layout == nil || m.ours == nil || m.theirs == nil {
		return
	}
	centre := d.view
	lineH := centre.LineHeight()
	if lineH <= 0 || m.ours.view.LineHeight() <= 0 || m.theirs.view.LineHeight() <= 0 {
		return
	}
	mid := float64(height / 2)
	place := func(v *editorview.View, x float32, line float64) {
		v.SetScrollOffset(x, float32(math.Round(line*float64(lineH)-mid)))
	}
	middle := func(v *editorview.View) float64 {
		_, y := v.ScrollOffset()
		return (float64(y) + mid) / float64(lineH)
	}
	moved := false
	cx, cy := centre.ScrollOffset()
	for _, side := range []struct {
		pane   *gitMergePane
		layout *diffLayout
		other  *gitMergePane
		map2   *diffLayout
	}{{m.ours, &m.left, m.theirs, &m.right}, {m.theirs, &m.right, m.ours, &m.left}} {
		x, y := side.pane.view.ScrollOffset()
		if x == side.pane.x && y == side.pane.y {
			continue
		}
		result := side.layout.mapLine(middle(side.pane.view), true)
		place(centre, cx, result)
		place(side.other.view, x, side.map2.mapLine(result, false))
		moved = true
		break
	}
	if !moved && (cx != m.resultX || cy != m.resultY) {
		result := middle(centre)
		ox, _ := m.ours.view.ScrollOffset()
		tx, _ := m.theirs.view.ScrollOffset()
		place(m.ours.view, ox, m.left.mapLine(result, false))
		place(m.theirs.view, tx, m.right.mapLine(result, false))
		moved = true
	}
	if moved {
		a.invalidator.Invalidate()
	}
	m.resultX, m.resultY = centre.ScrollOffset()
	m.ours.x, m.ours.y = m.ours.view.ScrollOffset()
	m.theirs.x, m.theirs.y = m.theirs.view.ScrollOffset()
}

// gitMergeControl is one control of a conflict in a gap.
type gitMergeControl int

const (
	// gitMergeControlAccept takes the gap's side.
	gitMergeControlAccept gitMergeControl = iota
	// gitMergeControlBoth takes both sides, the gap's side first.
	gitMergeControlBoth
	// gitMergeControlResolve takes what Core resolved the block to.
	gitMergeControlResolve
	gitMergeControls
)

// drawGitMergeGap paints a gap: a band for every difference of its side in view, and on each
// conflict the controls that settle it. A click on a control, delivered in this paint, does what
// it says.
func (a *App) drawGitMergeGap(dc *ui.DrawContext, p *project, d *document, s *gitConflictSelection, gap *gitMergeGapState, ours bool) {
	m, r, canvas := &s.merge, dc.Rect, dc.Canvas
	if m.layout == nil || m.ours == nil || m.theirs == nil || r.Width <= 0 || r.Height <= 0 {
		return
	}
	a.syncGitMergeScroll(d, s, r.Height)
	sideView, frags := m.theirs.view, m.layout.Theirs.Fragments
	if ours {
		sideView, frags = m.ours.view, m.layout.Ours.Fragments
	}
	centre := d.view
	lineH := centre.LineHeight()
	if lineH <= 0 || sideView.LineHeight() <= 0 {
		a.invalidator.Invalidate()
		return
	}
	parts := gap.handlers.Parts()
	if i, ok := canvas.ClickedIn(parts); ok {
		a.gitMergeGapClicked(p, d, s, ours, i)
	}
	canvas.Clip(r)
	defer canvas.Unclip()
	fresh := m.fresh(d)
	can := a.canAcceptGitMerge(p, d, s)
	lang := a.language()
	bottom := r.Y + r.Height
	x0, x1 := r.X, r.X+r.Width
	for _, f := range frags {
		st, sb := sideView.LineTop(f.Side[0]), sideView.LineTop(f.Side[1])
		rt, rb := centre.LineTop(f.Result[0]), centre.LineTop(f.Result[1])
		if (sb < r.Y && rb < r.Y) || (st > bottom && rt > bottom) {
			continue
		}
		color := a.colors.Accent
		if f.Block != nil {
			color = a.gitMergeBlockColor(m.layout, *f.Block)
		}
		if ours {
			a.drawDiffBand(canvas, r, x0, x1, st, sb, rt, rb, color)
		} else {
			a.drawDiffBand(canvas, r, x0, x1, rt, rb, st, sb, color)
		}
		if f.Block == nil || !fresh || *f.Block >= len(m.layout.Blocks) {
			continue
		}
		block := *f.Block
		inset := (lineH - diffControlSize) / 2
		// The controls stand by the side they take: at the left edge of the ours gap, at the
		// right edge of the theirs gap. Resolving is by the result.
		step := float32(diffControlSize + diffControlPad)
		accept := gfx.Rect{X: x0 + diffControlPad, Y: st + inset, Width: diffControlSize, Height: diffControlSize}
		both := accept
		both.X += step
		resolve := gfx.Rect{X: x1 - diffControlPad - diffControlSize, Y: rt + inset, Width: diffControlSize, Height: diffControlSize}
		acceptIcon, acceptText, bothText := icons.ChevronRight, i18n.Shared(lang, "desktop.gitMerge.acceptOurs"), i18n.Shared(lang, "desktop.gitMerge.acceptBothOursFirst")
		if !ours {
			accept.X = x1 - diffControlPad - diffControlSize
			both = accept
			both.X -= step
			resolve.X = x0 + diffControlPad
			acceptIcon, acceptText, bothText = icons.ChevronLeft, i18n.Shared(lang, "desktop.gitMerge.acceptTheirs"), i18n.Shared(lang, "desktop.gitMerge.acceptBothTheirsFirst")
		}
		number := i18n.SharedFormat(lang, "desktop.gitMerge.conflictN", map[string]string{"n": strconv.Itoa(block + 1)})
		control := func(kind gitMergeControl, box gfx.Rect, icon gfx.Icon, label string, tint gfx.Color) {
			canvas.HitWithOptions(parts.At(block*int(gitMergeControls)+int(kind)), box, number+" "+label, gfx.HitOptions{
				Role: gfx.RoleButton, Disabled: !can, Cursor: gfx.PointerCursorHand,
			})
			canvas.RoundedBorder(box.Inset(gfx.All(-1)), 3, 0, a.colors.Editor, a.colors.Editor)
			if !can {
				tint = a.colors.Subtle
			}
			canvas.DrawIcon(icon, box, tint)
		}
		control(gitMergeControlAccept, accept, acceptIcon, acceptText, a.colors.Text)
		control(gitMergeControlBoth, both, icons.Plus, bothText, a.colors.Text)
		// One resolve control per conflict, in the ours gap.
		if ours && m.layout.Blocks[block].Resolution != nil {
			control(gitMergeControlResolve, resolve, icons.Sparkles, gitMergeResolutionLabel(lang, m.layout.Blocks[block].Resolution.Kind), a.colors.Success)
		}
	}
}

// gitMergeResolutionLabel names why Core could resolve a block.
func gitMergeResolutionLabel(lang i18n.Language, kind string) string {
	switch kind {
	case "identical":
		return i18n.Shared(lang, "desktop.gitMerge.resolve.identical")
	case "whitespace":
		return i18n.Shared(lang, "desktop.gitMerge.resolve.whitespace")
	case "oneSided":
		return i18n.Shared(lang, "desktop.gitMerge.resolve.oneSided")
	}
	return i18n.Shared(lang, "desktop.gitMerge.resolve.words")
}

// gitMergeGapClicked does what control part of a gap asks.
func (a *App) gitMergeGapClicked(p *project, d *document, s *gitConflictSelection, ours bool, part int) {
	block, kind := part/int(gitMergeControls), gitMergeControl(part%int(gitMergeControls))
	choice := gitMergeTheirs
	switch {
	case kind == gitMergeControlResolve:
		choice = gitMergeResolved
	case kind == gitMergeControlBoth && ours:
		choice = gitMergeOursThenTheirs
	case kind == gitMergeControlBoth:
		choice = gitMergeTheirsThenOurs
	case ours:
		choice = gitMergeOurs
	}
	a.acceptGitMerge(p, d, s, []int{block}, choice)
}
