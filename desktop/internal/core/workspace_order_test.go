package core

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestOrderWorkspaceEntriesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("workspace/entry-order-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Version int `json:"version"`
		Cases   []struct {
			ID      string `json:"id"`
			Request struct {
				Entries          []WorkspaceOrderEntry `json:"entries"`
				DirectoriesFirst *bool                 `json:"directoriesFirst"`
			} `json:"request"`
			OrderedNames []string `json:"orderedNames"`
		} `json:"cases"`
		Invalid []struct {
			ID         string `json:"id"`
			NameBytes  int    `json:"nameBytes"`
			EntryCount int    `json:"entryCount"`
		} `json:"invalid"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Version != 1 || len(fixture.Cases) == 0 || len(fixture.Invalid) == 0 {
		t.Fatalf("unexpected fixture header: version=%d cases=%d invalid=%d", fixture.Version, len(fixture.Cases), len(fixture.Invalid))
	}

	ctx := testContext(t)
	client := NewClient()
	for _, tc := range fixture.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			directoriesFirst := true
			if tc.Request.DirectoriesFirst != nil {
				directoriesFirst = *tc.Request.DirectoriesFirst
			}
			order, err := client.OrderWorkspaceEntries(ctx, tc.Request.Entries, directoriesFirst)
			if err != nil {
				t.Fatalf("OrderWorkspaceEntries: %v", err)
			}
			got := make([]string, len(order))
			for i, idx := range order {
				got[i] = tc.Request.Entries[idx].Name
			}
			if !slices.Equal(got, tc.OrderedNames) {
				t.Fatalf("ordered names = %q, want %q (order=%v)", got, tc.OrderedNames, order)
			}
		})
	}
	for _, tc := range fixture.Invalid {
		t.Run("invalid/"+tc.ID, func(t *testing.T) {
			var entries []WorkspaceOrderEntry
			switch {
			case tc.NameBytes > 0:
				entries = []WorkspaceOrderEntry{{Name: strings.Repeat("a", tc.NameBytes)}}
			case tc.EntryCount > 0:
				entries = make([]WorkspaceOrderEntry, tc.EntryCount)
				for i := range entries {
					entries[i].Name = "a"
				}
			default:
				t.Fatalf("unhandled invalid fixture case: %+v", tc)
			}
			var coreErr *Error
			if _, err := client.OrderWorkspaceEntries(ctx, entries, true); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("err = %v, want %s", err, CodeInvalidRequest)
			}
		})
	}
}

func TestOrderWorkspaceEntriesEmptyStabilityAndUnknownField(t *testing.T) {
	ctx := testContext(t)
	client := NewClient()

	for _, entries := range [][]WorkspaceOrderEntry{nil, {}} {
		order, err := client.OrderWorkspaceEntries(ctx, entries, true)
		if err != nil {
			t.Fatalf("empty entries (%#v): %v", entries, err)
		}
		if order == nil || len(order) != 0 {
			t.Fatalf("empty entries (%#v) = %#v, want non-nil empty slice", entries, order)
		}
	}

	dup := []WorkspaceOrderEntry{
		{Name: "same.txt", IsDirectory: false},
		{Name: "same.txt", IsDirectory: false},
		{Name: "same.txt", IsDirectory: false},
	}
	order, err := client.OrderWorkspaceEntries(ctx, dup, false)
	if err != nil {
		t.Fatalf("duplicate names: %v", err)
	}
	if !slices.Equal(order, []int{0, 1, 2}) {
		t.Fatalf("duplicate order = %v, want [0 1 2]", order)
	}

	var coreErr *Error
	var out json.RawMessage
	err = client.Execute(ctx, "workspace.orderEntries", map[string]any{
		"entries":          []WorkspaceOrderEntry{{Name: "a.txt"}},
		"directoriesFirst": true,
		"unexpected":       true,
	}, &out)
	if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("unknown field err = %v, want %s", err, CodeInvalidRequest)
	}
}
