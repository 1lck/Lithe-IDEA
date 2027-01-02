// Floating Find & Replace bar for Markdown Studio (Preview, Split, and Source).
// Triggered either by the host's generic processView "find" message (Cmd+F / Cmd+H
// / Edit menu / Command Palette) or directly via keyboard shortcuts.

package main

import (
	"fmt"
	"math"
	"regexp"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	maxFindMatches   = 2000
	maxFindScanBytes = 2 << 20 // 2 MiB guard so find never stalls the UI thread
)

type findBarState struct {
	open        bool
	replace     bool
	focusQuery  bool
	query       ui.Field
	replacement ui.Field
	matchCase   bool
	wholeWord   bool
	useRegex    bool

	lastQuery   string
	lastOpts    uint8
	lastRev     int
	lastMode    viewMode
	lastFMBytes int

	matches   []editorview.Range
	truncated bool
	current   int
	regexErr  string
}

func (f *findBarState) optsMask() uint8 {
	var m uint8
	if f.matchCase {
		m |= 1
	}
	if f.wholeWord {
		m |= 2
	}
	if f.useRegex {
		m |= 4
	}
	return m
}

func (w *previewWindow) openFindBar(replace bool) {
	v := w.sourceView
	if v == nil || !w.loaded {
		return
	}
	w.closeWritingPopovers()
	start, end := v.Selection()
	if end > start && end-start <= 256 {
		if sel, _ := v.TextSnapshot().Substring(start, end); !strings.ContainsAny(sel, "\r\n") && sel != "" {
			w.find.query.SetText(sel)
		}
	}
	w.find.query.Select(0, utf8.RuneCountInString(w.find.query.Text()))
	w.find.open = true
	if replace && !w.isReadOnly() {
		w.find.replace = true
	} else if !replace {
		w.find.replace = false
	}
	w.find.focusQuery = true
	w.find.lastRev = -1
	w.recomputeFindMatches(true)
	w.wakes.Invalidate()
}

func (w *previewWindow) closeFindBar() {
	if !w.find.open && len(w.find.matches) == 0 {
		return
	}
	w.find.open = false
	w.find.focusQuery = false
	w.find.matches = nil
	w.find.truncated = false
	w.find.current = 0
	w.find.regexErr = ""
	if w.sourceView != nil {
		w.sourceView.ClearSearchMatches()
	}
	w.focusSource = true
	w.wakes.Invalidate()
}

func (w *previewWindow) recomputeFindMatches(reveal bool) {
	v := w.sourceView
	if !w.find.open || v == nil {
		return
	}
	q := w.find.query.Text()
	opts := w.find.optsMask()
	rev := v.Revision()
	fmBytes := 0
	if w.mode == modePreview && w.fmLines > 0 {
		fmBytes = w.fmOffset
	}
	if q == w.find.lastQuery && opts == w.find.lastOpts && rev == w.find.lastRev && w.mode == w.find.lastMode && fmBytes == w.find.lastFMBytes {
		return
	}
	w.find.lastQuery = q
	w.find.lastOpts = opts
	w.find.lastRev = rev
	w.find.lastMode = w.mode
	w.find.lastFMBytes = fmBytes
	w.find.regexErr = ""
	w.find.truncated = false
	w.find.matches = w.find.matches[:0]

	if q == "" {
		w.find.current = 0
		v.ClearSearchMatches()
		return
	}
	src := v.TextSnapshot()
	total := src.Len()
	if fmBytes > total {
		fmBytes = 0
	}
	limit := min(total, fmBytes+maxFindScanBytes)
	haystack, _ := src.Substring(fmBytes, limit)
	matches, truncated, errMsg := findMatchesInText(haystack, q, fmBytes, maxFindMatches, w.find.matchCase, w.find.wholeWord, w.find.useRegex)
	w.find.matches = matches
	w.find.truncated = truncated || limit < total
	w.find.regexErr = errMsg
	if len(matches) == 0 {
		w.find.current = 0
		v.ClearSearchMatches()
		return
	}
	v.SetSearchMatches(matches)
	// Count from where the selection starts, so that typing on extends the match
	// that is already selected.
	from, _ := v.Selection()
	idx := 0
	for i, m := range matches {
		if m.Start >= from {
			idx = i
			break
		}
	}
	w.find.current = idx
	if reveal {
		w.revealFindMatch(idx)
	}
}

