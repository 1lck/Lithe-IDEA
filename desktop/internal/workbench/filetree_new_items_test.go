package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

func openNewItemTree(t *testing.T, kernel *workbenchPluginViewKernel) (*harness, *project) {
	t.Helper()
	root := t.TempDir()
	writeTreeFiles(t, root, "source/keep.txt")
	kernel.functions = []string{"source.newItem"}
	options := uiPluginOptions(t, kernel, "dark", "en", []string{}, map[string]any{
		"newItems": []map[string]any{
			{"id": declarativeUIPluginID + ".type", "title": "Source File", "kind": "file", "function": "source.newItem", "order": 10,
				"variants": []map[string]string{{"id": "record", "title": "Record"}, {"id": "protocol", "title": "Protocol"}}},
			{"id": declarativeUIPluginID + ".package", "title": "Namespace", "kind": "directory", "function": "source.newItem", "order": 20},
		},
	}, "project.generate")
	h := newHarnessWithOptions(t, options)
	t.Cleanup(func() {
		if h.app.plugins != nil {
			h.app.plugins.DetachWorkspaces()()
		}
	})
	p := h.openTree(t, root)
	h.app.reloadPluginLanguages()
	h.settleChain()
	if len(h.app.newItemsOf(p)) != 2 {
		t.Fatalf("missing New menu contributions: %d, %s", len(h.app.pluginNewItems), lastNotification(h))
	}
	return h, p
}

func TestNewItemTemplateCreatesInSourceFolder(t *testing.T) {
	k := newWorkbenchPluginViewKernel()
	k.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		var answer string
		switch call.params["name"] {
		case "invalid":
			answer = `{"error":"Invalid declaration"}`
		case "pkg.Token":
			answer = `{"path":"pkg/Token.demo","text":"protocol Token {}"}`
		default:
			answer = `{"path":"pkg/Token.demo","text":"overwrite"}`
		}
		k.complete(events, call.operation, json.RawMessage(answer))
	}
	h, p := openNewItemTree(t, k)
	a := h.app
	folder := p.tree.find("source")
	p.indexing.presentation = map[string]core.ResolvedDirectoryEntry{"source": {Role: "sources"}}
	h.rightClickNamed("source")
	h.clickNamed(h.shared("native.new"))
	h.clickNamed("Source File")
	if !h.shows("Protocol") || !h.shows("Record") {
		t.Fatal("both template variants must be visible in the name dialog")
	}
	h.key(gfx.KeyDown)
	h.typeText("pkg.Token")
	h.key(gfx.KeyEnter)
	full := filepath.Join(p.root, "source", "pkg", "Token.demo")
	h.await("new source tab", func() bool { return p.docs.byPath(full) != nil || p.tree.prompt.err != "" })
	if p.docs.byPath(full) == nil || p.tree.prompt.open {
		t.Fatalf("new file did not open: %+v", p.tree.prompt)
	}
	h.settleChain()
	h.await("created source selected in the tree", func() bool { return p.tree.selected != nil && p.tree.selected.path == "source/pkg/Token.demo" })
	if p.tree.focusNode != nil {
		t.Fatal("the created file should keep keyboard focus in the editor")
	}
	if len(k.calls) != 1 {
		t.Fatalf("provider calls = %+v", k.calls)
	}
	call := k.calls[0]
	params := call.params
	if call.function != "source.newItem" || params["directory"] != "source" || params["sourceRoot"] != "source" || params["actionID"] != declarativeUIPluginID+".type" || params["variantID"] != "protocol" || params["language"] != "en" || params["name"] != "pkg.Token" {
		t.Fatalf("request = %+v", call)
	}
	a.openNewItem(p, folder, a.newItemsOf(p)[0])
	p.tree.prompt.name = "invalid"
	a.submitTreePrompt(p)
	h.settleChain()
	if !p.tree.prompt.open || p.tree.prompt.busy || p.tree.prompt.err != "Invalid declaration" {
		t.Fatalf("rejection lost: %+v", p.tree.prompt)
	}
	p.tree.prompt.name = "duplicate"
	a.submitTreePrompt(p)
	h.settleChain()
	if !p.tree.prompt.open || p.tree.prompt.busy || p.tree.prompt.err == "" || p.tree.prompt.err == "Invalid declaration" {
		t.Fatalf("expected conflict: %+v", p.tree.prompt)
	}
	if got, err := os.ReadFile(full); err != nil || string(got) != "protocol Token {}" {
		t.Fatalf("file is %q, %v", got, err)
	}
}

