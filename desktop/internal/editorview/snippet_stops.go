package editorview

import "slices"

// TextSpan is a half-open range of bytes of the text.
type TextSpan struct{ Start, End int }

// snippetStops is the snippet being filled in: where its tab stops are now and the one the caret
// is at. Tab visits them in order, and reaching the last one ends it.
type snippetStops struct {
	stops   []TextSpan
	current int
}

// WithStops makes the change select the first of stops, which are in the changed text, and lets
// Tab and Shift+Tab move between them until the last one is reached, the caret leaves or Escape.
func (c TextChange) WithStops(stops []TextSpan) TextChange {
	c.stops = slices.Clone(stops)
	return c
}

// startSnippet selects the first of stops. They come from the text an edit was prepared with, so
// one that does not lie in the text means the whole snippet is not followed.
func (v *View) startSnippet(stops []TextSpan) {
	v.snippet = nil
	for _, stop := range stops {
		if stop.Start < 0 || stop.End < stop.Start || stop.End > v.text.Len() {
			return
		}
	}
	if len(stops) == 0 {
		return
	}
	v.snippet = &snippetStops{stops: stops}
	v.visitStop(0)
}

func (v *View) visitStop(index int) {
	stop := v.snippet.stops[index]
	v.snippet.current = index
	if index == len(v.snippet.stops)-1 {
		v.snippet = nil
	}
	v.extra = nil
	v.anchor, v.caret = stop.Start, stop.End
	v.lastKind = editOther
	v.moved()
}

// snippetTab moves to the next tab stop, or back to the one before, and reports whether a snippet
// took the key. A selection outside the current stop says the user went on elsewhere.
func (v *View) snippetTab(back bool) bool {
	if v.snippet == nil {
		return false
	}
	stop := v.snippet.stops[v.snippet.current]
	if start, end := v.Selection(); start < stop.Start || end > stop.End || len(v.extra) > 0 {
		v.snippet = nil
		return false
	}
	next := v.snippet.current + 1
	if back {
		next = max(v.snippet.current-1, 0)
	}
	v.visitStop(next)
	return true
}

// shiftSnippet follows an edit that replaced the bytes start to oldEnd with those up to newEnd.
// Typing at the current stop grows it, and an edit elsewhere ends the snippet.
func (v *View) shiftSnippet(start, oldEnd, newEnd int) {
	if v.snippet == nil {
		return
	}
	current := v.snippet.stops[v.snippet.current]
	if start < current.Start || oldEnd > current.End {
		v.snippet = nil
		return
	}
	delta := newEnd - oldEnd
	for i, stop := range v.snippet.stops {
		switch {
		case i == v.snippet.current || stop.Start <= start && stop.End >= oldEnd && stop.Start < stop.End:
			stop.End += delta
		case stop.Start >= oldEnd:
			stop.Start, stop.End = stop.Start+delta, stop.End+delta
		case stop.End > start:
			// It lay in the default text that was just replaced.
			stop = TextSpan{Start: newEnd, End: newEnd}
		}
		v.snippet.stops[i] = stop
	}
}
