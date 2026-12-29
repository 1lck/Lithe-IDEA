package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestCompareSelectionMatchesCoreFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("diff/compare-selection-v1.json"))
	if err != nil {
		t.Fatalf("read compare-selection fixture: %v", err)
	}
	var fixture struct {
		Version int `json:"version"`
		Cases   []struct {
			Name    string `json:"name"`
			Request struct {
				OldText   string `json:"oldText"`
				NewText   string `json:"newText"`
				StartLine int    `json:"startLine"`
				EndLine   int    `json:"endLine"`
			} `json:"request"`
			Expected struct {
				Rows  []GitDiffRow `json:"rows"`
				Lines []struct {
					Kind    string `json:"kind"`
					Content string `json:"content"`
					OldLine *int   `json:"oldLine"`
					NewLine *int   `json:"newLine"`
				} `json:"lines"`
				OldLineCount int                  `json:"oldLineCount"`
				NewLineCount int                  `json:"newLineCount"`
				Additions    int                  `json:"additions"`
				Deletions    int                  `json:"deletions"`
				Restore      SelectionRestorePlan `json:"restore"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("decode compare-selection fixture: %v", err)
	}
	if fixture.Version != 1 || len(fixture.Cases) == 0 {
		t.Fatalf("unexpected fixture header: version=%d cases=%d", fixture.Version, len(fixture.Cases))
	}

	client := NewClient()
	ctx := context.Background()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.CompareSelection(ctx, tc.Request.OldText, tc.Request.NewText, tc.Request.StartLine, tc.Request.EndLine)
			if err != nil {
				t.Fatalf("CompareSelection failed: %v", err)
			}
			wantRows := tc.Expected.Rows
			if wantRows == nil {
				wantRows = []GitDiffRow{}
			}
			wantLines := make([]GitDiffLine, len(tc.Expected.Lines))
			for i, line := range tc.Expected.Lines {
				wantLines[i] = GitDiffLine{
					LineType: line.Kind,
					Content:  line.Content,
					OldLine:  line.OldLine,
					NewLine:  line.NewLine,
				}
			}
			want := SelectionDiff{
				File: GitDiffFile{
					Rows:      wantRows,
					Lines:     wantLines,
					Additions: tc.Expected.Additions,
					Deletions: tc.Expected.Deletions,
				},
				OldLineCount: tc.Expected.OldLineCount,
				NewLineCount: tc.Expected.NewLineCount,
				Restore:      tc.Expected.Restore,
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("CompareSelection mismatch:\ngot:  %+v\nwant: %+v", got, want)
			}
		})
	}
}

func TestCompareSelectionRejectsInvalidRange(t *testing.T) {
	client := NewClient()
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		startLine int
		endLine   int
	}{
		{name: "zero start line", startLine: 0, endLine: 1},
		{name: "end before start", startLine: 3, endLine: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.CompareSelection(ctx, "a\nb\nc\n", "a\nb\nc\n", tc.startLine, tc.endLine)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("CompareSelection(%d, %d) err = %v, want %s", tc.startLine, tc.endLine, err, CodeInvalidRequest)
			}
		})
	}
}
