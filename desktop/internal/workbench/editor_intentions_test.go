package workbench

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func TestEditorIntentionsCompletionResolve(t *testing.T) {
	for _, name := range []string{"apply", "moved-caret", "escape", "server-error"} {
		t.Run(name, func(t *testing.T) {
			f := newSemanticFixture(t)
			f.server.features = map[string]bool{"completion": true, "completionResolve": true}
			f.d.view.GoToNavigation(0, 3, false)
			if err := f.h.driver.Key(gfx.KeySpace, gfx.ModifierControl); err != nil {
				t.Fatal(err)
			}
			f.waitForRequests(t, 1)
			f.deliver(t, "op-1", pluginMethodCompletion, json.RawMessage(`{"items":[{"label":"Widget","insertText":"Widget","data":{"id":42},"resolvePayload":{"label":"Widget","data":{"id":42}}}]}`))
			if err := f.h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			f.waitForRequests(t, 2)
			if req := f.kernel.request(1); req.Operation != "resolveCompletion" || req.URI != f.d.sync.uri || string(req.CompletionItem) != `{"label":"Widget","data":{"id":42}}` {
				t.Fatalf("resolve request = %+v", req)
			}
			if got := f.d.view.TextSnapshot().String(); got != "one\n" {
				t.Fatalf("completion applied before resolve: %q", got)
			}
			if name == "server-error" {
				f.h.app.applyPluginSemanticEvent(f.server, core.BackendEvent{Type: pluginSemanticCompleted, OperationID: "op-2", Method: "completionItem/resolve", Error: json.RawMessage(`{"code":-32603}`)})
				f.h.await("fallback completion", func() bool { return f.d.view.TextSnapshot().String() == "oneWidget\n" })
				return
			}
			if name == "escape" {
				if err := f.h.driver.Key(gfx.KeyEscape, 0); err != nil {
					t.Fatal(err)
				}
			}
			if name == "moved-caret" {
				f.d.view.GoToNavigation(0, 0, false)
			}
			result, err := json.Marshal(map[string]any{"item": core.PluginSemanticCompletionItem{
				Label: "Widget", TextEdit: &wordEdit(0, 0, 3, "Widget")[0], InsertTextFormat: 2,
				AdditionalTextEdits: wordEdit(0, 0, 0, "import lib.$1Widget\n"),
			}})
			if err != nil {
				t.Fatal(err)
			}
			f.deliver(t, "op-2", "completionItem/resolve", result)
			f.h.settle()
			if name != "apply" {
				if got := f.d.view.TextSnapshot().String(); got != "one\n" {
					t.Fatalf("late resolve changed document: %q", got)
				}
				return
			}
			if got := f.d.view.TextSnapshot().String(); got != "import lib.$1Widget\nWidget\n" {
				t.Fatalf("resolved completion = %q", got)
			}
			if line, column := f.d.view.CaretUTF16(); line != 1 || column != 6 {
				t.Fatalf("caret = %d:%d", line, column)
			}
		})
	}
}

func TestEditorIntentionsMenu(t *testing.T) {
	for _, tc := range []struct{ label, kind string }{
		{"quickFix", "quickfix"}, {"refactor", "refactor"}, {"source", "source"}, {"organizeImports", "source.organizeImports"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f := newSemanticFixture(t)
			f.server.features = map[string]bool{featureCodeActions: true, "codeAction." + tc.kind: true}
			f.d.view.GoToNavigation(0, 1, false)
			f.h.settle()
			cell, ok := f.d.view.CaretRect()
			if !ok {
				t.Fatal("missing caret geometry")
			}
			f.d.view.SetSelection(0, 3)
			f.h.settle()
			f.h.rightClickAt(cell)
			f.h.popupClick(f.h.shared("desktop.contextMenu.code"))
			if tc.label != "organizeImports" && f.h.hasPopupMenuItem(f.h.shared("desktop.intentions.organizeImports")) {
				t.Fatal("unadvertised imports action visible")
			}
			before := f.kernel.requestCount()
			f.h.popupClick(f.h.shared("desktop.intentions." + tc.label))
			f.h.await("filtered code action request", func() bool {
				n := f.kernel.requestCount()
				return n > before && f.kernel.request(n-1).Operation == "codeActions"
			})
			req := f.kernel.request(f.kernel.requestCount() - 1)
			var filter struct{ Only []string }
			if err := json.Unmarshal(req.CodeActionContext, &filter); err != nil || len(filter.Only) != 1 || filter.Only[0] != tc.kind || req.Range == nil || req.Range.Start.UTF16Column != 0 || req.Range.End.UTF16Column != 3 {
				t.Fatalf("action request = %+v, context %s", req, req.CodeActionContext)
			}
			response, err := json.Marshal(map[string]any{"actions": []core.PluginSemanticCodeAction{
				{Title: "Unsupported new file", Edit: &core.PluginSemanticWorkspaceEdit{Changes: map[string][]core.PluginTextEdit{filepath.Join(f.p.root, "missing.txt"): wordEdit(0, 0, 0, "new")}}},
				{Title: "Replace selection", Edit: &core.PluginSemanticWorkspaceEdit{Changes: map[string][]core.PluginTextEdit{f.d.path: wordEdit(0, 0, 3, "two")}}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			f.deliver(t, fmt.Sprintf("op-%d", f.kernel.requestCount()), pluginMethodCodeActions, response)
			f.h.await("available action", func() bool { return f.h.app.semantics.codeActions.open })
			if actions := f.h.app.semantics.codeActions.actions; len(actions) != 1 || actions[0].Title != "Replace selection" {
				t.Fatalf("actions: %+v", actions)
			}
			if err := f.h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			f.h.await("workspace edit", func() bool { return f.d.view.TextSnapshot().String() == "two\n" })
		})
	}
}
