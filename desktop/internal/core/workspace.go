package core

import "context"

// WorkspaceRepositoryRole is how a discovered repository relates to the opened folder.
type WorkspaceRepositoryRole string

const (
	// RepositoryWorkspace is the repository that contains the opened folder. Discovery lists
	// at most one, first.
	RepositoryWorkspace WorkspaceRepositoryRole = "workspace"
	// RepositoryNested is a repository below the opened folder.
	RepositoryNested WorkspaceRepositoryRole = "nested"
)

// WorkspaceRepository is a Git root discovered by Core. Path is an absolute
// path and can be outside the opened folder when the folder is inside a
// containing repository. Core uses forward slashes on Windows too; callers
// that compare native paths must normalize separators. Ordering belongs to Core.
// The window hands entries back to Core unchanged, so every field is Core's.
type WorkspaceRepository struct {
	Path string `json:"path"`
	// ID is the root relative to the opened folder with "/" separators: "." for the folder
	// itself, "a/b" below it and ".." segments for a containing repository. It names the
	// repository in commit plans, color assignments and selections.
	ID string `json:"id"`
	// Name is what views show: the folder name of the workspace repository, the ID of a
	// nested one.
	Name string                  `json:"name"`
	Role WorkspaceRepositoryRole `json:"role"`
}

// WorkspaceRepositorySelection is the repository a multi-repository view acts on.
type WorkspaceRepositorySelection struct {
	// Active is the ID the view acts on, empty when the workspace has no repository.
	Active string
	// FellBack reports that the repository the view picked is no longer listed, so the view
	// drops what belonged to it.
	FellBack bool
	// Others are every other ID in discovery order: the repositories the view lists to
	// switch to.
	Others []string
	// Chosen are the repositories a view that walks several acts on, in discovery order, the
	// first of them Active; set only by SelectWorkspaceRepositories.
	Chosen []string
}

// SelectWorkspaceRepositories asks Core which repositories a view that walks several acts on,
// given the discovery list and the IDs the view chose before. Core keeps the chosen ones still
// listed and falls back to one repository when none is.
func (c *Client) SelectWorkspaceRepositories(ctx context.Context, repositories []WorkspaceRepository, chosen []string) (WorkspaceRepositorySelection, error) {
	request := struct {
		Repositories []WorkspaceRepository `json:"repositories"`
		Chosen       []string              `json:"chosen"`
	}{nonNil(repositories), nonNil(chosen)}
	var response struct {
		Active   *string  `json:"active"`
		FellBack bool     `json:"fellBack"`
		Others   []string `json:"others"`
		Chosen   []string `json:"chosen"`
	}
	if err := c.Execute(ctx, "git.workspaceRepositorySelection", request, &response); err != nil {
		return WorkspaceRepositorySelection{}, err
	}
	selection := WorkspaceRepositorySelection{FellBack: response.FellBack, Others: response.Others, Chosen: response.Chosen}
	if response.Active != nil {
		selection.Active = *response.Active
	}
	return selection, nil
}

// WorkspaceHistory is the history of one repository a log walks with others, as far as it is
// loaded.
type WorkspaceHistory struct {
	ID      string                   `json:"id"`
	Commits []WorkspaceHistoryCommit `json:"commits"`
	// Complete says Commits hold the whole walk, so no page is left to load.
	Complete bool `json:"complete"`
}

// WorkspaceHistoryCommit is one loaded commit as the merge places it.
type WorkspaceHistoryCommit struct {
	Hash         string   `json:"hash"`
	ParentHashes []string `json:"parentHashes"`
	// Timestamp is the commit's Unix seconds, nil when Git reported no valid date.
	Timestamp *int64 `json:"timestamp,omitempty"`
}

// WorkspaceHistoryEntry is one row of the merged list: the commit at Index of the history at
// Repository in the request, and its key and its parents' keys in the merged graph.
type WorkspaceHistoryEntry struct {
	Repository int      `json:"repository"`
	Index      int      `json:"index"`
	Key        string   `json:"key"`
	ParentKeys []string `json:"parentKeys"`
}

// WorkspaceHistoryMerge is Core's merged list, newest first, and the indices of the histories
// whose next page it waits on before it places more.
type WorkspaceHistoryMerge struct {
	Entries []WorkspaceHistoryEntry `json:"entries"`
	Pending []int                   `json:"pending"`
}

