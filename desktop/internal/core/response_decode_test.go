package core

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

// A result that already holds a value keeps what the reply does not mention, and data that
// belongs to no result does not fail the call.
func TestDecodeResponseKeepsTheValueOfAResult(t *testing.T) {
	type options struct {
		Name  string         `json:"name"`
		Limit int            `json:"limit"`
		Extra map[string]int `json:"extra"`
	}
	result := options{Limit: 7, Extra: map[string]int{"kept": 1}}
	if err := decodeResponse(t.Context(), "x", []byte(`{"ok":true,"data":{"name":"a","extra":{"new":2}}}`), &result); err != nil {
		t.Fatal(err)
	}
	if want := (options{Name: "a", Limit: 7, Extra: map[string]int{"kept": 1, "new": 2}}); !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %+v, want %+v", result, want)
	}
	var nothing *options
	if err := decodeResponse(t.Context(), "x", []byte(`{"ok":true,"data":{"name":"a"}}`), nil); err != nil {
		t.Fatal(err)
	}
	if err := decodeResponse(t.Context(), "x", []byte(`{"ok":true,"data":{"name":"a"}}`), nothing); err == nil {
		t.Fatal("a nil pointer took data")
	}
}

// The reply's memory is not the result's: raw parts of the data are copies.
func TestDecodeResponseCopiesRawData(t *testing.T) {
	reply := []byte(`{"ok":true,"data":{"raw":{"a":1}}}`)
	var result struct {
		Raw json.RawMessage `json:"raw"`
	}
	if err := decodeResponse(t.Context(), "x", reply, &result); err != nil {
		t.Fatal(err)
	}
	clear(reply)
	if string(result.Raw) != `{"a":1}` {
		t.Fatalf("raw = %q", result.Raw)
	}
}

func BenchmarkDecodeResponse(b *testing.B) {
	type comparison struct {
		Rows  []GitDiffRow  `json:"rows"`
		Lines []rawDiffLine `json:"lines"`
	}
	for _, count := range []int{1, 2000} {
		var data comparison
		for i := range count {
			line, text := i+1, fmt.Sprintf("\tvalue%d := compute(%q, %d)", i, "name", i)
			data.Rows = append(data.Rows, GitDiffRow{OldLine: &line, NewLine: &line, Left: text, Kind: "context"})
			data.Lines = append(data.Lines, rawDiffLine{Kind: "context", Content: text, OldLine: &line, NewLine: &line})
		}
		reply, err := json.Marshal(map[string]any{"id": nil, "ok": true, "data": data})
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("%dlines", count), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var result comparison
				if err := decodeResponse(b.Context(), "diff.compareTexts", reply, &result); err != nil || len(result.Rows) != count {
					b.Fatal(len(result.Rows), err)
				}
			}
		})
	}
}
