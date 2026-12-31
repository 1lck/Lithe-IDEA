package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestBackendBatchDecoding(t *testing.T) {
	cases := []string{
		`{"ok":true,"data":{"events":[{"sequence":7,"result":{"items":["a"]}},{"sequence":8,"diagnostics":[{}]}]}}`,
		`{"data":{"events":[]},"ok":true}`,
		`{"ok":true,"data":null}`,
		`{"ok":true}`,
		`{"ok":true,"data":{"events":[{"sequence":"x"}]}}`,
		`{"ok":false,"data":{"events":[{}]},"error":{"code":"connection_closed","message":"closed"}}`,
		`{"ok":false,"error":{"code":"cancelled"}}`,
		`{"ok":true,"data":`,
	}
	for _, raw := range cases {
		// The unnamed result exercises the generic two-step decoder.
		var want struct {
			Events []BackendEvent `json:"events"`
		}
		var got backendEventsResponse
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		wire := []byte(raw)
		expected := decodeResponse(ctx, "lsp.waitEvents", wire, &want)
		err := decodeResponse(ctx, "lsp.waitEvents", wire, &got)
		clear(wire)
		if !reflect.DeepEqual(got.Events, want.Events) || !reflect.DeepEqual(err, expected) {
			t.Fatalf("%s: got %v, %#v, want %v, %#v", raw, got.Events, err, want.Events, expected)
		}
	}
}

func TestRemoteOutputEscapesAndOwnership(t *testing.T) {
	var received [][]byte
	output := func(chunk []byte) { received = append(received, chunk) }
	terminal := RemoteTerminalEvents{Output: output}
	process := RemoteProcessEvents{Output: func(stream string, data []byte) { output(data) }}
	for _, kind := range []string{"terminal", "process"} {
		deliver := func(encoded string) error {
			raw := []byte(`{"params":{"data":` + encoded + `,"stream":"stderr"},"event":"` + kind + `.output","type":"remote"}`)
			defer clear(raw)
			if kind == "terminal" {
				return deliverRemoteTerminalEvent(raw, terminal)
			}
			return deliverRemoteProcessEvent(raw, process)
		}
		received = nil
		for _, data := range []string{`"\u0061Gk="`, `"\/w=="`, `"YQ\r\n=="`, `""`, `null`, `[1,2]`} {
			if err := deliver(data); err != nil {
				t.Fatalf("%s %s: %v", kind, data, err)
			}
		}
		if err := deliver(`"YWJj!!!"`); err == nil {
			t.Fatalf("%s accepted invalid base64", kind)
		}
		if !reflect.DeepEqual(received, [][]byte{[]byte("hi"), {255}, {'a'}}) {
			t.Fatalf("%s delivered %v", kind, received)
		}
	}
}

func TestWatchBatchFallbackAndOwnership(t *testing.T) {
	var batches [][]RemoteWatchChange
	events := RemoteWatchEvents{Changed: func(batch []RemoteWatchChange, overflow bool) { batches = append(batches, batch) }}
	for _, raw := range []string{
		`{"params":{"changes":[{"path":"/a","kind":"modified"}]},"event":"watch.changed","type":"remote"}`,
		`{"type":"remote","event":"watch.changed","params":{"changes":[{"path":"/b","kind":"created"}]}}`,
		`{"type":"remote","event":"watch.changed","params":null}`,
		`{"type":"progress","event":"watch.changed","params":{"overflow":true},"label":"remote"}`,
	} {
		wire := []byte(raw)
		if err := deliverRemoteWatchEvent(wire, events); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		clear(wire)
	}
	for _, raw := range []string{
		`{"type":"remote","event":"watch.changed"}`,
		`{"type":"remote","event":"watch.changed","params":{"changes":[{"path":"/x"},{"path":false}]}}`,
	} {
		if err := deliverRemoteWatchEvent([]byte(raw), events); err != errRemoteWatchEvent {
			t.Fatalf("%s: got %v", raw, err)
		}
	}
	if want := [][]RemoteWatchChange{{{Path: "/a", Kind: "modified"}}, {{Path: "/b", Kind: "created"}}}; !reflect.DeepEqual(batches, want) {
		t.Fatalf("delivered %v, want %v", batches, want)
	}
}

