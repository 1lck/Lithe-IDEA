package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// searchBoxHeight is the height of a search box unless its page says another.
const searchBoxHeight = 28

// searchBoxSpec is what differs between the search boxes of the window's pages. Each page keeps its
// own text and decides what the text does: the box only edits it.
type searchBoxSpec struct {
	// label names the field for assistive technology and is its placeholder.
	label string
	// width is the width the box has and shrinks from down to minWidth. Without it the box grows
	// into the room its row has, from minWidth up to maxWidth, or without a limit when that is 0.
	width, minWidth, maxWidth float32
	// height is the box's height when it is not searchBoxHeight.
	height float32
	filled bool
	// autoFocus takes the keyboard when the box appears, for a list where typing is the first thing
	// the user does.
	autoFocus bool
	// onKey handles a key before the field does, for a page that searches on Enter.
	onKey func(gfx.KeyEvent) gfx.EventResult
	// clear is what the button that clears the box does when emptying the text is not all of it.
	clear func()
}

// searchBox is the field of a page that narrows or searches what the page lists: a magnifier, the
// text and, while there is some, the button that clears it. It is one control so that the five
// pages that search look and behave alike.
func (w *window) searchBox(query *string, spec searchBoxSpec) {
	p := &w.pal
	height := spec.height
	if height == 0 {
		height = searchBoxHeight
	}
	ui.Part("field")
	row := ui.Row().Height(height).PadX(8).Gap(6).Radius(7).Background(p.card).Border(1, p.line).Items(ui.Center)
	fontSize, iconColor := float32(12), p.faint
	if spec.filled {
		row = row.Background(p.pill).Border(0, p.line).Radius(9).PadX(11)
		fontSize, iconColor = 14, p.ctlFg
	}
	if spec.width > 0 {
		row = row.Width(spec.width).Shrink(1).MinWidth(spec.minWidth)
	} else {
		row = row.Grow(1).Basis(0).MinWidth(spec.minWidth)
		if spec.maxWidth > 0 {
			row = row.MaxWidth(spec.maxWidth)
		}
	}
	row.Children(func() {
		ui.Icon(icons.Search).Size(13, 13).Color(iconColor).Shrink(0)
		ui.Part("text")
		field := ui.TextFieldBase(query, spec.label, spec.label).Grow(1).Shrink(1).MinWidth(0).FontSize(fontSize)
		if spec.autoFocus {
			field = field.AutoFocus()
		}
		if spec.onKey != nil {
			field.OnKey(spec.onKey)
		}
		if *query == "" {
			return
		}
		ui.Part("clear")
		if w.iconButton(icons.X, i18n.Shared(w.lang, "desktop.aiWindow.sessions.clearSearch"), false) {
			clear := spec.clear
			if clear == nil {
				clear = func() { *query = "" }
			}
			ui.After(clear)
		}
	})
}
