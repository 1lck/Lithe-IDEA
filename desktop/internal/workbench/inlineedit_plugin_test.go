package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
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
	service := installInlineGenerators(t, h, kernel, map[string]int{first: 1, second: 1, incompatible: 2})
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
	run(first)
	if !a.inline.hasResult {
		t.Fatal("missing suggestion")
	}
	if err := d.view.ApplyEdits([]editorview.TextEdit{{Range: editorview.Range{Start: 0, End: 3}, Text: "changed"}}); err != nil {
		t.Fatal(err)
	}
	a.acceptInlineEdit(p)
	if text, _ := d.view.Text(); string(text) != "changed\n" || a.inline.open {
		t.Fatalf("stale result changed text: %q", text)
	}
	if err := service.Manager.SetEnabled(first, false); err != nil {
		t.Fatal(err)
	}
	refresh()
	for _, id := range []string{"", first, incompatible, "dev.lithe.test.missing"} {
		a.settings.AIGeneration.InlineEditPluginID = id
		a.requestInlineEdit(p, d.view)
		if a.inline.open || a.inlineEditReady() {
			t.Fatalf("unavailable entry visible: %s", id)
		}
		if _, err := generateInlineEdit(t.Context(), service, p.root, id, inlineEditPrompt{SelectedText: "one", Instruction: "replace"}); err == nil {
			t.Fatalf("unexpected success for %s", id)
		}
	}
	kernel.mu.Lock()
	defer kernel.mu.Unlock()
	if len(kernel.calls) != 3 {
		t.Fatalf("got %d calls, want exactly three", len(kernel.calls))
	}
	for i, call := range kernel.calls {
		id := []string{first, second, first}[i]
		prompt, _ := call.params["prompt"].(string)
		if !strings.HasPrefix(call.session, "session-"+id+"-") || call.function != "ai.generate" || len(call.params) != 2 || !strings.Contains(prompt, `"selectedText":"one"`) || !strings.Contains(prompt, `"instruction":"replace"`) {
			t.Fatalf("wrong call: %+v", call)
		}
	}
}

func installInlineGenerators(t *testing.T, h *harness, kernel *workbenchPluginViewKernel, versions map[string]int) *pluginservice.Service {
	t.Helper()
	a := h.app
	root := t.TempDir()
	service, err := pluginservice.Open(kernel, h.store, root)
	if err != nil {
		t.Fatal(err)
	}
	a.plugins = service
	if err := service.AttachWorkbench(pluginWorkbench{app: a}); err != nil {
		t.Fatal(err)
	}
	for id, version := range versions {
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
	return service
}

// blockInlineExport holds the actual workspace call until the test releases it.
func blockInlineExport(t *testing.T, h *harness) *blockingGate {
	t.Helper()
	const id = "dev.lithe.test.inline"
	gate := newBlockingGate(t)
	kernel := newWorkbenchPluginViewKernel()
	kernel.functions = []string{"ai.generate"}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if err := gate.SignalAndWait(ctx); err != nil {
			return
		}
		// An invalid result returns to the instruction field rather than the diff.
		kernel.complete(events, call.operation, json.RawMessage(`{}`))
	}
	service := installInlineGenerators(t, h, kernel, map[string]int{id: 1})
	service.Contexts.Open(h.app.project.root)
	h.app.inlineGenerators = map[string]bool{id: true}
	h.app.settings.AIGeneration.InlineEditPluginID = id
	return gate
}

func TestInlineEditCloseCancelsWorkspaceCall(t *testing.T) {
	h := newHarness(t, core.NewClient())
	h.open(t.TempDir())
	gate := blockInlineExport(t, h)
	p, d := openSyncDocumentText(t, h, h.app.project.root, "a.txt", "one\n")
	h.app.requestInlineEdit(p, d.view)
	h.app.runInlineEdit(p)
	gate.AwaitStarted(t, "workspace ai.generate")
	request := h.app.inline.request
	h.app.closeInlineEdit()
	if request.Err() != context.Canceled {
		t.Fatal("workspace request not cancelled")
	}
	gate.Release()
	h.settle()
	if text, _ := d.view.Text(); string(text) != "one\n" || h.app.inline.open || h.app.inline.hasResult {
		t.Fatalf("cancelled edit changed text or reopened: %q", text)
	}
}

func TestInlineEditAfterWindowCloseCannotRestartGenerator(t *testing.T) {
	const id = "dev.lithe.test.inline"
	kernel := newWorkbenchPluginViewKernel()
	kernel.functions = []string{"ai.generate"}
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		kernel.complete(events, call.operation, json.RawMessage(`{"text":"two"}`))
	}
	h := newHarness(t, kernel)
	service := installInlineGenerators(t, h, kernel, map[string]int{id: 1})
	h.open(t.TempDir())
	root := h.app.project.root
	service.Contexts.Open(root)
	edit := inlineEditPrompt{SelectedText: "one", Instruction: "replace"}
	if result, err := generateInlineEdit(t.Context(), service, root, id, edit); err != nil || result != "two" {
		t.Fatalf("initial generation = %q, %v", result, err)
	}
	service.Host.Stop(id)
	h.app.unsubscribeSettings()

	// A request queued before the window closed can still hold the service
	// and a valid workspace reference when the backend has already stopped.
	if _, err := generateInlineEdit(t.Context(), service, root, id, edit); err != pluginservice.ErrBackendUnavailable {
		t.Fatalf("late generation error = %v, want backend unavailable", err)
	}
	kernel.mu.Lock()
	defer kernel.mu.Unlock()
	if kernel.starts != 1 || len(kernel.calls) != 1 {
		t.Fatalf("got %d starts and %d calls, want one of each", kernel.starts, len(kernel.calls))
	}
}
