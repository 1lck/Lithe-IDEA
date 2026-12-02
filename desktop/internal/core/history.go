package core

import "context"

// Local history: Core stores versioned snapshots of workspace files under a
// host-chosen storage root and decides, per editing event, which snapshots are
// taken (Lithe-core-rust rust/contracts/rust-core-api.md, history.*).

// HistoryEntry is one stored snapshot of a file.
type HistoryEntry struct {
	ID           string `json:"id"`
	Timestamp    int64  `json:"timestamp"`
	RelativePath string `json:"relativePath"`
	Reason       string `json:"reason"`
	ContentPath  string `json:"contentPath"`
	ByteCount    int    `json:"byteCount"`
	Label        string `json:"label,omitempty"`
	// OperationID groups the snapshots one history.snapshotBatch recorded.
	OperationID string `json:"operationId,omitempty"`
}

// HistorySnapshotPlan is one snapshot an event records: whose text (Source is
// beforeChange, afterChange or editorBuffer) under which reason.
type HistorySnapshotPlan struct {
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// PlanHistoryEvent asks which snapshots an editing event records (history.planEvent).
func (c *Client) PlanHistoryEvent(ctx context.Context, event string) ([]HistorySnapshotPlan, error) {
	var response struct {
		Snapshots []HistorySnapshotPlan `json:"snapshots"`
	}
	err := c.Execute(ctx, "history.planEvent", struct {
		Event string `json:"event"`
	}{event}, &response)
	return response.Snapshots, err
}

// HistoryIgnoreRules are the user's rules for files whose changes local history does not
// record. PathPatterns are globs in the hidden-path syntax; a "!**/name/" or "!name" entry turns
// one of Core's built-in folders off. PathRegexes are case-insensitive regular expressions
// matched anywhere in the project-relative path; an invalid one never matches.
type HistoryIgnoreRules struct {
	PathPatterns []string `json:"pathPatterns,omitempty"`
	PathRegexes  []string `json:"pathRegexes,omitempty"`
}

// HistoryPolicy is the user's local history settings a record follows: what is not recorded
// and how many bytes one project's history may take, zero keeping Core's default. Core keeps a
// configured limit within its own bounds.
type HistoryPolicy struct {
	IgnoreRules       HistoryIgnoreRules
	StorageLimitBytes uint64
}

// storageLimit is the limit as Core reads it: absent for its default.
func (p HistoryPolicy) storageLimit() *uint64 {
	if p.StorageLimitBytes == 0 {
		return nil
	}
	limit := p.StorageLimitBytes
	return &limit
}

// RecordHistory stores one snapshot (history.record) under policy. Core skips a file that is
// hidden, ignored, unchanged since its last snapshot or too large; it then returns nil.
func (c *Client) RecordHistory(ctx context.Context, workspaceRoot, storageRoot, path, reason, content string, policy HistoryPolicy) (*HistoryEntry, error) {
	var entry *HistoryEntry
	err := c.Execute(ctx, "history.record", struct {
		WorkspaceRoot     string             `json:"workspaceRoot"`
		StorageRoot       string             `json:"storageRoot"`
		Path              string             `json:"path"`
		Reason            string             `json:"reason"`
		Content           string             `json:"content"`
		IgnoreRules       HistoryIgnoreRules `json:"ignoreRules"`
		StorageLimitBytes *uint64            `json:"storageLimitBytes,omitempty"`
	}{workspaceRoot, storageRoot, path, reason, content, policy.IgnoreRules, policy.storageLimit()}, &entry)
	return entry, err
}

// HistoryIgnoreMatch is the rule that keeps a path out of local history. Kind is "hidden" (the
// path is hidden from the project tree), "pattern" (Pattern is the wildcard rule as written,
// built-in or the user's) or "regex" (Index is the rule's position in PathRegexes).
type HistoryIgnoreMatch struct {
	Kind    string `json:"kind"`
	Pattern string `json:"pattern,omitempty"`
	Index   int    `json:"index,omitempty"`
}

// HistoryRegexError is a regular expression rule Core cannot compile, by its position in
// PathRegexes, and the compiler's reason.
type HistoryRegexError struct {
	Index   int    `json:"index"`
	Message string `json:"message"`
}

// HistoryIgnorePreview is Core's reading of ignore rules (history.ignorePreview): the rules it
// cannot compile, its built-in wildcard rules, the rule a sample path matches (nil when the
// path is recorded or none was given), and whether Git ignores the path, which local history
// does not follow (nil without a path, a project or a repository).
type HistoryIgnorePreview struct {
	RegexErrors           []HistoryRegexError `json:"regexErrors"`
	BuiltInIgnorePatterns []string            `json:"builtInIgnorePatterns"`
	Matched               *HistoryIgnoreMatch `json:"matched"`
	GitIgnored            *bool               `json:"gitIgnored"`
}

// PreviewHistoryIgnore checks rules and, when path is not empty, which of them keeps the
// project-relative path out of local history; with workspaceRoot it also asks Git about the
// path. A path that is absolute or leaves the project is an invalid request.
func (c *Client) PreviewHistoryIgnore(ctx context.Context, rules HistoryIgnoreRules, workspaceRoot, path string) (HistoryIgnorePreview, error) {
	var preview HistoryIgnorePreview
	err := c.Execute(ctx, "history.ignorePreview", struct {
		Path          string             `json:"path,omitempty"`
		IgnoreRules   HistoryIgnoreRules `json:"ignoreRules"`
		WorkspaceRoot string             `json:"workspaceRoot,omitempty"`
	}{path, rules, workspaceRoot}, &preview)
	return preview, err
}

// HistoryUsage is the disk space one project's history takes, in allocated bytes, and the
// limit Core keeps it under.
type HistoryUsage struct {
	UsedBytes  uint64 `json:"usedBytes"`
	LimitBytes uint64 `json:"limitBytes"`
}

// LocalHistoryUsage measures the history under storageRoot (history.usage) and reports the
// limit Core applies for limitBytes, zero being its default.
func (c *Client) LocalHistoryUsage(ctx context.Context, storageRoot string, limitBytes uint64) (HistoryUsage, error) {
	var usage HistoryUsage
	err := c.Execute(ctx, "history.usage", struct {
		StorageRoot       string  `json:"storageRoot"`
		StorageLimitBytes *uint64 `json:"storageLimitBytes,omitempty"`
	}{storageRoot, HistoryPolicy{StorageLimitBytes: limitBytes}.storageLimit()}, &usage)
	return usage, err
}

// ClearHistory deletes every snapshot under storageRoot (history.clear); the folder stays.
func (c *Client) ClearHistory(ctx context.Context, storageRoot string) error {
	return c.Execute(ctx, "history.clear", struct {
		StorageRoot string `json:"storageRoot"`
	}{storageRoot}, nil)
}

// HistoryEntries lists one file's snapshots, newest first (history.entries).
func (c *Client) HistoryEntries(ctx context.Context, workspaceRoot, storageRoot, path string) ([]HistoryEntry, error) {
	var response struct {
		Entries []HistoryEntry `json:"entries"`
	}
	err := c.Execute(ctx, "history.entries", struct {
		WorkspaceRoot string `json:"workspaceRoot"`
		StorageRoot   string `json:"storageRoot"`
		Path          string `json:"path,omitempty"`
	}{workspaceRoot, storageRoot, path}, &response)
	return response.Entries, err
}

// HistoryContent reads one snapshot's text (history.content).
func (c *Client) HistoryContent(ctx context.Context, storageRoot, contentPath string) (string, error) {
	var response struct {
		Text string `json:"text"`
	}
	err := c.Execute(ctx, "history.content", struct {
		StorageRoot string `json:"storageRoot"`
		ContentPath string `json:"contentPath"`
	}{storageRoot, contentPath}, &response)
	return response.Text, err
}

// RenameHistory sets or, with an empty label, clears a snapshot's label (history.rename).
func (c *Client) RenameHistory(ctx context.Context, storageRoot, path, id, label string) error {
	var labelValue *string
	if label != "" {
		labelValue = &label
	}
	return c.Execute(ctx, "history.rename", struct {
		StorageRoot string  `json:"storageRoot"`
		Path        string  `json:"path"`
		ID          string  `json:"id"`
		Label       *string `json:"label"`
	}{storageRoot, path, id, labelValue}, nil)
}

// DeleteHistory deletes one snapshot (history.delete).
func (c *Client) DeleteHistory(ctx context.Context, storageRoot, path, id string) error {
	return c.Execute(ctx, "history.delete", struct {
		StorageRoot string `json:"storageRoot"`
		Path        string `json:"path"`
		ID          string `json:"id"`
	}{storageRoot, path, id}, nil)
}

// HistorySnapshotVcs names the Git operation whose changed files a batch snapshots.
// Target is the revision the operation moves the working tree to, empty for none;
// MergeBase compares from the merge base of HEAD and Target, as an update does;
// WorkingChanges also adds the files with uncommitted changes.
type HistorySnapshotVcs struct {
	RepositoryRoot string `json:"repositoryRoot"`
	Target         string `json:"target,omitempty"`
	MergeBase      bool   `json:"mergeBase,omitempty"`
	WorkingChanges bool   `json:"workingChanges,omitempty"`
}

// HistorySnapshotBatch is what one batch recorded: the snapshots under OperationID, and
// whether more files were affected than one batch records.
type HistorySnapshotBatch struct {
	OperationID string         `json:"operationId"`
	Entries     []HistoryEntry `json:"entries"`
	Truncated   bool           `json:"truncated"`
}

// SnapshotHistoryBatch snapshots, as one batch, the project-relative paths (directories
// contribute their files) and the files vcs reports, before an operation that may overwrite
// or remove them (history.snapshotBatch). reason is beforeDelete or one of the beforeVcs*
// reasons. Files that already match their latest snapshot are not stored again.
func (c *Client) SnapshotHistoryBatch(ctx context.Context, workspaceRoot, storageRoot, reason string, paths []string, vcs *HistorySnapshotVcs, policy HistoryPolicy) (HistorySnapshotBatch, error) {
	var batch HistorySnapshotBatch
	if paths == nil {
		paths = []string{}
	}
	err := c.Execute(ctx, "history.snapshotBatch", struct {
		WorkspaceRoot     string              `json:"workspaceRoot"`
		StorageRoot       string              `json:"storageRoot"`
		Reason            string              `json:"reason"`
		Paths             []string            `json:"paths"`
		Vcs               *HistorySnapshotVcs `json:"vcs,omitempty"`
		IgnoreRules       HistoryIgnoreRules  `json:"ignoreRules"`
		StorageLimitBytes *uint64             `json:"storageLimitBytes,omitempty"`
	}{workspaceRoot, storageRoot, reason, paths, vcs, policy.IgnoreRules, policy.storageLimit()}, &batch)
	return batch, err
}

// HistoryDirectoryEntry is a snapshot listed under a directory, with whether its file still
// exists.
type HistoryDirectoryEntry struct {
	HistoryEntry
	Exists bool `json:"exists"`
}

// HistoryDirectoryEvent is one change in a directory's history: a batch's snapshots
// together (Batch, ID is the operation ID) or a single snapshot (ID is its ID). Entries are
// in path order.
type HistoryDirectoryEvent struct {
	ID        string                  `json:"id"`
	Timestamp int64                   `json:"timestamp"`
	Reason    string                  `json:"reason"`
	Batch     bool                    `json:"batch"`
	Entries   []HistoryDirectoryEntry `json:"entries"`
}

// HistoryDirectoryEvents is a directory's history, newest first, the files under it that
// have snapshots but no longer exist, and whether older events were left out.
type HistoryDirectoryEvents struct {
	Events       []HistoryDirectoryEvent `json:"events"`
	DeletedPaths []string                `json:"deletedPaths"`
	Truncated    bool                    `json:"truncated"`
}

// DirectoryHistoryEvents lists the history under the project-relative directory, empty for
// the whole project, as change events (history.directoryEvents); deletedOnly keeps only
// snapshots of files that no longer exist.
func (c *Client) DirectoryHistoryEvents(ctx context.Context, workspaceRoot, storageRoot, directory string, deletedOnly bool) (HistoryDirectoryEvents, error) {
	var events HistoryDirectoryEvents
	err := c.Execute(ctx, "history.directoryEvents", struct {
		WorkspaceRoot string `json:"workspaceRoot"`
		StorageRoot   string `json:"storageRoot"`
		Directory     string `json:"directory,omitempty"`
		DeletedOnly   bool   `json:"deletedOnly,omitempty"`
	}{workspaceRoot, storageRoot, directory, deletedOnly}, &events)
	return events, err
}

// RelocateHistory moves retained history after a rename or move (history.relocate).
func (c *Client) RelocateHistory(ctx context.Context, storageRoot, source, destination string) error {
	return c.Execute(ctx, "history.relocate", struct {
		StorageRoot     string `json:"storageRoot"`
		SourcePath      string `json:"sourcePath"`
		DestinationPath string `json:"destinationPath"`
	}{storageRoot, source, destination}, nil)
}
