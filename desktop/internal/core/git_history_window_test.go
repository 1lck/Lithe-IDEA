package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitHistoryWindowMatchesSharedFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/history-window-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string          `json:"name"`
			Request  json.RawMessage `json:"request"`
			Response json.RawMessage `json:"response"`
		} `json:"cases"`
		Invalid []struct {
			Name    string          `json:"name"`
			Request json.RawMessage `json:"request"`
		} `json:"invalid"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) != 14 || len(fixture.Invalid) != 2 {
		t.Fatalf("unexpected fixture size: cases=%d invalid=%d", len(fixture.Cases), len(fixture.Invalid))
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			var rawGot json.RawMessage
			if err := client.Execute(ctx, "git.historyWindow", tc.Request, &rawGot); err != nil {
				t.Fatalf("raw Execute failed: %v", err)
			}
			var gotObj, wantObj any
			if err := json.Unmarshal(rawGot, &gotObj); err != nil {
				t.Fatalf("decode raw response: %v", err)
			}
			if err := json.Unmarshal(tc.Response, &wantObj); err != nil {
				t.Fatalf("decode fixture response: %v", err)
			}
			if !reflect.DeepEqual(gotObj, wantObj) {
				t.Fatalf("raw response = %s, want %s", rawGot, tc.Response)
			}

			var op struct {
				Operation      string   `json:"operation"`
				LoadedCount    int      `json:"loadedCount"`
				PageSize       int      `json:"pageSize"`
				PreserveLoaded bool     `json:"preserveLoaded"`
				Previous       []string `json:"previous"`
				Page           []string `json:"page"`
				CanContinue    bool     `json:"canContinue"`
				Window         []string `json:"window"`
				PageHasMore    bool     `json:"pageHasMore"`
				Selected       []string `json:"selected"`
				Focused        *string  `json:"focused"`
				Anchor         *string  `json:"anchor"`
			}
			if err := json.Unmarshal(tc.Request, &op); err != nil {
				t.Fatal(err)
			}
			switch op.Operation {
			case "refreshPlan":
				var want struct {
					Limit int `json:"limit"`
				}
				if err := json.Unmarshal(tc.Response, &want); err != nil {
					t.Fatal(err)
				}
				got, err := client.GitHistoryWindowRefreshPlan(ctx, op.LoadedCount, op.PageSize, op.PreserveLoaded)
				if err != nil || got != want.Limit {
					t.Fatalf("GitHistoryWindowRefreshPlan = %d, %v; want %d, nil", got, err, want.Limit)
				}
			case "extendPlan":
				var want struct {
					ExtensionLimit int `json:"extensionLimit"`
				}
				if err := json.Unmarshal(tc.Response, &want); err != nil {
					t.Fatal(err)
				}
				got, err := client.GitHistoryWindowExtendPlan(ctx, op.Previous, op.Page, op.CanContinue)
				if err != nil || got != want.ExtensionLimit {
					t.Fatalf("GitHistoryWindowExtendPlan = %d, %v; want %d, nil", got, err, want.ExtensionLimit)
				}
			case "mergePage":
				var want GitHistoryWindowMergeResult
				if err := json.Unmarshal(tc.Response, &want); err != nil {
					t.Fatal(err)
				}
				got, err := client.GitHistoryWindowMergePage(ctx, op.Window, op.Page, op.PageHasMore)
				if err != nil || got.HasMore != want.HasMore || !slices.Equal(got.Append, want.Append) {
					t.Fatalf("GitHistoryWindowMergePage = %+v, %v; want %+v, nil", got, err, want)
				}
			case "reconcileSelection":
				var want struct {
					Selected []string `json:"selected"`
					Focused  *string  `json:"focused"`
					Anchor   *string  `json:"anchor"`
				}
				if err := json.Unmarshal(tc.Response, &want); err != nil {
					t.Fatal(err)
				}
				got, err := client.GitHistoryWindowReconcileSelection(ctx, op.Window, op.Selected, derefWindowString(op.Focused), derefWindowString(op.Anchor))
				if err != nil {
					t.Fatalf("GitHistoryWindowReconcileSelection failed: %v", err)
				}
				if !slices.Equal(got.Selected, want.Selected) || got.Focused != derefWindowString(want.Focused) || got.Anchor != derefWindowString(want.Anchor) {
					t.Fatalf("GitHistoryWindowReconcileSelection = %+v, want selected=%v focused=%q anchor=%q", got, want.Selected, derefWindowString(want.Focused), derefWindowString(want.Anchor))
				}
			default:
				t.Fatalf("unknown fixture operation %q", op.Operation)
			}
		})
	}

	for _, tc := range fixture.Invalid {
		t.Run("invalid/"+tc.Name, func(t *testing.T) {
			var out json.RawMessage
			err := client.Execute(ctx, "git.historyWindow", tc.Request, &out)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("invalid request error = %v, want %s", err, CodeInvalidRequest)
			}
		})
	}
}

func TestGitHistoryWindowBoundaries(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)

	for _, tc := range []struct {
		name           string
		loaded, pageSz int
	}{
		{"negative loaded", -1, 50},
		{"negative pageSize", 0, -1},
		{"zero pageSize", 0, 0},
		{"oversized pageSize", 0, GitHistoryWindowMaxCommits + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.GitHistoryWindowRefreshPlan(ctx, tc.loaded, tc.pageSz, true)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("error = %v, want %s", err, CodeInvalidRequest)
			}
		})
	}

	// Nil slices must serialize as [] instead of null.
	if ext, err := client.GitHistoryWindowExtendPlan(ctx, nil, nil, true); err != nil || ext != 0 {
		t.Fatalf("extendPlan(nil, nil) = %d, %v; want 0, nil", ext, err)
	}
	if merged, err := client.GitHistoryWindowMergePage(ctx, nil, nil, true); err != nil || merged.Append == nil || len(merged.Append) != 0 || merged.HasMore {
		t.Fatalf("mergePage(nil, nil) = %+v, %v; want {[] false}, nil", merged, err)
	}
	if sel, err := client.GitHistoryWindowReconcileSelection(ctx, nil, nil, "", ""); err != nil || sel.Selected == nil || len(sel.Selected) != 0 || sel.Focused != "" || sel.Anchor != "" {
		t.Fatalf("reconcileSelection(nil, nil) = %+v, %v; want empty", sel, err)
	}

	// Duplicate hashes inside a single incoming page are deduplicated in order.
	merged, err := client.GitHistoryWindowMergePage(ctx, []string{"c1"}, []string{"c2", "c1", "c2", "c3"}, true)
	if err != nil || !slices.Equal(merged.Append, []int{0, 3}) || !merged.HasMore {
		t.Fatalf("mergePage dedupe = %+v, %v; want {[0 3] true}, nil", merged, err)
	}

	// Reaching the 5000 window cap ends hasMore cleanly.
	window := make([]string, GitHistoryWindowMaxCommits-1)
	for i := range window {
		window[i] = fmt.Sprintf("w%d", i)
	}
	capped, err := client.GitHistoryWindowMergePage(ctx, window, []string{"extra1", "extra2"}, true)
	if err != nil || !slices.Equal(capped.Append, []int{0}) || capped.HasMore {
		t.Fatalf("mergePage at cap = %+v, %v; want {[0] false}, nil", capped, err)
	}

	// Combined identities > 2 * MAX_WINDOW_COMMITS are rejected.
	tooMany := make([]string, GitHistoryWindowMaxCommits+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("a%d", i)
	}
	_, err = client.GitHistoryWindowExtendPlan(ctx, tooMany, tooMany, true)
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("oversized extendPlan error = %v, want %s", err, CodeInvalidRequest)
	}

	// Null element inside reconcileSelection.selected is rejected explicitly.
	var wire historyWindowReconcileWireResponse
	if err := json.Unmarshal([]byte(`{"selected":[null],"focused":null,"anchor":null}`), &wire); err != nil {
		t.Fatalf("decode wire response: %v", err)
	}
	if _, err := decodeHistoryWindowReconcile(wire); err == nil {
		t.Fatal("expected parse error for null element in reconcileSelection.selected")
	}
}
