package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
)

type object = map[string]any

// Exercise actual SDK framing, workspace scoping, and subscription delivery.
type testHost struct {
	t      testing.TB
	w      *previewWindow
	send   func(object)
	read   func() object
	posted chan func()
}

func newTestHost(t testing.TB) *testHost {
	t.Helper()
	client, server := net.Pipe()

	if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	backend := lithe.NewBackend("markdown")
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		defer server.Close()
		backend.Serve(server, server)
	}()
	t.Cleanup(func() {
		client.Close()
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Error("SDK did not stop")
		}
	})

	reader := bufio.NewReader(client)

	send := func(frame object) {
		t.Helper()
		frame["jsonrpc"] = "2.0"
		body, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintf(client, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			t.Fatal(err)
		}
	}
	read := func() object {
		t.Helper()
		var size int
		header, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Sscanf(header, "Content-Length: %d", &size); err != nil || size < 1 || size > 1<<20 {
			t.Fatalf("invalid header %q", header)
		}
		if blank, err := reader.ReadString('\n'); err != nil || blank != "\r\n" {
			t.Fatalf("invalid separator %q: %v", blank, err)
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(reader, body); err != nil {
			t.Fatal(err)
		}
		var frame object
		if err := json.Unmarshal(body, &frame); err != nil || frame["error"] != nil {
			t.Fatalf("SDK reply %s: %v", body, err)
		}
		return frame
	}
	versions := object{"versions": []int{0}}
	send(object{"id": 0, "method": "initialize", "params": object{"capabilities": object{"experimental": object{"litheLogging": versions, "litheFunctions": versions}}}})
	if read()["result"] == nil {
		t.Fatal("SDK did not initialize")
	}

	ref, err := lithe.NewWorkspaceContext("window1", 1)
	if err != nil {
		t.Fatal(err)
	}
	m, err := newModule(backend, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	posted := make(chan func(), 8)
	w := &previewWindow{m: m, ref: ref, docID: "doc", wakes: new(app.Invalidator), postUI: func(fn func()) { posted <- fn }}
	w.initHandlers()
	t.Cleanup(w.close)
	return &testHost{t, w, send, read, posted}
}

func (h *testHost) dispatch() {
	h.t.Helper()
	select {
	case fn := <-h.posted:
		fn()
	case <-time.After(5 * time.Second):
		h.t.Fatal("no UI callback")
	}
}

func (h *testHost) request(method string) (any, object) {
	h.t.Helper()
	frame := h.read()
	params, ok := frame["params"].(object)
	if !ok || frame["method"] != "lithe/host/"+method {
		h.t.Fatalf("expected %s, got %v", method, frame)
	}
	if method != "subscriptions/dispose" {
		ctx, _ := params["context"].(object)
		if ctx["contextID"] != "window1" || ctx["generation"] != float64(1) {
			h.t.Fatal("wrong workspace", params)
		}
	}
	if strings.HasPrefix(method, "documents/") || method == "editor/applyEdits" {
		if params["documentID"] != "doc" {
			h.t.Fatal("wrong document", params)
		}
	}
	return frame["id"], params
}

func (h *testHost) reply(id any, result any) { h.send(object{"id": id, "result": result}) }

func TestEditorReadsOneDocumentAcrossSnapshotParts(t *testing.T) {
	h := newTestHost(t)
	w := h.w
	w.watchDocument()
	id, _ := h.request("workspace/getFolders")
	h.reply(id, object{"folders": []object{{"rootID": "root2"}}})
	id, _ = h.request("documents/watch")
	h.reply(id, object{"subscriptionID": "watch1"})
	h.dispatch()
	doc := object{"documentID": "doc", "path": "notes/当前 记录.md", "version": 9, "isReadOnly": true, "lineEnding": "crlf"}
	first := "# " + strings.Repeat("文", (128*1024-2)/3)
	rest := "🙂\r\n"
	size := len(first) + len(rest)
	id, params := h.request("documents/getSnapshot")
	if params["offset"] != float64(0) {
		t.Fatal(params)
	}
	h.reply(id, object{"document": doc, "text": first, "byteCount": size, "nextOffset": len(first)})
	id, params = h.request("documents/getSnapshot")
	if params["offset"] != float64(len(first)) || params["expectedVersion"] != float64(9) {
		t.Fatal(params)
	}
	h.reply(id, object{"document": doc, "text": rest, "byteCount": size, "nextOffset": nil})
	id, _ = h.request("editor/getSelections")
	h.reply(id, object{"documentID": "doc", "version": 9})
	h.dispatch()
	if w.rawSource != first+rest || w.path != doc["path"] || w.rootID != "root2" || !w.ensureSourceEditor().ReadOnly() {
		t.Fatal("live snapshot or metadata missing")
	}
	doc["version"] = 10
	doc["isReadOnly"] = false
	h.send(object{"method": "lithe/host/subscriptions/notify", "params": object{"subscriptionID": "watch1", "sequence": 1, "event": object{"document": doc}}})
	h.dispatch()
	id, _ = h.request("documents/getSnapshot")
	h.reply(id, object{"document": doc, "text": "# undo", "byteCount": 6})
	id, _ = h.request("editor/getSelections")
	h.reply(id, object{"documentID": "doc", "version": 10, "supportsEditSelections": true,
		"selections": []object{{"anchor": object{"line": 1, "column": 7}, "active": object{"line": 1, "column": 3}}}})

	h.dispatch()
	if w.version != 10 || w.sourceView.ReadOnly() || w.sourceView.TextSnapshot().String() != "# undo" || w.headings[0].text != "undo" {
		t.Fatal("host change missed")
	}
	if a, b := w.sourceView.SelectionOffsets(); a != 6 || b != 2 {
		t.Fatalf("restored selection = %d..%d", a, b)
	}
	w.close()
	id, params = h.request("subscriptions/dispose")
	if params["subscriptionID"] != "watch1" {
		t.Fatal(params)
	}
	h.reply(id, nil)
}

func TestPreviewResourcesUseTheTabFolder(t *testing.T) {
	h := newTestHost(t)
	w := h.w
	w.rootID, w.path = "root", "notes/中文/guide.md"
	for _, dest := range []string{"../../../outside", "/absolute", "file:///outside", "//example.org/path", "https://example.org/logo.png"} {
		if got := w.relativePath(dest); got != "" {
			t.Fatalf("invalid project resource %q resolved to %s", dest, got)
		}
	}
	w.followLink("../My%20File.md")
	id, params := h.request("editor/open")
	resource := params["resource"].(object)
	if resource["rootID"] != "root" || resource["path"] != "notes/My File.md" {
		t.Fatal(params)
	}
	h.reply(id, object{"opened": true})
	if _, ok := w.previewImage("./logo.png"); ok {
		t.Fatal("image painted before loading")
	}
	id, params = h.request("workspace/readFile")
	if params["resource"].(object)["path"] != "notes/中文/logo.png" {
		t.Fatal(params)
	}
	h.reply(id, object{"base64": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="})
	h.dispatch()
	if bmp, ok := w.previewImage("./logo.png"); !ok || bmp.Width != 1 || bmp.Height != 1 {
		t.Fatal("local image missing")
	}
}

func TestReadMarkdownSnapshotDistinguishesNotFoundFromTransientError(t *testing.T) {
	for _, tc := range []struct {
		name      string
		code      int
		wantError bool
	}{
		{"closed", -32016, false}, {"timeout", -32015, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHost(t)
			h.w.applySnapshot(&documentSnapshot{DocumentID: "doc", Path: "a.md", Text: "draft"})
			h.w.refreshAsync()
			id, _ := h.request("documents/getSnapshot")
			h.send(object{"id": id, "error": object{"code": tc.code, "message": "failed"}})
			h.dispatch()
			if (h.w.loadError != "") != tc.wantError || h.w.loaded != tc.wantError {
				t.Fatalf("loaded=%v error=%s", h.w.loaded, h.w.loadError)
			}
		})
	}
}
