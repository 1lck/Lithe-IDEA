package main

import (
	"regexp"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	emojiRowHeight = 30
	emojiPageRows  = 5
)

type emojiMatch struct{ name, symbol string }

// emojiMenu lists the emoji whose names go with the one being typed after a
// colon. Nothing is chosen until an arrow key moves into the list, so Enter
// keeps ending the line.
type emojiMenu struct {
	start, end, revision int
	matches              []emojiMatch
	selected             int
	visible, reveal      bool
}

var (
	emojiQueryRe = regexp.MustCompile(`:(\w+)$`)
	emojiTailRe  = regexp.MustCompile(`^(\w*:*)(\s|$)`)
)

// searchEmoji ranks the exact name first, then the names that start with query,
// then those with a later word that does.
func searchEmoji(query string) []emojiMatch {
	names := emojiNames()
	var starts, words []emojiMatch
	for name, symbol := range names {
		if name == query {
			continue
		}
		if strings.HasPrefix(name, query) {
			starts = append(starts, emojiMatch{name, symbol})
		} else if strings.Contains(name, "_"+query) || strings.Contains(name, "-"+query) {
			words = append(words, emojiMatch{name, symbol})
		}
	}
	byName := func(a, b emojiMatch) int { return strings.Compare(a.name, b.name) }
	slices.SortFunc(starts, byName)
	slices.SortFunc(words, byName)
	var out []emojiMatch
	if symbol, ok := names[query]; ok {
		out = append(out, emojiMatch{query, symbol})
	}
	return append(append(out, starts...), words...)
}

func (w *previewWindow) updateEmojiMenu() {
	previous := w.emoji
	w.emoji = nil
	v := w.sourceView
	start, end := v.Selection()
	if w.slash != nil || v.ReadOnly() || v.IsComposing() || v.HasExtraCarets() || start != end {
		return
	}
	src := v.TextSnapshot()
	line := src.LineOf(end)
	from, to := src.LineStart(line), trimCR(src, src.LineEnd(line))
	if to-from > maxLiveBlockBytes || !w.proseLine(line) {
		return
	}
	before, _ := src.Substring(from, end)
	after, _ := src.Substring(end, to)
	query := emojiQueryRe.FindStringSubmatchIndex(before)
	tail := emojiTailRe.FindStringSubmatch(after)
	if query == nil || tail == nil || insideBacktickCode(before, query[0]) {
		return
	}
	m := &emojiMenu{start: from + query[0], end: end + len(tail[1]), revision: v.Revision(), selected: -1}
	m.matches = searchEmoji(before[query[2]:] + strings.TrimRight(tail[1], ":"))
	if len(m.matches) == 0 {
		return
	}
	if previous != nil && previous.start == m.start {
		m.selected, m.reveal = min(previous.selected, 0), true
	}
	w.emoji = m
}

func (w *previewWindow) emojiKey(e gfx.KeyEvent) bool {
	m := w.emoji
	if m == nil {
		return false
	}
	if !m.visible || m.revision != w.sourceView.Revision() || e.Modifiers != 0 {
		return false
	}
	step := 0
	switch e.Key {
	case gfx.KeyDown:
		step = 1
	case gfx.KeyPageDown:
		step = emojiPageRows
	case gfx.KeyEnd:
		step = len(m.matches)
	case gfx.KeyUp:
		step = -1
	case gfx.KeyPageUp:
		step = -emojiPageRows
	case gfx.KeyHome:
		step = -len(m.matches)
	case gfx.KeyEnter:
		if m.selected >= 0 {
			w.insertEmoji(m.selected)
			return true
		}
		w.emoji = nil
		return false
	case gfx.KeyEscape:
		w.emoji = nil
		return true
	default:
		return false
	}
	switch {
	case m.selected >= 0:
		m.selected = min(max(m.selected+step, 0), len(m.matches)-1)
	case step > 0:
		m.selected = 0
	default:
		w.emoji = nil
		return false
	}
	m.reveal = true
	return true
}

func (w *previewWindow) insertEmoji(i int) {
	m := w.emoji
	w.emoji = nil
	if m == nil || i >= len(m.matches) || m.revision != w.sourceView.Revision() {
		return
	}
	text := ":" + m.matches[i].name + ":"
	w.replaceSource(m.start, m.end, text, m.start+len(text), m.start+len(text))
}

func (w *previewWindow) declareEmojiMenu(c palette, caret gfx.Rect) {
	m := w.emoji
	height := float32(min(len(m.matches), emojiPageRows)*emojiRowHeight + 8)
	r := w.writingOverlay(caret, 240, height, false)
	if r.Height < emojiRowHeight || r.Width < 120 {
		w.emoji = nil
		return
	}
	m.visible = true
	chosen := -1
	ui.Key("markdown-emoji-menu")
	writingPanel(r, c).Children(func() {
		list := ui.Scroll().Scrollbars().Fill().Label(tr(w.lang, "emoji.list"))
		if m.reveal {
			scroll := list.ScrollState()
			top, room := float32(max(m.selected, 0)*emojiRowHeight), r.Height-8
			if top < scroll.Offset {
				scroll.ScrollTo(top)
			} else if top+emojiRowHeight > scroll.Offset+room {
				scroll.ScrollTo(top + emojiRowHeight - room)
			}
			m.reveal = false
		}
		list.Children(func() {
			for i, match := range m.matches {
				ui.Key(match.name)
				row := ui.Row().FillWidth().Height(emojiRowHeight).Shrink(0).PadX(6).Gap(8).Items(ui.Center).Radius(4).
					HitWith(ui.ID(), ":"+match.name+":", gfx.HitOptions{Role: gfx.RoleOption, SkipFocus: true, Selected: i == m.selected, Cursor: gfx.PointerCursorHand}).
					Hover(ui.Look{}.Background(c.Hover))
				if i == m.selected {
					row.Background(c.Selection)
				}
				row.Children(func() {
					ui.Row().Width(24).Shrink(0).Center().Children(func() { ui.Text(match.symbol).FontSize(15) })
					ui.Text(":" + match.name + ":").FontSize(13).Color(c.Text).Ellipsis().Grow(1).Shrink(1)
				})
				if row.Clicked() {
					chosen = i
				}
			}
		})
	})
	if chosen >= 0 {
		w.insertEmoji(chosen)
	}
}
