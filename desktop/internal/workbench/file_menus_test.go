package workbench

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

// fileMenuOptions installs a plugin that adds entries to the menus of Markdown files and puts its
// own in place of the window's on *.board files. titles are those of the entries.
func fileMenuOptions(t testing.TB, kernel *workbenchPluginViewKernel, theme, language string, titles [4]string) Options {
	t.Helper()
	kernel.functions = []string{"files.export", "files.lanes"}
	id := func(suffix string) string { return declarativeUIPluginID + "." + suffix }
	places := []string{"editor", "editorTab", "projectTree"}
	return uiPluginOptions(t, kernel, theme, language, []string{}, map[string]any{"fileMenus": []map[string]any{
		{"id": id("markdown"), "files": []string{"*.md"}, "places": places, "items": []map[string]any{
			{"id": id("export"), "title": titles[0], "icon": map[string]string{"host": "plugin"}, "items": []map[string]any{
				{"id": id("export-html"), "title": titles[1], "function": "files.export"},
				{"id": id("export-pdf"), "title": titles[2], "function": "files.export"},
			}},
		}},
		{"id": id("board"), "files": []string{"*.board"}, "places": places, "mode": "replace", "items": []map[string]any{
			{"id": id("lanes"), "title": titles[3], "function": "files.lanes"},
		}},
	}}, "documents.read")
}

func TestPluginEntriesInFileMenus(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		if call.function == "files.lanes" {
			events <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation, Error: json.RawMessage(`{"code":"plugin.function.failed","message":"The board is locked."}`)}
			return
		}
		kernel.complete(events, call.operation, json.RawMessage(`{"ignored":true}`))
	}
	h := newHarnessWithOptions(t, fileMenuOptions(t, kernel, "dark", "en", [4]string{"Export", "As HTML", "As PDF", "Edit Lanes"}))
	openUIPlugin(h)
	p := h.app.project
	writeTreeFiles(t, p.root, "notes.md", "plan.board", "main.txt")
	// Not "Close", which the window's own button is also called on Linux and Windows.
	closeAll, own := h.shared("native.closeAllTabs"), h.shared("desktop.fileMenu.host")
	open := func(name string) *document { return h.openTreeFileTab(p, filepath.Join(p.root, name)) }
	menu := func(name string) {
		t.Helper()
		h.rightClickAt(h.tabHit(name))
	}

	open("main.txt")
	menu("main.txt")
	if h.hasPopupItem("Export") || h.hasPopupItem("Edit Lanes") || !h.hasPopupItem(closeAll) {
		t.Fatal("a file the plugin does not name has its entries")
	}
	h.key(gfx.KeyEscape)

	notes := open("notes.md")
	menu("notes.md")
	if !h.hasPopupItem(closeAll) || h.hasPopupItem(own) {
		t.Fatal("added entries took the place of the window's")
	}
	h.popupClick("Export")
	h.popupClick("As PDF")
	if len(kernel.calls) != 1 {
		t.Fatalf("calls = %+v, notified %q", kernel.calls, lastNotification(h))
	}
	call := kernel.calls[0]
	resource, _ := call.params["resource"].(map[string]any)
	document, _ := call.params["document"].(map[string]any)
	if call.function != "files.export" || call.params["itemID"] != declarativeUIPluginID+".export-pdf" || call.params["place"] != "editorTab" || call.params["language"] != "en" ||
		resource["path"] != "notes.md" || resource["rootID"] == "" || document["documentID"] != documentPublicID(notes) {
		t.Fatalf("params = %v", call.params)
	}

	open("plan.board")
	menu("plan.board")
	if h.hasPopupItem(closeAll) || !h.hasPopupItem("Edit Lanes") {
		t.Fatal("the plugin's menu did not take the place of the window's")
	}
	h.popupClick(own)
	if !h.hasPopupItem(closeAll) {
		t.Fatal("the window's entries are not in the submenu")
	}
	h.popupClick("Edit Lanes")
	if got := lastNotification(h); got != "“Edit Lanes” failed: The board is locked." {
		t.Fatalf("notification = %q", got)
	}

	for place, show := range map[string]func(){
		"editor": func() { h.rightClickAt(h.hit(p.selectedDocument(p.docs.group).hit)) },
		"projectTree": func() {
			h.chromeAction(core.SetChromeOpen(itemProject, true))
			h.app.refreshProjectTree(p)
			h.settle()
			h.rightClickAt(h.treeRowHit("plan.board").Bounds)
		},
	} {
		before := len(kernel.calls)
		show()
		if !h.hasPopupItem(own) {
			t.Fatalf("%s: no replaced menu", place)
		}
		h.popupClick("Edit Lanes")
		if len(kernel.calls) != before+1 || kernel.calls[before].params["place"] != place {
			t.Fatalf("%s: calls = %+v", place, kernel.calls)
		}
	}
}
