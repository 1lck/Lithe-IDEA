package workbench

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
)

const (
	pageEditorID    = declarativeUIPluginID + ".page"
	outlineEditorID = declarativeUIPluginID + ".outline"
)

// customEditorOptions installs a plugin with two editors for Markdown files, which it draws in its
// own process.
func customEditorOptions(t testing.TB, kernel *workbenchPluginViewKernel, theme, language, page, outline string) Options {
	t.Helper()
	kernel.functions = []string{"page.open", "outline.open"}
	editor := func(id, title, function string, order int, files ...string) map[string]any {
		return map[string]any{
			"id": id, "title": title, "files": files, "order": order, "icon": map[string]string{"host": "plugin"},
			"processView": map[string]any{"function": function, "protocol": remote.Protocol},
		}
	}
	return uiPluginOptions(t, kernel, theme, language, []string{"onView:" + pageEditorID, "onView:" + outlineEditorID}, map[string]any{"customEditors": []map[string]any{
		editor(pageEditorID, page, "page.open", 1, "*.md"), editor(outlineEditorID, outline, "outline.open", 2, "docs/**/*.md", "*.md"),
	}}, "documents.read")
}

// editorConnections has the plugin connect to each editor opened, whose ends it receives.
func editorConnections(t *testing.T, kernel *workbenchPluginViewKernel) chan net.Conn {
	drawn := make(chan net.Conn, 8)
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		endpoint, _ := call.params["endpoint"].(string)
		conn, err := net.Dial("unix", endpoint)
		if err != nil {
			t.Errorf("connect to the editor: %v", err)
			return
		}
		t.Cleanup(func() { _ = conn.Close() })
		drawn <- conn
		kernel.complete(events, call.operation, json.RawMessage(`null`))
	}
	return drawn
}

func (h *harness) openMarkdown(name string) *document {
	h.t.Helper()
	p := h.app.project
	path := filepath.Join(p.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Title\n"), 0o600); err != nil {
		h.t.Fatal(err)
	}
	return h.openTreeFileTab(p, path)
}

// openWith picks an entry of the menu of the strip's button, whose hint names the editor in use.
func (h *harness) openWith(current, entry string) {
	h.t.Helper()
	h.clickNamed("Open with: " + current)
	h.popupClick(entry)
}

func openedEditor(t *testing.T, h *harness, d *document, drawn chan net.Conn) net.Conn {
	t.Helper()
	h.awaitWithin(10*time.Second, "the plugin's editor", func() bool {
		return len(drawn) > 0 && d.custom.view != nil && d.custom.view.process.visible
	})
	return <-drawn
}

// A plugin's editor changes nothing until the user picks it, for one tab or for every file like
// it. The plugin is told which document it shows.
func TestFilesOpenInThePluginEditorTheUserChose(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	drawn := editorConnections(t, kernel)
	h := newHarnessWithOptions(t, customEditorOptions(t, kernel, "dark", "en", "Page", "Outline"))
	openUIPlugin(h)
	first := h.openMarkdown("docs/first.md")
	if first.custom.view != nil || len(kernel.calls) != 0 {
		t.Fatal("the plugin's editor opened without being chosen")
	}
	h.openWith("Text Editor", "Page")
	page := openedEditor(t, h, first, drawn)
	surface, _ := kernel.calls[0].params["surface"].(map[string]any)
	document, _ := surface["document"].(map[string]any)
	if kernel.calls[0].function != "page.open" || surface["customEditorID"] != pageEditorID || document["documentID"] != documentPublicID(first) || document["path"] != "docs/first.md" {
		t.Fatalf("the editor was asked with %+v", kernel.calls[0])
	}
	if len(h.app.settings.CustomEditorChoices) != 0 {
		t.Fatalf("switching one tab chose %v", h.app.settings.CustomEditorChoices)
	}

	h.openWith("Page", "Outline")
	disconnected(t, page)
	outline := openedEditor(t, h, first, drawn)
	h.openWith("Outline", "Always open docs/**/*.md with Outline")
	if got := h.app.settings.CustomEditorChoices; len(got) != 1 || got[0] != (core.CustomEditorChoice{Pattern: "docs/**/*.md", EditorID: outlineEditorID}) {
		t.Fatalf("choices = %v", got)
	}
	second := h.openMarkdown("docs/second.md")
	openedEditor(t, h, second, drawn)
	if other := h.openMarkdown("other.md"); other.custom.view != nil {
		t.Fatal("a file outside the pattern opened in the editor")
	}
	if first.custom.view == nil {
		t.Fatal("looking at another tab ended the editor")
	}

	h.app.openFileAt(h.app.project, first.path, 1)
	h.settle()
	disconnected(t, outline)
	if first.custom.view != nil {
		t.Fatal("going to a line did not show it in the text editor")
	}
	h.app.closeTab(shownTab{doc: second})
	// The check of the file before closing may queue behind one already running.
	h.await("the closed tab's editor to end", func() bool { return second.custom.view == nil })
}

