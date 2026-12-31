package markdowntoc

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestProjectMatchesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/markdown-toc-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string
			Request  Request
			Expected Response
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			got, _ := json.Marshal(Project(c.Request))
			want, _ := json.Marshal(c.Expected)
			if string(got) != string(want) {
				t.Errorf("projection mismatch\n got %s\nwant %s", got, want)
			}
		})
	}
}

func TestVisibleActiveRowFallsBackToCollapsedAncestor(t *testing.T) {
	resp := Project(Request{
		Headings: []HeadingInput{
			{Level: 1, Text: "Root", BlockIndex: 0, Start: 0, Line: 1},
			{Level: 2, Text: "Child", BlockIndex: 2, Start: 20, Line: 4},
			{Level: 3, Text: "Leaf", BlockIndex: 4, Start: 40, Line: 8},
		},
		BlockCount:   6,
		TocCollapsed: []string{"1:Root#0"},
	})
	rowIdx, direct := VisibleActiveRow(resp.Nodes, resp.VisibleRows, 2)
	if rowIdx != 0 || direct {
		t.Fatalf("VisibleActiveRow = (%d, %v), want (0, false)", rowIdx, direct)
	}
	if got := ActiveHeadingByOffset(resp.Nodes, 35); got != 1 {
		t.Fatalf("ActiveHeadingByOffset(35) = %d, want 1", got)
	}
}

func TestPruningOnlyRequiresProjectionWhenLiveKeysAreEvicted(t *testing.T) {
	nodes := make([]Node, MaxFoldStateKeys+1)
	folds := map[string]bool{"stale": true, "off": false}
	for i := range nodes {
		nodes[i].Key = strconv.Itoa(i)
		folds[nodes[i].Key] = true
	}
	if !PruneFoldMap(folds, nodes) || len(folds) != MaxFoldStateKeys || folds[nodes[MaxFoldStateKeys].Key] {
		t.Fatal("expected the last live key to be evicted")
	}
	folds["missing"] = true
	if PruneFoldMap(folds, nodes) || len(folds) != MaxFoldStateKeys {
		t.Fatal("a missing key changed the projection")
	}
}