// MergeWorkspaceHistories asks Core to interleave the loaded histories of several repositories
// by date, each in its own order (git.workspaceHistoryMerge).
func (c *Client) MergeWorkspaceHistories(ctx context.Context, histories []WorkspaceHistory) (WorkspaceHistoryMerge, error) {
	for i := range histories {
		histories[i].Commits = nonNil(histories[i].Commits)
		for j := range histories[i].Commits {
			histories[i].Commits[j].ParentHashes = nonNil(histories[i].Commits[j].ParentHashes)
		}
	}
	request := struct {
		Repositories []WorkspaceHistory `json:"repositories"`
	}{nonNil(histories)}
	var merged WorkspaceHistoryMerge
	if err := c.Execute(ctx, "git.workspaceHistoryMerge", request, &merged); err != nil {
		return WorkspaceHistoryMerge{}, err
	}
	return merged, nil
}

// SelectWorkspaceRepository asks Core which repository a view acts on, given the discovery
// list and the ID the view picked before, empty when it has not picked one.
func (c *Client) SelectWorkspaceRepository(ctx context.Context, repositories []WorkspaceRepository, selected string) (WorkspaceRepositorySelection, error) {
	request := struct {
		Repositories []WorkspaceRepository `json:"repositories"`
		Selected     string                `json:"selected,omitempty"`
	}{nonNil(repositories), selected}
	var response struct {
		Active   *string  `json:"active"`
		FellBack bool     `json:"fellBack"`
		Others   []string `json:"others"`
	}
	if err := c.Execute(ctx, "git.workspaceRepositorySelection", request, &response); err != nil {
		return WorkspaceRepositorySelection{}, err
	}
	selection := WorkspaceRepositorySelection{FellBack: response.FellBack, Others: response.Others}
	if response.Active != nil {
		selection.Active = *response.Active
	}
	return selection, nil
}

// WorkspaceRepositoryChanges is a discovery entry with the changes git.status read for it.
type WorkspaceRepositoryChanges struct {
	WorkspaceRepository
	Changes []GitChange `json:"changes"`
}

// StagingOperation is what a checkbox of the Commit tool window writes.
type StagingOperation string

const (
	StageChanges   StagingOperation = "stage"
	UnstageChanges StagingOperation = "unstage"
)

// StagingPlan is the operation one checkbox applies to one repository.
type StagingPlan struct {
	Operation StagingOperation `json:"operation"`
	// Paths are repository-relative, both sides of a rename, in change order.
	Paths []string `json:"paths"`
}

// ParentReference says whether the listed ancestor that records a nested repository as a
// submodule moved its recorded commit.
type ParentReference string

const (
	// ParentReferenceMoved is a gitlink the ancestor lists with a new commit.
	ParentReferenceMoved ParentReference = "moved"
	// ParentReferenceUnchanged is a gitlink the ancestor lists with only content changes: a
	// commit here still has to be recorded in the parent.
	ParentReferenceUnchanged ParentReference = "unchanged"
)

// WorkspaceChangeGroup is one repository with changes in the Commit tool window.
type WorkspaceChangeGroup struct {
	ID   string                  `json:"id"`
	Name string                  `json:"name"`
	Role WorkspaceRepositoryRole `json:"role"`
	// FileCount counts each file below a summarized untracked directory.
	FileCount   int `json:"fileCount"`
	StagedCount int `json:"stagedCount"`
	// AllStaged reports that every change that can toggle is staged in full.
	AllStaged bool `json:"allStaged"`
	// Toggleable reports that some change can be staged or unstaged.
	Toggleable bool `json:"toggleable"`
	// Staging is what the group's checkbox writes, nil when it writes nothing.
	Staging *StagingPlan `json:"staging,omitempty"`
	// ParentReference is empty when no listed ancestor records the repository as a submodule.
	ParentReference ParentReference `json:"parentReference,omitempty"`
}

// RepositoryStaging is the paths one repository stages or unstages.
type RepositoryStaging struct {
	ID    string   `json:"id"`
	Paths []string `json:"paths"`
}