func (w *previewWindow) revealFindMatch(idx int) {
	v := w.sourceView
	if v == nil || idx < 0 || idx >= len(w.find.matches) {
		return
	}
	m := w.find.matches[idx]
	w.find.current = idx
	v.SetSelection(m.Start, m.End)
	w.followSourceScroll()
	w.wakes.Invalidate()
}

func (w *previewWindow) stepFindMatch(delta int) {
	w.recomputeFindMatches(false)
	n := len(w.find.matches)
	if n == 0 {
		return
	}
	next := w.find.current
	// After an edit or a click the current match is the nearest one ahead, which
	// has not been visited yet.
	if start, end := w.sourceView.Selection(); delta < 0 || w.find.matches[next] == (editorview.Range{Start: start, End: end}) {
		next = (next + delta + n) % n
	}
	w.revealFindMatch(next)
}

func (w *previewWindow) replaceCurrentFindMatch() bool {
	if w.isReadOnly() || w.sourceView == nil {
		return false
	}
	w.recomputeFindMatches(false)
	if len(w.find.matches) == 0 || w.find.current < 0 || w.find.current >= len(w.find.matches) {
		return false
	}
	m := w.find.matches[w.find.current]
	rep := w.find.replacement.Text()
	caret := m.Start + len(rep)
	if !w.replaceSource(m.Start, m.End, rep, caret, caret) {
		return false
	}
	w.find.lastRev = -1
	w.recomputeFindMatches(true)
	return true
}

func (w *previewWindow) replaceAllFindMatches() bool {
	if w.isReadOnly() || w.sourceView == nil {
		return false
	}
	w.recomputeFindMatches(false)
	if len(w.find.matches) == 0 {
		return false
	}
	src := w.sourceView.TextSnapshot()
	matches := w.find.matches
	if w.find.truncated {
		// The bar lists a limited number of matches, but All means all of them.
		from := w.find.lastFMBytes
		text, _ := src.Substring(from, src.Len())
		matches, _, _ = findMatchesInText(text, w.find.query.Text(), from, math.MaxInt-1, w.find.matchCase, w.find.wholeWord, w.find.useRegex)
	}
	first := matches[0].Start
	last := matches[len(matches)-1].End
	raw, _ := src.Substring(first, last)
	rep := w.find.replacement.Text()
	var out strings.Builder
	out.Grow(len(raw))
	cursor := first
	for _, m := range matches {
		if m.Start > cursor {
			out.WriteString(raw[cursor-first : m.Start-first])
		}
		out.WriteString(rep)
		cursor = m.End
	}
	if cursor < last {
		out.WriteString(raw[cursor-first:])
	}
	replacement := out.String()
	caret := first + len(replacement)
	if !w.replaceSource(first, last, replacement, caret, caret) {
		return false
	}
	w.find.lastRev = -1
	w.recomputeFindMatches(false)
	return true
}

func findMatchesInText(haystack, query string, baseOffset, limit int, matchCase, wholeWord, useRegex bool) ([]editorview.Range, bool, string) {
	if query == "" || haystack == "" {
		return nil, false, ""
	}
	if useRegex {
		pattern := query
		if !matchCase {
			pattern = "(?i)" + pattern
		}
		if wholeWord {
			pattern = `\b(?:` + pattern + `)\b`
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, false, err.Error()
		}
		found := re.FindAllStringIndex(haystack, limit+1)
		truncated := len(found) > limit
		if truncated {
			found = found[:limit]
		}
		out := make([]editorview.Range, 0, len(found))
		for _, pair := range found {
			if pair[1] > pair[0] {
				out = append(out, editorview.Range{Start: baseOffset + pair[0], End: baseOffset + pair[1]})
			}
		}
		return out, truncated, ""
	}
	searchText := haystack
	needle := query
	if !matchCase {
		// Case-insensitive search using strings.ToLower only when ASCII-safe length holds,
		// falling back to regexp (?i)\Q...\E when Unicode case folding changes byte lengths.
		lt := strings.ToLower(haystack)
		lq := strings.ToLower(query)
		if len(lt) == len(haystack) && len(lq) == len(query) {
			searchText = lt
			needle = lq
		} else {
			pattern := "(?i)" + regexp.QuoteMeta(query)
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, false, err.Error()
			}
			found := re.FindAllStringIndex(haystack, limit+1)
			truncated := len(found) > limit
			if truncated {
				found = found[:limit]
			}
			out := make([]editorview.Range, 0, len(found))
			for _, pair := range found {
				// \b only knows ASCII words.
				if wholeWord && !isWholeWordBounds(haystack, pair[0], pair[1]) {
					continue
				}
				out = append(out, editorview.Range{Start: baseOffset + pair[0], End: baseOffset + pair[1]})
			}
			return out, truncated, ""
		}
	}
	var out []editorview.Range
	pos := 0
	for pos <= len(searchText)-len(needle) {
		idx := strings.Index(searchText[pos:], needle)
		if idx < 0 {
			break
		}
		start := pos + idx
		end := start + len(needle)
		if (matchCase || strings.EqualFold(haystack[start:end], query)) && (!wholeWord || isWholeWordBounds(haystack, start, end)) {
			if len(out) >= limit {
				return out, true, ""
			}
			out = append(out, editorview.Range{Start: baseOffset + start, End: baseOffset + end})
		}
		pos = start + max(len(needle), 1)
	}
	return out, false, ""
}

