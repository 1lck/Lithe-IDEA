package core

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// Decode the shared success cases through the host's types and the real Core ABI.
// Core's dispatcher also tests malformed requests that these Go types cannot send.
func TestWorkbenchPreferencesMatchCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("workbench/preferences-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string
			Payload  json.RawMessage
			Expected *WorkbenchPreferences
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var answered int
	for _, tc := range fixture.Cases {
		if tc.Expected == nil {
			continue
		}
		answered++
		t.Run(tc.Name, func(t *testing.T) {
			var stored StoredWorkbenchPreferences
			if err := json.Unmarshal(tc.Payload, &stored); err != nil {
				t.Fatal(err)
			}
			got, err := NewClient().ResolveWorkbenchPreferences(context.Background(), stored)
			if err != nil || got != *tc.Expected {
				t.Fatalf("resolved %+v, error %v, want %+v", got, err, *tc.Expected)
			}
		})
	}
	if answered == 0 {
		t.Fatal("missing workbench preference fixture cases")
	}
}
