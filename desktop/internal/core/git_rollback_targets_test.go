package core

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// The client sends each change's path and staged state with the row selection and maps Core's
// indices back to the changes it sent, for every case of the shared fixture.
func TestGitRollbackTargetsFollowSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/rollback-targets-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Changes   []GitChange  `json:"changes"`
				Selection RowSelection `json:"selection"`
			} `json:"request"`
			Indices []int `json:"indices"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the fixture has no cases")
	}
	client := NewClient()
	for _, c := range fixture.Cases {
		got, err := client.GitRollbackTargets(testContext(t), c.Request.Changes, c.Request.Selection)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		want := make([]string, len(c.Indices))
		for i, at := range c.Indices {
			want[i] = c.Request.Changes[at].Path
		}
		paths := make([]string, len(got))
		for i, change := range got {
			paths[i] = change.Path
		}
		if !slices.Equal(paths, want) {
			t.Fatalf("%s: targets = %v, want %v", c.Name, paths, want)
		}
	}
}
