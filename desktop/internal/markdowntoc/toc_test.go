package markdowntoc

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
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
	base := Project(Request{
		Headings: []HeadingInput{
			{Level: 1, Text: "Root", BlockIndex: 0, Start: 0, Line: 1},
			{Level: 2, Text: "Child", BlockIndex: 2, Start: 20, Line: 4},
			{Level: 3, Text: "Leaf", BlockIndex: 4, Start: 40, Line: 8},
		},
		BlockCount: 6,
	})
	resp := Project(Request{
		Headings: []HeadingInput{
			{Level: 1, Text: "Root", BlockIndex: 0, Start: 0, Line: 1},
			{Level: 2, Text: "Child", BlockIndex: 2, Start: 20, Line: 4},
			{Level: 3, Text: "Leaf", BlockIndex: 4, Start: 40, Line: 8},
		},
		BlockCount:   6,
		TocCollapsed: []string{base.Nodes[0].Key},
	})
	rowIdx, direct := VisibleActiveRow(resp.Nodes, resp.VisibleRows, 2)
	if rowIdx != 0 || direct {
		t.Fatalf("VisibleActiveRow = (%d, %v), want (0, false)", rowIdx, direct)
	}
	if got := ActiveHeadingByOffset(resp.Nodes, 35); got != 1 {
		t.Fatalf("ActiveHeadingByOffset(35) = %d, want 1", got)
	}
}

func TestLongParentWithManyChildrenKeepsKeyMemoryBounded(t *testing.T) {
	headings := make([]HeadingInput, 0, 8193)
	headings = append(headings, HeadingInput{
		Level:      1,
		Text:       strings.Repeat("A", 128*1024),
		BlockIndex: 0,
		Start:      0,
		Line:       1,
	})
	for i := range 8192 {
		headings = append(headings, HeadingInput{
			Level:      2,
			Text:       fmt.Sprintf("Child %d", i),
			BlockIndex: i + 1,
			Start:      (i + 1) * 16,
			Line:       i + 2,
		})
	}
	resp := Project(Request{
		Headings:   headings,
		BlockCount: 8200,
		Numbering:  true,
	})
	if len(resp.Nodes) != 8193 {
		t.Fatalf("nodes = %d, want 8193", len(resp.Nodes))
	}
	totalKeyBytes := 0
	seen := make(map[string]struct{}, len(resp.Nodes))
	for _, n := range resp.Nodes {
		if len(n.Key) != 35 || !strings.HasPrefix(n.Key, "k1:") {
			t.Fatalf("node %d key %q is not a 35-byte k1 key", n.Index, n.Key)
		}
		totalKeyBytes += len(n.Key)
		if _, dup := seen[n.Key]; dup {
			t.Fatalf("duplicate key %q", n.Key)
		}
		seen[n.Key] = struct{}{}
	}
	if totalKeyBytes >= 512*1024 {
		t.Fatalf("total key bytes = %d, want < 512 KiB", totalKeyBytes)
	}
}

func TestPruningPreservesMoreThan512ActiveBranches(t *testing.T) {
	const branches = MaxFoldStateKeys + 15
	headings := make([]HeadingInput, 0, branches*2)
	for i := range branches {
		headings = append(headings,
			HeadingInput{Level: 1, Text: fmt.Sprintf("Chapter %d", i), BlockIndex: i * 4, Start: i * 40, Line: i*4 + 1},
			HeadingInput{Level: 2, Text: fmt.Sprintf("Sub %d", i), BlockIndex: i*4 + 2, Start: i*40 + 20, Line: i*4 + 3},
		)
	}
	base := Project(Request{Headings: headings, BlockCount: branches * 4})
	folds := map[string]bool{"stale": true, "off": false}
	for _, n := range base.Nodes {
		if n.HasChildren {
			folds[n.Key] = true
		}
	}
	if PruneFoldMap(folds, base.Nodes) {
		t.Fatal("PruneFoldMap should not evict live keys")
	}
	if len(folds) != branches {
		t.Fatalf("retained branches = %d, want %d (including branch > %d)", len(folds), branches, MaxFoldStateKeys)
	}
	lastBranchKey := base.Nodes[(branches-1)*2].Key
	if !folds[lastBranchKey] {
		t.Fatal("last branch past 512 was unexpectedly evicted")
	}
	collapsed := Project(Request{
		Headings:     headings,
		BlockCount:   branches * 4,
		TocCollapsed: SortedKeys(folds),
	})
	if len(collapsed.VisibleRows) != branches {
		t.Fatalf("visible rows after collapsing all %d branches = %d, want %d", branches, len(collapsed.VisibleRows), branches)
	}
	if !collapsed.VisibleRows[branches-1].TocCollapsed {
		t.Fatal("branch 527 was not collapsed")
	}
}

