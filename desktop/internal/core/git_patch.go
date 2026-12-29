package core

import "context"

// MaxPatchBytes is Core's UTF-8 patch exchange limit, also used for native file I/O.
const MaxPatchBytes = 32 * 1024 * 1024

// GitPatchSource identifies the trees Core compares without changing the real index.
type GitPatchSource string

const (
	GitPatchWorkingTree GitPatchSource = "workingTree"
	GitPatchStaged      GitPatchSource = "staged"
	GitPatchUnstaged    GitPatchSource = "unstaged"
	GitPatchCommits     GitPatchSource = "commits"
)

// GitPatchTarget selects the destinations of a checked application.
type GitPatchTarget string

const (
	GitPatchWorktree         GitPatchTarget = "worktree"
	GitPatchIndexAndWorktree GitPatchTarget = "indexAndWorktree"
)

// GitPatchExportRequest selects repository-relative literal paths; an empty Paths selects all.
// Commits requires two commit revisions. IncludeUntracked applies only to Unstaged;
// WorkingTree already includes untracked files. MetadataOnly returns statistics without text.
type GitPatchExportRequest struct {
	Root             string         `json:"root"`
	Source           GitPatchSource `json:"source"`
	Paths            []string       `json:"paths"`
	BaseRevision     string         `json:"baseRevision,omitempty"`
	TargetRevision   string         `json:"targetRevision,omitempty"`
	MetadataOnly     bool           `json:"metadataOnly,omitempty"`
	IncludeUntracked bool           `json:"includeUntracked,omitempty"`
}

// GitPatchFile is Core's ordered path summary. Nil counts mean binary data;
// OriginalPath is present for a rename or copy.
type GitPatchFile struct {
	Path         string  `json:"path"`
	OriginalPath *string `json:"originalPath"`
	Additions    *uint64 `json:"additions"`
	Deletions    *uint64 `json:"deletions"`
}

// GitPatchExportResponse preserves the exact patch text for a native save.
type GitPatchExportResponse struct {
	Patch      string         `json:"patch"`
	Files      []GitPatchFile `json:"files"`
	ByteLength uint64         `json:"byteLength"`
}

// GitPatchPreviewRequest checks a direction and target without modifying the repository.
// MetadataOnly inspects paths without checking applicability and returns no state token.
type GitPatchPreviewRequest struct {
	Root         string         `json:"root"`
	Patch        string         `json:"patch"`
	Target       GitPatchTarget `json:"target"`
	Reverse      bool           `json:"reverse,omitempty"`
	MetadataOnly bool           `json:"metadataOnly,omitempty"`
}

// GitPatchPreviewResponse permits Apply only with Applicable and a nonempty ExpectedState.
// The opaque token binds the repository bytes, patch, target and direction.
type GitPatchPreviewResponse struct {
	Applicable    bool           `json:"applicable"`
	Files         []GitPatchFile `json:"files"`
	Diagnostic    string         `json:"diagnostic"`
	ExpectedState *string        `json:"expectedState"`
	ByteLength    uint64         `json:"byteLength"`
}

// GitPatchApplyRequest carries the unchanged options and token of the reviewed preview.
type GitPatchApplyRequest struct {
	Root          string         `json:"root"`
	Patch         string         `json:"patch"`
	Target        GitPatchTarget `json:"target"`
	Reverse       bool           `json:"reverse,omitempty"`
	ExpectedState string         `json:"expectedState"`
}

// GitPatchApplyResponse is the process outcome of git.patchApply. A successful C ABI
// envelope can still contain a process failure; GitPatchApply returns that as an error.
type GitPatchApplyResponse struct {
	Output         string     `json:"output"`
	Stdout         string     `json:"stdout"`
	Stderr         string     `json:"stderr"`
	ExitCode       int        `json:"exitCode"`
	OperationError *wireError `json:"operationError,omitempty"`
}

func (r GitPatchApplyResponse) failure() error {
	err := (gitWriteResponse{Output: r.Output, Stderr: r.Stderr, ExitCode: r.ExitCode, OperationError: r.OperationError}).failure()
	if failure, ok := err.(*Error); ok {
		failure.Command = "git.patchApply"
	}
	return err
}

// GitPatchExport starts Git and blocks; call it from background work.
func (c *Client) GitPatchExport(ctx context.Context, request GitPatchExportRequest) (GitPatchExportResponse, error) {
	request.Paths = nonNil(request.Paths)
	var response GitPatchExportResponse
	if err := c.Execute(ctx, "git.patchExport", request, &response); err != nil {
		return GitPatchExportResponse{}, err
	}
	response.Files = nonNil(response.Files)
	return response, nil
}

// GitPatchPreview starts Git and blocks; call it from cancellable background work.
func (c *Client) GitPatchPreview(ctx context.Context, request GitPatchPreviewRequest) (GitPatchPreviewResponse, error) {
	var response GitPatchPreviewResponse
	if err := c.Execute(ctx, "git.patchPreview", request, &response); err != nil {
		return GitPatchPreviewResponse{}, err
	}
	response.Files = nonNil(response.Files)
	return response, nil
}

// GitPatchApply rechecks the reviewed state and applies the patch without creating a commit.
// Always refresh the repository and open documents after an attempt, including an error.
func (c *Client) GitPatchApply(ctx context.Context, request GitPatchApplyRequest) (GitPatchApplyResponse, error) {
	var response GitPatchApplyResponse
	if err := c.Execute(ctx, "git.patchApply", request, &response); err != nil {
		return response, err
	}
	return response, response.failure()
}
