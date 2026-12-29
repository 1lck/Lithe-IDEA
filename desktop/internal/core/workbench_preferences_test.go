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

// An absent command in the linked Core is permanent; retrying it in a paint callback can
// produce log records that wake the same window again.
func TestWorkbenchPreferenceCacheReportsUnsupportedOncePerWindow(t *testing.T) {
	var calls, reports int
	lookup := func(context.Context, StoredWorkbenchPreferences) (WorkbenchPreferences, error) {
		calls++
		return WorkbenchPreferences{}, &Error{Code: CodeNotSupported}
	}
	report := func(error) { reports++ }
	var window WorkbenchPreferenceCache
	for _, stored := range []StoredWorkbenchPreferences{{}, {}, {GitLogLimit: 45}} {
		if _, ok := window.resolve(stored, lookup, report); ok {
			t.Fatal("unavailable preferences accepted")
		}
	}
	if calls != 1 || reports != 1 {
		t.Fatalf("lookups/reports = %d/%d; want 1/1", calls, reports)
	}
	var nextWindow WorkbenchPreferenceCache
	if _, ok := nextWindow.resolve(StoredWorkbenchPreferences{}, lookup, report); ok || calls != 2 || reports != 2 {
		t.Fatalf("new window: ok=%v lookups/reports=%d/%d; want false, 2/2", ok, calls, reports)
	}
}

func TestWorkbenchPreferenceCacheRetriesTransientFailure(t *testing.T) {
	var calls, reports int
	lookup := func(_ context.Context, stored StoredWorkbenchPreferences) (WorkbenchPreferences, error) {
		calls++
		if calls == 2 {
			return WorkbenchPreferences{}, &Error{Code: CodeTimedOut}
		}
		return WorkbenchPreferences{GitLogLimit: PreferenceLimit{Value: stored.GitLogLimit}}, nil
	}
	var window WorkbenchPreferenceCache
	for _, step := range []struct {
		input, want int
		ok          bool
	}{
		{10, 10, true}, {20, 10, false}, {20, 20, true}, {20, 20, true},
	} {
		got, ok := window.resolve(StoredWorkbenchPreferences{GitLogLimit: step.input}, lookup, func(error) { reports++ })
		if ok != step.ok || got.GitLogLimit.Value != step.want {
			t.Fatalf("input %d: got %d, %v; want %d, %v", step.input, got.GitLogLimit.Value, ok, step.want, step.ok)
		}
	}
	if calls != 3 || reports != 1 {
		t.Fatalf("lookups/reports = %d/%d; want 3/1", calls, reports)
	}
	var nilReport WorkbenchPreferenceCache
	if _, ok := nilReport.resolve(StoredWorkbenchPreferences{}, func(context.Context, StoredWorkbenchPreferences) (WorkbenchPreferences, error) {
		return WorkbenchPreferences{}, &Error{Code: CodeTimedOut}
	}, nil); ok {
		t.Fatal("nil report error lookup reported ok")
	}
}
