package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// symbolIconCase is one symbol a language server reports with an LSP SymbolKind.
type symbolIconCase struct {
	name string
	kind int
}

// The theme worker publishes independently of the workbench task queue. Wait for the
// requested mode and its rendered palette before sampling the painted symbol rows.
func symbolIconSnapshot(t *testing.T, h *harness, dark bool) app.Snapshot {
	t.Helper()
	mode := themeLight
	if dark {
		mode = themeDark
	}
	h.app.setTheme(mode)
	h.settleUntil("symbol icons in "+string(mode)+" mode", func() bool {
		pub := h.app.themes.published.Load()
		return pub != nil && pub.Catalog.Mode == string(mode) &&
			h.app.themes.rendered != nil && h.app.themes.rendered == pub.Look(dark)
	})
	if h.app.colors.Dark != dark {
		t.Fatalf("dark look = %v, want %v", h.app.colors.Dark, dark)
	}
	return h.driver.Snapshot()
}

// TestOutlineDrawsSymbolKindIconsAndKeepsLettersForTheRest checks the Structure tool window in
// both looks: a kind with an IntelliJ node icon paints that icon's colors in its row and no
// letter, and a kind without one, or a number outside the protocol, keeps its colored letter.
func TestOutlineDrawsSymbolKindIconsAndKeepsLettersForTheRest(t *testing.T) {
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	f := openSemanticFixtureText(t, h, kernel, strings.Repeat("line\n", 20))
	f.server.features = map[string]bool{featureDocumentSymbols: true}
	h.app.reduceChrome(core.SetChromeOpen(itemStructure, true))
	h.settle()
	f.waitForRequests(t, 1)
	cases := []symbolIconCase{
		{"pkgSymbol", 4}, {"ClassSymbol", 5}, {"methodSymbol", 6}, {"propertySymbol", 7},
		{"fieldSymbol", 8}, {"constructorSymbol", 9}, {"EnumSymbol", 10}, {"InterfaceSymbol", 11},
		{"functionSymbol", 12}, {"variableSymbol", 13}, {"CONSTANT_SYMBOL", 14}, {"MEMBER_SYMBOL", 22},
		{"StructSymbol", 23}, {"stringSymbol", 15}, {"TypeParam", 26}, {"unknownSymbol", 99},
	}
	symbols := make([]core.DocumentSymbol, 0, len(cases))
	for line, symbol := range cases {
		symbols = append(symbols, symbolAt(symbol.name, symbol.kind, line, line))
	}
	f.deliver(t, "op-1", pluginMethodDocumentSymbols, symbolsResult(t, symbols...))
	h.await("every symbol row", func() bool { return h.shows("unknownSymbol") })
	for _, dark := range []bool{false, true} {
		snapshot := symbolIconSnapshot(t, h, dark)
		for _, symbol := range cases {
			band := rowBand(t, snapshot, symbol.name, gfx.Role(0))
			letter := labelPaintedIn(snapshot, band, symbolKindMark(symbol.kind))
			icon, ok := fileicons.ForSymbolKind(symbol.kind, dark)
			switch {
			case ok && !iconPaintedIn(snapshot, band, icon):
				t.Errorf("dark %v: %s (kind %d) row does not paint its kind's icon", dark, symbol.name, symbol.kind)
			case ok && letter:
				t.Errorf("dark %v: %s (kind %d) row still paints the letter %q", dark, symbol.name, symbol.kind, symbolKindMark(symbol.kind))
			case !ok && !letter:
				t.Errorf("dark %v: %s (kind %d) has no icon but its row lacks the letter %q", dark, symbol.name, symbol.kind, symbolKindMark(symbol.kind))
			}
		}
	}
}

