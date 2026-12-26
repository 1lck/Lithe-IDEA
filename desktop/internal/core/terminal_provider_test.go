package core

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestResolveTerminalProvider(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("terminal/provider-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string
			Request  ResolveTerminalProviderRequest
			Expected TerminalProviderResolution
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil || len(fixture.Cases) == 0 {
		t.Fatalf("invalid fixture: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := NewClient()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.ResolveTerminalProvider(ctx, tc.Request)
			if err != nil || !reflect.DeepEqual(got, tc.Expected) {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.Expected)
			}
		})
	}
	t.Run("nil features represent no capabilities", func(t *testing.T) {
		rows := []TerminalProviderCandidate{{
			PluginID: "dev.lithe.test.terminal", ProviderID: "demo", VariantID: "A",
			Session: "stream", Surface: "canvas", Authority: []string{"local"},
		}}
		want := rows[0]
		want.Features = []string{}
		got, err := client.ResolveTerminalProvider(ctx, ResolveTerminalProviderRequest{
			Authority: "local", Candidates: rows,
		})
		if err != nil || got.Status != "selected" || !reflect.DeepEqual(got.Selected, &want) {
			t.Fatalf("zero-feature candidate: %+v, %v", got, err)
		}
		if rows[0].Features != nil {
			t.Fatal("bridge modified caller-owned candidate")
		}
	})
	got, err := client.ResolveTerminalProvider(ctx, ResolveTerminalProviderRequest{Authority: "local"})
	if err != nil || got.Status != "unavailable" || got.Reason != "noMatch" {
		t.Fatalf("empty inventory: %+v, %v", got, err)
	}
	if _, err := client.ResolveTerminalProvider(ctx, ResolveTerminalProviderRequest{Authority: "other"}); err == nil {
		t.Fatal("invalid authority accepted")
	}
}
