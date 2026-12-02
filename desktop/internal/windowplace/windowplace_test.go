package windowplace

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestZeroPlacementOpensAtDefaultWhereTheSystemPuts(t *testing.T) {
	config := app.Config{MinWidth: 600, MinHeight: 400}
	Placement{}.Apply(&config, 1000, 700)
	if config.Width != 1000 || config.Height != 700 || config.Origin != nil || config.Maximized {
		t.Fatalf("config = %dx%d origin=%v maximized=%v, want 1000x700 placed by the system", config.Width, config.Height, config.Origin, config.Maximized)
	}
}

func TestFramedPlacementReopensWhereTheWindowWas(t *testing.T) {
	var p Placement
	p.Framed(gfx.Rect{X: 120, Y: -40, Width: 1333.6, Height: 801.2})
	p.Maximized = true
	// The placement goes through the file the window keeps it in.
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Placement
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	loaded.Sanitize()
	config := app.Config{MinWidth: 600, MinHeight: 400}
	loaded.Apply(&config, 1000, 700)
	if config.Width != 1334 || config.Height != 801 {
		t.Fatalf("size = %dx%d, want 1334x801", config.Width, config.Height)
	}
	if config.Origin == nil || *config.Origin != (gfx.Point{X: 120, Y: -40}) {
		t.Fatalf("origin = %v, want (120, -40)", config.Origin)
	}
	if !config.Maximized {
		t.Fatal("maximized was not kept")
	}
}

func TestSavedSizeIsRaisedToTheMinimum(t *testing.T) {
	config := app.Config{MinWidth: 900, MinHeight: 500}
	Placement{Width: 300, Height: 200}.Apply(&config, 1100, 720)
	if config.Width != 900 || config.Height != 500 {
		t.Fatalf("size = %dx%d, want the minimum 900x500", config.Width, config.Height)
	}
}

func TestFramedIgnoresAnEmptyFrame(t *testing.T) {
	p := Placement{Width: 800, Height: 600, Origin: &Origin{X: 10, Y: 20}}
	p.Framed(gfx.Rect{X: 500, Y: 500})
	if p.Width != 800 || p.Height != 600 || *p.Origin != (Origin{X: 10, Y: 20}) {
		t.Fatalf("placement = %+v origin %+v, want it unchanged", p, *p.Origin)
	}
}

func TestSanitizeDropsWhatNoWindowCanHave(t *testing.T) {
	nan := float32(math.NaN())
	p := Placement{Width: -5, Height: 400, Origin: &Origin{X: nan, Y: 0}}
	p.Sanitize()
	if p.Width != 0 || p.Height != 0 || p.Origin != nil {
		t.Fatalf("placement = %+v, want the default size placed by the system", p)
	}
	far := Placement{Width: 800, Height: 600, Origin: &Origin{X: 1e9, Y: 0}}
	far.Sanitize()
	if far.Origin != nil || far.Width != 800 {
		t.Fatalf("placement = %+v, want the size kept and the origin dropped", far)
	}
}
