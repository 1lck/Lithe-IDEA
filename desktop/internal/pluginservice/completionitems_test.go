package pluginservice

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

func TestDeclaredSnippetsCompleteTheirLanguagesWithoutABackend(t *testing.T) {
	service, workspace, _ := workflowService(t, &workflowWindow{})
	snapshot := InstalledSnapshot{catalog: core.InstalledContributions{Plugins: []core.PluginContributions{
		{PluginID: "dev.lithe.test.plain"},
		{PluginID: "dev.lithe.test.snippets", Snippets: json.RawMessage(
			`[{"prefix":"forr","body":"for ${1:i} {\n\t$0\n}","description":"Loop","languages":["Sample"]}]`)},
	}}}
	declared, err := snapshot.Snippets()
	if err != nil {
		t.Fatal(err)
	}
	service.SetSnippets(declared)
	if service.HasCompletionProvider(workspace.Path, "/work/a.txt", "other") || !service.HasCompletionProvider(workspace.Path, "/work/a.src", "sample") {
		t.Fatal("snippets serve the wrong languages")
	}
	items, err := service.PluginCompletions(t.Context(), workspace.Path, "/work/a.src", "sample", "d", 1, 4, 4, "  fo")
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v, %v", items, err)
	}
	item := items[0]
	want := core.PluginTextEdit{NewText: "for ${1:i} {\n  \t$0\n  }", Range: core.PluginDocumentRange{
		Start: core.PluginDocumentPosition{Line: 4, UTF16Column: 2}, End: core.PluginDocumentPosition{Line: 4, UTF16Column: 4},
	}}
	if item.Label != "forr" || item.Detail != "Loop" || item.InsertTextFormat != 2 || item.TextEdit == nil || *item.TextEdit != want {
		t.Fatalf("item = %+v with edit %+v", item, item.TextEdit)
	}
}

// Core hands provider answers on in their LSP shape, which once lost the columns of an edit and
// refused any item with documentation.
func TestProviderCompletionItemsKeepTheirEditsAndDocumentation(t *testing.T) {
	decoded, err := core.NewClient().DecodeEditorProviders(t.Context(), map[string]any{"kind": "result", "type": "completion", "value": json.RawMessage(
		`[{"label":"a","documentation":"Notes",
			"textEdit":{"newText":"ab","range":{"start":{"line":1,"character":3},"end":{"line":1,"character":5}}},
			"additionalTextEdits":[{"newText":"x","range":{"start":{"line":0,"character":2},"end":{"line":0,"character":2}}}]},
		{"label":"b","textEdit":{"newText":"b","insert":{"start":{"line":1,"character":3},"end":{"line":1,"character":4}},"replace":{"start":{"line":1,"character":3},"end":{"line":1,"character":6}}}}]`)})
	if err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Result completionItems `json:"result"`
	}
	if err := json.Unmarshal(decoded, &answer); err != nil {
		t.Fatal(err)
	}
	items, err := answer.Result.items()
	if err != nil || len(items) != 2 {
		t.Fatalf("items = %+v, %v", items, err)
	}
	if items[0].Documentation != "Notes" || items[0].TextEdit.Range.Start.UTF16Column != 3 || items[0].TextEdit.Range.End.UTF16Column != 5 ||
		len(items[0].AdditionalTextEdits) != 1 || items[0].AdditionalTextEdits[0].Range.Start.UTF16Column != 2 {
		t.Fatalf("first item = %+v", items[0])
	}
	if end := items[1].TextEdit.Range.End.UTF16Column; end != 4 {
		t.Fatalf("an item with two ranges ends at %d", end)
	}
}

type themeWindow struct {
	*workflowWindow
	next    int
	offered map[int]core.ThemePlugin
}

func (w *themeWindow) RegisterThemes(_ context.Context, themes core.ThemePlugin) (func(), error) {
	id := w.next
	w.next++
	w.offered[id] = themes
	return func() { delete(w.offered, id) }, nil
}

func TestRegisteredThemesLastAsLongAsTheirSubscription(t *testing.T) {
	const theme = `{"version":1,"id":"dusk","name":"Dusk","type":"dark"}`
	service, workspace, _ := workflowService(t, &workflowWindow{})
	register := func(themes string) (string, *pluginhost.Failure) {
		result, refusal := respond(t, service, "a", "themes/register", `{`+contextJSONOf(workspace)+`,"themes":`+themes+`}`)
		var created struct{ SubscriptionID string }
		if refusal == nil {
			if err := json.Unmarshal(result, &created); err != nil {
				t.Fatal(err)
			}
		}
		return created.SubscriptionID, refusal
	}
	if _, refusal := register("[" + theme + "]"); refusal == nil {
		t.Fatal("a window without themes accepted them")
	}
	window := &themeWindow{offered: map[int]core.ThemePlugin{}}
	service.workbench = window
	var ids []string
	for range maxThemeRegistrations {
		id, refusal := register("[" + theme + "]")
		if refusal != nil {
			t.Fatal(refusal)
		}
		ids = append(ids, id)
	}
	if len(window.offered) != maxThemeRegistrations {
		t.Fatalf("offered %d registrations", len(window.offered))
	}
	if _, refusal := register("[" + theme + "]"); refusal == nil || refusal.Code != CodeLimitExceeded || len(window.offered) != maxThemeRegistrations {
		t.Fatalf("one registration too many: %+v", refusal)
	}
	if _, refusal := register(`[]`); refusal == nil || refusal.Code != CodeInvalidParams {
		t.Fatalf("no themes: %+v", refusal)
	}
	service.resources.dispose(pluginhost.Caller{PluginID: "a", SessionID: "session-a"}, ids[0])
	if len(window.offered) != maxThemeRegistrations-1 {
		t.Fatal("a disposed registration is still offered")
	}
	service.Contexts.CloseAll()
	if len(window.offered) != 0 {
		t.Fatalf("closing the workspace kept %v", window.offered)
	}
}
