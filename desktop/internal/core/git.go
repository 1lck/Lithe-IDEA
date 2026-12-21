package core

import "context"

// GitChange is one normalized index or working-tree change.
type GitChange struct {
	// Path is relative to the repository root with "/" separators. A summarized untracked
	// directory ends with "/".
	Path string `json:"path"`
	// OriginalPath is the previous path of a rename or copy, empty otherwise.
	OriginalPath string `json:"originalPath,omitempty"`
	// Status is the kernel's normalized porcelain status code for the path.
	Status string `json:"status"`
	// Staged reports a change recorded in the index.
	Staged bool `json:"staged"`
	// Worktree reports a change in the working tree that is not in the index.
	Worktree bool `json:"worktree"`
	// Untracked reports a path Git does not track yet.
	Untracked bool `json:"untracked"`
	// CanToggleStaging is false for a parent gitlink whose only change is uncommitted content
	// inside the submodule, which cannot be staged from the parent.
	CanToggleStaging bool `json:"canToggleStaging"`
	// Conflicted reports an unmerged path (DD, AU, UD, UA, DU, AA, UU).
	Conflicted bool `json:"conflicted"`
	// Submodule is set on a gitlink and tells a new recorded commit from content changes
	// inside the submodule.
	Submodule *GitSubmoduleStatus `json:"submodule,omitempty"`
	// UntrackedFileCount is the number of non-ignored files below a summarized untracked
	// directory, and 0 for every other change.
	UntrackedFileCount int `json:"untrackedFileCount,omitempty"`
}

// GitSubmoduleStatus is what Git porcelain v2 reports about a gitlink.
type GitSubmoduleStatus struct {
	// CommitChanged reports that the submodule's HEAD is not the commit the parent records.
	CommitChanged    bool `json:"commitChanged"`
	TrackedChanges   bool `json:"trackedChanges"`
	UntrackedChanges bool `json:"untrackedChanges"`
}

// GitStatus is the repository identity, branch divergence and file changes of a directory.
type GitStatus struct {
	// RepositoryRoot is the repository's top-level directory, relative to the root that was
	// asked about: "." when they are the same directory, and an absolute path when the
	// repository's top level lies outside it. It is empty when the directory is not inside a
	// Git repository.
	RepositoryRoot string `json:"repositoryRoot"`
	// Branch is the checked-out local branch, "detached" when HEAD is detached, and empty when
	// the directory is not inside a Git repository.
	Branch string `json:"branch"`
	// Ahead is the number of commits the branch has that its upstream lacks.
	Ahead int `json:"ahead"`
	// Behind is the number of commits the upstream has that the branch lacks.
	Behind int `json:"behind"`
	// Changes are the index and working-tree changes in the kernel's deterministic order.
	Changes []GitChange `json:"changes"`
	// IgnoredPaths are repository-relative paths Git ignores, including directories with a
	// trailing slash, when requested with IncludeIgnored. They never enter Changes.
	IgnoredPaths []string `json:"ignoredPaths,omitempty"`
}

// gitStatusRequest is the payload of git.status.
type gitStatusRequest struct {
	Root                          string `json:"root"`
	IncludeIndexOnlyChanges       bool   `json:"includeIndexOnlyChanges"`
	SummarizeUntrackedDirectories bool   `json:"summarizeUntrackedDirectories"`
	IncludeIgnored                bool   `json:"includeIgnored,omitempty"`
}

// GitStatus returns the Git status of the directory root.
//
// It asks the kernel to keep additions deleted only from the working tree, as a staging UI
// needs, and to report a large wholly untracked directory as one entry carrying
// UntrackedFileCount instead of one entry per file.
//
// A directory that is not inside a Git repository is not an error: the result has an empty
// RepositoryRoot and Branch, zero Ahead and Behind, and no Changes. A root that does not exist
// or is not a directory fails with CodeWorkspaceNotFound. A missing git executable or a failing
// git process fails with the matching process error code.
//
// GitStatus starts git and blocks; call it from a background goroutine.
func (c *Client) GitStatus(ctx context.Context, root string) (GitStatus, error) {
	return c.gitStatus(ctx, root, false)
}

// GitStatusWithIgnored is GitStatus with the repository's ignored paths included in
// IgnoredPaths, for callers that color ignored rows in a project tree.
func (c *Client) GitStatusWithIgnored(ctx context.Context, root string) (GitStatus, error) {
	return c.gitStatus(ctx, root, true)
}

