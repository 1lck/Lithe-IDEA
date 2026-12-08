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
