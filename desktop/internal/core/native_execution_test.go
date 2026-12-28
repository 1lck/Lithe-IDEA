package core

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestNativeExecutionFollowsTheSharedCases(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/native-execution.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest             json.RawMessage
		TerminalManifest     json.RawMessage
		ToolWindowManifest   json.RawMessage
		CustomEditorManifest json.RawMessage
		PlainManifest        json.RawMessage
		Options              []struct {
			Name, Manifest string
			Request        NativeExecutionOptionsRequest
			Response       struct{ Options NativeExecutionOptions }
		}
		Cases []struct {
			Name     string
			Request  NativeExecutionRequest
			Response struct{ Execution NativeExecution }
			Rejected *struct{ Code, Field string }
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil || len(fixture.Cases) == 0 || len(fixture.Options) == 0 {
		t.Fatalf("%d cases, %d options: %v", len(fixture.Cases), len(fixture.Options), err)
	}
	client := NewClient()
	manifests := map[string]json.RawMessage{
		"manifest": fixture.Manifest, "terminalManifest": fixture.TerminalManifest,
		"toolWindowManifest": fixture.ToolWindowManifest, "customEditorManifest": fixture.CustomEditorManifest,
		"plainManifest": fixture.PlainManifest,
	}
	for _, tc := range fixture.Options {
		t.Run(tc.Name, func(t *testing.T) {
			tc.Request.Manifest = manifests[tc.Manifest]
			got, err := client.NativeExecutionOptions(t.Context(), tc.Request)
			if err != nil || !reflect.DeepEqual(got, tc.Response.Options) {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.Response.Options)
			}
		})
	}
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
