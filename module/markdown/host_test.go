package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// Drive the real command handler through the pinned SDK. Raw method names
// without the lithe/host/ prefix are rejected before reaching the host.
func TestMarkdownTabCommandOpensTheActiveDocument(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	backend := lithe.NewBackend("markdown")
	m := &module{backend: backend}
	done := make(chan error, 1)
	if err := backend.OnCommand(openTabCommandID, func(id string, ref *lithe.WorkspaceContext) error {
		err := m.openActiveTab(id, ref)
		done <- err
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); defer server.Close(); backend.Serve(server, server) }()
	t.Cleanup(func() {
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Error("SDK did not stop")
		}
	})

	reader := bufio.NewReader(client)
	type object = map[string]any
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
	send(object{"method": "lithe/host/commands/didRun", "params": object{"commandID": openTabCommandID, "context": object{"contextID": "window1", "generation": 1}}})
	doc := object{"documentID": "doc", "languageID": "markdown", "path": "notes/当前.md", "version": 9}
	for _, step := range []struct {
		method string
		result object
	}{
		{"editor/getActive", doc},
		{"documents/getSnapshot", object{"document": doc, "text": "# live"}},
		{"editor/openView", object{"opened": true}},
	} {
		frame := read()
		params, ok := frame["params"].(object)
		if !ok || frame["method"] != "lithe/host/"+step.method {
			t.Fatalf("want %s, got %v", step.method, frame)
		}
		ctx, _ := params["context"].(object)
		if ctx["contextID"] != "window1" || ctx["generation"] != float64(1) {
			t.Fatalf("wrong workspace %v", params)
		}
		if step.method == "documents/getSnapshot" && params["documentID"] != "doc" {
			t.Fatal(params)
		}
		if step.method == "editor/openView" && (params["key"] != previewKey("doc", "notes/当前.md") || params["title"] != "当前.md" || params["viewID"] != previewWindowID) {
			t.Fatal(params)
		}
		send(object{"id": frame["id"], "result": step.result})
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("command did not return")
	}
}

func TestPinnedPreviewSamePathAcrossRoots(t *testing.T) {
	docs := []markdownDocument{{DocumentID: "a", Path: "README.md"}, {DocumentID: "b", Path: "README.md"}}
	key := previewKey("b", "README.md")
	if pinnedDocumentID(docs, key) != "b" || pinnedDocumentID(docs[:1], key) != "" || pinnedDocumentID(docs, "README.md") != "" {
		t.Fatal("preview must not substitute another root's README")
	}
}

func TestOpenPreviewTabUsesHostPrefixAndSurfacesErrors(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	backend := lithe.NewBackend("markdown")
	m := &module{backend: backend}
	errCh := make(chan error, 1)
	if err := backend.OnCommand("test.open", func(_ string, ref *lithe.WorkspaceContext) error {
		err := m.openPreviewTab(*ref, "guide", "docs/guide.md")
		errCh <- err
		return err
	}); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); defer server.Close(); backend.Serve(server, server) }()
	t.Cleanup(func() {
		client.Close()
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Error("SDK did not stop")
		}
	})

	reader := bufio.NewReader(client)
	type object = map[string]any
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
		if err := json.Unmarshal(body, &frame); err != nil {
			t.Fatalf("SDK frame %s: %v", body, err)
		}
		return frame
	}
	versions := object{"versions": []int{0}}
	send(object{"id": 0, "method": "initialize", "params": object{"capabilities": object{"experimental": object{"litheLogging": versions, "litheFunctions": versions}}}})
	if read()["result"] == nil {
		t.Fatal("SDK did not initialize")
	}

	send(object{"method": "lithe/host/commands/didRun", "params": object{"commandID": "test.open", "context": object{"contextID": "window1", "generation": 2}}})
	frame := read()
	params, ok := frame["params"].(object)
	if !ok || frame["method"] != "lithe/host/editor/openView" {
		t.Fatalf("want lithe/host/editor/openView, got %v", frame)
	}
	ctx, _ := params["context"].(object)
	if ctx["contextID"] != "window1" || ctx["generation"] != float64(2) {
		t.Fatalf("wrong workspace context: %v", params)
	}
	if params["viewID"] != previewWindowID || params["key"] != previewKey("guide", "docs/guide.md") || params["title"] != "guide.md" {
		t.Fatalf("unexpected openView params: %v", params)
	}
	send(object{"id": frame["id"], "error": object{"code": -32000, "message": "denied"}})
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected openPreviewTab error when host rejects editor/openView")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("openPreviewTab did not return")
	}
}

func TestReadMarkdownSnapshotDistinguishesNotFoundFromTransientError(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rpcCode   int64
		wantError bool
	}{
		{name: "notFound treated as absent document", rpcCode: -32016, wantError: false},
		{name: "timeout treated as transient read error", rpcCode: -32015, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			backend := lithe.NewBackend("markdown")
			m := &module{backend: backend}
			type result struct {
				snap *documentSnapshot
				err  error
			}
			resCh := make(chan result, 1)
			if err := backend.OnCommand("test.snap", func(_ string, ref *lithe.WorkspaceContext) error {
				snap, err := m.readMarkdownSnapshot(*ref, "notes/A.md")
				resCh <- result{snap: snap, err: err}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			stopped := make(chan struct{})
			go func() { defer close(stopped); defer server.Close(); backend.Serve(server, server) }()
			t.Cleanup(func() {
				client.Close()
				select {
				case <-stopped:
				case <-time.After(5 * time.Second):
					t.Error("SDK did not stop")
				}
			})

			reader := bufio.NewReader(client)
			type object = map[string]any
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
				if err := json.Unmarshal(body, &frame); err != nil {
					t.Fatalf("SDK frame %s: %v", body, err)
				}
				return frame
			}
			versions := object{"versions": []int{0}}
			send(object{"id": 0, "method": "initialize", "params": object{"capabilities": object{"experimental": object{"litheLogging": versions, "litheFunctions": versions}}}})
			if read()["result"] == nil {
				t.Fatal("SDK did not initialize")
			}

			send(object{"method": "lithe/host/commands/didRun", "params": object{"commandID": "test.snap", "context": object{"contextID": "window1", "generation": 1}}})
			listFrame := read()
			if listFrame["method"] != "lithe/host/documents/list" {
				t.Fatalf("want documents/list, got %v", listFrame)
			}
			send(object{"id": listFrame["id"], "result": object{"documents": []object{
				{"documentID": "doc-a", "path": "notes/A.md", "languageID": "markdown", "version": 1},
			}}})

			snapFrame := read()
			if snapFrame["method"] != "lithe/host/documents/getSnapshot" {
				t.Fatalf("want documents/getSnapshot, got %v", snapFrame)
			}
			send(object{"id": snapFrame["id"], "error": object{"code": tc.rpcCode, "message": "failed"}})

			select {
			case got := <-resCh:
				if got.snap != nil {
					t.Fatalf("expected nil snapshot, got %+v", got.snap)
				}
				if (got.err != nil) != tc.wantError {
					t.Fatalf("err = %v, wantError=%v", got.err, tc.wantError)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("readMarkdownSnapshot did not return")
			}
		})
	}
}
