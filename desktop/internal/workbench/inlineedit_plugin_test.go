package workbench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestInlineEditPluginReplacement(t *testing.T) {
	const first, second, incompatible = "dev.lithe.test.first", "dev.lithe.test.second", "dev.lithe.test.incompatible"
	kernel := newWorkbenchPluginViewKernel()
	kernel.functions = []string{"ai.generate"}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		text := "two"
		if strings.HasPrefix(call.session, "session-"+second+"-") {
			text = "three"
		}
		kernel.complete(events, call.operation, json.RawMessage(`{"text":"`+text+`"}`))
	}
	h := newHarness(t, kernel)
	a := h.app
	a.aiKernel = nil // A selected plugin must work independently of the built-in kernel.
	root := t.TempDir()
	service, err := pluginservice.Open(kernel, h.store, root)
	if err != nil {
		t.Fatal(err)
	}
	a.plugins = service
	if err := service.AttachWorkbench(pluginWorkbench{app: a}); err != nil {
		t.Fatal(err)
	}
	for id, version := range map[string]int{first: 1, second: 1, incompatible: 2} {
		dir := filepath.Join(root, id, "1.0.0")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		manifest := fmt.Sprintf(`{"schemaVersion":0,"id":%q,"displayName":"Generator","version":"1.0.0","pluginAPIVersion":0,
			"requires":{"backend":0,"pluginFunctions":0},"permissions":["backend.launch"],
			"vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
			"pluginFunctions":{"exports":[{"id":"ai.generate","version":%d,"context":"workspace"}]},
			"backend":{"launch":{"kind":"packaged","path":"fixture.exe"}}}`, id, version)
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		copyTestBinary(t, filepath.Join(dir, "fixture.exe"))
		if err := service.Manager.SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}
	h.open(t.TempDir())
	p, d := openSyncDocumentText(t, h, a.project.root, "a.txt", "one\n")
	service.Contexts.Open(p.root)
	refresh := func() {
		entries, err := service.CurrentInstalled(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := service.ReadInstalled(t.Context(), entries)
		if err != nil {
			t.Fatal(err)
		}
		a.inlineGenerators = snapshot.WorkspaceExporters("ai.generate", 1)
	}
	refresh()
	run := func(id string) {
		t.Helper()
		a.settings.AIGeneration.InlineEditPluginID = id
		d.view.GoToNavigation(0, 0, false)
		a.requestInlineEdit(p, d.view)
		a.inline.instruction.SetText("replace")
		a.runInlineEdit(p)
		h.awaitWithin(5*time.Second, "inline generation", func() bool { return !a.inline.running })
	}
	for i, id := range []string{first, second} {
		run(id)
		want := []string{"two", "three"}[i]
		if !a.inline.hasResult || a.inline.result != want || len(a.inline.diff) != 2 {
			t.Fatalf("%s: result %q, failure %q, diff %v", id, a.inline.result, a.inline.failure, a.inline.diff)
		}
		if text, _ := d.view.Text(); string(text) != "one\n" {
			t.Fatalf("applied before confirmation: %q", text)
		}
		a.acceptInlineEdit(p)
		if text, _ := d.view.Text(); string(text) != want+"\n" || !d.view.Undo() {
			t.Fatalf("accept/undo: %q", text)
		}
	}
	if err := service.Manager.SetEnabled(first, false); err != nil {
		t.Fatal(err)
	}
	refresh()
	for _, id := range []string{first, incompatible, "dev.lithe.test.missing"} {
		a.settings.AIGeneration.InlineEditPluginID = id
		a.requestInlineEdit(p, d.view)
		if a.inline.open || a.inlineEditReady() {
			t.Fatalf("unavailable entry visible: %s", id)
		}
		if _, err := generateInlineEdit(t.Context(), service, p.root, id, ai.InlineEdit{SelectedText: "one", Instruction: "replace"}); err == nil {
			t.Fatalf("unexpected success for %s", id)
		}
	}
	kernel.mu.Lock()
	defer kernel.mu.Unlock()
	if len(kernel.calls) != 2 {
		t.Fatalf("got %d calls, want exactly two", len(kernel.calls))
	}
	for i, call := range kernel.calls {
		id := []string{first, second}[i]
		prompt, _ := call.params["prompt"].(string)
		if !strings.HasPrefix(call.session, "session-"+id+"-") || call.function != "ai.generate" || len(call.params) != 2 || !strings.Contains(prompt, `"selectedText":"one"`) || !strings.Contains(prompt, `"instruction":"replace"`) {
			t.Fatalf("wrong call: %+v", call)
		}
	}
}
