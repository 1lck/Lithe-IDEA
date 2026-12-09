package editorview

import (
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func vimTestMessages() Messages {
	return Messages{
		VimNormal:     "NORMAL",
		VimInsert:     "INSERT",
		VimReplace:    "REPLACE",
		VimVisual:     "VISUAL",
		VimVisualLine: "VISUAL LINE",
		VimUnknown:    func(cmd string) string { return "E492: " + cmd },
		VimNotFound:   func(pat string) string { return "E486: " + pat },
	}
}

func newVimTestView(t *testing.T, text string) *View {
	t.Helper()
	v := newTestView(t, text)
	v.SetMessages(vimTestMessages())
	v.SetVimMode(true)
	return v
}

func paintVimViewRows(v *View, rows int) {
	canvas := new(gfx.Canvas)
	v.Paint(canvas, gfx.Rect{Width: 600, Height: 200}, Look{})
	if rows > 0 && v.lineH > 0 {
		canvas.Reset()
		v.Paint(canvas, gfx.Rect{Width: 600, Height: float32(rows)*v.lineH + 1}, Look{})
	}
}

func vimCtrl(v *View, ch string) (gfx.EventResult, bool) {
	return v.Shortcut(gfx.KeyEvent{
		Target:    v.cfg.HitID,
		Key:       gfx.KeyUnknown,
		Modifiers: gfx.ModifierControl,
		Text:      ch,
	})
}

func TestVimModesToggleStatusAndInsertEntryPoints(t *testing.T) {
	t.Run("toggle clamps caret and preserves register", func(t *testing.T) {
		v := newTestView(t, "abc\ndef")
		v.SetMessages(vimTestMessages())
		if v.VimOn() || v.VimStatus() != "" {
			t.Fatalf("initial VimOn=%v VimStatus=%q, want false and empty", v.VimOn(), v.VimStatus())
		}

		// Caret past the last rune of line 0 clamps back onto 'c' when Vim turns on.
		v.SetSelection(3, 3)
		v.SetVimMode(true)
		if !v.VimOn() || v.VimStatus() != "NORMAL" {
			t.Fatalf("after enabling: VimOn=%v VimStatus=%q", v.VimOn(), v.VimStatus())
		}
		if line, col := v.Caret(); line != 0 || col != 2 {
			t.Fatalf("clamped caret = %d:%d, want 0:2", line, col)
		}

		v.typeText("yiw")
		v.SetVimMode(false)
		if v.VimOn() || v.VimStatus() != "" {
			t.Fatalf("after disabling: VimOn=%v VimStatus=%q", v.VimOn(), v.VimStatus())
		}
		v.SetVimMode(true)
		v.typeText("j0P")
		if got := v.contents(); got != "abc\nabcdef" {
			t.Fatalf("register across toggle = %q, want %q", got, "abc\nabcdef")
		}
	})

	t.Run("insert replace open line and status prompts", func(t *testing.T) {
		v := newVimTestView(t, "  hello")

		// I inserts at first non-blank; Escape steps back onto the last inserted rune.
		v.typeText("I!")
		if got := v.VimStatus(); got != "INSERT" {
			t.Fatalf("status in Insert = %q, want INSERT", got)
		}
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "  !hello" {
			t.Fatalf("after I! = %q", got)
		}
		if _, col := v.Caret(); col != 2 {
			t.Fatalf("caret after Escape = col %d, want 2", col)
		}

		// a appends after caret; A appends at line end.
		v.typeText("a?")
		v.press(gfx.KeyEscape, 0)
		v.typeText("A$")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "  !?hello$" {
			t.Fatalf("after a and A = %q", got)
		}

		// o / O preserve line indentation and insert counts repeat typed text.
		v.typeText("oX")
		v.press(gfx.KeyEscape, 0)
		v.typeText("OY")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "  !?hello$\n  Y\n  X" {
			t.Fatalf("after o and O = %q", got)
		}

		// R enters Replace mode, overwrites existing runes and appends past EOL.
		v.typeText("0R12345")
		if got := v.VimStatus(); got != "REPLACE" {
			t.Fatalf("status in Replace = %q, want REPLACE", got)
		}
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "  !?hello$\n12345\n  X" {
			t.Fatalf("after R = %q", got)
		}

		// Repeat count before i duplicates inserted text on Escape (gg lands at col 2, after leading spaces).
		v.typeText("gg3i-")
		v.press(gfx.KeyEscape, 0)
		if !strings.HasPrefix(v.contents(), "  ---!?hello$") {
			t.Fatalf("after 3i- = %q", v.contents())
		}

		// Visual, Visual Line, Search, and Ex prompts update VimStatus.
		v.typeText("v")
		if got := v.VimStatus(); got != "VISUAL" {
			t.Fatalf("status in Visual = %q", got)
		}
		v.typeText("V")
		if got := v.VimStatus(); got != "VISUAL LINE" {
			t.Fatalf("status in Visual Line = %q", got)
		}
		v.press(gfx.KeyEscape, 0)

		for _, prompt := range []string{"/abc", "?xyz", ":1"} {
			v.typeText(prompt)
			if got := v.VimStatus(); got != prompt {
				t.Fatalf("prompt status = %q, want %q", got, prompt)
			}
			v.press(gfx.KeyEscape, 0)
		}
	})
}

func TestVimMotionsCountsAndScreenNavigation(t *testing.T) {
	t.Run("basic vertical goal column line and named keys", func(t *testing.T) {
		v := newVimTestView(t, "  abcdef\nx\n  123456")
		v.typeText("6l")
		if line, col := v.Caret(); line != 0 || col != 6 {
			t.Fatalf("after 6l = %d:%d, want 0:6", line, col)
		}
		// Vertical j across a short line preserves the goal column on the third line.
		v.typeText("j")
		if line, col := v.Caret(); line != 1 || col != 0 {
			t.Fatalf("on short line = %d:%d, want 1:0", line, col)
		}
		v.typeText("j")
		if line, col := v.Caret(); line != 2 || col != 6 {
			t.Fatalf("after second j = %d:%d, want 2:6", line, col)
		}
		v.typeText("^")
		if line, col := v.Caret(); line != 2 || col != 2 {
			t.Fatalf("after ^ = %d:%d, want 2:2", line, col)
		}
		v.typeText("0")
		if _, col := v.Caret(); col != 0 {
			t.Fatalf("after 0 col = %d, want 0", col)
		}
		v.typeText("$")
		if _, col := v.Caret(); col != 7 {
			t.Fatalf("after $ col = %d, want 7", col)
		}
		v.typeText("g_")
		if _, col := v.Caret(); col != 7 {
			t.Fatalf("after g_ col = %d, want 7", col)
		}

		// Enter / - move to first non-blank; Backspace / Space move horizontally.
		v.typeText("-")
		if line, col := v.Caret(); line != 1 || col != 0 {
			t.Fatalf("after - = %d:%d, want 1:0", line, col)
		}
		v.press(gfx.KeyEnter, 0)
		if line, col := v.Caret(); line != 2 || col != 2 {
			t.Fatalf("after Enter = %d:%d, want 2:2", line, col)
		}
		v.typeText(" ")
		if _, col := v.Caret(); col != 3 {
			t.Fatalf("after Space col = %d, want 3", col)
		}
		v.press(gfx.KeyBackspace, 0)
		if _, col := v.Caret(); col != 2 {
			t.Fatalf("after Backspace col = %d, want 2", col)
		}

		// Named navigation keys route through vimKeyText.
		v.press(gfx.KeyUp, 0)
		v.press(gfx.KeyUp, 0)
		v.press(gfx.KeyHome, 0)
		if line, col := v.Caret(); line != 0 || col != 0 {
			t.Fatalf("after KeyUp/KeyHome = %d:%d, want 0:0", line, col)
		}
		v.press(gfx.KeyEnd, 0)
		v.press(gfx.KeyDown, 0)
		if line, col := v.Caret(); line != 1 || col != 0 {
			t.Fatalf("after KeyEnd/KeyDown = %d:%d, want 1:0", line, col)
		}
		v.press(gfx.KeyRight, 0) // line 1 has only 1 char, stays at 0
		v.press(gfx.KeyDown, 0)
		v.press(gfx.KeyRight, 0)
		v.press(gfx.KeyLeft, 0)
		if line, col := v.Caret(); line != 2 || col != 0 {
			t.Fatalf("after arrow keys = %d:%d, want 2:0", line, col)
		}
	})

	t.Run("words paragraphs brackets and character find", func(t *testing.T) {
		v := newVimTestView(t, "alpha.beta gamma\n\npara one\n\nfoo (a [b] c) bar")
		v.typeText("w")
		if line, col := v.Caret(); line != 0 || col != 5 {
			t.Fatalf("after w = %d:%d, want 0:5 ('.')", line, col)
		}
		v.typeText("W")
		if line, col := v.Caret(); line != 0 || col != 11 {
			t.Fatalf("after W = %d:%d, want 0:11 ('gamma')", line, col)
		}
		v.typeText("2b")
		if line, col := v.Caret(); line != 0 || col != 5 {
			t.Fatalf("after 2b = %d:%d, want 0:5 ('.')", line, col)
		}
		v.typeText("0e")
		if line, col := v.Caret(); line != 0 || col != 4 {
			t.Fatalf("after 0e = %d:%d, want 0:4", line, col)
		}
		v.typeText("0E")
		if line, col := v.Caret(); line != 0 || col != 9 {
			t.Fatalf("after 0E = %d:%d, want 0:9", line, col)
		}
		v.typeText("B")
		if line, col := v.Caret(); line != 0 || col != 0 {
			t.Fatalf("after B = %d:%d, want 0:0", line, col)
		}

		// Paragraph, gg, and G.
		v.typeText("}")
		if line, _ := v.Caret(); line != 1 {
			t.Fatalf("after } line = %d, want 1", line)
		}
		v.typeText("}")
		if line, _ := v.Caret(); line != 3 {
			t.Fatalf("after second } line = %d, want 3", line)
		}
		v.typeText("{")
		if line, _ := v.Caret(); line != 1 {
			t.Fatalf("after { line = %d, want 1", line)
		}
		v.typeText("G")
		if line, _ := v.Caret(); line != 4 {
			t.Fatalf("after G line = %d, want 4", line)
		}
		v.typeText("3gg")
		if line, _ := v.Caret(); line != 2 {
			t.Fatalf("after 3gg line = %d, want 2", line)
		}
		v.typeText("5G")
		if line, _ := v.Caret(); line != 4 {
			t.Fatalf("after 5G line = %d, want 4", line)
		}

		// % matches nested bracket forward from before '('.
		v.typeText("0%")
		if line, col := v.Caret(); line != 4 || col != 12 {
			t.Fatalf("after 0%% = %d:%d, want 4:12 (closing ')')", line, col)
		}
		v.typeText("%")
		if line, col := v.Caret(); line != 4 || col != 4 {
			t.Fatalf("after second %% = %d:%d, want 4:4 (opening '(')", line, col)
		}

		// f / F / t / T and ; / , repeats.
		v.typeText("0fa")
		if _, col := v.Caret(); col != 5 {
			t.Fatalf("after fa col = %d, want 5", col)
		}
		v.typeText(";")
		if _, col := v.Caret(); col != 15 {
			t.Fatalf("after ; col = %d, want 15", col)
		}
		v.typeText(",")
		if _, col := v.Caret(); col != 5 {
			t.Fatalf("after , col = %d, want 5", col)
		}
		v.typeText("tr")
		if _, col := v.Caret(); col != 15 {
			t.Fatalf("after tr col = %d, want 15", col)
		}
		v.typeText("Ta")
		if _, col := v.Caret(); col != 6 {
			t.Fatalf("after Ta col = %d, want 6", col)
		}
		v.typeText("Fz") // miss leaves caret unchanged
		if _, col := v.Caret(); col != 6 {
			t.Fatalf("after missed Fz col = %d, want 6", col)
		}
	})

	t.Run("screen motions paging and workbench chord ownership", func(t *testing.T) {
		var lines []string
		for i := 0; i < 20; i++ {
			lines = append(lines, "line")
		}
		v := newVimTestView(t, strings.Join(lines, "\n"))
		paintVimViewRows(v, 5)

		v.typeText("L")
		if line, _ := v.Caret(); line != 4 {
			t.Fatalf("L line = %d, want 4", line)
		}
		v.typeText("M")
		if line, _ := v.Caret(); line != 2 {
			t.Fatalf("M line = %d, want 2", line)
		}
		v.typeText("H")
		if line, _ := v.Caret(); line != 0 {
			t.Fatalf("H line = %d, want 0", line)
		}

		if res, ok := vimCtrl(v, "f"); !ok || !res.Handled {
			t.Fatalf("Ctrl+F = (%+v, %v), want handled", res, ok)
		}
		if line, _ := v.Caret(); line != v.vimPageRows() {
			t.Fatalf("after Ctrl+F line = %d, want %d", line, v.vimPageRows())
		}
		if res, ok := vimCtrl(v, "b"); !ok || !res.Handled {
			t.Fatalf("Ctrl+B = (%+v, %v), want handled", res, ok)
		}
		if line, _ := v.Caret(); line != 0 {
			t.Fatalf("after Ctrl+B line = %d, want 0", line)
		}

		for _, owned := range []string{"w", "t"} {
			if res, ok := vimCtrl(v, owned); !ok || !res.Handled {
				t.Fatalf("Ctrl+%s = (%+v, %v), want handled no-op", owned, res, ok)
			}
		}
		if _, ok := vimCtrl(v, "p"); ok {
			t.Fatal("Ctrl+P should not be owned by Vim mode")
		}
	})
}

func TestVimOperatorsTextObjectsUndoAndDotRepeat(t *testing.T) {
	t.Run("operators counts undo redo and dot repeat", func(t *testing.T) {
		v := newVimTestView(t, "one two three\n  indented\nlast")

		// dw deletes word + trailing space; cw preserves space after word.
		v.typeText("dw")
		if got := v.contents(); got != "two three\n  indented\nlast" {
			t.Fatalf("after dw = %q", got)
		}
		v.typeText(".")
		if got := v.contents(); got != "three\n  indented\nlast" {
			t.Fatalf("after . repeating dw = %q", got)
		}

		// Single undo step reverts the last dot-repeated command, then Undo reverts dw.
		v.typeText("u")
		if got := v.contents(); got != "two three\n  indented\nlast" {
			t.Fatalf("after u = %q", got)
		}
		if res, ok := vimCtrl(v, "r"); !ok || !res.Handled {
			t.Fatalf("Ctrl+R = (%+v, %v), want handled redo", res, ok)
		}
		if got := v.contents(); got != "three\n  indented\nlast" {
			t.Fatalf("after Ctrl+R = %q", got)
		}

		// Multi-character Insert is undone in one u step and repeated with .
		v.typeText("ia-")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "a-three\n  indented\nlast" {
			t.Fatalf("after insert = %q", got)
		}
		v.typeText("u")
		if got := v.contents(); got != "three\n  indented\nlast" {
			t.Fatalf("multi-char insert did not undo as one step: %q", got)
		}
		if res, ok := vimCtrl(v, "r"); !ok || !res.Handled {
			t.Fatal("Ctrl+R failed")
		}
		v.typeText("$.")
		if got := v.contents(); got != "a-threa-e\n  indented\nlast" {
			t.Fatalf("after . repeating insert = %q", got)
		}

		// >> and << shift indentation, cc keeps leading whitespace, r replaces chars, ~ toggles case.
		v.typeText("j>>")
		if !strings.Contains(v.contents(), "\n      indented\n") {
			t.Fatalf("after >> = %q", v.contents())
		}
		v.typeText("<<")
		if !strings.Contains(v.contents(), "\n  indented\n") {
			t.Fatalf("after << = %q", v.contents())
		}
		v.typeText("ccNEW")
		v.press(gfx.KeyEscape, 0)
		if !strings.Contains(v.contents(), "\n  NEW\n") {
			t.Fatalf("after cc = %q", v.contents())
		}
		// Caret after ccNEW<Esc> is at 'W' (col 4); ^2~ jumps to 'N' and toggles "NE".
		v.typeText("^2~")
		if !strings.Contains(v.contents(), "\n  neW\n") {
			t.Fatalf("after ^2~ = %q", v.contents())
		}
		v.typeText("^3rx")
		if !strings.Contains(v.contents(), "\n  xxx\n") {
			t.Fatalf("after 3rx = %q", v.contents())
		}

		// J joins lines; dd on final line removes the preceding newline without leaving a trailing blank line.
		v.typeText("ggJ")
		if got := v.contents(); got != "a-threa-e xxx\nlast" {
			t.Fatalf("after J = %q", got)
		}
		v.typeText("Gdd")
		if got := v.contents(); got != "a-threa-e xxx" {
			t.Fatalf("after Gdd = %q", got)
		}
	})

	t.Run("x X D C s S Y and cw", func(t *testing.T) {
		v := newVimTestView(t, "abc def\nxyz")
		v.typeText("cwONE")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "ONE def\nxyz" {
			t.Fatalf("after cw = %q", got)
		}
		// After cwONE<Esc>, caret is on 'E' (col 2); x deletes 'E' leaving caret on ' ' (col 2),
		// then X deletes 'N' before the caret.
		v.typeText("xX")
		if got := v.contents(); got != "O def\nxyz" {
			t.Fatalf("after xX = %q, want %q", got, "O def\nxyz")
		}
		v.typeText("Ctail")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "Otail\nxyz" {
			t.Fatalf("after Ctail = %q", got)
		}
		v.typeText("0sQ")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "Qtail\nxyz" {
			t.Fatalf("after sQ = %q", got)
		}
		v.typeText("jYp")
		if got := v.contents(); got != "Qtail\nxyz\nxyz" {
			t.Fatalf("after Yp = %q", got)
		}
		v.typeText("Srep")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != "Qtail\nxyz\nrep" {
			t.Fatalf("after Srep = %q", got)
		}
		v.typeText("0lD")
		if got := v.contents(); got != "Qtail\nxyz\nr" {
			t.Fatalf("after 0lD = %q", got)
		}
	})

	t.Run("text objects and count override on dot", func(t *testing.T) {
		v := newVimTestView(t, `one "two" [a] {'b'}`)

		v.typeText("diw")
		if got := v.contents(); got != ` "two" [a] {'b'}` {
			t.Fatalf("after diw = %q", got)
		}
		v.typeText("wci\"Z")
		v.press(gfx.KeyEscape, 0)
		if got := v.contents(); got != ` "Z" [a] {'b'}` {
			t.Fatalf("after ci\" = %q", got)
		}
		v.typeText(`f"da"`)
		if got := v.contents(); got != ` [a] {'b'}` {
			t.Fatalf("after da\" = %q", got)
		}
		v.typeText("fadi[")
		if got := v.contents(); got != ` [] {'b'}` {
			t.Fatalf("after di[ = %q", got)
		}
		v.typeText("f'di'")
		if got := v.contents(); got != ` [] {''}` {
			t.Fatalf("after di' = %q", got)
		}
		v.typeText("da{")
		if got := v.contents(); got != ` [] ` {
			t.Fatalf("after da{ = %q", got)
		}

		// Dot repeat count override: 1x followed by 3. deletes 3 characters.
		v2 := newVimTestView(t, "abcdef")
		v2.typeText("x")
		v2.typeText("3.")
		if got := v2.contents(); got != "ef" {
			t.Fatalf("after x then 3. = %q, want %q", got, "ef")
		}
	})
}

func TestVimVisualAndVisualBlock(t *testing.T) {
	t.Run("visual and visual line operators swap and paste", func(t *testing.T) {
		v := newVimTestView(t, "alpha\nbeta\ngamma")

		// vlloy swaps ends and yanks "alp"; p in normal pastes after caret.
		v.typeText("vlloy")
		if got := v.contents(); got != "alpha\nbeta\ngamma" {
			t.Fatalf("visual yank edited text: %q", got)
		}
		v.typeText("vlop")
		// Visual selection "al" replaced with yanked "alp" -> "alppha" (replaced "al" moves to unnamed reg).
		if got := v.contents(); got != "alppha\nbeta\ngamma" {
			t.Fatalf("after visual paste = %q", got)
		}
		// Unnamed register now holds the replaced selection "al" ("alp" + "al" + "pha").
		v.typeText("p")
		if got := v.contents(); got != "alpalpha\nbeta\ngamma" {
			t.Fatalf("after p of overwritten visual text = %q", got)
		}

		// Visual Line > indents both lines; uppercase D deletes full lines even from charwise Visual.
		v.typeText("ggVj>")
		if got := v.contents(); got != "    alpalpha\n    beta\ngamma" {
			t.Fatalf("after Vj> = %q", got)
		}
		v.typeText("ggvD")
		if got := v.contents(); got != "    beta\ngamma" {
			t.Fatalf("after vD = %q", got)
		}

		// Visual 'o' swaps anchor and caret so extending left expands the prior anchor end.
		vo := newVimTestView(t, "abcde")
		vo.typeText("lvlo")
		if line, col := vo.Caret(); line != 0 || col != 1 {
			t.Fatalf("after lvlo caret = %d:%d, want 0:1", line, col)
		}
		vo.typeText("hd")
		if got := vo.contents(); got != "de" {
			t.Fatalf("after lvlohd = %q, want %q", got, "de")
		}
	})

	t.Run("visual block y p r d dollar I setup and exit", func(t *testing.T) {
		v := newVimTestView(t, "1234\n12\n1234")
		paintVimViewRows(v, 5)

		// y then p across same line count pastes one part per line; r replaces block chars.
		if res, ok := vimCtrl(v, "v"); !ok || !res.Handled {
			t.Fatalf("Ctrl+V = (%+v, %v)", res, ok)
		}
		v.typeText("2jy")
		if got := v.VimStatus(); got != "NORMAL" {
			t.Fatalf("after block y status = %q", got)
		}
		v.typeText("ll")
		_, _ = vimCtrl(v, "v")
		v.typeText("2jp")
		if got := v.contents(); got != "1212\n1212\n1212" {
			t.Fatalf("after block y and p = %q", got)
		}

		v.typeText("gg")
		_, _ = vimCtrl(v, "v")
		v.typeText("2jr_")
		if got := v.contents(); got != "__12\n__12\n__12" {
			t.Fatalf("after block r_ = %q", got)
		}

		// $ extends to EOL per line; d deletes the ragged right rectangle across lines.
		v.typeText("gg2l")
		_, _ = vimCtrl(v, "v")
		v.typeText("j$D")
		if got := v.contents(); got != "__\n__\n__12" {
			t.Fatalf("after block $D = %q", got)
		}

		// I sets up one caret per block line in Insert mode (typing multi-caret text is tracked separately).
		v.typeText("gg")
		_, _ = vimCtrl(v, "v")
		v.typeText("2jI")
		if !v.HasExtraCarets() || v.VimStatus() != "INSERT" {
			t.Fatalf("after block I setup: extra=%v status=%q", v.HasExtraCarets(), v.VimStatus())
		}
		v.press(gfx.KeyEscape, 0)
		if v.HasExtraCarets() || v.VimStatus() != "NORMAL" {
			t.Fatalf("after Escape from block I: extra=%v status=%q", v.HasExtraCarets(), v.VimStatus())
		}

		// Visual Block 'O' swaps horizontal corners (seen on Escape landing col), 'o' swaps rows (k extends up), and Escape clears extra carets.
		vSwap := newVimTestView(t, "1234\n1234\n1234")
		paintVimViewRows(vSwap, 5)
		_, _ = vimCtrl(vSwap, "v")
		vSwap.typeText("j")
		if !vSwap.HasExtraCarets() {
			t.Fatal("Visual Block did not create extra carets")
		}
		vSwap.press(gfx.KeyEscape, 0)
		if vSwap.HasExtraCarets() || vSwap.VimStatus() != "NORMAL" {
			t.Fatalf("after Escape from block: extra=%v status=%q", vSwap.HasExtraCarets(), vSwap.VimStatus())
		}
		if line, col := vSwap.Caret(); line != 1 || col != 1 {
			t.Fatalf("after block j Escape caret = %d:%d, want 1:1", line, col)
		}

		vSwap.typeText("gg")
		_, _ = vimCtrl(vSwap, "v")
		vSwap.typeText("jO")
		vSwap.press(gfx.KeyEscape, 0)
		if line, col := vSwap.Caret(); line != 1 || col != 0 {
			t.Fatalf("after block jO Escape caret = %d:%d, want 1:0", line, col)
		}

		vSwap.typeText("ggj")
		_, _ = vimCtrl(vSwap, "v")
		vSwap.typeText("jokrZ")
		if got := vSwap.contents(); got != "Z234\nZ234\nZ234" {
			t.Fatalf("after block o corner swap + krZ = %q, want %q", got, "Z234\nZ234\nZ234")
		}
	})
}

func TestVimRegistersPasteAndMarks(t *testing.T) {
	t.Run("unnamed yank delete ring named append and TextPaste", func(t *testing.T) {
		v := newVimTestView(t, "one\ntwo\nthree")

		// Yank goes to "0 and is not overwritten by subsequent d commands.
		v.typeText("yy")
		v.typeText("jdd") // linewise delete goes to "1
		v.typeText("x")   // small non-newline delete goes to "-
		v.typeText(`"0P`)
		if got := v.contents(); got != "one\none\nhree" {
			t.Fatalf("after \"0P = %q", got)
		}
		v.typeText(`"1p`)
		if got := v.contents(); got != "one\none\ntwo\nhree" {
			t.Fatalf("after \"1p = %q", got)
		}
		v.typeText(`"-p`)
		if got := v.contents(); got != "one\none\nttwo\nhree" {
			t.Fatalf("after \"-p = %q, want %q", got, "one\none\nttwo\nhree")
		}

		// Named register "a writes and "A appends.
		v2 := newVimTestView(t, "foo bar")
		v2.typeText(`"ayiw`)
		v2.typeText(`w"Ayiw`)
		v2.typeText(`$"ap`)
		if got := v2.contents(); got != "foo barfoobar" {
			t.Fatalf("after \"a and \"A = %q", got)
		}

		// TextPaste in Normal mode acts like p.
		v2.typeText("0")
		v2.applyText(app.TextEvent{Kind: app.TextPaste, Text: "!"})
		if got := v2.contents(); got != "f!oo barfoobar" {
			t.Fatalf("after TextPaste in Normal = %q", got)
		}
	})

	t.Run("marks jump operator range and shift on edits", func(t *testing.T) {
		v := newVimTestView(t, "  first\n  second\n  third")
		v.typeText("jwma") // line 1, col 2 ('s')
		v.typeText("gg")
		// Insert 3 bytes on line 0 before mark a: mark shifts by +3.
		v.typeText("I+++")
		v.press(gfx.KeyEscape, 0)
		v.typeText("`a")
		if line, col := v.Caret(); line != 1 || col != 2 {
			t.Fatalf("after `a after earlier insert = %d:%d, want 1:2", line, col)
		}
		v.typeText("$'a")
		if line, col := v.Caret(); line != 1 || col != 2 {
			t.Fatalf("after 'a = %d:%d, want 1:2", line, col)
		}
		// Unset mark is a safe no-op.
		v.typeText("`z")
		if line, col := v.Caret(); line != 1 || col != 2 {
			t.Fatalf("after unset `z = %d:%d, want 1:2", line, col)
		}
		// Operator to mark: delete from line 2 col 4 back to mark a.
		v.typeText("jllld`a")
		if got := v.contents(); got != "  +++first\n  rd" {
			t.Fatalf("after d`a = %q", got)
		}
	})
}

func TestVimSearchAndExCommands(t *testing.T) {
	t.Run("literal search backward wrap and whole word star hash", func(t *testing.T) {
		v := newVimTestView(t, "a.b[0] foo foobar _foo a.b[0] foo")

		// / matches literal regex metacharacters, Backspace trims prompt and cancels when empty.
		v.typeText("/z")
		v.press(gfx.KeyBackspace, 0)
		v.press(gfx.KeyBackspace, 0)
		if v.VimStatus() != "NORMAL" {
			t.Fatalf("empty search backspace did not cancel: %q", v.VimStatus())
		}

		v.typeText("/a.b[0]")
		v.press(gfx.KeyEnter, 0)
		if _, col := v.Caret(); col != 23 {
			t.Fatalf("first /a.b[0] col = %d, want 23", col)
		}
		// Empty / repeats previous pattern and wraps around.
		v.typeText("/")
		v.press(gfx.KeyEnter, 0)
		if _, col := v.Caret(); col != 0 {
			t.Fatalf("wrapped / col = %d, want 0", col)
		}
		v.typeText("N")
		if _, col := v.Caret(); col != 23 {
			t.Fatalf("N backward wrap col = %d, want 23", col)
		}

		// ? searches backward.
		v.typeText("?a.b[0]")
		v.press(gfx.KeyEnter, 0)
		if _, col := v.Caret(); col != 0 {
			t.Fatalf("? col = %d, want 0", col)
		}

		// W jumps across "a.b[0]" to "foo"; * searches whole word only (skips foobar and _foo).
		v.typeText("W*")
		if _, col := v.Caret(); col != 30 {
			t.Fatalf("* whole word col = %d, want 30", col)
		}
		v.typeText("#")
		if _, col := v.Caret(); col != 7 {
			t.Fatalf("# whole word back col = %d, want 7", col)
		}
	})

	t.Run("ex goto substitute visual range errors and exit callback", func(t *testing.T) {
		v := newVimTestView(t, "foo a/b\nfoo 2\nfoo 3\nfoo 4")
		var exits []string
		v.SetVimExit(func(cmd string) bool {
			exits = append(exits, cmd)
			return cmd != "q!"
		})

		v.typeText(":3")
		v.press(gfx.KeyEnter, 0)
		if line, _ := v.Caret(); line != 2 {
			t.Fatalf(":3 line = %d, want 2", line)
		}
		v.typeText(":99")
		v.press(gfx.KeyEnter, 0)
		if line, _ := v.Caret(); line != 3 {
			t.Fatalf(":99 clamped line = %d, want 3", line)
		}

		// Visual range substitution only touches selected lines 1..2.
		v.typeText("2ggVj:s/foo/BAR/g")
		v.press(gfx.KeyEnter, 0)
		if got := v.contents(); got != "foo a/b\nBAR 2\nBAR 3\nfoo 4" {
			t.Fatalf("after '<,'>s = %q", got)
		}
		v.typeText("u")
		if got := v.contents(); got != "foo a/b\nfoo 2\nfoo 3\nfoo 4" {
			t.Fatalf("substitution did not undo in one step: %q", got)
		}

		// Whole-file substitution with custom delimiter and capture groups.
		v.typeText(`:1`)
		v.press(gfx.KeyEnter, 0)
		v.typeText(`:s|a/b|(\0)-$|`)
		v.press(gfx.KeyEnter, 0)
		if got := v.contents(); got != "foo (a/b)-$\nfoo 2\nfoo 3\nfoo 4" {
			t.Fatalf("after custom delimiter :s = %q", got)
		}
		v.typeText(":%s/foo/baz/g")
		v.press(gfx.KeyEnter, 0)
		if got := v.contents(); got != "baz (a/b)-$\nbaz 2\nbaz 3\nbaz 4" {
			t.Fatalf("after %%s = %q", got)
		}

		// :noh and error messages (not found, unknown command), cleared by next Normal key.
		v.typeText(":noh")
		v.press(gfx.KeyEnter, 0)
		if v.VimStatus() != "NORMAL" {
			t.Fatalf(":noh status = %q, want NORMAL", v.VimStatus())
		}
		v.typeText(":%s/missing/x/")
		v.press(gfx.KeyEnter, 0)
		if v.VimStatus() != "E486: missing" {
			t.Fatalf("not found status = %q, want E486: missing", v.VimStatus())
		}
		v.typeText("l")
		if v.VimStatus() != "NORMAL" {
			t.Fatalf("next key did not clear error status: %q", v.VimStatus())
		}
		v.typeText(":bogus")
		v.press(gfx.KeyEnter, 0)
		if v.VimStatus() != "E492: bogus" {
			t.Fatalf("unknown command status = %q, want E492: bogus", v.VimStatus())
		}

		for _, cmd := range []string{"w", "q", "wq", "x", "q!"} {
			v.typeText(":" + cmd)
			v.press(gfx.KeyEnter, 0)
		}
		if !slices.Equal(exits, []string{"w", "q", "wq", "x", "q!"}) {
			t.Fatalf("exit commands = %v", exits)
		}
		// Callback returning false for q! shows VimUnknown.
		if v.VimStatus() != "E492: q!" {
			t.Fatalf("rejected exit status = %q, want E492: q!", v.VimStatus())
		}
	})
}
