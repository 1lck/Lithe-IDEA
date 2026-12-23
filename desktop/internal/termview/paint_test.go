package termview

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestHiddenMountPumpShowAndHide(t *testing.T) {
	v, p, n := liveTestView(t, Config{Prefill: "restored"})
	if !slices.Equal(n.calls, []string{"mount", "viewport", "prefill", "start"}) || n.views[0].Visible || len(p.input) != 0 {
		t.Fatal(n.calls)
	}
	if err := v.View(); err != nil {
		t.Fatal(err)
	}
	p.output = []byte("next")
	v.Pump()
	if !slices.Equal(n.calls, []string{"mount", "viewport", "prefill", "start", "pump"}) || string(n.input) != "restorednext" {
		t.Fatal(n.calls)
	}
	for range 2 {
		if err := v.Layout(gfx.Rect{Width: 640, Height: 240}, 2, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.View(); err != nil {
		t.Fatal(err)
	}
	if err := v.Hide(); err != nil {
		t.Fatal(err)
	}
	if len(n.views) != 3 || !n.views[1].Focused || n.views[1].HeightPX != 480 || n.views[1].WidthPX != 1280 || n.views[2].Visible || n.views[2].Focused || !v.live() {
		t.Fatal(n.views)
	}
	if !slices.Equal(n.calls[5:], []string{"viewport", "view", "viewport"}) {
		t.Fatal(n.calls)
	}
}

func TestViewFaultRetiresProviderAndTransport(t *testing.T) {
	for _, op := range []string{"viewport", "pump", "view"} {
		t.Run(op, func(t *testing.T) {
			exits := 0
			v, p, n := liveTestView(t, Config{Exited: func(*int) { exits++ }})
			n.fail = op
			if err := v.Layout(gfx.Rect{Width: 640, Height: 240}, 2, true); err == nil {
				if op == "view" {
					if v.View() == nil {
						t.Fatal("view failure swallowed")
					}
				} else {
					p.output = []byte("output")
					v.Pump()
				}
			}
			within(t, v.Close(), "fault cleanup")
			if exits != 1 || n.calls[len(n.calls)-1] != "close" {
				t.Fatal(exits, n.calls)
			}
		})
	}
}
