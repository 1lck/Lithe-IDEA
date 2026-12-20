package editorview

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/vivaui/viva/gfx"
)

func TestSameModeSyntaxPublicationReplacesCachedColors(t *testing.T) {
	var v View
	makeTheme := func(color string) *syntax.Theme {
		return syntax.NewTheme([]syntax.ThemeRule{{Token: "keyword", Foreground: color}})
	}
	look := Look{Dark: true, Foreground: gfx.RGB24(0xEEEEEE), Syntax: makeTheme("#123456")}
	v.applyLook(look)
	if got := v.theme.Match("keyword").Foreground; got != 0x123456 {
		t.Fatalf("first keyword = %x", got)
	}
	look.Syntax = makeTheme("#ABCDEF")
	v.applyLook(look)
	if got := v.theme.Match("keyword").Foreground; got != 0xABCDEF {
		t.Fatalf("stale keyword = %x", got)
	}
	if allocations := testing.AllocsPerRun(50, func() { v.applyLook(look) }); allocations != 0 {
		t.Fatalf("cached theme allocated %v", allocations)
	}
}
