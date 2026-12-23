package termview

import (
	"github.com/vivaui/viva/gfx"
	"math"
	"testing"
)

// A new view draws with the font it drew with before the font could be chosen.
func TestDefaultFontIsWhatTheTerminalAlwaysDrewWith(t *testing.T) {
	want := Font{Face: gfx.MonoSystem, Size: 13, LineSpacing: 1, Ligatures: true}
	if got := DefaultFont(); got != want {
		t.Fatalf("DefaultFont() = %+v, want %+v", got, want)
	}
	if got := New(Config{}).font; got != want {
		t.Fatalf("a new view's font = %+v, want %+v", got, want)
	}
}

// A size or spacing that names nothing usable falls back to its default, so the font a view
// holds is always one that can be laid out and two fonts that draw alike are equal.
func TestSetFontDefaultsWhatItIsNotGiven(t *testing.T) {
	nan := float32(math.NaN())
	inf := float32(math.Inf(1))
	for _, tc := range []struct {
		name  string
		given Font
		want  Font
	}{
		{
			name:  "nothing given",
			given: Font{},
			want:  Font{Face: gfx.MonoSystem, Size: 13, LineSpacing: 1},
		},
		{
			name:  "negative",
			given: Font{Size: -5, LineSpacing: -1, Ligatures: true},
			want:  Font{Size: 13, LineSpacing: 1, Ligatures: true},
		},
		{
			name:  "not a number or infinite",
			given: Font{Size: nan, LineSpacing: inf},
			want:  Font{Size: 13, LineSpacing: 1},
		},
		{
			name:  "all given",
			given: Font{Face: gfx.MonoClassic, Size: 15, LineSpacing: 1.4, Ligatures: true},
			want:  Font{Face: gfx.MonoClassic, Size: 15, LineSpacing: 1.4, Ligatures: true},
		},
	} {
		view := New(Config{})
		view.SetFont(tc.given)
		if view.font != tc.want {
			t.Errorf("%s: SetFont(%+v) left %+v, want %+v", tc.name, tc.given, view.font, tc.want)
		}
	}
}
