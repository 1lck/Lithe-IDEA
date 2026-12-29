package core

import (
	"errors"
	"reflect"
	"testing"
)

func TestMergeWorkspaceStatusesMatchesCoreRules(t *testing.T) {
	client := NewClient()
	got, err := client.MergeWorkspaceStatuses(
		testContext(t),
		[]string{"alpha", "beta", "gamma"},
		[]string{"alpha", "beta", "removed"},
		[]WorkspaceStatusOutcome{
			{Root: "alpha", Success: true},
			{Root: "beta", Success: false},
			{Root: "gamma", Success: false},
		},
	)
	if err != nil {
		t.Fatalf("MergeWorkspaceStatuses failed: %v", err)
	}
	want := WorkspaceStatusMergePlan{
		Entries: []WorkspaceStatusEntry{
			{Root: "alpha", Source: WorkspaceStatusCurrent},
			{Root: "beta", Source: WorkspaceStatusPrevious},
			{Root: "gamma", Source: WorkspaceStatusMissing},
		},
		ConfirmedRoots: []string{"alpha"},
		FailedRoots:    []string{"beta", "gamma"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("MergeWorkspaceStatuses = %#v, want %#v", got, want)
	}

	empty, err := client.MergeWorkspaceStatuses(testContext(t), nil, nil, nil)
	if err != nil {
		t.Fatalf("MergeWorkspaceStatuses(nil) failed: %v", err)
	}
	if empty.Entries == nil || empty.ConfirmedRoots == nil || empty.FailedRoots == nil {
		t.Fatalf("expected non-nil empty slices, got %#v", empty)
	}
	if len(empty.Entries) != 0 || len(empty.ConfirmedRoots) != 0 || len(empty.FailedRoots) != 0 {
		t.Fatalf("expected empty merge plan, got %#v", empty)
	}
}

func TestMergeWorkspaceStatusesRejectsInvalidInputs(t *testing.T) {
	client := NewClient()
	cases := []struct {
		name     string
		roots    []string
		previous []string
		outcomes []WorkspaceStatusOutcome
	}{
		{
			name:     "incomplete outcomes",
			roots:    []string{"alpha", "beta"},
			outcomes: []WorkspaceStatusOutcome{{Root: "alpha", Success: true}},
		},
		{
			name:  "duplicate outcomes",
			roots: []string{"alpha"},
			outcomes: []WorkspaceStatusOutcome{
				{Root: "alpha", Success: true},
				{Root: "alpha", Success: false},
			},
		},
		{
			name:     "foreign outcome",
			roots:    []string{"alpha"},
			outcomes: []WorkspaceStatusOutcome{{Root: "beta", Success: true}},
		},
		{
			name:  "duplicate roots",
			roots: []string{"alpha", "alpha"},
			outcomes: []WorkspaceStatusOutcome{
				{Root: "alpha", Success: true},
				{Root: "alpha", Success: true},
			},
		},
		{
			name:     "empty root",
			roots:    []string{""},
			outcomes: []WorkspaceStatusOutcome{{Root: "", Success: true}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.MergeWorkspaceStatuses(testContext(t), tc.roots, tc.previous, tc.outcomes)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("error = %v, want CodeInvalidRequest", err)
			}
		})
	}
}
