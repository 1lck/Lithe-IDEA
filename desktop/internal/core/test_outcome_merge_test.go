package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestMergeBuildTestOutcomesMatchesSharedFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("build/test-outcome-merge-v1.json"))
	if err != nil {
		t.Fatalf("read shared fixture: %v", err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Previous []string              `json:"previous"`
				Incoming []string              `json:"incoming"`
				Scope    BuildTestOutcomeScope `json:"scope"`
			} `json:"request"`
			Expected struct {
				Entries []BuildTestOutcomeMergeEntry `json:"entries"`
			} `json:"expected"`
		} `json:"cases"`
		Rejected []struct {
			Name    string `json:"name"`
			Request struct {
				Previous []string              `json:"previous"`
				Incoming []string              `json:"incoming"`
				Scope    BuildTestOutcomeScope `json:"scope"`
			} `json:"request"`
		} `json:"rejected"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("unmarshal shared fixture: %v", err)
	}
	if len(fixture.Cases) == 0 || len(fixture.Rejected) == 0 {
		t.Fatalf("shared fixture incomplete: %d cases, %d rejected", len(fixture.Cases), len(fixture.Rejected))
	}

	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.MergeBuildTestOutcomes(ctx, tc.Request.Previous, tc.Request.Incoming, tc.Request.Scope)
			if err != nil {
				t.Fatalf("MergeBuildTestOutcomes: %v", err)
			}
			want := tc.Expected.Entries
			if want == nil {
				want = []BuildTestOutcomeMergeEntry{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("entries = %+v, want %+v", got, want)
			}
		})
	}
	for _, tc := range fixture.Rejected {
		t.Run("reject/"+tc.Name, func(t *testing.T) {
			_, err := client.MergeBuildTestOutcomes(ctx, tc.Request.Previous, tc.Request.Incoming, tc.Request.Scope)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("err = %v, want *core.Error with code %q", err, CodeInvalidRequest)
			}
		})
	}
}

func TestMergeBuildTestOutcomesNilSlicesAndNullDelimitedIDs(t *testing.T) {
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	got, err := client.MergeBuildTestOutcomes(ctx, nil, nil, BuildTestOutcomeScope{})
	if err != nil {
		t.Fatalf("MergeBuildTestOutcomes(nil, nil): %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("entries = %+v, want empty", got)
	}

	previous := []string{
		"lib\x00Suite\x00case(a)[1]",
		"lib\x00Suite2\x00case#x/y:z$1",
		".\x00Suite\x00case(a)[1]",
	}
	incoming := []string{
		"lib\x00Suite\x00case(a)[1]",
		"lib\x00Suite\x00case(a)[2]",
		"lib\x00Suite2\x00case#x/y:z$1",
	}
	got, err = client.MergeBuildTestOutcomes(ctx, previous, incoming, BuildTestOutcomeScope{
		Prefixes: []string{"lib\x00Suite\x00"},
	})
	if err != nil {
		t.Fatalf("MergeBuildTestOutcomes(null-delimited): %v", err)
	}
	want := []BuildTestOutcomeMergeEntry{
		{Source: BuildTestOutcomeSourcePrevious, Index: 1},
		{Source: BuildTestOutcomeSourcePrevious, Index: 2},
		{Source: BuildTestOutcomeSourceIncoming, Index: 0},
		{Source: BuildTestOutcomeSourceIncoming, Index: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("entries = %+v, want %+v", got, want)
	}
}

func TestDecodeBuildTestResultsDecodesTypedCoverage(t *testing.T) {
	root := t.TempDir()
	client := NewClient()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	inline := json.RawMessage(`{
		"format": "litheTestResults",
		"version": 0,
		"tests": [
			{"project": "lib", "suite": "LibSuite", "case": "alpha", "status": "passed"}
		],
		"coverage": [
			{"project": "lib"},
			{"project": "lib", "suite": "LibSuite"},
			{"project": "lib", "suite": "LibSuite", "case": "alpha"}
		]
	}`)
	results, err := client.DecodeInlineTestResults(ctx, inline)
	if err != nil {
		t.Fatalf("DecodeInlineTestResults(%s): %v", root, err)
	}
	want := []BuildTestCoverage{
		{Project: "lib"},
		{Project: "lib", Suite: "LibSuite"},
		{Project: "lib", Suite: "LibSuite", Case: "alpha"},
	}
	if !reflect.DeepEqual(results.Coverage, want) {
		t.Fatalf("coverage = %+v, want %+v", results.Coverage, want)
	}
}