func isWholeWordBounds(text string, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(text[:start])
		if isWordRune(r) {
			return false
		}
	}
	if end < len(text) {
		r, _ := utf8.DecodeRuneInString(text[end:])
		if isWordRune(r) {
			return false
		}
	}
	return true
}

func (w *previewWindow) findShortcut(e gfx.KeyEvent) bool {
	if e.Release {
		return false
	}
	if e.Key == gfx.KeyEscape && w.find.open {
		w.closeFindBar()
		return true
	}
	if e.Key != gfx.KeyUnknown {
		return false
	}
	primary := gfx.ModifierControl
	if runtime.GOOS == "darwin" {
		primary = gfx.ModifierMeta
	}
	key := strings.ToLower(e.Text)
	switch {
	case key == "f" && e.Modifiers == primary:
		w.openFindBar(false)
		return true
	case key == "f" && e.Modifiers == (primary|gfx.ModifierAlt):
		w.openFindBar(true)
		return true
	case key == "h" && e.Modifiers == primary && runtime.GOOS != "darwin":
		w.openFindBar(true)
		return true
	case key == "g" && e.Modifiers == primary && w.find.open:
		w.stepFindMatch(1)
		return true
	case key == "g" && e.Modifiers == (primary|gfx.ModifierShift) && w.find.open:
		w.stepFindMatch(-1)
		return true
	}
	return false
}