// WorkspaceStageAll is what the workspace line's checkbox writes: one operation for every
// repository with something to write.
type WorkspaceStageAll struct {
	Operation    StagingOperation    `json:"operation"`
	Repositories []RepositoryStaging `json:"repositories"`
}

// WorkspaceChangeGroups is the Commit tool window of a workspace with several repositories:
// one line for all changes and a group per repository that has changes, in discovery order.
type WorkspaceChangeGroups struct {
	Groups      []WorkspaceChangeGroup `json:"groups"`
	FileCount   int                    `json:"fileCount"`
	StagedCount int                    `json:"stagedCount"`
	AllStaged   bool                   `json:"allStaged"`
	// StageAll is nil when the workspace line writes nothing.
	StageAll *WorkspaceStageAll `json:"stageAll,omitempty"`
}

// GroupWorkspaceChanges asks Core to group the changes of every repository and plan what
// each checkbox writes. It reads nothing from disk.
func (c *Client) GroupWorkspaceChanges(ctx context.Context, repositories []WorkspaceRepositoryChanges) (WorkspaceChangeGroups, error) {
	request := make([]WorkspaceRepositoryChanges, len(repositories))
	for i, repository := range repositories {
		repository.Changes = nonNil(repository.Changes)
		request[i] = repository
	}
	var groups WorkspaceChangeGroups
	err := c.Execute(ctx, "git.workspaceChangeGroups", struct {
		Repositories []WorkspaceRepositoryChanges `json:"repositories"`
	}{request}, &groups)
	return groups, err
}

// WorkspaceStatusOutcome reports whether one repository's status read succeeded.
type WorkspaceStatusOutcome struct {
	Root    string `json:"root"`
	Success bool   `json:"success"`
}

// WorkspaceStatusSource identifies which snapshot Core selects for a repository root.
type WorkspaceStatusSource string

const (
	// WorkspaceStatusCurrent publishes the status read from the current refresh.
	WorkspaceStatusCurrent WorkspaceStatusSource = "current"
	// WorkspaceStatusPrevious retains the previously confirmed status snapshot.
	WorkspaceStatusPrevious WorkspaceStatusSource = "previous"
	// WorkspaceStatusMissing marks a failed root that has no prior confirmed snapshot.
	WorkspaceStatusMissing WorkspaceStatusSource = "missing"
)

// WorkspaceStatusEntry is Core's snapshot publication decision for one root.
type WorkspaceStatusEntry struct {
	Root   string                `json:"root"`
	Source WorkspaceStatusSource `json:"source"`
}

// WorkspaceStatusMergePlan is Core's ordered publication plan from git.workspaceStatusMerge.
type WorkspaceStatusMergePlan struct {
	Entries        []WorkspaceStatusEntry `json:"entries"`
	ConfirmedRoots []string               `json:"confirmedRoots"`
	FailedRoots    []string               `json:"failedRoots"`
}

// MergeWorkspaceStatuses asks Core how to publish fresh, retained, and unavailable nested
// repository snapshots without treating failures as clean trees or resurrecting removed roots.
func (c *Client) MergeWorkspaceStatuses(ctx context.Context, roots, previousRoots []string, outcomes []WorkspaceStatusOutcome) (WorkspaceStatusMergePlan, error) {
	var plan WorkspaceStatusMergePlan
	err := c.Execute(ctx, "git.workspaceStatusMerge", struct {
		Roots         []string                 `json:"roots"`
		PreviousRoots []string                 `json:"previousRoots"`
		Outcomes      []WorkspaceStatusOutcome `json:"outcomes"`
	}{
		Roots:         nonNil(roots),
		PreviousRoots: nonNil(previousRoots),
		Outcomes:      nonNil(outcomes),
	}, &plan)
	if err != nil {
		return WorkspaceStatusMergePlan{}, err
	}
	plan.Entries = nonNil(plan.Entries)
	plan.ConfirmedRoots = nonNil(plan.ConfirmedRoots)
	plan.FailedRoots = nonNil(plan.FailedRoots)
	return plan, nil
}

// WorkspaceRepositoriesResult is Core's bounded repository discovery response.
type WorkspaceRepositoriesResult struct {
	Repositories   []WorkspaceRepository `json:"repositories"`
	Truncated      bool                  `json:"truncated"`
	MaxDirectories int                   `json:"maxDirectories"`
	MaxDepth       int                   `json:"maxDepth"`
}

