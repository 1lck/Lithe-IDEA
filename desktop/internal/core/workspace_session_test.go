package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestWorkspaceSessionSharedFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := os.ReadFile(contractfixture.CoreFixture("workbench/workspace-session-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Version int `json:"version"`
		Cases   []struct {
			Name     string          `json:"name"`
			Command  string          `json:"command"`
			Payload  json.RawMessage `json:"payload"`
			Expected json.RawMessage `json:"expected"`
		} `json:"cases"`
		Errors []struct {
			Name    string          `json:"name"`
			Command string          `json:"command"`
			Payload json.RawMessage `json:"payload"`
			Error   string          `json:"error"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Version != 1 {
		t.Fatalf("fixture version = %d, want 1", fixture.Version)
	}
	client := NewClient()
	for _, tc := range fixture.Cases {
		var actual json.RawMessage
		if err := client.Execute(ctx, tc.Command, tc.Payload, &actual); err != nil {
			t.Fatalf("%s: Execute(%s): %v", tc.Name, tc.Command, err)
		}
		var wantBuf, gotBuf bytes.Buffer
		if err := json.Compact(&wantBuf, tc.Expected); err != nil {
			t.Fatalf("%s: compact expected: %v", tc.Name, err)
		}
		if err := json.Compact(&gotBuf, actual); err != nil {
			t.Fatalf("%s: compact actual: %v", tc.Name, err)
		}
		if !bytes.Equal(gotBuf.Bytes(), wantBuf.Bytes()) {
			t.Fatalf("%s: got %s, want %s", tc.Name, gotBuf.String(), wantBuf.String())
		}
	}
	for _, tc := range fixture.Errors {
		var actual json.RawMessage
		err := client.Execute(ctx, tc.Command, tc.Payload, &actual)
		var coreErr *Error
		if !errors.As(err, &coreErr) || string(coreErr.Code) != tc.Error {
			t.Fatalf("%s: got err=%v, want code %q", tc.Name, err, tc.Error)
		}
	}
}

func TestWorkspaceSessionClientMethods(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := NewClient()

	normalized, err := client.NormalizeWorkspaceSession(ctx, WorkspaceSession{
		Projects: []string{"/work/alpha", "/work/beta", "/work/alpha"},
		Active:   "/work/beta",
	})
	if err != nil {
		t.Fatalf("NormalizeWorkspaceSession: %v", err)
	}
	if !slices.Equal(normalized.Projects, []string{"/work/alpha", "/work/beta"}) || normalized.Active != "/work/beta" {
		t.Fatalf("unexpected normalized session: %+v", normalized)
	}

	plan, err := client.PlanWorkspaceSessionRestore(ctx, WorkspaceSessionRestoreRequest{
		Saved:            normalized,
		ExistingProjects: []string{"/work/alpha"},
	})
	if err != nil {
		t.Fatalf("PlanWorkspaceSessionRestore: %v", err)
	}
	if !plan.Restore || !slices.Equal(plan.Projects, []string{"/work/alpha"}) || plan.Active != "/work/alpha" {
		t.Fatalf("unexpected restore plan: %+v", plan)
	}
}
