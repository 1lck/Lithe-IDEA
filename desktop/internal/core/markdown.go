package core

import "context"

// MarkdownEditRequest identifies a source window and a selection in UTF-16 units.
type MarkdownEditRequest struct {
	Source          string `json:"source"`
	Prefix          string `json:"prefix,omitempty"`
	Action          string `json:"action"`
	SelectionStart  int    `json:"selectionStart"`
	SelectionLength int    `json:"selectionLength"`
	CRLF            bool   `json:"crlf,omitempty"`
}

// MarkdownEdit describes one action returned by markdown.editPlan.
type MarkdownEdit struct {
	LineEditOutcome
	Action     string `json:"action"`
	SelectOnly bool   `json:"selectOnly,omitempty"`
}

func (c *Client) MarkdownEditPlan(ctx context.Context, in MarkdownEditRequest) ([]MarkdownEdit, error) {
	var edits []MarkdownEdit
	err := c.Execute(ctx, "markdown.editPlan", in, &edits)
	return edits, err
}

// RenderMarkdown renders Markdown source to the sanitized HTML fragment of Core's shared
// dialect (Comrak and Ammonia). Closed leading front matter is omitted. A host that draws
// Markdown itself from the source does not need it; it is for the places that need HTML.
func (c *Client) RenderMarkdown(ctx context.Context, source string) (string, error) {
	var response struct {
		HTML string `json:"html"`
	}
	err := c.Execute(ctx, "markdown.render", struct {
		Source string `json:"source"`
	}{source}, &response)
	return response.HTML, err
}

// MarkdownOutline outlines the headings of Markdown source in Core's shared dialect, as the
// symbol tree a language server's document symbols are normalized into: a heading is a child
// of the nearest heading before it of a lower level, its selection range is the heading and its
// range the section up to the next heading of the same or a higher level. The headings are the
// ones the preview's outline lists; front matter, code and raw HTML headings are not headings.
func (c *Client) MarkdownOutline(ctx context.Context, source string) ([]DocumentSymbol, error) {
	var response struct {
		Symbols []DocumentSymbol `json:"symbols"`
	}
	err := c.Execute(ctx, "markdown.outline", struct {
		Source string `json:"source"`
	}{source}, &response)
	return response.Symbols, err
}

// MarkdownTocHeadingInput is one parsed heading in reading order for markdown.toc.
type MarkdownTocHeadingInput struct {
	Level      int    `json:"level"`
	Text       string `json:"text"`
	BlockIndex int    `json:"blockIndex"`
	Start      int    `json:"start"`
	Line       int    `json:"line"`
}

// MarkdownTocRequest asks Core to project native Markdown TOC hierarchy, numbering,
// search filtering, hidden body blocks, and jump-unfold keys.
type MarkdownTocRequest struct {
	Headings     []MarkdownTocHeadingInput `json:"headings"`
	BlockCount   int                       `json:"blockCount"`
	Windowed     bool                      `json:"windowed,omitempty"`
	Numbering    bool                      `json:"numbering"`
	Query        string                    `json:"query"`
	TocCollapsed []string                  `json:"tocCollapsed"`
	BodyFolded   []string                  `json:"bodyFolded"`
	JumpIndex    *int                      `json:"jumpIndex,omitempty"`
}

// MarkdownTocNode is one normalized heading node returned by markdown.toc.
type MarkdownTocNode struct {
	Index           int    `json:"index"`
	Key             string `json:"key"`
	Level           int    `json:"level"`
	Text            string `json:"text"`
	Number          string `json:"number"`
	Depth           int    `json:"depth"`
	Parent          *int   `json:"parent"`
	HasChildren     bool   `json:"hasChildren"`
	BlockIndex      int    `json:"blockIndex"`
	SectionEndBlock int    `json:"sectionEndBlock"`
	Foldable        bool   `json:"foldable"`
	Start           int    `json:"start"`
	Line            int    `json:"line"`
}

