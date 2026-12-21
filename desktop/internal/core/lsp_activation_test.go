package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestLSPActivationPolicyMatchesSharedFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("lsp/activation-policy-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string          `json:"name"`
			Request  json.RawMessage `json:"request"`
			Response json.RawMessage `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("activation-policy-v1.json has no cases")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := NewClient()

	for i, tc := range fixture.Cases {
		var gotRaw json.RawMessage
		if err := client.Execute(ctx, "lsp.activationPolicy", tc.Request, &gotRaw); err != nil {
			t.Fatalf("case %d (%s): Execute: %v", i, tc.Name, err)
		}
		var gotCompact, wantCompact bytes.Buffer
		if err := json.Compact(&gotCompact, gotRaw); err != nil {
			t.Fatalf("case %d (%s): compact got: %v", i, tc.Name, err)
		}
		if err := json.Compact(&wantCompact, tc.Response); err != nil {
			t.Fatalf("case %d (%s): compact want: %v", i, tc.Name, err)
		}
		if gotCompact.String() != wantCompact.String() {
			t.Fatalf("case %d (%s): raw response = %s, want %s", i, tc.Name, gotCompact.String(), wantCompact.String())
		}

		var req struct {
			State *LSPActivationState `json:"state"`
			Event LSPActivationEvent  `json:"event"`
			NowMs uint64              `json:"nowMs"`
		}
		if err := json.Unmarshal(tc.Request, &req); err != nil {
			t.Fatalf("case %d (%s): decode request: %v", i, tc.Name, err)
		}
		var want LSPActivationResult
		if err := json.Unmarshal(tc.Response, &want); err != nil {
			t.Fatalf("case %d (%s): decode response: %v", i, tc.Name, err)
		}
		got, err := client.EvaluateLSPActivation(ctx, req.State, req.Event, req.NowMs)
		if err != nil {
			t.Fatalf("case %d (%s): EvaluateLSPActivation: %v", i, tc.Name, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("case %d (%s): result = %+v, want %+v", i, tc.Name, got, want)
		}
	}
}

func TestLSPActivationPolicyRejectsMalformedRequests(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := NewClient()

	var coreErr *Error
	if _, err := client.EvaluateLSPActivation(ctx, nil, LSPActivationEvent("unknown"), 1000); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("unknown event err = %v, want %s", err, CodeInvalidRequest)
	}

	for _, tc := range []struct {
		name    string
		payload string
	}{
		{"unknown field", `{"state":null,"event":"automaticStart","nowMs":1000,"extra":true}`},
		{"missing nowMs", `{"state":null,"event":"automaticStart"}`},
	} {
		var out json.RawMessage
		if err := client.Execute(ctx, "lsp.activationPolicy", json.RawMessage(tc.payload), &out); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("%s err = %v, want %s", tc.name, err, CodeInvalidRequest)
		}
	}
}
