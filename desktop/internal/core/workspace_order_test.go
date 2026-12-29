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

func TestOrderWorkspaceEntriesValidation(t *testing.T) {
	t.Run("isIndexPermutation", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			order []int
			n     int
			want  bool
		}{
			{"empty zero", []int{}, 0, true},
			{"empty one", []int{}, 1, false},
			{"single valid", []int{0}, 1, true},
			{"reversed valid", []int{1, 0}, 2, true},
			{"three valid", []int{2, 0, 1}, 3, true},
			{"negative single", []int{-1}, 1, false},
			{"negative mixed", []int{-1, 0}, 2, false},
			{"duplicate", []int{0, 0}, 2, false},
			{"duplicate three", []int{0, 1, 1}, 3, false},
			{"out of range single", []int{1}, 1, false},
			{"out of range pair", []int{0, 2}, 2, false},
			{"too short", []int{0}, 2, false},
			{"too long", []int{0, 1, 2}, 2, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if got := isIndexPermutation(tc.order, tc.n); got != tc.want {
					t.Fatalf("isIndexPermutation(%v, %d) = %v, want %v", tc.order, tc.n, got, tc.want)
				}
			})
		}
	})

	t.Run("decoded response", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			raw       string
			n         int
			wantOrder []int
		}{
			{"missing order empty", `{}`, 0, nil},
			{"missing order nonempty", `{}`, 1, nil},
			{"null order empty", `{"order": null}`, 0, nil},
			{"null order nonempty", `{"order": null}`, 1, nil},
			{"empty order empty", `{"order": []}`, 0, []int{}},
			{"empty order nonempty", `{"order": []}`, 1, nil},
			{"duplicate order", `{"order": [0, 0]}`, 2, nil},
			{"element null order", `{"order": [null, 1]}`, 2, nil},
			{"negative order", `{"order": [-1]}`, 1, nil},
			{"too long order", `{"order": [0, 1, 2]}`, 2, nil},
			{"valid order", `{"order": [1, 0]}`, 2, []int{1, 0}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var result workspaceOrderResult
				if err := json.Unmarshal([]byte(tc.raw), &result); err != nil {
					t.Fatalf("json.Unmarshal(%s): %v", tc.raw, err)
				}
				got, err := validateWorkspaceEntryOrder(result.Order, tc.n)
				if tc.wantOrder == nil {
					var coreErr *Error
					if !errors.As(err, &coreErr) || coreErr.Code != CodeParseFailed || coreErr.Command != "workspace.orderEntries" {
						t.Fatalf("raw=%s n=%d: err = %v, want %s for workspace.orderEntries", tc.raw, tc.n, err, CodeParseFailed)
					}
					return
				}
				if err != nil {
					t.Fatalf("raw=%s n=%d: unexpected error %v", tc.raw, tc.n, err)
				}
				if got == nil || !slices.Equal(got, tc.wantOrder) {
					t.Fatalf("raw=%s n=%d: got %#v, want %#v", tc.raw, tc.n, got, tc.wantOrder)
				}
			})
		}
	})
}