// DiscoverWorkspaceRepositories returns Core's ordered repository roots and scan bounds.
// Core owns discovery, nested checkout validation and exclusions. This reads the
// filesystem and must run away from the window thread.
func (c *Client) DiscoverWorkspaceRepositories(ctx context.Context, root string) (WorkspaceRepositoriesResult, error) {
	var response WorkspaceRepositoriesResult
	err := c.Execute(ctx, "workspace.repositories", struct {
		Root string `json:"root"`
	}{Root: root}, &response)
	return response, err
}

// WorkspaceNode is a file or a directory of a project, as the kernel lists it.
type WorkspaceNode struct {
	// Path is relative to the project root with "/" separators.
	Path string `json:"path"`
	// Name is the last element of Path.
	Name        string `json:"name"`
	IsDirectory bool   `json:"isDirectory"`
	// Children is nil when the kernel did not look inside the directory, and empty when it
	// knows the directory shows nothing.
	Children []WorkspaceNode `json:"children,omitempty"`
	// Leaf says the kernel sent an empty list of children: a directory that shows nothing.
	Leaf bool `json:"-"`
	// Hidden says this entry is metadata-hidden and returned only because IncludeHidden was set.
	Hidden bool `json:"hidden,omitempty"`
	// AutoExcluded says this directory is automatically excluded from workspace indexing
	// (plugin-declared generated folder, .worktree/.worktrees, or a nested linked worktree).
	AutoExcluded bool `json:"autoExcluded,omitempty"`
	// NestedWorktree says this directory is a linked Git worktree inside its own repository.
	NestedWorktree bool `json:"nestedWorktree,omitempty"`
}

// DirectoryListing is the visible children of one directory, directories first and then by
// name, in the kernel's order.
type DirectoryListing struct {
	Linked bool `json:"linked"`
	// Path is relative to the project root; empty for the root.
	Path            string          `json:"path"`
	Children        []WorkspaceNode `json:"children"`
	NestedWorktrees []string        `json:"nestedWorktrees,omitempty"`
}

// DirectoryListingOptions controls which hidden and excluded entries ListDirectories returns.
type DirectoryListingOptions struct {
	// IncludeHidden includes metadata-hidden entries (.git, .lithe, .DS_Store, plugin VCS metadata).
	IncludeHidden bool
	// IncludeExcluded includes excluded, auto-excluded, and nested-worktree directories.
	IncludeExcluded bool
}

// directoryListingRequest is the payload of workspace.listDirectories.
type directoryListingRequest struct {
	DeferEmptyCheck bool     `json:"deferEmptyCheck"`
	Root            string   `json:"root"`
	Paths           []string `json:"paths"`
	IncludeHidden   bool     `json:"includeHidden,omitempty"`
	IncludeExcluded *bool    `json:"includeExcluded,omitempty"`
}

// rawWorkspaceNode tells a directory the kernel left unlisted, whose children it omits,
// from one it knows is empty, whose children it sends as an empty list.
type rawWorkspaceNode struct {
	Path           string              `json:"path"`
	Name           string              `json:"name"`
	IsDirectory    bool                `json:"isDirectory"`
	Children       *[]rawWorkspaceNode `json:"children"`
	Hidden         bool                `json:"hidden"`
	AutoExcluded   bool                `json:"autoExcluded"`
	NestedWorktree bool                `json:"nestedWorktree"`
}

// ListDirectories returns the visible children of each directory in paths, relative to
// root and with "" for the root itself, with default tree options (excluded folders shown,
// metadata-hidden entries omitted).
//
// ListDirectories reads the file system and blocks; call it from a background goroutine.
func (c *Client) ListDirectories(ctx context.Context, root string, paths []string) ([]DirectoryListing, error) {
	return c.ListDirectoriesWithOptions(ctx, root, paths, DirectoryListingOptions{IncludeExcluded: true})
}

