package core

import "context"

// EditorTextPosition is a one-based line and one-based UTF-16 column as
// editor.planTextEdits expects.
type EditorTextPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// EditorTextRange is a half-open span in one-based UTF-16 editor coordinates.
type EditorTextRange struct {
	Start EditorTextPosition `json:"start"`
	End   EditorTextPosition `json:"end"`
}

// EditorTextEdit is one replacement in a plugin document edit batch.
type EditorTextEdit struct {
	Range EditorTextRange `json:"range"`
	Text  string          `json:"text"`
}

// EditorTextEditPlanRequest is the payload for editor.planTextEdits.
type EditorTextEditPlanRequest struct {
	Text      string               `json:"text"`
	Edits     []EditorTextEdit     `json:"edits"`
	Positions []EditorTextPosition `json:"positions,omitempty"`
}

// EditorPlannedTextEdit is one validated, ordered replacement returned by
// editor.planTextEdits. Text uses the document's LineSeparator; NormalizedText
// uses LF.
type EditorPlannedTextEdit struct {
	Index          int    `json:"index"`
	UTF16Offset    int    `json:"utf16Offset"`
	UTF16Length    int    `json:"utf16Length"`
	Text           string `json:"text"`
	NormalizedText string `json:"normalizedText"`
}

// EditorTextEditRejection describes the first invalid edit or extra position
// reported by editor.planTextEdits.
type EditorTextEditRejection struct {
	Reason         string `json:"reason"`
	EditIndex      *int   `json:"editIndex,omitempty"`
	OtherEditIndex *int   `json:"otherEditIndex,omitempty"`
	PositionIndex  *int   `json:"positionIndex,omitempty"`
}

// EditorTextEditPlan is the response from editor.planTextEdits.
type EditorTextEditPlan struct {
	LineEnding    string                   `json:"lineEnding"`
	LineSeparator string                   `json:"lineSeparator"`
	Edits         []EditorPlannedTextEdit  `json:"edits"`
	Rejection     *EditorTextEditRejection `json:"rejection"`
}

// PlanEditorTextEdits delegates strict validation, stable ordering, and line-ending
// normalization of a plugin document edit batch to Core's pure payload command
// editor.planTextEdits.
func (c *Client) PlanEditorTextEdits(ctx context.Context, request EditorTextEditPlanRequest) (EditorTextEditPlan, error) {
	if request.Edits == nil {
		request.Edits = []EditorTextEdit{}
	}
	var response EditorTextEditPlan
	if err := c.Execute(ctx, "editor.planTextEdits", request, &response); err != nil {
		return EditorTextEditPlan{}, err
	}
	if response.Edits == nil {
		response.Edits = []EditorPlannedTextEdit{}
	}
	return response, nil
}
