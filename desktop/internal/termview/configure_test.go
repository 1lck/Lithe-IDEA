package termview

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func lastConfig(t *testing.T, p *peer) configuration {
	t.Helper()
	var got configuration
	if err := json.Unmarshal(p.configs[len(p.configs)-1], &got); err != nil {
		t.Fatal(err)
	}
	got.Behavior.PromptToken = "" // Never print session metadata in appearance diagnostics.
	return got
}

// The provider draws with what the workbench chose: it hears of it before the first viewport,
// which decides the grid the shell starts with, and again only when something changed.
func TestAppearanceReachesTheProvider(t *testing.T) {
	view, p := configuredView(Config{Scrollback: 1234, Prefill: "old"})
	t.Cleanup(func() { view.Close() })
	resolved := lightANSI
	resolved[1] = [3]uint8{1, 2, 3}
	look := Look{
		Background: gfx.Color{Red: 1, Green: 1, Blue: 1}, Solid: gfx.RGB(250, 251, 252), Foreground: gfx.RGB(16, 17, 18),
		Cursor: gfx.RGB(0, 0, 255), Selection: gfx.RGB(176, 209, 250), Resolved: &resolved,
	}
	view.SetLook(look)
	view.SetFont(Font{Face: gfx.MonoClassic, Size: 12, Weight: gfx.WeightBold, LineSpacing: 1.5})
	view.SetCell(7.5, 15)
	view.SetCursor(Cursor{Shape: CursorBar, Thickness: CursorThick})
	view.SetOptions(Options{PlainShell: true, OptionAsMeta: true, WordWrapOff: true})
	area := gfx.Rect{Width: 640, Height: 384}
	layout := func() {
		t.Helper()
		if err := view.Layout(area, 2, true); err != nil {
			t.Fatal(err)
		}
		if err := view.View(); err != nil {
			t.Fatal(err)
		}
	}
	layout()
	if want := []string{"mount", "configure", "viewport", "prefill", "start"}; !slices.Equal(p.calls[:5], want) {
		t.Fatalf("the provider was called with %v, want %v first", p.calls, want)
	}
	got := lastConfig(t, p)
	want := configuration{
		Colors: &configurationColors{
			Background: "#ffffff00", Solid: "#fafbfc", Foreground: "#101112", Cursor: "#0000ff", Selection: "#b0d1fa", ANSI: got.Colors.ANSI,
		},
		// Rows are a whole pixel tall: 15 * 1.5 rounds to 23.
		Font:       configurationFont{Face: uint32(gfx.MonoClassic), Size: 12, Weight: gfx.WeightBold, CellWidth: 7.5, CellHeight: 23},
		Cursor:     configurationCursor{Shape: "bar", Thickness: "thick"},
		Scrollback: 1234,
		Behavior:   configurationBehavior{OptionAsMeta: true, WordWrapOff: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("configuration = %+v\nwant %+v", got, want)
	}
	if got.Colors.ANSI[1] != "#010203" || got.Colors.ANSI[2] != "#1a7f37" {
		t.Fatalf("ANSI colors = %v", got.Colors.ANSI)
	}

	// The host alone acts on the shell integration and Ctrl+V switches.
	view.SetOptions(Options{OptionAsMeta: true, WordWrapOff: true, CtrlVSendsToProgram: true})
	layout()
	if len(p.configs) != 1 {
		t.Fatalf("%d configurations for one appearance", len(p.configs))
	}
	view.SetLook(Look{Dark: true, Background: gfx.RGB(1, 1, 1), Foreground: gfx.RGB(255, 255, 255)})
	p.calls = nil
	layout()
	if got := lastConfig(t, p); len(p.configs) != 2 || got.Colors.Solid != "#010101" {
		t.Fatalf("a changed theme sent %d configurations, last %+v", len(p.configs), got)
	}
	if len(p.calls) == 0 || p.calls[0] != "configure" {
		t.Fatalf("the change must precede the layout: %v", p.calls)
	}
}

func TestHiddenTerminalReceivesChangedColorsOnce(t *testing.T) {
	view, p := configuredView(Config{})
	t.Cleanup(func() { view.Close() })
	view.Start()
	view.SetLook(Look{Background: gfx.RGB(24, 25, 26), Foreground: gfx.RGB(250, 250, 250)})
	for range 2 {
		if err := view.Hide(); err != nil {
			t.Fatal(err)
		}
	}
	if got := lastConfig(t, p); len(p.configs) != 2 || got.Colors == nil || got.Colors.Solid != "#18191a" {
		t.Fatalf("hidden provider received %d configurations, last %+v", len(p.configs), got)
	}
}

func TestAppearanceHasNoCellBeforeTheFirstFrame(t *testing.T) {
	view, p := configuredView(Config{})
	t.Cleanup(func() { view.Close() })
	view.SetCell(0, 0)
	view.Start()
	if got := lastConfig(t, p); got.Font.CellWidth != 0 || got.Font.CellHeight != 0 || got.Font.Size != defaultFontSize || got.Colors != nil {
		t.Fatalf("a terminal that was not laid out sent %+v", got)
	}
}

// A provider that refuses the appearance still runs the program.
func TestRefusedAppearanceKeepsTheTerminal(t *testing.T) {
	var failures []Failure
	view, p := configuredView(Config{Failed: func(f Failure) { failures = append(failures, f) }})
	t.Cleanup(func() { view.Close() })
	p.fail = "configure"
	view.Start()
	if !view.running || len(failures) != 1 || failures[0].Operation != "terminal_configure" {
		t.Fatalf("running %v after %+v", view.running, failures)
	}

	failures = nil
	view, p = configuredView(Config{Failed: func(f Failure) { failures = append(failures, f) }})
	t.Cleanup(func() { view.Close() })
	p.refuse = &nativeplugin.TerminalCallError{Operation: "configure", Status: nativeplugin.TerminalUnsupported}
	view.Start()
	if !view.running || len(failures) != 0 {
		t.Fatalf("a provider without the slot was reported: running %v, %+v", view.running, failures)
	}
}

func configuredView(c Config) (*View, *peer) {
	p := newPeer(OpenOptions{})
	c.start = func(localshell.Config) (shell, error) { return &fakeShell{done: make(chan struct{})}, nil }
	view := testView(c)
	view.open = openPeer(p)
	return view, p
}

// The composition of an input method lies on the provider's cursor, in the terminal's font.
func TestCompositionLiesOnTheCursor(t *testing.T) {
	view, p := configuredView(Config{})
	t.Cleanup(func() { view.Close() })
	host, control := gfx.Scope(1).At(0), gfx.Scope(1).At(1)
	view.BindControl(host, control)
	view.SetLook(Look{Background: gfx.RGB(255, 255, 255), Foreground: gfx.RGB(16, 17, 18)})
	view.SetFont(Font{Face: gfx.MonoClassic, Size: 12, Weight: gfx.WeightBold, LineSpacing: 1.5})
	view.SetCell(7.5, 15)
	ctx := app.TextInputContext{ID: control, Bounds: gfx.Rect{X: 100, Y: 200, Width: 640, Height: 384}}
	p.caret = gfx.Rect{X: 29, Y: 31, Width: 15, Height: 23}
	place := func(ctx app.TextInputContext) app.TextInput {
		var input app.TextInput
		view.PlaceComposition(ctx, &input)
		return input
	}
	if got := place(ctx); got.Bounds != (gfx.Rect{}) {
		t.Fatalf("placed at %v before the program ran", got.Bounds)
	}
	if err := errors.Join(view.Layout(gfx.Rect{Width: 640, Height: 384}, 2, true), view.View()); err != nil {
		t.Fatal(err)
	}
	got := place(ctx)
	if want := (gfx.Rect{X: 129, Y: 235, Width: 15, Height: 15}); got.Bounds != want {
		t.Errorf("composes at %v, want %v", got.Bounds, want)
	}
	if got.FontSize != 12 || got.Weight != gfx.WeightBold || got.MonoFace != gfx.MonoClassic || got.Color != gfx.RGB(16, 17, 18) {
		t.Errorf("composes in %+v", got)
	}
	view.PlaceComposition(ctx, nil)
	if got := place(app.TextInputContext{ID: host, Bounds: ctx.Bounds}); got.Bounds != (gfx.Rect{}) {
		t.Errorf("placed another control's input at %v", got.Bounds)
	}
	p.fail = "caret"
	if got := place(ctx); got.Bounds != (gfx.Rect{}) || got.FontSize != 0 {
		t.Errorf("without a cursor: %+v", got)
	}
}
