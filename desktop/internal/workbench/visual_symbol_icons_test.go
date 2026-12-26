//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Capture the same declarations on the three surfaces that present language symbols.
// Use the real outline response and search merge; the screenshot fixture supplies only
// the language server's data and ranking, never a preselected icon.
func TestVisualSymbolIcons(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
			h, _, shot := ellipsisVisual(t, kernel, look.theme, look.language, "symbol-icons")
			f := openSemanticFixtureText(t, h, kernel, "interface OrderStore {}\nenum OrderStatus { OPEN }\nclass Order {\n    int orderId;\n    Order() {}\n    void submitOrder() {}\n}\n")
			f.server.features = map[string]bool{featureDocumentSymbols: true}
			h.app.reduceChrome(core.SetChromeOpen(itemStructure, true))
			h.settle()
			f.waitForRequests(t, 1)
			declarations := []core.DocumentSymbol{
				symbolAt("OrderStore", 11, 0, 0), symbolAt("OrderStatus", 10, 1, 1),
				symbolAt("Order", 5, 2, 6, symbolAt("orderId", 8, 3, 3), symbolAt("Order", 9, 4, 4), symbolAt("submitOrder", 6, 5, 5)),
			}
			f.deliver(t, "op-1", pluginMethodDocumentSymbols, symbolsResult(t, declarations...))
			h.await("structure members", func() bool { return h.shows("submitOrder") && h.shows("OrderStatus") })
			shot("structure")

			path := filepath.Join(f.p.root, "A.java")
			uri, err := core.NewClient().PluginDocumentURI(context.Background(), path, "auto")
			if err != nil {
				t.Fatal(err)
			}
			var items []core.WorkspaceSymbol
			var order []int
			// The class and its constructor have the same name and URI. Their
			// source ranges distinguish the two declarations in real results.
			for i, d := range append(declarations, declarations[2].Children...) {
				items = append(items, core.WorkspaceSymbol{Name: d.Name, Kind: d.Kind, URI: uri, Range: &d.Range})
				order = append(order, i)
			}
			resolved, err := h.app.resolveWorkspaceSymbols(t.Context(), f.p.root, items)
			if err != nil {
				t.Fatal(err)
			}
			if len(resolved) != len(items) {
				t.Fatalf("resolved %d of %d distinct declarations", len(resolved), len(items))
			}
			h.app.openEverywhere(f.p)
			defer h.app.closeEverywhere(f.p)
			h.app.everywhereView.query.SetText("Order")
			for _, tab := range []struct {
				scope int
				name  string
			}{{1, "types"}, {3, "symbols"}} {
				h.app.everywhereView.scope = tab.scope
				h.app.updateEverywhere(f.p, "Order", tab.scope)
				s := &f.p.everywhereSymbols
				s.ranked = everywhereRankedMatches(resolved, order)
				h.app.everywhereSymbolsMerge(f.p)
				h.settleChain()
				h.await("three visible "+tab.name, func() bool {
					if len(f.p.everywhere.matches) != 3 {
						return false
					}
					for _, m := range f.p.everywhere.matches {
						if _, ok := h.findPageHit(searchMatchLabel(m)); !ok {
							return false
						}
					}
					return true
				})
				shot(tab.name)
			}
		})
	}
}
