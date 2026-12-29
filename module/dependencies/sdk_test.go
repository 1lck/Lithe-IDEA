package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

// Exercise the pinned SDK's actual frames, including its automatic parent
// operation handling. net.Pipe is an in-memory full duplex stream.
func TestNativeRelayFrames(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(3 * time.Second))
	go func() {
		defer server.Close()
		backend().Serve(server, server)
	}()
	reader := bufio.NewReader(client)
	type object = map[string]any
	exchange := func(frame object) object {
		t.Helper()
		frame["jsonrpc"] = "2.0"
		body, _ := json.Marshal(frame)
		if _, err := fmt.Fprintf(client, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			t.Fatal(err)
		}
		header, err := reader.ReadString('\n')
		var size int
		if _, scan := fmt.Sscanf(header, "Content-Length: %d", &size); err != nil || scan != nil {
			t.Fatalf("header %q: %v %v", header, err, scan)
		}
		reader.ReadString('\n')
		body = make([]byte, size)
		var answer object
		if _, err := io.ReadFull(reader, body); err != nil || json.Unmarshal(body, &answer) != nil || answer["error"] != nil {
			t.Fatalf("answer: %s %v", body, err)
		}
		return answer
	}
	versions := object{"versions": []int{0}}
	exchange(object{"id": 0, "method": "initialize", "params": object{"capabilities": object{"experimental": object{"litheLogging": versions, "litheFunctions": versions}}}})
	w := object{"contextID": "native", "generation": 7}
	frame := exchange(object{"id": 1, "method": "lithe/function/invoke", "params": object{"context": w, "functionID": "dependencies.list", "operationID": "op-123", "params": object{}}})
	for _, id := range []string{inventory, update} {
		if frame["method"] != "lithe/host/functions/providers" || frame["params"].(object)["functionID"] != id {
			t.Fatal(frame)
		}
		frame = exchange(object{"id": frame["id"], "result": object{"providers": []object{{"pluginID": "example.a", "version": 1}}}})
	}
	params := frame["params"].(object)
	_, parent := params["parentOperationID"]
	if frame["method"] != "lithe/host/functions/invoke" || parent || params["context"].(object)["contextID"] != "native" || params["functionID"] != inventory || len(params["params"].(object)) != 0 {
		t.Fatal(frame)
	}
	frame = exchange(object{"id": frame["id"], "result": object{"value": empty("")}})
	if frame["result"] == nil || frame["id"] != float64(1) {
		t.Fatal(frame)
	}
}
