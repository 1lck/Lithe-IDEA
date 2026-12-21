package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestActionSearchSharedFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := os.ReadFile(contractfixture.CoreFixture("search/actions-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Version int `json:"version"`
		Cases   []struct {
			Query      string                  `json:"query"`
			Candidates []ActionSearchCandidate `json:"candidates"`
			Indices    []int                   `json:"indices"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Version != 1 || len(fixture.Cases) == 0 {
		t.Fatalf("unexpected fixture header: version=%d cases=%d", fixture.Version, len(fixture.Cases))
	}
	client := NewClient()
	for i, tc := range fixture.Cases {
		payload := struct {
			Query      string                  `json:"query"`
			Candidates []ActionSearchCandidate `json:"candidates"`
		}{Query: tc.Query, Candidates: nonNil(tc.Candidates)}
		var raw json.RawMessage
		if err := client.Execute(ctx, "search.actions", payload, &raw); err != nil {
			t.Fatalf("case %d (%q): Execute(search.actions): %v", i, tc.Query, err)
		}
		wantRaw, err := json.Marshal(struct {
			Indices []int `json:"indices"`
		}{Indices: nonNil(tc.Indices)})
		if err != nil {
			t.Fatal(err)
		}
		var gotCompact bytes.Buffer
		if err := json.Compact(&gotCompact, raw); err != nil {
			t.Fatalf("case %d (%q): compact response: %v", i, tc.Query, err)
		}
		if !bytes.Equal(gotCompact.Bytes(), wantRaw) {
			t.Fatalf("case %d (%q): raw response = %s, want %s", i, tc.Query, gotCompact.String(), string(wantRaw))
		}

		got, err := client.SearchActions(ctx, tc.Query, tc.Candidates)
		if err != nil {
			t.Fatalf("case %d (%q): SearchActions: %v", i, tc.Query, err)
		}
		if !slices.Equal(got, tc.Indices) {
			t.Fatalf("case %d (%q): indices = %v, want %v", i, tc.Query, got, tc.Indices)
		}
	}
}

func TestActionSearchClientValidationAndBudgets(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := NewClient()

	got, err := client.SearchActions(ctx, "run", nil)
	if err != nil {
		t.Fatalf("nil candidates: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("nil candidates = %#v, want non-nil empty slice", got)
	}

	got, err = client.SearchActions(ctx, "run", []ActionSearchCandidate{})
	if err != nil {
		t.Fatalf("empty candidates: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("empty candidates = %#v, want non-nil empty slice", got)
	}

	got, err = client.SearchActions(ctx, "   ", []ActionSearchCandidate{{Texts: nil}})
	if err != nil {
		t.Fatalf("whitespace query with nil texts: %v", err)
	}
	if !slices.Equal(got, []int{0}) {
		t.Fatalf("whitespace query with nil texts = %v, want [0]", got)
	}

	got, err = client.SearchActions(ctx, "a", []ActionSearchCandidate{{Texts: nil}})
	if err != nil {
		t.Fatalf("non-empty query with nil texts: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("non-empty query with nil texts = %v, want []", got)
	}

	var coreErr *Error
	if _, err := client.SearchActions(ctx, strings.Repeat("x", 4097), nil); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("oversized query err = %v, want %s", err, CodeInvalidRequest)
	}

	tooManyCandidates := make([]ActionSearchCandidate, 4097)
	if _, err := client.SearchActions(ctx, "x", tooManyCandidates); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("oversized candidates err = %v, want %s", err, CodeInvalidRequest)
	}

	tooManyFields := make([]string, 17)
	if _, err := client.SearchActions(ctx, "x", []ActionSearchCandidate{{Texts: tooManyFields}}); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("oversized fields err = %v, want %s", err, CodeInvalidRequest)
	}
}
