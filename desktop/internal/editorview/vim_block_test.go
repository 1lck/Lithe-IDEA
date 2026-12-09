package editorview

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func vimBlockCtrl(t *testing.T, v *View, ch string) {
	t.Helper()
	res, ok := v.Shortcut(gfx.KeyEvent{
		Text:      ch,
		Modifiers: gfx.ModifierControl,
		Target:    v.cfg.HitID,
	})
	if !ok || !res.Handled {
		t.Fatalf("Ctrl+%s = (%+v, %v), want handled", ch, res, ok)
	}
}

func TestVimVisualBlockInsertEditUndoAndRepeat(t *testing.T) {
	t.Run("block I types at every caret skips short lines and undoes in one step", func(t *testing.T) {
		v := newTestView(t, "1234\n12\n1234")
		v.SetVimMode(true)

		vimBlockCtrl(t, v, "v")
		v.typeText("2jI!?")
		if !v.HasExtraCarets() || v.vim.mode != vimInsert {
			t.Fatalf("during block I insert: extra=%v mode=%v", v.HasExtraCarets(), v.vim.mode)
		}
		if got := v.contents(); got != "!?1234\n!?12\n!?1234" {
			t.Fatalf("during block I typing = %q, want %q", got, "!?1234\n!?12\n!?1234")
		}

		v.press(gfx.KeyEscape, 0)
		if v.HasExtraCarets() || v.vim.mode != vimNormal {
			t.Fatalf("after Escape from block I: extra=%v mode=%v", v.HasExtraCarets(), v.vim.mode)
		}

		// Single Vim undo restores all lines and leaves Normal mode without leaked extra carets.
		v.typeText("u")
		if got := v.contents(); got != "1234\n12\n1234" {
			t.Fatalf("after single u = %q, want %q", got, "1234\n12\n1234")
		}
		if v.HasExtraCarets() || v.SelectedText() != "" {
			t.Fatalf("after u: extra=%v selected=%q, want none", v.HasExtraCarets(), v.SelectedText())
		}

		vimBlockCtrl(t, v, "r")
		if got := v.contents(); got != "!?1234\n!?12\n!?1234" {
			t.Fatalf("after redo = %q, want %q", got, "!?1234\n!?12\n!?1234")
		}
		if v.HasExtraCarets() {
			t.Fatalf("after redo: extra=%v, want false", v.HasExtraCarets())
		}

		// Undo again and verify a subsequent single-caret insert only touches one line (no hidden multi-carets).
		v.typeText("u")
		if got := v.contents(); got != "1234\n12\n1234" || v.HasExtraCarets() {
			t.Fatalf("after second u: contents=%q extra=%v", got, v.HasExtraCarets())
		}
		v.typeText("iZ")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "1234\n12\nZ1234" {
			t.Fatalf("after single-caret insert post-undo = %q, want %q", got, "1234\n12\nZ1234")
		}

		// Lines shorter than the block's left column are skipped by I.
		vShort := newTestView(t, "1234\n12\n1234")
		vShort.SetVimMode(true)
		vShort.typeText("3l")
		vimBlockCtrl(t, vShort, "v")
		vShort.typeText("2jI!")
		vShort.press(gfx.KeyEscape, 0)
		if got := vShort.contents(); got != "123!4\n12\n123!4" {
			t.Fatalf("block I skipping short line = %q, want %q", got, "123!4\n12\n123!4")
		}
		vShort.typeText("u")
		if got := vShort.contents(); got != "1234\n12\n1234" {
			t.Fatalf("after u on short-line block I = %q, want %q", got, "1234\n12\n1234")
		}
	})

	t.Run("block A pads short lines types at every caret and undoes padding with insert", func(t *testing.T) {
		v := newTestView(t, "1234\n12\n1234")
		v.SetVimMode(true)

		v.typeText("2l")
		vimBlockCtrl(t, v, "v")
		v.typeText("2jA!?")
		if !v.HasExtraCarets() || v.vim.mode != vimInsert {
			t.Fatalf("during block A insert: extra=%v mode=%v", v.HasExtraCarets(), v.vim.mode)
		}
		if got := v.contents(); got != "1234!?\n12  !?\n1234!?" {
			t.Fatalf("during block A typing = %q, want %q", got, "1234!?\n12  !?\n1234!?")
		}
		v.press(gfx.KeyEscape, 0)
		if v.HasExtraCarets() || v.vim.mode != vimNormal {
			t.Fatalf("after Escape from block A: extra=%v mode=%v", v.HasExtraCarets(), v.vim.mode)
		}

		v.typeText("u")
		if got := v.contents(); got != "1234\n12\n1234" {
			t.Fatalf("after single u from block A = %q, want %q", got, "1234\n12\n1234")
		}
		if v.HasExtraCarets() {
			t.Fatalf("after u from block A: extra=%v, want false", v.HasExtraCarets())
		}

		// $A appends at each line's own end without space padding.
		v.typeText("gg")
		vimBlockCtrl(t, v, "v")
		v.typeText("2j$A!")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "1234!\n12!\n1234!" {
			t.Fatalf("after block $A = %q, want %q", got, "1234!\n12!\n1234!")
		}
		v.typeText("u")
		if got := v.contents(); got != "1234\n12\n1234" {
			t.Fatalf("after u from block $A = %q, want %q", got, "1234\n12\n1234")
		}
	})

	t.Run("block c and C replace across all lines and undo in one step", func(t *testing.T) {
		v := newTestView(t, "1234\n12\n1234")
		v.SetVimMode(true)

		vimBlockCtrl(t, v, "v")
		v.typeText("2jcXY")
		if !v.HasExtraCarets() || v.vim.mode != vimInsert {
			t.Fatalf("during block c insert: extra=%v mode=%v", v.HasExtraCarets(), v.vim.mode)
		}
		if got := v.contents(); got != "XY34\nXY\nXY34" {
			t.Fatalf("during block c typing = %q, want %q", got, "XY34\nXY\nXY34")
		}
		v.press(gfx.KeyEscape, 0)
		if v.HasExtraCarets() || v.vim.mode != vimNormal {
			t.Fatalf("after Escape from block c: extra=%v mode=%v", v.HasExtraCarets(), v.vim.mode)
		}

		v.typeText("u")
		if got := v.contents(); got != "1234\n12\n1234" {
			t.Fatalf("after single u from block c = %q, want %q", got, "1234\n12\n1234")
		}
		if v.HasExtraCarets() || v.SelectedText() != "" {
			t.Fatalf("after u from block c: extra=%v selected=%q", v.HasExtraCarets(), v.SelectedText())
		}

		vEnd := newTestView(t, "abcd\nef\nghij")
		vEnd.SetVimMode(true)
		vEnd.typeText("l")
		vimBlockCtrl(t, vEnd, "v")
		vEnd.typeText("2jC_")
		vEnd.press(gfx.KeyEscape, 0)
		if got := vEnd.contents(); got != "a_\ne_\ng_" {
			t.Fatalf("after block C = %q, want %q", got, "a_\ne_\ng_")
		}
		vEnd.typeText("u")
		if got := vEnd.contents(); got != "abcd\nef\nghij" {
			t.Fatalf("after single u from block C = %q, want %q", got, "abcd\nef\nghij")
		}
	})

	t.Run("block insert Backspace and dot repeat do not duplicate key events", func(t *testing.T) {
		v := newTestView(t, "1234\n1234\n1234")
		v.SetVimMode(true)

		vimBlockCtrl(t, v, "v")
		v.typeText("2jIab")
		v.press(gfx.KeyBackspace, 0)
		v.typeText("c")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "ac1234\nac1234\nac1234" {
			t.Fatalf("after block I with Backspace = %q, want %q", got, "ac1234\nac1234\nac1234")
		}
		if v.HasExtraCarets() {
			t.Fatalf("after Escape: extra=%v, want false", v.HasExtraCarets())
		}

		// Repeat with '.' on col 4 (before '3'). If Backspace was recorded once per extra caret,
		// replaying '.' would backspace multiple times and corrupt "ac12".
		v.typeText("gg4l.")
		if got := v.contents(); got != "ac12ac34\nac12ac34\nac12ac34" {
			t.Fatalf("after dot repeat = %q, want %q", got, "ac12ac34\nac12ac34\nac12ac34")
		}
		if v.HasExtraCarets() {
			t.Fatalf("after dot repeat: extra=%v, want false", v.HasExtraCarets())
		}

		v.typeText("u")
		if got := v.contents(); got != "ac1234\nac1234\nac1234" {
			t.Fatalf("after first u = %q, want %q", got, "ac1234\nac1234\nac1234")
		}
		if v.HasExtraCarets() {
			t.Fatalf("after first u: extra=%v, want false", v.HasExtraCarets())
		}

		v.typeText("u")
		if got := v.contents(); got != "1234\n1234\n1234" {
			t.Fatalf("after second u = %q, want %q", got, "1234\n1234\n1234")
		}
		if v.HasExtraCarets() {
			t.Fatalf("after second u: extra=%v, want false", v.HasExtraCarets())
		}
	})

	t.Run("block insert handles multi-byte UTF-8 text across lines", func(t *testing.T) {
		v := newTestView(t, "12\n34\n56")
		v.SetVimMode(true)

		vimBlockCtrl(t, v, "v")
		v.typeText("2jI中")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "中12\n中34\n中56" {
			t.Fatalf("after UTF-8 block I = %q, want %q", got, "中12\n中34\n中56")
		}
		v.typeText("u")
		if got := v.contents(); got != "12\n34\n56" {
			t.Fatalf("after u on UTF-8 block I = %q, want %q", got, "12\n34\n56")
		}
	})
}
