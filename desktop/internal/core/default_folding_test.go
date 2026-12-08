package core

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// The Go request types carry every field Core needs: each case of the shared fixture with an
// expected answer, decoded into DefaultFoldingRequest and sent through the client, gets that
// answer. Error cases need fields or shapes the Go types never produce, so they are Core's alone.
func TestDefaultFoldingMatchesTheCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/default-folding-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Documents map[string]map[string]json.RawMessage `json:"documents"`
		Cases     []struct {
			Name     string                     `json:"name"`
			Document string                     `json:"document"`
			Payload  map[string]json.RawMessage `json:"payload"`
			Expected *struct {
				Folds []DefaultFold `json:"folds"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	ran := 0
	for _, tc := range fixture.Cases {
		if tc.Expected == nil {
			continue
		}
		t.Run(tc.Name, func(t *testing.T) {
			payload := map[string]json.RawMessage{}
			if tc.Document != "" {
				document, ok := fixture.Documents[tc.Document]
				if !ok {
					t.Fatalf("unknown document %q", tc.Document)
				}
				maps.Copy(payload, document)
				delete(payload, "description")
			}
			maps.Copy(payload, tc.Payload)
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			var request DefaultFoldingRequest
			if err := json.Unmarshal(raw, &request); err != nil {
				t.Fatal(err)
			}
			folds, err := client.DefaultCollapsedFolds(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(folds, tc.Expected.Folds) {
				t.Fatalf("folds = %v, want %v", folds, tc.Expected.Folds)
			}
		})
		ran++
	}
	if ran == 0 {
		t.Fatal("the fixture has no case with an expected answer")
	}
}

func TestDefaultFoldingPreferencesOfResolvedPreferences(t *testing.T) {
	prefs := DefaultFoldingPreferencesOf(EditorPreferences{FoldImportsByDefault: true})
	if !prefs.Any() || prefs.WantsSymbols() {
		t.Fatalf("imports only: Any = %v, WantsSymbols = %v", prefs.Any(), prefs.WantsSymbols())
	}
	for _, p := range []EditorPreferences{
		{FoldMethodsByDefault: true}, {FoldNestedTypesByDefault: true}, {FoldTypesInFunctionsByDefault: true},
	} {
		if prefs := DefaultFoldingPreferencesOf(p); !prefs.Any() || !prefs.WantsSymbols() {
			t.Fatalf("%+v: Any = %v, WantsSymbols = %v", p, prefs.Any(), prefs.WantsSymbols())
		}
	}
	if (DefaultFoldingPreferences{}).Any() {
		t.Fatal("no choice reports Any")
	}
}

func TestPluginFoldingRangesPreservesOptionalColumns(t *testing.T) {
	event := BackendEvent{
		Result: json.RawMessage(`{"ranges":[{"startLine":1,"startUtf16Column":0,"endLine":5,"endUtf16Column":1,"kind":"region","collapsedText":"body"},{"startLine":2,"startUtf16Column":null,"endLine":4},{"startLine":6,"endLine":8,"kind":"imports"}]}`),
	}
	ranges, err := PluginFoldingRanges(event)
	if err != nil {
		t.Fatal(err)
	}
	if len(ranges) != 3 {
		t.Fatalf("len(ranges) = %d, want 3", len(ranges))
	}
	if ranges[0].StartUTF16Column == nil || *ranges[0].StartUTF16Column != 0 ||
		ranges[0].EndUTF16Column == nil || *ranges[0].EndUTF16Column != 1 ||
		ranges[0].Kind != "region" || ranges[0].CollapsedText != "body" {
		t.Fatalf("ranges[0] = %+v, want startUtf16Column=0 endUtf16Column=1 kind=region collapsedText=body", ranges[0])
	}
	if ranges[1].StartUTF16Column != nil || ranges[1].EndUTF16Column != nil {
		t.Fatalf("ranges[1] = %+v, want nil optional columns", ranges[1])
	}
	if ranges[2].StartUTF16Column != nil || ranges[2].EndUTF16Column != nil || ranges[2].Kind != "imports" {
		t.Fatalf("ranges[2] = %+v, want nil optional columns and kind=imports", ranges[2])
	}

	raw, err := json.Marshal(ranges)
	if err != nil {
		t.Fatal(err)
	}
	var encoded []map[string]any
	if err := json.Unmarshal(raw, &encoded); err != nil {
		t.Fatal(err)
	}
	if len(encoded) != 3 {
		t.Fatalf("len(encoded) = %d, want 3", len(encoded))
	}
	if got, ok := encoded[0]["startUtf16Column"].(float64); !ok || got != 0 {
		t.Fatalf("encoded[0][startUtf16Column] = %#v, want 0", encoded[0]["startUtf16Column"])
	}
	if got, ok := encoded[0]["endUtf16Column"].(float64); !ok || got != 1 {
		t.Fatalf("encoded[0][endUtf16Column] = %#v, want 1", encoded[0]["endUtf16Column"])
	}
	for i := 1; i < len(encoded); i++ {
		if _, exists := encoded[i]["startUtf16Column"]; exists {
			t.Fatalf("encoded[%d] unexpectedly contains startUtf16Column: %#v", i, encoded[i])
		}
		if _, exists := encoded[i]["endUtf16Column"]; exists {
			t.Fatalf("encoded[%d] unexpectedly contains endUtf16Column: %#v", i, encoded[i])
		}
	}
}