// An editor that cannot open, was disabled or cannot take the file leaves it in the text editor,
// and the choice as it is.
func TestTheTextEditorStandsInForAPluginEditor(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		events <- core.BackendEvent{Type: "requestCompleted", OperationID: call.operation, Error: json.RawMessage(`{"code":"plugin.function.failed","message":"The schema is newer."}`)}
	}
	h := newHarnessWithOptions(t, customEditorOptions(t, kernel, "dark", "en", "Page", "Outline"))
	openUIPlugin(h)
	h.app.settings.CustomEditorChoices = []core.CustomEditorChoice{{Pattern: "*.md", EditorID: pageEditorID}}
	d := h.openMarkdown("a.md")
	h.awaitWithin(10*time.Second, "the refusal", func() bool { return d.custom.refused == pageEditorID })
	if got := lastNotification(h); got != "“Page” couldn’t open a.md, so it’s in the text editor. The schema is newer." {
		t.Fatalf("notification = %q", got)
	}
	h.pageHit("Open with: Text Editor")
	if len(kernel.calls) != 1 || len(h.app.settings.CustomEditorChoices) != 1 {
		t.Fatalf("calls = %v, choices = %v", kernel.calls, h.app.settings.CustomEditorChoices)
	}

	drawn := editorConnections(t, kernel)
	h.openWith("Text Editor", "Page")
	conn := openedEditor(t, h, d, drawn)
	insertFirst(t, d, strings.Repeat("x", pluginservice.DocumentSnapshotMaxBytes))
	h.app.invalidator.Invalidate()
	h.settle()
	h.pageHit("Open with: Page")
	d.large = true
	h.app.invalidator.Invalidate()
	h.settle()
	disconnected(t, conn)
	h.pageHit("Open with: Text Editor")
	d.large = false
	h.app.invalidator.Invalidate()
	h.settle()
	conn = openedEditor(t, h, d, drawn)

	h.app.setPluginEnabled(declarativeUIPluginID, false)
	h.awaitWithin(10*time.Second, "the disabled plugin's editor to close", func() bool { return d.custom.view == nil })
	disconnected(t, conn)
	if _, offered := h.findPageHit("Open with: Text Editor"); offered || len(h.app.settings.CustomEditorChoices) != 1 {
		t.Fatalf("offered = %v, choices = %v", offered, h.app.settings.CustomEditorChoices)
	}
}

