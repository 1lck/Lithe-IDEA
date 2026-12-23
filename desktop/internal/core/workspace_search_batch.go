package core

import "context"

// Limits enforced by Core's workspace.searchTextBatch handler.
const (
	SearchTextBatchMaxFiles        = 32
	SearchTextBatchMaxFileBytes    = 2 << 20
	SearchTextBatchMaxTotalBytes   = 16 << 20
	SearchTextBatchMaxContextLines = 20
)

// SearchTextSnapshot is one caller-captured path and its text content. Core
// returns Path unchanged and never resolves it against the filesystem.
type SearchTextSnapshot struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// SearchTextBatchRequest is the payload of workspace.searchTextBatch.
type SearchTextBatchRequest struct {
	Query             string               `json:"query"`
	CaseSensitive     bool                 `json:"caseSensitive,omitempty"`
	WholeWords        bool                 `json:"wholeWords,omitempty"`
	RegularExpression bool                 `json:"regularExpression,omitempty"`
	ContextLines      int                  `json:"contextLines,omitempty"`
	Files             []SearchTextSnapshot `json:"files"`
}

// SearchTextBatchMatch is one matching line returned by workspace.searchTextBatch.
// Line is 1-based and Ranges use UTF-16 code units within LineText.
type SearchTextBatchMatch struct {
	Line          int               `json:"line"`
	LineText      string            `json:"lineText"`
	Ranges        []SearchNameRange `json:"ranges"`
	ContextBefore []string          `json:"contextBefore"`
	ContextAfter  []string          `json:"contextAfter"`
}

// SearchTextBatchFile groups matches for one snapshot path.
type SearchTextBatchFile struct {
	Path    string                 `json:"path"`
	Matches []SearchTextBatchMatch `json:"matches"`
}

// SearchTextBatch searches caller-supplied text snapshots using Core's shared
// workspace matcher without filesystem I/O.
func (c *Client) SearchTextBatch(ctx context.Context, request SearchTextBatchRequest) ([]SearchTextBatchFile, error) {
	const command = "workspace.searchTextBatch"
	request.Files = nonNil(request.Files)
	var response struct {
		Files []SearchTextBatchFile `json:"files"`
	}
	if err := c.Execute(ctx, command, request, &response); err != nil {
		return nil, err
	}
	files := nonNil(response.Files)
	for i := range files {
		files[i].Matches = nonNil(files[i].Matches)
		for j := range files[i].Matches {
			match := &files[i].Matches[j]
			if match.Line < 1 {
				return nil, newParseError(command, "workspace.searchTextBatch returned a non-positive line number", "")
			}
			match.Ranges = nonNil(match.Ranges)
			for _, r := range match.Ranges {
				if r.Start < 0 || r.Length < 0 {
					return nil, newParseError(command, "workspace.searchTextBatch returned a negative match range", "")
				}
			}
			match.ContextBefore = nonNil(match.ContextBefore)
			match.ContextAfter = nonNil(match.ContextAfter)
		}
	}
	return files, nil
}