// ListDirectoriesWithOptions returns the children of each directory in paths according to opts.
//
// ListDirectoriesWithOptions reads the file system and blocks; call it from a background goroutine.
func (c *Client) ListDirectoriesWithOptions(ctx context.Context, root string, paths []string, opts DirectoryListingOptions) ([]DirectoryListing, error) {
	var response struct {
		Directories []struct {
			Path            string             `json:"path"`
			Linked          bool               `json:"linked"`
			Children        []rawWorkspaceNode `json:"children"`
			NestedWorktrees []string           `json:"nestedWorktrees"`
		} `json:"directories"`
	}
	includeExcluded := opts.IncludeExcluded
	req := directoryListingRequest{
		Root:            root,
		Paths:           paths,
		DeferEmptyCheck: true,
		IncludeHidden:   opts.IncludeHidden,
		IncludeExcluded: &includeExcluded,
	}
	if err := c.Execute(ctx, "workspace.listDirectories", req, &response); err != nil {
		return nil, err
	}
	listings := make([]DirectoryListing, 0, len(response.Directories))
	for _, d := range response.Directories {
		children := make([]WorkspaceNode, 0, len(d.Children))
		for _, child := range d.Children {
			children = append(children, WorkspaceNode{
				Path:           child.Path,
				Name:           child.Name,
				IsDirectory:    child.IsDirectory,
				Leaf:           child.IsDirectory && child.Children != nil && len(*child.Children) == 0,
				Hidden:         child.Hidden,
				AutoExcluded:   child.AutoExcluded,
				NestedWorktree: child.NestedWorktree,
			})
		}
		var nestedWorktrees []string
		if len(d.NestedWorktrees) > 0 {
			nestedWorktrees = d.NestedWorktrees
		}
		listings = append(listings, DirectoryListing{
			Path:            d.Path,
			Linked:          d.Linked,
			Children:        children,
			NestedWorktrees: nestedWorktrees,
		})
	}
	return listings, nil
}

// WorkspaceSearchRequest is the shared Core search query and its visibility options.
// Paths in the response are workspace-relative with forward slashes.
type WorkspaceSearchRequest struct {
	Root              string            `json:"root"`
	Query             string            `json:"query"`
	CaseSensitive     bool              `json:"caseSensitive,omitempty"`
	WholeWords        bool              `json:"wholeWords,omitempty"`
	RegularExpression bool              `json:"regularExpression,omitempty"`
	FileMask          string            `json:"fileMask,omitempty"`
	ScopeExpression   string            `json:"scopeExpression,omitempty"`
	ScopePaths        []string          `json:"scopePaths,omitempty"`
	IncludeIgnored    bool              `json:"includeIgnored,omitempty"`
	IncludeGenerated  bool              `json:"includeGenerated,omitempty"`
	FollowSymlinks    bool              `json:"followSymlinks,omitempty"`
	CountPaths        []string          `json:"countPaths,omitempty"`
	CountOnly         bool              `json:"countOnly,omitempty"`
	MaxFileBytes      uint64            `json:"maxFileBytes,omitempty"`
	TextOverrides     map[string]string `json:"textOverrides,omitempty"`
	PageSize          int               `json:"pageSize,omitempty"`
	Cursor            *string           `json:"cursor,omitempty"`
	ProjectPage       bool              `json:"projectPage,omitempty"`
	MaxResults        int               `json:"maxResults"`
	// MaxFileResults caps the file-name matches within MaxResults; nil leaves them
	// capped only by MaxResults and zero asks for content matches alone.
	MaxFileResults *int `json:"maxFileResults,omitempty"`
	// IncludeContentRanges asks for the untrimmed line and the match ranges of each
	// content match (WorkspaceSearchMatch.SourceLine and ContentMatchRanges).
	IncludeContentRanges bool `json:"includeContentRanges,omitempty"`
}

// WorkspaceSearchMatch is a file name or a content line returned by Core.
type WorkspaceSearchMatch struct {
	Kind            string            `json:"kind"`
	Path            string            `json:"path"`
	Line            *int              `json:"line"`
	Preview         string            `json:"preview"`
	SymbolName      *string           `json:"symbolName,omitempty"`
	NameMatchRanges []SearchNameRange `json:"nameMatchRanges,omitempty"`
	// MatchingDegree is Core's rank of a name match, higher first.
	MatchingDegree *int `json:"matchingDegree,omitempty"`
	// SourceLine and ContentMatchRanges are the untrimmed line of a content match and
	// its matches in UTF-16 units, returned when the request sets IncludeContentRanges.
	SourceLine         *string           `json:"sourceLine,omitempty"`
	ContentMatchRanges []SearchNameRange `json:"contentMatchRanges,omitempty"`
	// PreviewRanges, returned with SourceLine, are the matches in Preview, which is then the
	// line as a result row shows it: without its indentation, cut in front of a far match.
	PreviewRanges []SearchNameRange `json:"previewRanges,omitempty"`
}