func TestNewItemTemplateRejectsEscapeAndStaleResults(t *testing.T) {
	k := newWorkbenchPluginViewKernel()
	k.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		answer := `{"path":"pkg/nested"}`
		if call.params["name"] == "escape" {
			answer = `{"path":"../other"}`
		}
		k.complete(events, call.operation, json.RawMessage(answer))
	}
	h, p := openNewItemTree(t, k)
	a := h.app
	folder := p.tree.find("source")
	action := a.newItemsOf(p)[1]
	a.openNewItem(p, folder, action)
	p.tree.prompt.name = "escape"
	a.submitTreePrompt(p)
	h.settleChain()
	if !p.tree.prompt.open || p.tree.prompt.err == "" {
		t.Fatalf("accepted invalid path: %+v", p.tree.prompt)
	}
	p.tree.prompt.name = "pkg.nested"
	a.submitTreePrompt(p)
	a.wait()
	a.pluginNewItems = nil
	h.settleChain()
	if !p.tree.prompt.open || p.tree.prompt.err == "" {
		t.Fatalf("accepted stale result: %+v", p.tree.prompt)
	}
	for _, name := range []string{"other", "source/pkg"} {
		if _, err := os.Stat(filepath.Join(p.root, name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected write at %s: %v", name, err)
		}
	}
	a.reloadPluginLanguages()
	h.settleChain()
	a.openNewItem(p, folder, action)
	p.tree.prompt.name = "pkg.nested"
	a.submitTreePrompt(p)
	a.wait()
	a.cancelTreePrompt(p)
	h.settleChain()
	if _, err := os.Stat(filepath.Join(p.root, "source", "pkg")); !os.IsNotExist(err) {
		t.Fatalf("cancelled template wrote a directory: %v", err)
	}
	a.openNewItem(p, folder, action)
	p.tree.prompt.name = "pkg.nested"
	a.submitTreePrompt(p)
	h.settleChain()
	if d, err := os.Stat(filepath.Join(p.root, "source", "pkg", "nested")); err != nil || !d.IsDir() || p.tree.prompt.open {
		t.Fatalf("directory = %v, %v, prompt=%+v", d, err, p.tree.prompt)
	}
	if _, set := k.calls[len(k.calls)-1].params["variantID"]; set {
		t.Fatal("directory received a variant")
	}
}

func TestNewItemTreeShortcutSharesMenuAndCreationTarget(t *testing.T) {
	k := newWorkbenchPluginViewKernel()
	h, p := openNewItemTree(t, k)
	h.clickNamed("source")
	h.settleChain()
	if !p.tree.rowFocused(h.driver.Snapshot().Focused) {
		t.Fatal("no keyboard focus on source row")
	}
	if primaryModifier() == gfx.ModifierMeta {
		if err := h.driver.Chord(gfx.ModifierMeta, "n"); err != nil {
			t.Fatal(err)
		}
	} else if err := h.driver.Key(gfx.KeyInsert, gfx.ModifierAlt); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if !h.hasPopupItem("Source File") || !h.hasPopupItem("Namespace") {
		t.Fatal("New is missing the plugin templates")
	}
	h.clickNamed("Namespace")
	if pr := p.tree.prompt; !pr.open || pr.node != p.tree.find("source") || pr.template == nil || pr.kind != treePromptNewDirectory || h.driver.Snapshot().Focused != treeItemField {
		t.Fatalf("New folder prompt is %+v", pr)
	}
	h.key(gfx.KeyEscape)
	if p.tree.prompt.open {
		t.Fatal("Escape did not close the name prompt")
	}
}