// MarkdownTocRow is one visible TOC row after applying query or tocCollapsed.
type MarkdownTocRow struct {
	Index        int  `json:"index"`
	DirectMatch  bool `json:"directMatch"`
	TocCollapsed bool `json:"tocCollapsed"`
	BodyFolded   bool `json:"bodyFolded"`
}

// MarkdownTocResponse is the projected TOC returned by markdown.toc.
type MarkdownTocResponse struct {
	Nodes        []MarkdownTocNode `json:"nodes"`
	VisibleRows  []MarkdownTocRow  `json:"visibleRows"`
	MatchCount   int               `json:"matchCount"`
	HiddenBlocks []int             `json:"hiddenBlocks"`
	UnfoldKeys   []string          `json:"unfoldKeys"`
}

// MarkdownToc projects native Markdown TOC hierarchy, numbering, search filter,
// hidden body blocks, and jump-unfold keys using Core's shared rules.
func (c *Client) MarkdownToc(ctx context.Context, in MarkdownTocRequest) (MarkdownTocResponse, error) {
	if in.Headings == nil {
		in.Headings = []MarkdownTocHeadingInput{}
	}
	if in.TocCollapsed == nil {
		in.TocCollapsed = []string{}
	}
	if in.BodyFolded == nil {
		in.BodyFolded = []string{}
	}
	var response MarkdownTocResponse
	err := c.Execute(ctx, "markdown.toc", in, &response)
	return response, err
}

// MarkdownStats holds deterministic prose and structure counts computed by Core's
// markdown.stats command.
type MarkdownStats struct {
	CJKChars        int `json:"cjkChars"`
	EnglishWords    int `json:"englishWords"`
	Chars           int `json:"chars"`
	CharsWithSpaces int `json:"charsWithSpaces"`
	Paragraphs      int `json:"paragraphs"`
	Lines           int `json:"lines"`
	CodeLines       int `json:"codeLines"`
	ReadMinutes     int `json:"readMinutes"`
}

// MarkdownStats computes prose statistics for an inline Markdown string.
func (c *Client) MarkdownStats(ctx context.Context, source string) (MarkdownStats, error) {
	var response MarkdownStats
	err := c.Execute(ctx, "markdown.stats", struct {
		Source string `json:"source"`
	}{source}, &response)
	return response, err
}

// MarkdownReferencePurpose says whether a reference is a clicked link or an image the page loads.
type MarkdownReferencePurpose string

const (
	// MarkdownLink is a link the user clicked.
	MarkdownLink MarkdownReferencePurpose = "link"
	// MarkdownResource is an image a preview loads.
	MarkdownResource MarkdownReferencePurpose = "resource"
)

// MarkdownReference is what a link or an image of a rendered document points at. Kind is
// "external" or "remote" with URL, "anchor" with Anchor, "file" with Path (and MIME for a
// resource), or "none" when nothing is followed or loaded.
type MarkdownReference struct {
	Kind   string `json:"kind"`
	URL    string `json:"url,omitempty"`
	Anchor string `json:"anchor,omitempty"`
	Path   string `json:"path,omitempty"`
	MIME   string `json:"mime,omitempty"`
}

// ResolveMarkdownReference asks Core what one link destination or image src of the document at
// documentPath points at. workspaceRoot may be empty. A resource file is canonical, inside the
// document's scope and an image; a host reads it without following another link and loads
// nothing the answer refuses. Resources are checked on the file system, so it runs off the
// window thread.
func (c *Client) ResolveMarkdownReference(ctx context.Context, documentPath, workspaceRoot, reference string, purpose MarkdownReferencePurpose) (MarkdownReference, error) {
	var response MarkdownReference
	err := c.Execute(ctx, "markdown.resolveReference", struct {
		DocumentPath  string                   `json:"documentPath"`
		WorkspaceRoot string                   `json:"workspaceRoot,omitempty"`
		Reference     string                   `json:"reference"`
		Purpose       MarkdownReferencePurpose `json:"purpose"`
	}{documentPath, workspaceRoot, reference, purpose}, &response)
	return response, err
}