func TestWindowedKeysAndCrossWindowBoundedRetention(t *testing.T) {
	win1 := Project(Request{
		Headings: []HeadingInput{
			{Level: 1, Text: "Part", BlockIndex: 0, Start: 0, Line: 10},
			{Level: 2, Text: "Notes", BlockIndex: 2, Start: 20, Line: 500},
		},
		BlockCount: 4,
		Windowed:   true,
	})
	win2 := Project(Request{
		Headings: []HeadingInput{
			{Level: 2, Text: "Notes", BlockIndex: 0, Start: 0, Line: 25000},
		},
		BlockCount: 4,
		Windowed:   true,
	})
	if win1.Nodes[1].Key == win2.Nodes[0].Key {
		t.Fatalf("identical headings in different windows collided: %q", win1.Nodes[1].Key)
	}

	// Fold win1's Notes, shift to win2: win2's Notes must NOT be folded, and win1's fold must survive.
	folds := map[string]bool{win1.Nodes[1].Key: true}
	var recency []string
	RetainWindowedFoldMap(folds, &recency, win2.Nodes, MaxFoldStateKeys)
	if !folds[win1.Nodes[1].Key] {
		t.Fatal("off-window fold was dropped on window shift")
	}
	if folds[win2.Nodes[0].Key] {
		t.Fatal("fold state transferred to duplicate heading in another window")
	}

	// Verify off-window cache is strictly bounded while keeping all live keys.
	for i := range MaxFoldStateKeys + 20 {
		folds["off-"+strconv.Itoa(i)] = true
	}
	folds[win2.Nodes[0].Key] = true
	RetainWindowedFoldMap(folds, &recency, win2.Nodes, MaxFoldStateKeys)
	if !folds[win2.Nodes[0].Key] {
		t.Fatal("live key was evicted by off-window retention cap")
	}
	if len(recency) != MaxFoldStateKeys {
		t.Fatalf("off-window retained = %d, want %d", len(recency), MaxFoldStateKeys)
	}
	if len(folds) != MaxFoldStateKeys+1 {
		t.Fatalf("total retained = %d, want %d (live + bounded off-window)", len(folds), MaxFoldStateKeys+1)
	}
}

func TestActiveHeadingByLayoutTopDisambiguatesSameStartHTMLHeadings(t *testing.T) {
	// Two headings emitted from a single HTML fragment share Start=0, Line=1,
	// but occupy distinct blocks and vertical positions.
	resp := Project(Request{
		Headings: []HeadingInput{
			{Level: 2, Text: "First HTML Heading", BlockIndex: 0, Start: 0, Line: 1},
			{Level: 2, Text: "Second HTML Heading", BlockIndex: 2, Start: 0, Line: 1},
		},
		BlockCount: 4,
	})
	tops := map[int]float32{0: 10, 2: 240}
	lookup := func(block int) (float32, bool) {
		y, ok := tops[block]
		return y, ok
	}
	if got, ok := ActiveHeadingByLayoutTop(resp.Nodes, 50, lookup); !ok || got != 0 {
		t.Fatalf("at y=50: got (%d, %v), want (0, true)", got, ok)
	}
	if got, ok := ActiveHeadingByLayoutTop(resp.Nodes, 260, lookup); !ok || got != 1 {
		t.Fatalf("at y=260: got (%d, %v), want (1, true)", got, ok)
	}
}
