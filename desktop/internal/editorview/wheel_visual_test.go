//go:build vivahead && lithevisual

package editorview

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestVisualEditorWheel(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture wheel frames")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		name, label := "light-en", "Editor line"
		look := Look{Background: gfx.RGB24(0xffffff), Foreground: gfx.RGB24(0x232529), Subtle: gfx.RGB24(0x62666c), Scrollbar: gfx.RGB24(0x888888)}
		if dark {
			name, label = "dark-zh", "编辑器行"
			look.Dark = true
			look.Background, look.Foreground, look.Subtle = gfx.RGB24(0x1e1f22), gfx.RGB24(0xbcbec4), gfx.RGB24(0x93979c)
		}
		var text strings.Builder
		for i := 1; i <= 160; i++ {
			fmt.Fprintf(&text, "%s %03d   %s\n", label, i, strings.Repeat("abc ", i%12+1))
		}
		v := newChromeView(t, text.String())
		session, err := headless.Open(app.Config{Width: 760, Height: 340,
			Paint:    func(c *gfx.Canvas, s gfx.Size) { v.Paint(c, gfx.Rect{Width: s.Width, Height: s.Height}, look) },
			OnScroll: func(e gfx.ScrollEvent) gfx.EventResult { r, _ := v.Scroll(e); return r },
		}, nil, headless.Options{Scale: 1})
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		if err := session.Scroll(gfx.ScrollEvent{X: 180, Y: 100, DeltaY: 240}); err != nil {
			t.Fatal(err)
		}
		var previous float32
		for i, step := range []time.Duration{0, 40 * time.Millisecond, 100 * time.Millisecond} {
			if err := session.Advance(step); err != nil {
				t.Fatal(err)
			}
			if v.scroll <= previous || v.scroll > 240 || session.Transitioning() != (i < 2) || (i == 2 && v.scroll != 240) {
				t.Fatalf("%s frame %d: scroll %v -> %v, transitioning %v", name, i, previous, v.scroll, session.Transitioning())
			}
			previous = v.scroll
			t.Log(name, session.Now(), v.scroll)
			if err := session.Screenshot(filepath.Join(out, fmt.Sprintf("%s-%d.png", name, i))); err != nil {
				t.Fatal(err)
			}
		}
	}
}
