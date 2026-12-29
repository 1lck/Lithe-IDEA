package nativeplugin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Exercise the packaged backend and the real native receiver. Only host routing,
// credential lookup and HTTP are simulated; no keychain, live account or network.
func broadcastFromBackend(t *testing.T, r requestProbe, target *panel, status int, body, topic string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("GITHUB_PANEL_PACKAGE"), "bin", "github-backend"))
	cmd.Dir = t.TempDir()
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	check(t, err)
	out, err := cmd.StdoutPipe()
	check(t, err)
	check(t, cmd.Start())
	defer func() {
		_ = in.Close()
		check(t, cmd.Wait())
	}()
	type object = map[string]any
	send := func(msg object) {
		t.Helper()
		msg["jsonrpc"] = "2.0"
		data, err := json.Marshal(msg)
		check(t, err)
		_, err = fmt.Fprintf(in, "Content-Length: %d\r\n\r\n%s", len(data), data)
		check(t, err)
	}
	reader := bufio.NewReader(out)
	read := func() object {
		t.Helper()
		var n int
		_, err := fmt.Fscanf(reader, "Content-Length: %d\r\n\r\n", &n)
		check(t, err)
		if n <= 0 || n > 65536 {
			t.Fatal("invalid frame size", n)
		}
		data := make([]byte, n)
		_, err = io.ReadFull(reader, data)
		check(t, err)
		var msg object
		check(t, json.Unmarshal(data, &msg))
		if msg["error"] != nil {
			t.Fatal("backend rejected operation", r.name)
		}
		return msg
	}
	offer := object{"versions": []int{0}}
	send(object{"id": "init", "method": "initialize", "params": object{"capabilities": object{"experimental": object{"litheFunctions": offer, "litheLogging": offer}}}})
	if read()["id"] != "init" {
		t.Fatal("backend did not initialize")
	}
	args := decode(t, r)
	if r.name == "github.list" {
		// No real repository lookup: provide the test project's resolved origin.
		args["repo"] = "demo/repo"
	}
	send(object{"id": "invoke", "method": "lithe/function/invoke", "params": object{"operationID": "test", "context": object{"contextID": "source", "generation": 1}, "functionID": r.name, "params": args}})
	notified := false
	for range 8 {
		msg := read()
		var result any
		switch msg["method"] {
		case "lithe/host/credentials/get":
			result = object{"secret": "offline-fixture"}
		case "lithe/host/network/request":
			result = object{"status": status, "encoding": "utf8", "body": body, "headers": object{}}
		case "lithe/host/views/notify":
			params, ok := msg["params"].(object)
			if !ok || len(params) != 1 || params["topic"] != topic || notified {
				t.Fatal("expected one topic-only invalidation", topic)
			}
			if !target.native.Notify(params["topic"].(string), nil) {
				t.Fatal("target rejected notification")
			}
			notified = true
			result = object{"notified": 1}
		case nil:
			if msg["id"] != "invoke" || !notified {
				t.Fatal("missing backend notification")
			}
			data, err := json.Marshal(msg["result"])
			check(t, err)
			send(object{"id": "stop", "method": "shutdown", "params": object{}})
			if read()["id"] != "stop" {
				t.Fatal("unexpected extra notification")
			}
			return string(data)
		default:
			t.Fatal("unexpected host request", msg["method"])
		}
		send(object{"id": msg["id"], "result": result})
	}
	t.Fatal("too many backend requests")
	return ""
}