// TestEverywhereRowsDrawTheIconOfTheReportedSymbolKind follows workspace/symbol answers through
// Core's ranking and the merge into the All tab's rows, in both looks: each type or symbol row
// paints the icon of the SymbolKind its server reported, while a kind without an icon, a missing
// kind, and the file and text matches Core found paint the icon of their file.
func TestEverywhereRowsDrawTheIconOfTheReportedSymbolKind(t *testing.T) {
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "SearchNotes.txt"), []byte("Search notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Opening a project starts background reads of the installed run types.
	service, err := pluginservice.Open(kernel, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	h.open(root)
	p := h.app.project
	server := &pluginServer{
		session:    &pluginservice.LanguageSession{PluginID: "dev.lithe.test.symbols", Session: pluginbackend.Session{ID: "symbols"}},
		project:    p,
		buildReady: true,
		state:      "ready",
		features:   map[string]bool{featureWorkspaceSymbols: true},
	}
	h.app.pluginServerMu.Lock()
	h.app.pluginServers = map[string]*pluginServer{"dev.lithe.test.symbols": server}
	h.app.pluginServerMu.Unlock()
	defer func() {
		h.app.closeEverywhere(p)
		h.app.pluginServerMu.Lock()
		delete(h.app.pluginServers, "dev.lithe.test.symbols")
		h.app.pluginServerMu.Unlock()
	}()
	h.app.openEverywhere(p)
	h.app.everywhereView.scope = 0
	h.app.everywhereView.query.SetText("Search")
	h.settleChain()
	h.await("workspace symbols request", func() bool { return kernel.requestCount() == 1 })

	uri, err := core.NewClient().PluginDocumentURI(context.Background(), filepath.Join(p.root, "Shapes.fixture"), "auto")
	if err != nil {
		t.Fatal(err)
	}
	cases := []symbolIconCase{
		{"SearchClass", 5}, {"SearchInterface", 11}, {"SearchEnum", 10}, {"SearchStruct", 23},
		{"searchMethod", 6}, {"SEARCH_CONSTANT", 14}, {"searchString", 15}, {"searchMissingKind", 0},
	}
	// The answer is the JSON a server sends: each symbol has its kind and a one-line range.
	reported := make([]map[string]any, 0, len(cases))
	kinds := make(map[string]int, len(cases))
	for line, symbol := range cases {
		position := map[string]int{"line": line, "utf16Column": 0}
		reported = append(reported, map[string]any{
			"name": symbol.name, "kind": symbol.kind, "uri": uri,
			"range": map[string]any{"start": position, "end": position},
		})
		kinds[symbol.name] = symbol.kind
	}
	result, err := json.Marshal(map[string]any{"symbols": reported})
	if err != nil {
		t.Fatal(err)
	}
	h.app.applyPluginSemanticEvent(server, core.BackendEvent{Type: pluginSemanticCompleted, OperationID: "op-1", Method: pluginMethodWorkspaceSymbols, Result: result})
	h.settleChain()
	counts := func() map[string]int {
		got := map[string]int{}
		for _, match := range p.everywhere.matches {
			got[match.Kind]++
		}
		return got
	}
	h.await("ranked symbols beside the file and text matches", func() bool {
		got := counts()
		return got["type"] == 4 && got["symbol"] == 4 && got["file"] > 0 && got["content"] > 0 && !p.everywhere.running
	})
	for _, dark := range []bool{false, true} {
		snapshot := symbolIconSnapshot(t, h, dark)
		for _, match := range p.everywhere.matches {
			want := fileicons.ForFile(path.Base(match.Path), dark)
			symbolIcon := false
			if match.Kind == "type" || match.Kind == "symbol" {
				if match.SymbolName == nil {
					t.Fatalf("symbol match without a name: %+v", match)
				}
				kind, reportedKind := kinds[*match.SymbolName]
				if !reportedKind {
					t.Fatalf("unexpected symbol match %+v", match)
				}
				if icon, ok := fileicons.ForSymbolKind(kind, dark); ok {
					want, symbolIcon = icon, true
				}
			}
			label := searchMatchLabel(match)
			if got := h.app.everywhereRowIcon(p, match); !sameGeneratedIcon(got, want) {
				t.Errorf("dark %v: %s row (%s) icon is not the expected asset (symbol icon %v)", dark, label, match.Kind, symbolIcon)
			}
			band := rowBand(t, snapshot, label, gfx.RoleOption)
			if !iconPaintedIn(snapshot, band, want) {
				t.Errorf("dark %v: %s row (%s) does not paint the expected icon (symbol icon %v)", dark, label, match.Kind, symbolIcon)
			}
		}
	}
}

// sameGeneratedIcon reports whether got is a copy of the generated asset want.
func sameGeneratedIcon(got, want gfx.Icon) bool {
	return len(got.Layers) > 0 && len(want.Layers) > 0 && &got.Layers[0] == &want.Layers[0]
}

// rowBand is the area of the row named label: a list or tree row control (of role, when it is
// not zero) that is not a text label.
func rowBand(t *testing.T, snapshot app.Snapshot, label string, role gfx.Role) gfx.Rect {
	t.Helper()
	var band gfx.Rect
	found := false
	for _, hit := range snapshot.Hits {
		if hit.Label != label || hit.IsLabel || hit.Backdrop || hit.Bounds.Height <= 0 || (role != 0 && hit.Role != role) {
			continue
		}
		if !found || hit.Bounds.Width > band.Width {
			band, found = hit.Bounds, true
		}
	}
	if !found {
		t.Fatalf("no row named %q is painted", label)
	}
	return band
}

// iconPaintedIn reports whether the frame painted every layer color of icon inside band.
func iconPaintedIn(snapshot app.Snapshot, band gfx.Rect, icon gfx.Icon) bool {
	if len(icon.Layers) == 0 {
		return false
	}
	for _, layer := range icon.Layers {
		if !colorPaintedIn(snapshot, band, layer.Fill) {
			return false
		}
	}
	return true
}

// colorPaintedIn reports whether a primitive centered inside band has color's red, green and blue.
func colorPaintedIn(snapshot app.Snapshot, band gfx.Rect, color gfx.Color) bool {
	const tolerance = 0.5 / 255
	near := func(a, b float32) bool { return a-b <= tolerance && b-a <= tolerance }
	for _, primitive := range snapshot.Primitives {
		bounds := primitive.Bounds
		x, y := bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2
		if primitive.Kind == app.TrianglePrimitive {
			// An icon is painted as triangles, which are placed by their corners.
			points := primitive.Points
			x, y = (points[0].X+points[1].X+points[2].X)/3, (points[0].Y+points[1].Y+points[2].Y)/3
		}
		if x < band.X || x > band.X+band.Width || y < band.Y || y > band.Y+band.Height {
			continue
		}
		c := primitive.Color
		if c.Alpha > 0 && near(c.Red, color.Red) && near(c.Green, color.Green) && near(c.Blue, color.Blue) {
			return true
		}
	}
	return false
}

// labelPaintedIn reports whether a text label reading value is drawn inside band.
func labelPaintedIn(snapshot app.Snapshot, band gfx.Rect, value string) bool {
	for _, label := range snapshot.Labels {
		bounds := label.Bounds
		y := bounds.Y + bounds.Height/2
		if label.Value == value && bounds.X >= band.X && bounds.X < band.X+band.Width && y >= band.Y && y <= band.Y+band.Height {
			return true
		}
	}
	return false
}
