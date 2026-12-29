package workbench

import (
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type sidebarPreviewState struct {
	active   gfx.Rect
	scrolled bool
}

// sidebarName shares timing, limits and wheel dismissal across tool panes.
// The caller owns the row hit, selection, text style and any trailing controls.
func (a *App) sidebarName(row gfx.ID, selected bool) treelist.OverflowName {
	return treelist.OverflowName{
		Row: row, Height: treelist.RowHeight, Selected: selected,
		Style:          gfx.TextStyle{Size: treeFontSize, Weight: gfx.WeightRegular, Color: a.colors.Text},
		Active:         &a.sidebarPreview.active,
		Suppress:       a.sidebarPreview.scrolled || a.dnd.tree.Dragging(),
		Limit:          settingswindow.TreeNameLimit(a.settings.TreeNameLimit),
		RevealDuration: time.Duration(settingswindow.TreeNameDurationMS(a.settings.TreeNameDurationMS)) * time.Millisecond,
	}
}

// Only the name can overflow its slot; reserve space for badges and actions.
func sidebarNameSlot() ui.Box {
	return ui.Row().Shrink(1).MinWidth(0).Clip().Items(ui.Center)
}
