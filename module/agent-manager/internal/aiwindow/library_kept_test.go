package aiwindow

import (
	"encoding/json"
	"reflect"
	"testing"
)

// fieldsOf decodes what value encodes, as Core reads a save.
func fieldsOf(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

// A save of an edited server or hook gives back what the window has no editor for, as the read
// answered it: the server's variables and note, the hook's name and the library's other lists. A
// renamed server names the name it had, so Core keeps the values of its variables.
func TestLibrarySaveKeepsWhatTheWindowDoesNotEdit(t *testing.T) {
	source := newFakeSource()
	library := fieldsOf(t, source.library.Library)
	library["subagents"] = []any{map[string]any{"name": "reviewer", "description": "Reviews a change", "body": "Review the change.", "fields": map[string]any{"model": "fast"}}}
	library["environment"] = []any{map[string]any{"name": "SHARED_TOKEN", "valueSet": true}}
	// Core holds the value a read gives as valueSet, and keeps it while a save gives none.
	source.environmentFake.library = map[string]string{"SHARED_TOKEN": "kept"}
	server := library["mcpServers"].([]any)[0].(map[string]any)
	server["note"] = "Searches the docs"
	server["environment"] = []any{map[string]any{"name": "DOCS_TOKEN", "valueSet": true}}
	library["hooks"].([]any)[0].(map[string]any)["name"] = "Format"
	data, err := json.Marshal(library)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &source.library.Library); err != nil {
		t.Fatal(err)
	}
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	m.openServer("docs-search")
	l.server.name = "docs"
	m.saveServer()
	settle(t, m)
	m.openHook("hook-1")
	l.hook.command = "make format"
	m.saveHook()
	settle(t, m)
	if len(source.saves) != 2 {
		t.Fatalf("saves = %d", len(source.saves))
	}

	for i, save := range source.saves {
		saved := fieldsOf(t, save.library)
		if !reflect.DeepEqual(saved["subagents"], library["subagents"]) || !reflect.DeepEqual(saved["environment"], library["environment"]) {
			t.Fatalf("save %d dropped the library's other lists: %v", i, saved)
		}
	}
	saved := fieldsOf(t, source.saves[0].library)["mcpServers"].([]any)[0].(map[string]any)
	if saved["name"] != "docs" || saved["renamedFrom"] != "docs-search" || saved["note"] != "Searches the docs" || !reflect.DeepEqual(saved["environment"], server["environment"]) {
		t.Fatalf("the renamed server = %v", saved)
	}
	hook := fieldsOf(t, source.saves[1].library)["hooks"].([]any)[0].(map[string]any)
	if hook["command"] != "make format" || hook["name"] != "Format" {
		t.Fatalf("the edited hook = %v", hook)
	}
}