func (c *Client) gitStatus(ctx context.Context, root string, includeIgnored bool) (GitStatus, error) {
	request := gitStatusRequest{
		Root:                          root,
		IncludeIndexOnlyChanges:       true,
		SummarizeUntrackedDirectories: true,
		IncludeIgnored:                includeIgnored,
	}
	var status GitStatus
	if err := c.Execute(ctx, "git.status", request, &status); err != nil {
		return GitStatus{}, err
	}
	status.Changes = nonNil(status.Changes)
	status.IgnoredPaths = nonNil(status.IgnoredPaths)
	return status, nil
}

// GitRepositoryRoot returns the normalized root of the checkout containing root.
// The result is empty outside Git. Call off the window thread.
func (c *Client) GitRepositoryRoot(ctx context.Context, root string) (string, error) {
	var repository string
	err := c.Execute(ctx, "git.repositoryRoot", gitRootRequest{Root: root}, &repository)
	return repository, err
}

// GitFileContext is a file's actual checkout and its slash-relative path within it.
type GitFileContext struct {
	Root string `json:"root"`
	Path string `json:"path"`
}

// GitPendingStaging is one in-flight or queued host staging write sent to Core
// so single-file menu availability matches optimistic Commit UI state.
type GitPendingStaging struct {
	Root  string   `json:"root"`
	Stage bool     `json:"stage"`
	All   bool     `json:"all,omitempty"`
	Paths []string `json:"paths,omitempty"`
}

// GitFileMenuActions are Core's deterministic preconditions for single-file Git menu actions.
type GitFileMenuActions struct {
	StageAndCommit bool `json:"stageAndCommit"`
	Stage          bool `json:"stage"`
	Unstage        bool `json:"unstage"`
	ShowDiff       bool `json:"showDiff"`
	Annotate       bool `json:"annotate"`
	Rollback       bool `json:"rollback"`
}

// GitFileMenu is Core's single-file status projection and standard action availability.
type GitFileMenu struct {
	Tracked bool               `json:"tracked"`
	Ignored bool               `json:"ignored"`
	Change  *GitChange         `json:"change,omitempty"`
	Actions GitFileMenuActions `json:"actions"`
}

// GitFileMenuContext is a file's actual checkout, slash-relative path, and menu projection.
type GitFileMenuContext struct {
	Root      string       `json:"root"`
	Path      string       `json:"path"`
	Ownership string       `json:"ownership,omitempty"`
	Menu      *GitFileMenu `json:"menu,omitempty"`
}

type gitResolveFileMenuRequest struct {
	Root           string              `json:"root"`
	Path           string              `json:"path"`
	ForMenu        bool                `json:"forMenu"`
	PendingStaging []GitPendingStaging `json:"pendingStaging,omitempty"`
}

// ResolveGitFileContext resolves a file on the owning host without following the last
// path component. A nil result means Core found no repository. Call off the window thread.
func (c *Client) ResolveGitFileContext(ctx context.Context, root, path string) (*GitFileContext, error) {
	request := struct {
		Root string `json:"root"`
		Path string `json:"path"`
	}{Root: root, Path: path}
	var file *GitFileContext
	err := c.Execute(ctx, "git.resolveFileContext", request, &file)
	return file, err
}

// ResolveGitFileMenu resolves a file's owning checkout, slash-relative path, and single-file Git
// menu projection on the owning host without following the last path component. A nil result
// means Core found no repository. Call off the window thread.
func (c *Client) ResolveGitFileMenu(ctx context.Context, root, path string, pendingStaging []GitPendingStaging) (*GitFileMenuContext, error) {
	request := gitResolveFileMenuRequest{
		Root:           root,
		Path:           path,
		ForMenu:        true,
		PendingStaging: pendingStaging,
	}
	var file *GitFileMenuContext
	err := c.Execute(ctx, "git.resolveFileContext", request, &file)
	return file, err
}

// GitFileHistoryPath returns the spelling Git tracks for path in the repository at root, so
// history finds a file whose case changed in the worktree only. root must be the repository
// root that owns path; without a tracked identity Core keeps the worktree spelling. An empty
// result means Core found no repository. Call off the window thread.
func (c *Client) GitFileHistoryPath(ctx context.Context, root, path string) (string, error) {
	request := struct {
		Root       string `json:"root"`
		Path       string `json:"path"`
		ForHistory bool   `json:"forHistory"`
	}{Root: root, Path: path, ForHistory: true}
	var file *struct {
		Path        string `json:"path"`
		HistoryPath string `json:"historyPath"`
	}
	if err := c.Execute(ctx, "git.resolveFileContext", request, &file); err != nil || file == nil {
		return "", err
	}
	if file.HistoryPath != "" {
		return file.HistoryPath, nil
	}
	return file.Path, nil
}
