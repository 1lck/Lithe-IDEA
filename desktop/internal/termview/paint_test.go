package termview

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/vivaui/viva/gfx"
)

func TestHiddenMountPumpShowAndHide(t *testing.T) {
	v, p, n := liveTestView(t, Config{Prefill: "restored"})
	if !slices.Equal(n.calls, []string{"mount", "configure", "viewport", "prefill", "start"}) || n.views[0].Visible || len(p.input) != 0 {
		t.Fatal(n.calls)
	}
	if err := v.View(); err != nil {
		t.Fatal(err)
	}
	p.output = []byte("next")
	v.Pump()
	if !slices.Equal(n.calls, []string{"mount", "configure", "viewport", "prefill", "start", "pump"}) || string(n.input) != "restorednext" {
		t.Fatal(n.calls)
	}
	for range 2 {
		if err := v.Layout(gfx.Rect{X: 12, Y: 34, Width: 640, Height: 240}, 2, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.View(); err != nil {
		t.Fatal(err)
	}
	if err := v.Hide(); err != nil {
		t.Fatal(err)
	}
	if len(n.views) != 3 || !n.views[1].Focused || n.views[1].HeightPX != 480 || n.views[1].WidthPX != 1280 || n.views[1].OriginX != 12 || n.views[1].OriginY != 34 || n.views[2].Visible || n.views[2].Focused || !v.live() {
		t.Fatal(n.views)
	}
	if !slices.Equal(n.calls[6:], []string{"viewport", "view", "viewport"}) {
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

func TestProviderLinkEventsDispatch(t *testing.T) {
	var links, textLinks []string
	var raw []string
	v, _, _ := liveTestView(t, Config{
		OpenLink:     func(uri string) { links = append(links, uri) },
		OpenTextLink: func(text string) { textLinks = append(textLinks, text) },
		Event:        func(ev json.RawMessage) { raw = append(raw, string(ev)) },
	})
	if v.stream == nil {
		t.Fatal("missing stream endpoint")
	}
	for _, ev := range []string{
		`{"event":"openLink","uri":"https://example.test/docs"}`,
		`{"event":"openTextLink","text":"src/main.go:42:5"}`,
		`{"event":"openLink","uri":""}`,
		`{"event":"other"}`,
	} {
		if rc := v.stream.emit(json.RawMessage(ev)); rc != nativeplugin.TerminalOK {
			t.Fatalf("emit %s: %d", ev, rc)
		}
	}
	v.Pump()
	if !slices.Equal(links, []string{"https://example.test/docs"}) {
		t.Fatalf("OpenLink = %v", links)
	}
	if !slices.Equal(textLinks, []string{"src/main.go:42:5"}) {
		t.Fatalf("OpenTextLink = %v", textLinks)
	}
	if len(raw) != 4 {
		t.Fatalf("Event count = %d, want 4", len(raw))
	}
}
