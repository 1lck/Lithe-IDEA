package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// The answers a commit action may give are the contract's, and Core's refusal keeps its code.
func TestDecodePluginCommitResultFollowsTheContractFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.Path("fixtures/ui/commit-action-results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string              `json:"name"`
			Result  json.RawMessage     `json:"result"`
			Decoded *PluginCommitResult `json:"decoded"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil || len(fixture.Cases) == 0 {
		t.Fatalf("%d cases, %v", len(fixture.Cases), err)
	}
	client := NewClient()
	for _, item := range fixture.Cases {
		got, err := client.DecodePluginCommitResult(context.Background(), item.Result)
		if item.Decoded != nil {
			if err != nil || got != *item.Decoded {
				t.Errorf("%s: %+v, %v", item.Name, got, err)
			}
			continue
		}
		var rejected *MarketplaceRejection
		if !errors.As(err, &rejected) || rejected.Code != "plugin.ui.invalidCommitResult" {
			t.Errorf("%s: %+v, %v", item.Name, got, err)
		}
	}
	if got, err := client.DecodePluginCommitResult(context.Background(), nil); err != nil || got != (PluginCommitResult{}) {
		t.Errorf("no answer: %+v, %v", got, err)
	}
}