type WorkspaceSearchPage struct {
	Matches    []WorkspaceSearchMatch `json:"matches"`
	NextCursor *string                `json:"nextCursor"`
}

// WorkspaceSearchCounts contains complete totals, independent of the loaded page.
type WorkspaceSearchCounts struct {
	Files           int            `json:"files"`
	Lines           int            `json:"lines"`
	Occurrences     int            `json:"occurrences"`
	FileOccurrences map[string]int `json:"fileOccurrences"`
}

func (c *Client) CountWorkspaceSearch(ctx context.Context, request WorkspaceSearchRequest) (WorkspaceSearchCounts, error) {
	request.CountOnly = true
	request.Cursor = nil
	var counts WorkspaceSearchCounts
	err := c.Execute(ctx, "workspace.search", request, &counts)
	return counts, err
}

type SearchPreferences struct {
	MaxFileBytes            uint64 `json:"maxFileBytes"`
	ReplacementMaxFileBytes uint64 `json:"replacementMaxFileBytes"`
	MaximumFileBytes        uint64 `json:"maximumFileBytes"`
}

type StoredSearchPreferences struct {
	MaxFileBytes            *uint64 `json:"maxFileBytes,omitempty"`
	ReplacementMaxFileBytes *uint64 `json:"replacementMaxFileBytes,omitempty"`
}

func (c *Client) ResolveSearchPreferences(ctx context.Context, maxFileBytes, replacementMaxFileBytes *uint64) (SearchPreferences, error) {
	var result SearchPreferences
	err := c.Execute(ctx, "workspace.searchPreferences", struct {
		MaxFileBytes            *uint64 `json:"maxFileBytes,omitempty"`
		ReplacementMaxFileBytes *uint64 `json:"replacementMaxFileBytes,omitempty"`
	}{maxFileBytes, replacementMaxFileBytes}, &result)
	return result, err
}

// SearchNameRange locates one Core-selected highlight in UTF-16 code units.
type SearchNameRange struct {
	Start  int `json:"start"`
	Length int `json:"length"`
}

// EverywhereSearchRequest selects the bounded sources and continuation cursor
// of a Core Search Everywhere request. The cursor is opaque and is valid only
// for the same root, query, options and context.
type EverywhereSearchRequest struct {
	Root                      string                   `json:"root"`
	Query                     string                   `json:"query"`
	PageSize                  int                      `json:"pageSize"`
	Cursor                    *string                  `json:"cursor,omitempty"`
	ResultKinds               []string                 `json:"resultKinds"`
	IncludeGeneratedFileNames bool                     `json:"includeGeneratedFileNames"`
	Context                   *EverywhereSearchContext `json:"context,omitempty"`
	// The text options apply to content matches, as in Find in Files.
	CaseSensitive        bool              `json:"caseSensitive,omitempty"`
	WholeWords           bool              `json:"wholeWords,omitempty"`
	RegularExpression    bool              `json:"regularExpression,omitempty"`
	IncludeContentRanges bool              `json:"includeContentRanges,omitempty"`
	MaxFileBytes         uint64            `json:"maxFileBytes,omitempty"`
	TextOverrides        map[string]string `json:"textOverrides,omitempty"`
	ScopePaths           []string          `json:"scopePaths,omitempty"`
	IncludeIgnored       bool              `json:"includeIgnored,omitempty"`
	IncludeGenerated     bool              `json:"includeGenerated,omitempty"`
	FollowSymlinks       bool              `json:"followSymlinks,omitempty"`
}

type EverywhereSearchContext struct {
	OpenPaths   []string `json:"openPaths,omitempty"`
	RecentPaths []string `json:"recentPaths,omitempty"`
}

