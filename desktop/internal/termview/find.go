package termview

import (
	"runtime"

	"github.com/1lck/Lithe-IDEA/desktop/internal/term"
	"github.com/vivaui/viva/gfx"
)

// findLimit bounds the matches one search keeps.
const findLimit = 2000

// findState is the terminal's Find: the query, its matches in buffer order and
// the one selected.
type findState struct {
	query     string
	options   term.SearchOptions
	matches   []term.SearchMatch
	current   int
	truncated bool
}

// Find searches the retained output for query, case-insensitively, and selects
// the match nearest the bottom, as a terminal's find starts from the newest
// output. It returns the number of matches and the selected one's index, or -1.
func (v *View) Find(query string) (count, current int) {
	count, current, _ = v.FindWith(query, term.SearchOptions{})
	return count, current
}

// FindWith searches with options. valid is false when a regular expression
// cannot be compiled; the matches and selection are then cleared.
func (v *View) FindWith(query string, options term.SearchOptions) (count, current int, valid bool) {
	f := &v.find
	f.query, f.options = query, options
	if err := term.ValidateSearch(query, options); err != nil {
		f.matches, f.truncated, f.current = f.matches[:0], false, -1
		v.showMatch()
		return 0, -1, false
	}
	f.matches, f.truncated = v.screen.SearchWith(f.matches, query, options, findLimit)
	f.current = len(f.matches) - 1
	v.showMatch()
	return len(f.matches), f.current, true
}

// FindStep moves to the next (delta 1) or previous (delta -1) match, wrapping.
func (v *View) FindStep(delta int) (count, current int) {
	f := &v.find
	if f.query != "" && term.ValidateSearch(f.query, f.options) == nil {
		// Output arrives while the bar is open; search again so the matches are current.
		f.matches, f.truncated = v.screen.SearchWith(f.matches, f.query, f.options, findLimit)
	}
	if len(f.matches) == 0 {
		f.current = -1
		return 0, -1
	}
	f.current = ((f.current+delta)%len(f.matches) + len(f.matches)) % len(f.matches)
	v.showMatch()
	return len(f.matches), f.current
}

// FindClear ends Find, dropping the selection it made.
func (v *View) FindClear() {
	if v.find.query != "" {
		v.selection.clear()
	}
	v.find = findState{}
}

// showMatch selects the current match and scrolls it into view.
func (v *View) showMatch() {
	f := &v.find
	if f.current < 0 || f.current >= len(f.matches) {
		v.selection.clear()
		return
	}
	match := f.matches[f.current]
	end := match.End
	if end.Column > 0 {
		end.Column--
	}
	v.selection.clear()
	v.selection.anchor = v.screen.BufferPoint(match.Start)
	v.selection.focus = v.screen.BufferPoint(end)
	v.selection.selected = true
	v.screen.RevealLine(match.Start.Line)
}

// linkModifier is the modifier that turns a click on a link into opening it:
// Command on macOS, Control elsewhere.
func linkModifier() gfx.Modifiers {
	if runtime.GOOS == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl
}

// updateLinkHover follows the link under the pointer. A link is marked while
// the terminal can open it and the pointer is not holding Shift, the selection
// modifier. It reports whether the underline or pointer cursor changed.
func (v *View) updateLinkHover(event gfx.PointerEvent, position term.Position) bool {
	if event.Kind == gfx.PointerExit {
		if v.hoverLinkValid {
			v.hoverLinkValid, v.hoverLink = false, term.Link{}
			return true
		}
		return false
	}
	if event.Kind != gfx.PointerMove {
		return false
	}
	link, ok := term.Link{}, false
	if v.cfg.OpenLink != nil && event.Modifiers&gfx.ModifierShift == 0 {
		if line := v.screen.ViewLine(position.Row); line >= 0 {
			link, ok = v.screen.LinksAt(term.BufferPosition{Line: line, Column: position.Column})
			ok = ok && link.Target != ""
		}
	}
	if !ok {
		if v.hoverLinkValid {
			v.hoverLinkValid, v.hoverLink = false, term.Link{}
			return true
		}
		return false
	}
	if v.hoverLinkValid && v.hoverLink == link {
		return false
	}
	v.hoverLink, v.hoverLinkValid = link, true
	return true
}

// hoverCursor is the pointer cursor over the grid: a link under the pointer is
// the hand, a program tracking the mouse keeps the default arrow, and text
// elsewhere is the I-beam.
func (v *View) hoverCursor() gfx.PointerCursor {
	if v.hoverLinkValid {
		return gfx.PointerCursorHand
	}
	if v.screen.Modes().Mouse != term.MouseOff {
		return gfx.PointerCursorDefault
	}
	return gfx.PointerCursorText
}

// openLinkAt opens the link under a modified primary click and reports whether
// there was one. Explicit OSC 8 and detected web links take precedence over
// plain-text tokens passed to OpenTextLink.
func (v *View) openLinkAt(event gfx.PointerEvent, position term.Position) bool {
	if (v.cfg.OpenLink == nil && v.cfg.OpenTextLink == nil) || event.Kind != gfx.PointerDown ||
		event.Button != gfx.PointerButtonPrimary || event.Modifiers&linkModifier() == 0 {
		return false
	}
	line := v.screen.ViewLine(position.Row)
	if line < 0 {
		return false
	}
	pos := term.BufferPosition{Line: line, Column: position.Column}
	if link, ok := v.screen.LinksAt(pos); ok && link.Target != "" {
		if v.cfg.OpenLink == nil {
			return false
		}
		v.cfg.OpenLink(link.Target)
		return true
	}
	if v.cfg.OpenTextLink != nil {
		if token, ok := v.screen.LinkTokenAt(pos); ok {
			v.cfg.OpenTextLink(token)
			return true
		}
	}
	return false
}

// ChordModifiers are the terminal's Copy and Paste modifiers: Command on macOS
// and Control-Shift elsewhere.
func ChordModifiers() gfx.Modifiers {
	if clipboardPlatform == "darwin" {
		return gfx.ModifierMeta
	}
	return gfx.ModifierControl | gfx.ModifierShift
}
