package core

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// tabLimitFixtureCases reads the cases of a shared tab limit fixture that expect an answer.
// Error cases need fields or shapes the Go types never produce, so they are Core's alone.
func tabLimitFixtureCases[Expected any](t *testing.T, name string) []struct {
	Name     string          `json:"name"`
	Payload  json.RawMessage `json:"payload"`
	Expected *Expected       `json:"expected"`
} {
	t.Helper()
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/" + name))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string          `json:"name"`
			Payload  json.RawMessage `json:"payload"`
			Expected *Expected       `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	cases := fixture.Cases[:0]
	for _, tc := range fixture.Cases {
		if tc.Expected != nil {
			cases = append(cases, tc)
		}
	}
	if len(cases) == 0 {
		t.Fatalf("%s has no case with an expected answer", name)
	}
	return cases
}

// Each answered case of the shared fixtures, decoded into the Go request types and sent through
// the client, gets that answer: the Go types carry every field Core reads.
func TestTabLimitResolveMatchesTheCoreFixture(t *testing.T) {
	client := NewClient()
	for _, tc := range tabLimitFixtureCases[TabLimit](t, "tab-limit-resolve-v1.json") {
		t.Run(tc.Name, func(t *testing.T) {
			var stored TabLimitStored
			if err := json.Unmarshal(tc.Payload, &stored); err != nil {
				t.Fatal(err)
			}
			got, err := client.ResolveTabLimit(context.Background(), stored)
			if err != nil {
				t.Fatal(err)
			}
			if got != *tc.Expected {
				t.Fatalf("resolved = %+v, want %+v", got, *tc.Expected)
			}
		})
	}
}

func TestTabLimitPlanMatchesTheCoreFixture(t *testing.T) {
	client := NewClient()
	for _, tc := range tabLimitFixtureCases[TabLimitPlan](t, "tab-limit-plan-v1.json") {
		t.Run(tc.Name, func(t *testing.T) {
			var request TabLimitPlanRequest
			if err := json.Unmarshal(tc.Payload, &request); err != nil {
				t.Fatal(err)
			}
			got, err := client.PlanTabLimit(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, *tc.Expected) {
				t.Fatalf("plan = %+v, want %+v", got, *tc.Expected)
			}
		})
	}
}