func (w *previewWindow) declareFindBar(look windowLook, region gfx.Rect) {
	if !w.find.open || w.sourceView == nil || region.Width < 260 || region.Height < 100 {
		return
	}
	w.recomputeFindMatches(false)
	c := look.Colors
	barW := min(float32(416), region.Width-24)
	barH := float32(40)
	if w.find.replace && !w.isReadOnly() {
		barH = 74
	}
	if w.find.regexErr != "" {
		barH += 18
	}
	x := region.Right() - barW - 12
	y := region.Y + 46
	if w.toolsButtonRect.Height == 0 {
		y = region.Y + 8
	}
	if y+barH > region.Bottom()-8 {
		return
	}
	countText := tr(w.lang, "find.noResults")
	if w.find.query.Text() == "" {
		countText = ""
	} else if len(w.find.matches) > 0 {
		suffix := ""
		if w.find.truncated {
			suffix = "+"
		}
		countText = fmt.Sprintf("%d/%d%s", w.find.current+1, len(w.find.matches), suffix)
	}
	toggleBtn := func(part, text, tooltip string, active bool) ui.Box {
		ui.Part(part)
		ink := c.Subtle
		btn := ui.ButtonBase(tooltip).Height(22).PadX(5).Shrink(0).Radius(4).
			Hover(ui.Look{}.Background(c.Hover)).
			Focus(ui.Look{}.Ring(2, c.Accent)).
			Tooltip(tooltip)
		if active {
			ink = c.Accent
			btn = btn.Background(c.Selection)
		}
		btn.Children(func() {
			ui.Text(text).Mono().FontSize(11).Weight(gfx.WeightMedium).Color(ink)
		})
		return btn
	}
	ui.Key("markdown-find-bar")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.Rect{X: x, Y: y, Width: barW, Height: barH}}).
		Radius(8).Background(c.Panel).Border(1, c.Line).Shadow(gfx.ShadowMD).PadSides(6, 8, 6, 8).Children(func() {
		ui.Column().Fill().Gap(6).Children(func() {
			ui.Row().FillWidth().Height(26).Gap(4).Items(ui.Center).Children(func() {
				if !w.isReadOnly() {
					chev := icons.ChevronRight
					if w.find.replace {
						chev = icons.ChevronDown
					}
					if w.codeButton("find-toggle-replace", tr(w.lang, "find.toggleReplace"), chev, w.find.replace, false, look).Clicked() {
						w.find.replace = !w.find.replace
						w.wakes.Invalidate()
					}
				}
				ui.Part("find-query")
				qf := ui.TextField(&w.find.query, tr(w.lang, "find.placeholder"), tr(w.lang, "find.placeholder")).
					Grow(1).Shrink(1).Height(26)
				if w.find.focusQuery {
					qf = qf.AutoFocus()
					w.find.focusQuery = false
				}
				if qf.Changed() {
					w.find.lastRev = -1
					w.recomputeFindMatches(true)
				}
				if qf.Submitted() {
					w.stepFindMatch(1)
				}
				if toggleBtn("find-case", "Aa", tr(w.lang, "find.matchCase"), w.find.matchCase).Clicked() {
					w.find.matchCase = !w.find.matchCase
					w.recomputeFindMatches(true)
					w.wakes.Invalidate()
				}
				if toggleBtn("find-word", "W", tr(w.lang, "find.wholeWord"), w.find.wholeWord).Clicked() {
					w.find.wholeWord = !w.find.wholeWord
					w.recomputeFindMatches(true)
					w.wakes.Invalidate()
				}
				if toggleBtn("find-regex", ".*", tr(w.lang, "find.regex"), w.find.useRegex).Clicked() {
					w.find.useRegex = !w.find.useRegex
					w.recomputeFindMatches(true)
					w.wakes.Invalidate()
				}
				if countText != "" {
					ui.Text(countText).Mono().FontSize(11).Color(c.Subtle).Shrink(0)
				}
				if w.codeButton("find-prev", tr(w.lang, "find.prev"), icons.ArrowUp, false, len(w.find.matches) == 0, look).Clicked() {
					w.stepFindMatch(-1)
				}
				if w.codeButton("find-next", tr(w.lang, "find.next"), icons.ArrowDown, false, len(w.find.matches) == 0, look).Clicked() {
					w.stepFindMatch(1)
				}
				if w.codeButton("find-close", tr(w.lang, "find.close"), icons.X, false, false, look).Clicked() {
					w.closeFindBar()
				}
			})
			if w.find.replace && !w.isReadOnly() {
				ui.Row().FillWidth().Height(26).Gap(4).Items(ui.Center).Children(func() {
					ui.Part("find-replacement")
					rf := ui.TextField(&w.find.replacement, tr(w.lang, "find.replacePlaceholder"), tr(w.lang, "find.replacePlaceholder")).
						Grow(1).Shrink(1).Height(26)
					if rf.Submitted() {
						w.replaceCurrentFindMatch()
					}
					repLbl := tr(w.lang, "find.replace")
					ui.Part("find-replace-one")
					repBtn := ui.ButtonBase(repLbl).Height(24).PadX(8).Shrink(0).Radius(4).
						Background(c.Hover).Hover(ui.Look{}.Background(c.Active)).
						Disabled(len(w.find.matches) == 0)
					repBtn.Children(func() { ui.Text(repLbl).FontSize(11).Color(c.Text) })
					if repBtn.Clicked() {
						w.replaceCurrentFindMatch()
					}
					allLbl := tr(w.lang, "find.replaceAll")
					ui.Part("find-replace-all")
					allBtn := ui.ButtonBase(allLbl).Height(24).PadX(8).Shrink(0).Radius(4).
						Background(c.Hover).Hover(ui.Look{}.Background(c.Active)).
						Disabled(len(w.find.matches) == 0)
					allBtn.Children(func() { ui.Text(allLbl).FontSize(11).Color(c.Text) })
					if allBtn.Clicked() {
						w.replaceAllFindMatches()
					}
				})
			}
			if w.find.regexErr != "" {
				accent, _ := alertPalette("caution", c.Dark)
				ui.Text(w.find.regexErr).FontSize(10.5).Color(accent).Ellipsis()
			}
		})
	})
}
