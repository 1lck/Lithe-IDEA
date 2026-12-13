package core

import "context"

// MergeRange is one range of a merge result, by zero-based half-open lines and UTF-8 bytes.
type MergeRange struct {
	Lines [2]int `json:"lines"`
	Bytes [2]int `json:"bytes"`
}

// MergeResolution is text that replaces a whole conflict block, markers included, and why
// Core judged it safe: identical, whitespace, oneSided or words.
type MergeResolution struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
}

// MergeBlock is one conflict block of a merge result.
type MergeBlock struct {
	// Whole spans the opening through the closing marker line.
	Whole  MergeRange  `json:"whole"`
	Ours   MergeRange  `json:"ours"`
	Base   *MergeRange `json:"base"`
	Theirs MergeRange  `json:"theirs"`
	// OursLabel and TheirsLabel follow the opening and closing markers, such as HEAD.
	OursLabel   string `json:"oursLabel"`
	TheirsLabel string `json:"theirsLabel"`
	// BaseText is the clean ancestor text for this block (from diff3 or aligned stage-1 base).
	BaseText *string `json:"baseText,omitempty"`
	// Resolution is nil when the sides really collide and the user has to choose.
	Resolution *MergeResolution `json:"resolution"`
}

// MergeFragment pairs lines of one side with the lines of the result they correspond to.
type MergeFragment struct {
	Side   [2]int `json:"side"`
	Result [2]int `json:"result"`
	// Block is the conflict block the fragment shows; nil for a difference the result
	// already took from the other side.
	Block *int `json:"block"`
}

// MergeChange is a run of a side's lines that differs from the common ancestor: added,
// modified, or removed (an empty range marking where).
type MergeChange struct {
	Lines [2]int `json:"lines"`
	Kind  string `json:"kind"`
}

// MergeWord is a changed stretch of one line, in UTF-16 columns.
type MergeWord struct {
	Line    int    `json:"line"`
	Columns [2]int `json:"columns"`
}

// MergeSide is how one side's complete text lines up with the result and the ancestor.
type MergeSide struct {
	LineCount int             `json:"lineCount"`
	Fragments []MergeFragment `json:"fragments"`
	Changes   []MergeChange   `json:"changes"`
	Words     []MergeWord     `json:"words"`
}

// MergeLayout is Core's layout of a conflicted text against both sides of the merge.
type MergeLayout struct {
	Blocks          []MergeBlock `json:"blocks"`
	ResultLineCount int          `json:"resultLineCount"`
	Ours            MergeSide    `json:"ours"`
	Theirs          MergeSide    `json:"theirs"`
}

// MergeLayoutRequest names the texts of one conflicted file, all held by the host. Base is
// nil when both sides added the file.
type MergeLayoutRequest struct {
	Ours             string  `json:"ours"`
	Theirs           string  `json:"theirs"`
	Base             *string `json:"base,omitempty"`
	Result           string  `json:"result"`
	IgnoreWhitespace bool    `json:"ignoreWhitespace,omitempty"`
}

// MergeLayout has Core parse the conflict markers of request.Result and align both sides
// with it; each text is at most 16 MiB.
func (c *Client) MergeLayout(ctx context.Context, request MergeLayoutRequest) (MergeLayout, error) {
	var layout MergeLayout
	err := c.Execute(ctx, "diff.mergeLayout", request, &layout)
	return layout, err
}

// GitConflictVersions are the index stages of one conflicted file. A side that deleted the
// file is nil, as is Base when both sides added it.
type GitConflictVersions struct {
	Base   *string `json:"base"`
	Ours   *string `json:"ours"`
	Theirs *string `json:"theirs"`
}

// GitConflictVersions reads the ancestor, current and incoming versions of the conflicted
// repository-relative path from the index of the repository at root.
//
// GitConflictVersions starts git and blocks; call it from a background goroutine.
func (c *Client) GitConflictVersions(ctx context.Context, root, path string) (GitConflictVersions, error) {
	var versions GitConflictVersions
	err := c.Execute(ctx, "git.conflictVersions", struct {
		Root string `json:"root"`
		Path string `json:"path"`
	}{root, path}, &versions)
	return versions, err
}
