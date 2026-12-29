package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"unicode/utf16"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func applyPlannedUTF16Edits(t *testing.T, text string, edits []EditorPlannedTextEdit) string {
	t.Helper()
	units := utf16.Encode([]rune(text))
	for _, edit := range slices.Backward(edits) {
		end := edit.UTF16Offset + edit.UTF16Length
		if edit.UTF16Offset < 0 || edit.UTF16Length < 0 || end > len(units) {
			t.Fatalf("planned edit out of UTF-16 bounds: %+v (len=%d)", edit, len(units))
		}
		repl := utf16.Encode([]rune(edit.Text))
		next := make([]uint16, 0, len(units)-edit.UTF16Length+len(repl))
		next = append(next, units[:edit.UTF16Offset]...)
		next = append(next, repl...)
		next = append(next, units[end:]...)
		units = next
	}
	return string(utf16.Decode(units))
}

func equalIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalEditRejection(a, b *EditorTextEditRejection) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Reason == b.Reason &&
		equalIntPtr(a.EditIndex, b.EditIndex) &&
		equalIntPtr(a.OtherEditIndex, b.OtherEditIndex) &&
		equalIntPtr(a.PositionIndex, b.PositionIndex)
}

func TestPlanEditorTextEditsFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("editor/text-edit-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name         string               `json:"name"`
			Text         string               `json:"text"`
			Edits        []EditorTextEdit     `json:"edits"`
			Positions    []EditorTextPosition `json:"positions"`
			Expected     EditorTextEditPlan   `json:"expected"`
			ExpectedText *string              `json:"expectedText"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.PlanEditorTextEdits(ctx, EditorTextEditPlanRequest{
				Text:      tc.Text,
				Edits:     tc.Edits,
				Positions: tc.Positions,
			})
			if err != nil {
				t.Fatalf("PlanEditorTextEdits() error = %v", err)
			}
			if got.LineEnding != tc.Expected.LineEnding {
				t.Fatalf("lineEnding = %q, want %q", got.LineEnding, tc.Expected.LineEnding)
			}
			if got.LineSeparator != tc.Expected.LineSeparator {
				t.Fatalf("lineSeparator = %q, want %q", got.LineSeparator, tc.Expected.LineSeparator)
			}
			if !equalEditRejection(got.Rejection, tc.Expected.Rejection) {
				t.Fatalf("rejection = %+v, want %+v", got.Rejection, tc.Expected.Rejection)
			}
			if !slices.Equal(got.Edits, tc.Expected.Edits) {
				t.Fatalf("edits = %+v, want %+v", got.Edits, tc.Expected.Edits)
			}
			if tc.ExpectedText != nil {
				if actualText := applyPlannedUTF16Edits(t, tc.Text, got.Edits); actualText != *tc.ExpectedText {
					t.Fatalf("applied text = %q, want %q", actualText, *tc.ExpectedText)
				}
			}
		})
	}
}

func TestPlanEditorTextEditsNilEditsAndInvalidCoordinates(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)

	plan, err := client.PlanEditorTextEdits(ctx, EditorTextEditPlanRequest{
		Text:  "alpha\r\nbeta",
		Edits: nil,
	})
	if err != nil {
		t.Fatalf("nil edits error = %v", err)
	}
	if plan.LineEnding != "crlf" || plan.LineSeparator != "\r\n" || plan.Rejection != nil || plan.Edits == nil || len(plan.Edits) != 0 {
		t.Fatalf("nil edits plan = %+v", plan)
	}

	_, err = client.PlanEditorTextEdits(ctx, EditorTextEditPlanRequest{
		Text: "alpha",
		Edits: []EditorTextEdit{{
			Range: EditorTextRange{
				Start: EditorTextPosition{Line: -1, Column: 1},
				End:   EditorTextPosition{Line: 1, Column: 1},
			},
			Text: "x",
		}},
	})
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("negative coordinate error = %v, want %s", err, CodeInvalidRequest)
	}
}

func TestPlanEditorTextEditsWithRemoteWorkspaceRunsLocally(t *testing.T) {
	client := NewClient()
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	for _, attached := range []bool{false, true} {
		if attached {
			binding.Attach("session-7")
		}
		ctx := WithRemoteWorkspace(context.Background(), binding)
		plan, err := client.PlanEditorTextEdits(ctx, EditorTextEditPlanRequest{
			Text: "a\r\nb",
			Edits: []EditorTextEdit{{
				Range: EditorTextRange{
					Start: EditorTextPosition{Line: 2, Column: 1},
					End:   EditorTextPosition{Line: 2, Column: 1},
				},
				Text: "x\ny",
			}},
		})
		if err != nil {
			t.Fatalf("attached=%v PlanEditorTextEdits() error = %v", attached, err)
		}
		if plan.LineEnding != "crlf" || plan.LineSeparator != "\r\n" || len(plan.Edits) != 1 || plan.Edits[0].Text != "x\r\ny" {
			t.Fatalf("attached=%v plan = %+v", attached, plan)
		}
	}
}