// Undo, redo and save work on the window's document while the plugin has the keyboard.
func TestUndoAndSaveStayTheWindowsInAPluginEditor(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	drawnByAProcess(t, kernel, 20)
	options := customEditorOptions(t, kernel, "dark", "en", "Page", "Outline")
	h := newHarnessWithOptions(t, options)
	h.app.settings.DisableAutoSave = true
	openUIPlugin(h)
	d := h.openMarkdown("a.md")
	h.openWith("Text Editor", "Page")
	h.awaitWithin(20*time.Second, "the plugin's picture", func() bool { return h.shows("Amber 100") })
	h.click(center(h.pageHit("Sort").Bounds))
	h.awaitWithin(10*time.Second, "the keyboard in the plugin's editor", func() bool { return h.app.focusedCustomEditor(h.driver.Snapshot().Focused) == d })

	// The custom editor has a backwards selection which the hidden host
	// view did not see. Exercise the actual window shortcuts below.
	before := editorview.EditSelection{AnchorColumn: 7, ActiveColumn: 2}
	after := editorview.EditSelection{AnchorColumn: 14, ActiveColumn: 9}
	if err := d.view.ApplyEditsWithSelection([]editorview.TextEdit{{Text: "Edited "}}, before, after); err != nil {
		t.Fatal(err)
	}
	primary := primaryModifier()
	chord := func(modifiers gfx.Modifiers, key rune) {
		t.Helper()
		if _, err := h.driver.ShortcutChord(modifiers, key); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	chord(primary, 'z')
	if got := d.view.TextSnapshot().String(); got != "# Title\n" {
		t.Fatalf("after undo: %q", got)
	}
	if a, c := d.view.SelectionOffsets(); a != 7 || c != 2 {
		t.Fatalf("selection after undo: %d..%d", a, c)
	}
	if runtime.GOOS == "darwin" {
		chord(primary|gfx.ModifierShift, 'z')
	} else {
		chord(primary, 'y')
	}
	if got := d.view.TextSnapshot().String(); !strings.Contains(got, "Edited") {
		t.Fatalf("after redo: %q", got)
	}
	if a, c := d.view.SelectionOffsets(); a != 14 || c != 9 {
		t.Fatalf("selection after redo: %d..%d", a, c)
	}
	chord(primary, 's')
	h.await("the save", func() bool { return !d.dirty() && !d.saving })
	if saved, err := os.ReadFile(d.path); err != nil || !strings.Contains(string(saved), "Edited") {
		t.Fatalf("saved %q, %v", saved, err)
	}
}

// A watch reports what the document became, whoever changed it, and its end.
func TestDocumentWatchFollowsADocumentUntilItCloses(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	h.app.settings.DisableAutoSave = true
	d := h.openMarkdown("a.md")
	root, id := h.app.project.root, documentPublicID(d)
	var seen []*pluginservice.DocumentSummary
	watch := func(id string) (func(), error) {
		return callOnWindow(h, "the watch", func(ctx context.Context) (func(), error) {
			return pluginWorkbench{app: h.app}.WatchDocument(ctx, root, id, func(summary *pluginservice.DocumentSummary) { seen = append(seen, summary) })
		})
	}
	if _, err := watch("d999"); hostErrorCode(err) != pluginservice.CodeNotFound {
		t.Fatalf("watching no document: %v", err)
	}
	stop, err := watch(id)
	if err != nil {
		t.Fatal(err)
	}
	h.app.invalidator.Invalidate()
	h.settle()
	if len(seen) != 0 {
		t.Fatalf("an unchanged document reported %+v", seen[0])
	}
	insertFirst(t, d, "x")
	h.app.invalidator.Invalidate()
	h.settle()
	if len(seen) != 1 || seen[0].DocumentID != id || seen[0].Version != d.view.Revision() || !seen[0].IsDirty {
		t.Fatalf("after an edit: %+v", seen)
	}
	h.app.saveDocument(h.app.project, d.id)
	h.await("the save", func() bool { return !d.dirty() && !d.saving })
	h.settle()
	if last := seen[len(seen)-1]; last == nil || last.IsDirty {
		t.Fatalf("after the save: %+v", last)
	}

	if _, err := watch(id); err != nil {
		t.Fatal(err)
	}
	stop()
	stop()
	h.settle()
	seen = nil
	h.app.closeTab(shownTab{doc: d})
	h.settle()
	if len(seen) != 1 || seen[0] != nil || len(h.app.project.docs.followers) != 0 {
		t.Fatalf("after the close: %+v, %d watches", seen, len(h.app.project.docs.followers))
	}
}

// insertFirst changes the document as a plugin's edit does.
func insertFirst(t *testing.T, d *document, text string) {
	t.Helper()
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Text: text}}); err != nil {
		t.Fatal(err)
	}
}
