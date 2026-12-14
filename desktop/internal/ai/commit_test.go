package ai

import "testing"

func TestStagedChangeKindUsesTheIndexSide(t *testing.T) {
	for status, want := range map[string]string{"A ": "added", "M ": "modified", "MM": "modified", "D ": "deleted", "R ": "renamed", "C ": "copied", "UU": "unmerged", "": "modified"} {
		if got := StagedChangeKind(status); got != want {
			t.Errorf("%q = %q, want %q", status, got, want)
		}
	}
}

func TestCommitAPIDoesNotPersistUnsafeAddresses(t *testing.T) {
	for _, endpoint := range []string{"", "file:///config", "http://example.test/v1", "https://user@example.test", "https://example.test?key=value", "https://example.test/#fragment"} {
		api := CommitAPI{Endpoint: endpoint, Model: "m", Protocol: "responses"}
		if err := api.SaveKey(t.Context(), nil, "test-only"); err != ErrCommitAPI {
			t.Fatal("unsafe address accepted")
		}
	}
}
