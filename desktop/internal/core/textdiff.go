package core

import "context"

// SelectionTextEdit is a UTF-8 byte replacement in newText returned by diff.compareSelection.
type SelectionTextEdit struct {
	StartByte int    `json:"startByte"`
	EndByte   int    `json:"endByte"`
	Text      string `json:"text"`
}

// SelectionRestorePlan describes the scoped replacement produced by diff.compareSelection.
type SelectionRestorePlan struct {
	Valid     bool               `json:"valid"`
	Changed   bool               `json:"changed"`
	StartLine int                `json:"startLine"`
	EndLine   int                `json:"endLine"`
	Edit      *SelectionTextEdit `json:"edit,omitempty"`
}

// SelectionDiff is a text comparison filtered to a 1-based inclusive line range in newText.
type SelectionDiff struct {
	File         GitDiffFile
	OldLineCount int
	NewLineCount int
	Restore      SelectionRestorePlan
}

type rawDiffLine struct {
	Kind    string `json:"kind"`
	Content string `json:"content"`
	OldLine *int   `json:"oldLine"`
	NewLine *int   `json:"newLine"`
}

func buildDiffFile(command string, rows []GitDiffRow, lines []rawDiffLine, additions, deletions int) (GitDiffFile, error) {
	file := GitDiffFile{
		Additions: additions,
		Deletions: deletions,
		Rows:      rows,
		Lines:     make([]GitDiffLine, len(lines)),
	}
	if file.Rows == nil {
		file.Rows = []GitDiffRow{}
	}
	// The unified kinds of the comparison are the line types of a Git diff.
	for index, line := range lines {
		switch line.Kind {
		case "context", "removed", "added":
		default:
			return GitDiffFile{}, newParseError(command, "the comparison returned an unknown line kind", line.Kind)
		}
		file.Lines[index] = GitDiffLine{LineType: line.Kind, Content: line.Content, OldLine: line.OldLine, NewLine: line.NewLine}
	}
	return file, nil
}

// CompareTexts has Core compare two texts the host already holds, line by line, and returns
// the comparison as the file diff the Diff tab shows, its path and status left for the caller.
// Core never reads a file for it; each text is at most 16 MiB.
func (c *Client) CompareTexts(ctx context.Context, oldText, newText string) (GitDiffFile, error) {
	const command = "diff.compareTexts"
	var result struct {
		Rows      []GitDiffRow  `json:"rows"`
		Lines     []rawDiffLine `json:"lines"`
		Additions int           `json:"additions"`
		Deletions int           `json:"deletions"`
	}
	if err := c.Execute(ctx, command, struct {
		OldText string `json:"oldText"`
		NewText string `json:"newText"`
	}{oldText, newText}, &result); err != nil {
		return GitDiffFile{}, err
	}
	return buildDiffFile(command, result.Rows, result.Lines, result.Additions, result.Deletions)
}

// CompareSelection has Core compare two texts under LF-only line splitting, filter the diff to
// the 1-based inclusive line range [startLine, endLine] in newText, and return a minimal local-EOL
// restore edit plan. Core never reads a file for it; each text is at most 16 MiB.
func (c *Client) CompareSelection(ctx context.Context, oldText, newText string, startLine, endLine int) (SelectionDiff, error) {
	const command = "diff.compareSelection"
	var result struct {
		Rows         []GitDiffRow         `json:"rows"`
		Lines        []rawDiffLine        `json:"lines"`
		OldLineCount int                  `json:"oldLineCount"`
		NewLineCount int                  `json:"newLineCount"`
		Additions    int                  `json:"additions"`
		Deletions    int                  `json:"deletions"`
		Restore      SelectionRestorePlan `json:"restore"`
	}
	if err := c.Execute(ctx, command, struct {
		OldText   string `json:"oldText"`
		NewText   string `json:"newText"`
		StartLine int    `json:"startLine"`
		EndLine   int    `json:"endLine"`
	}{oldText, newText, startLine, endLine}, &result); err != nil {
		return SelectionDiff{}, err
	}
	file, err := buildDiffFile(command, result.Rows, result.Lines, result.Additions, result.Deletions)
	if err != nil {
		return SelectionDiff{}, err
	}
	restore := result.Restore
	if restore.Changed != (restore.Edit != nil) {
		return SelectionDiff{}, newParseError(command, "restore.changed does not match presence of restore.edit", "")
	}
	if restore.Edit != nil && (restore.Edit.StartByte < 0 || restore.Edit.EndByte < restore.Edit.StartByte || restore.Edit.EndByte > len(newText)) {
		return SelectionDiff{}, newParseError(command, "restore.edit byte range is out of bounds", "")
	}
	if restore.Valid && (restore.StartLine < 1 || restore.EndLine < restore.StartLine || restore.EndLine > result.NewLineCount) {
		return SelectionDiff{}, newParseError(command, "restore line range is out of bounds", "")
	}
	return SelectionDiff{
		File:         file,
		OldLineCount: result.OldLineCount,
		NewLineCount: result.NewLineCount,
		Restore:      restore,
	}, nil
}
