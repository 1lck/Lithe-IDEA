package core

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestPluginSearchProvidersDecodeFixture(t *testing.T) {
	var fixture struct {
		Cases []struct {
			ID      string `json:"id"`
			Request struct {
				Query  string          `json:"query"`
				Limit  int             `json:"limit"`
				Result json.RawMessage `json:"result"`
			} `json:"request"`
			ExpectedIDs []string `json:"expectedIds"`
		} `json:"cases"`
		InvalidRequests []struct {
			ID      string `json:"id"`
			Request struct {
				Query  string          `json:"query"`
				Limit  int             `json:"limit"`
				Result json.RawMessage `json:"result"`
			} `json:"request"`
		} `json:"invalidRequests"`
	}
	raw, err := os.ReadFile(contractfixture.CoreFixture("search/plugin-search-providers-v1.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	client := NewClient()
	ctx := context.Background()
	for _, tc := range fixture.Cases {
		items, err := client.DecodePluginSearchResults(ctx, tc.Request.Query, tc.Request.Limit, tc.Request.Result)
		if err != nil {
			t.Fatalf("%s: unexpected decode error: %v", tc.ID, err)
		}
		if len(items) != len(tc.ExpectedIDs) {
			t.Fatalf("%s: got %d items, want %d (%+v)", tc.ID, len(items), len(tc.ExpectedIDs), items)
		}
		for i, want := range tc.ExpectedIDs {
			if items[i].ID != want {
				t.Fatalf("%s: item[%d].ID = %q, want %q", tc.ID, i, items[i].ID, want)
			}
		}
	}
	for _, tc := range fixture.InvalidRequests {
		if _, err := client.DecodePluginSearchResults(ctx, tc.Request.Query, tc.Request.Limit, tc.Request.Result); err == nil {
			t.Fatalf("%s: expected decode error for invalid request", tc.ID)
		}
	}
}