type EverywhereSearchPage struct {
	Matches    []WorkspaceSearchMatch `json:"matches"`
	NextCursor *string                `json:"nextCursor"`
}

// SearchEverywherePage asks Core to rank and page workspace matches without
// transferring the complete workspace inventory to the window.
func (c *Client) SearchEverywherePage(ctx context.Context, request EverywhereSearchRequest) (EverywhereSearchPage, error) {
	var page EverywhereSearchPage
	err := c.Execute(ctx, "workspace.searchEverywhere", request, &page)
	return page, err
}

// SearchWorkspace asks Core to match a bounded result set; it performs disk I/O
// and must run away from the window thread.
func (c *Client) SearchWorkspace(ctx context.Context, request WorkspaceSearchRequest) ([]WorkspaceSearchMatch, error) {
	var response struct {
		Matches []WorkspaceSearchMatch `json:"matches"`
	}
	if err := c.Execute(ctx, "workspace.search", request, &response); err != nil {
		return nil, err
	}
	return response.Matches, nil
}

func (c *Client) SearchWorkspacePage(ctx context.Context, request WorkspaceSearchRequest) (WorkspaceSearchPage, error) {
	request.ProjectPage = true
	var response WorkspaceSearchPage
	err := c.Execute(ctx, "workspace.search", request, &response)
	return response, err
}

// WorkspaceSearchIndexWarmRequest asks Core to build or reuse the workspace
// trigram search index (workspace.searchIndex.warm) for Root and its visibility options.
type WorkspaceSearchIndexWarmRequest struct {
	Root                 string   `json:"root"`
	WorkspaceRoots       []string `json:"workspaceRoots,omitempty"`
	HiddenDirectoryNames []string `json:"hiddenDirectoryNames,omitempty"`
	HiddenFilePatterns   []string `json:"hiddenFilePatterns,omitempty"`
	MaxFileBytes         uint64   `json:"maxFileBytes,omitempty"`
	IncludeIgnored       bool     `json:"includeIgnored,omitempty"`
}

// WorkspaceSearchIndexStatus is what workspace.searchIndex.warm returns:
// the counts of indexed files and trigram postings held in Core's cache.
type WorkspaceSearchIndexStatus struct {
	FileCount    int  `json:"fileCount"`
	SymbolCount  int  `json:"symbolCount"`
	PostingCount int  `json:"postingCount"`
	Rebuilt      bool `json:"rebuilt"`
}

// WarmWorkspaceSearch builds or reuses Core's trigram search index for request.Root
// so interactive Find in Files and Search Everywhere queries reuse warmed postings
// instead of scanning every file from the names inventory.
func (c *Client) WarmWorkspaceSearch(ctx context.Context, request WorkspaceSearchIndexWarmRequest) (WorkspaceSearchIndexStatus, error) {
	var status WorkspaceSearchIndexStatus
	if err := c.Execute(ctx, "workspace.searchIndex.warm", request, &status); err != nil {
		return WorkspaceSearchIndexStatus{}, err
	}
	return status, nil
}

// InvalidateWorkspaceSearch discards Core's cached filesystem inventory, so the
// next search observes file additions and edits even when native events were lost.
func (c *Client) InvalidateWorkspaceSearch(ctx context.Context, root string) error {
	return c.Execute(ctx, "workspace.searchIndex.invalidate", struct {
		Root string `json:"root"`
	}{root}, nil)
}

// FilterWorkspaceChanges applies Core's workspace visibility rules to native
// watcher paths before deciding whether an incremental update is worthwhile.
func (c *Client) FilterWorkspaceChanges(ctx context.Context, paths []string) ([]string, error) {
	var filtered []string
	if err := c.Execute(ctx, "workspace.filterChanges", paths, &filtered); err != nil {
		return nil, err
	}
	return filtered, nil
}

// UpdateWorkspaceSearch applies native file events to Core's cached index.
// Paths are relative to root and are interpreted by Core.
func (c *Client) UpdateWorkspaceSearch(ctx context.Context, root string, paths []string) error {
	return c.Execute(ctx, "workspace.searchIndex.update", struct {
		Root  string   `json:"root"`
		Paths []string `json:"paths"`
	}{root, paths}, nil)
}