func TestTerminalWriteEncoding(t *testing.T) {
	cases := []struct {
		input []byte
		want  string
	}{
		{nil, `{"terminalId":5,"data":""}`},
		{[]byte{}, `{"terminalId":5,"data":""}`},
		{[]byte{0, 255, 128, 1}, `{"terminalId":5,"data":"AP+AAQ=="}`},
	}
	for _, test := range cases {
		got, err := json.Marshal(terminalWriteParams{5, nonNil(test.input)})
		if err != nil || string(got) != test.want {
			t.Fatalf("terminal.write = %s, %v, want %s", got, err, test.want)
		}
	}
}

func BenchmarkDesktopEvents(b *testing.B) {
	b.Run("Write64KiB", func(b *testing.B) {
		data := bytes.Repeat([]byte{0, 1, 0xff, '\n'}, 16384)
		encode := func() []byte {
			raw, err := json.Marshal(terminalWriteParams{5, nonNil(data)})
			if err != nil {
				b.Fatal(err)
			}
			return raw
		}
		var decoded struct {
			TerminalID uint64
			Data       []byte
		}
		if err := json.Unmarshal(encode(), &decoded); err != nil || decoded.TerminalID != 5 || !bytes.Equal(decoded.Data, data) {
			b.Fatalf("write payload: %v", err)
		}
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		for b.Loop() {
			encode()
		}
	})
	for _, count := range []int{1, 128} {
		b.Run(fmt.Sprintf("Backend%d", count), func(b *testing.B) {
			events := make([]BackendEvent, count)
			for i := range events {
				events[i] = BackendEvent{
					Type: "completed", SessionID: "test", Sequence: uint64(i + 1),
					Result: json.RawMessage(fmt.Sprintf("%q", strings.Repeat("value", 1024))),
				}
			}
			reply, err := json.Marshal(map[string]any{"ok": true, "data": map[string]any{"events": events}})
			if err != nil {
				b.Fatal(err)
			}
			decode := func() []BackendEvent {
				var response backendEventsResponse
				if err := decodeResponse(b.Context(), "lsp.waitEvents", reply, &response); err != nil {
					b.Fatal(err)
				}
				return response.Events
			}
			if got := decode(); len(got) != count || got[count-1].Sequence != uint64(count) || !bytes.Equal(got[0].Result, events[0].Result) {
				b.Fatal("invalid batch")
			}
			b.SetBytes(int64(len(reply)))
			b.ReportAllocs()
			for b.Loop() {
				decode()
			}
		})
	}
	b.Run("Watch2048", func(b *testing.B) {
		changes := make([]RemoteWatchChange, 2048)
		for i := range changes {
			changes[i] = RemoteWatchChange{Path: fmt.Sprintf("/workspace/src/目录/%05d.go", i), Kind: "modified"}
		}
		raw, err := json.Marshal(map[string]any{"type": "remote", "event": "watch.changed", "params": map[string]any{"changes": changes}})
		if err != nil {
			b.Fatal(err)
		}
		var got []RemoteWatchChange
		events := RemoteWatchEvents{Changed: func(c []RemoteWatchChange, overflow bool) { got = c }}
		if err := deliverRemoteWatchEvent(raw, events); err != nil || len(got) != len(changes) || got[2047] != changes[2047] {
			b.Fatalf("invalid changes: %v", err)
		}
		b.SetBytes(int64(len(raw)))
		b.ReportAllocs()
		for b.Loop() {
			if err := deliverRemoteWatchEvent(raw, events); err != nil {
				b.Fatal(err)
			}
		}
	})
	for _, kind := range []string{"terminal", "process"} {
		b.Run(kind+"64KiB", func(b *testing.B) {
			data := bytes.Repeat([]byte{0, 1, 0xff, '\n'}, 16384)
			raw, err := json.Marshal(map[string]any{"type": "remote", "event": kind + ".output", "params": map[string]any{"stream": "stdout", "data": data}})
			if err != nil {
				b.Fatal(err)
			}
			var got []byte
			terminal := RemoteTerminalEvents{Output: func(chunk []byte) { got = chunk }}
			process := RemoteProcessEvents{Output: func(stream string, chunk []byte) { got = chunk }}
			deliver := func() error {
				if kind == "terminal" {
					return deliverRemoteTerminalEvent(raw, terminal)
				}
				return deliverRemoteProcessEvent(raw, process)
			}
			if err := deliver(); err != nil || !bytes.Equal(data, got) {
				b.Fatalf("invalid output: %v", err)
			}
			b.SetBytes(int64(len(raw)))
			b.ReportAllocs()
			for b.Loop() {
				if err := deliver(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
