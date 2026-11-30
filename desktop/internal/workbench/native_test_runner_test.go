package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// exerciseRunnerMarkers drives the gutter, the backend host methods and the Tests tree.
// The fixture backend returns failing then passing reports for the same selection.
func exerciseRunnerMarkers(t *testing.T, build func(Options) *harness, capture func(string)) {
	t.Helper()
	var h *harness
	var ref pluginservice.ContextRef
	var marker atomic.Value
	marker.Store("test")
	var runs atomic.Int32
	var docID string
	call := func(method string, params map[string]any) json.RawMessage {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		caller := pluginhost.WithCaller(ctx, pluginhost.Caller{PluginID: navFixturePluginID, SessionID: "nav-fixture"})
		params["context"] = ref
		raw, err := json.Marshal(params)
		if err != nil {
			t.Error(err)
			return nil
		}
		result, refused := h.app.plugins.HostServices.Respond(caller, pluginhost.MethodPrefix+method, raw)
		if refused != nil {
			t.Errorf("%s refused: %+v", method, refused)
			return nil
		}
		return result
	}
	options, kernel := editorActionFixture(t, nil, func(raw json.RawMessage) json.RawMessage {
		var request struct{ ActionID, RunID, Outcome, Suite, Case string }
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Error(err)
			return nil
		}
		switch {
		case request.ActionID != "":
			call("tests/start", map[string]any{"runner": "nav.invoke", "filters": []string{"case"}, "suite": "Checkout", "case": "adds item", "onFinish": "nav.invoke"})
		case request.Outcome != "":
			var page struct{ Tests []struct{ Status string } }
			if err := json.Unmarshal(call("tests/results", map[string]any{"runID": request.RunID}), &page); err != nil || len(page.Tests) != 1 {
				t.Errorf("result page: %+v, %v", page, err)
				return nil
			}
			marker.Store("test-" + page.Tests[0].Status)
			reply, _ := json.Marshal(map[string]any{"documents": []string{docID}})
			return reply
		case request.RunID != "":
			if request.Suite != "Checkout" || request.Case != "adds item" {
				t.Errorf("runner received the wrong selection: %s", raw)
			}
			status := "passed"
			if runs.Add(1) == 1 {
				status = "failed"
			}
			return json.RawMessage(fmt.Sprintf(`{"exitCode":0,"testResults":{"format":"litheTestResults","version":0,"tests":[{"suite":"Checkout","case":"adds item","status":%q,"durationMillis":19,"path":"Checkout.java","line":2}]}}`, status))
		}
		return json.RawMessage(`{}`)
	})
	kernel.collectFn = func() json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`{"actions":[{"id":"case","range":{"start":{"line":2,"column":1},"end":{"line":2,"column":9}},"title":"Run adds item","icon":%q,"invoke":{"functionID":"nav.invoke","params":{}}}]}`, marker.Load().(string)))
	}
	h = build(options)
	root := t.TempDir()
	writeFixture(t, root, map[string]string{"Checkout.java": "class Checkout {\n  void addsItem() {}\n}\n"})
	h.open(root)
	p := h.app.project
	h.app.openFile(p, filepath.Join(root, "Checkout.java"))
	h.settle()
	d := documentNamed(p, "Checkout.java")
	if d == nil {
		t.Fatal("source was not opened")
	}
	docID = strconv.Itoa(d.id)
	ref = h.app.plugins.Contexts.Open(root).ContextRef
	installCollectedNavActions(t, h, kernel, p, d)
	cell := findGutterIconCell(t, d, 1, 0)
	h.sendClick(center(cell))
	awaitMarker := func(status string) {
		h.await("native Tests "+status+" and updated gutter", func() bool {
			return p.tests.hasResults && len(p.tests.results.Tests) == 1 && p.tests.results.Tests[0].Status == status && len(d.actions) == 1 && d.actions[0].Icon == "test-"+status
		})
	}
	awaitMarker("failed")
	if !p.canRerunTestFilter("case") || p.canRerunTestFilter("suite") {
		t.Fatal("row actions ignore runner filters")
	}
	if capture != nil {
		capture("failed")
	}
	h.sendNamed("adds item")
	h.app.rerunTestRow(p, "", "Checkout", "adds item")
	awaitMarker("passed")
	if capture != nil {
		capture("passed")
	}
}

func TestNativeTestRunnerGutterAndRowRerun(t *testing.T) {
	exerciseRunnerMarkers(t, func(options Options) *harness { return newHarnessWithOptions(t, options) }, nil)
}
