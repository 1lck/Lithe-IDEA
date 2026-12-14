package core

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// TestReflogMatchesTheCoreFixture checks that the client reads the reflog answer Core's shared
// fixture gives, field by field.
func TestReflogMatchesTheCoreFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("git/reflog-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Response GitReflog `json:"response"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	got := fixture.Response
	want := GitReflog{Reference: "HEAD", Entries: []GitReflogEntry{
		{Selector: "HEAD@{0}", OID: "a0fdde947ebbf76b3122705df3fd216f8039ad45", ShortOID: "a0fdde9", Action: "reset",
			Description: "moving to HEAD~1", Subject: "base", Time: 1797218256, Referenced: true},
		{Selector: "HEAD@{1}", OID: "da830a4b70a8a2149373865fe713270eaa94fac7", ShortOID: "da830a4", Action: "commit",
			Description: "lost", Subject: "lost", Time: 1797218250},
	}}
	if got.Reference != want.Reference || got.Truncated || len(got.Entries) != len(want.Entries) {
		t.Fatalf("reflog = %+v, want %+v", got, want)
	}
	for i := range want.Entries {
		if got.Entries[i] != want.Entries[i] {
			t.Fatalf("entry %d = %+v, want %+v", i, got.Entries[i], want.Entries[i])
		}
	}
	request, err := json.Marshal(gitReflogRequest{Root: "/r", Limit: 300})
	if err != nil || string(request) != `{"root":"/r","limit":300}` {
		t.Fatalf("request = %s, %v", request, err)
	}
}
