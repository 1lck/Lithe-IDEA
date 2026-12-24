package core

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestNativeExecutionFollowsTheSharedCases(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/native-execution.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest json.RawMessage
		Cases    []struct {
			Name     string
			Request  NativeExecutionRequest
			Response struct{ Execution NativeExecution }
			Rejected *struct{ Code, Field string }
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil || len(fixture.Cases) == 0 {
		t.Fatalf("%d cases: %v", len(fixture.Cases), err)
	}
	client := NewClient()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			tc.Request.Manifest = fixture.Manifest
			got, err := client.ResolveNativeExecution(t.Context(), tc.Request)
			if tc.Rejected == nil {
				if err != nil || got != tc.Response.Execution {
					t.Fatalf("got %+v, %v; want %+v", got, err, tc.Response.Execution)
				}
				return
			}
			var rejection *MarketplaceRejection
			if !errors.As(err, &rejection) || rejection.Code != tc.Rejected.Code || got != (NativeExecution{}) {
				t.Fatalf("got %+v, %v; want %s", got, err, tc.Rejected.Code)
			}
		})
	}
}
