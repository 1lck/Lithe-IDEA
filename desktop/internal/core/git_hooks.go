package core

import "context"

// GitHooksSource names where the effective Git hooks directory configuration originated.
type GitHooksSource string

const (
	GitHooksSourceDefault          GitHooksSource = "default"
	GitHooksSourceRepositoryConfig GitHooksSource = "repositoryConfig"
	GitHooksSourceGlobalConfig     GitHooksSource = "globalConfig"
	GitHooksSourceSystemConfig     GitHooksSource = "systemConfig"
	GitHooksSourceWorktreeConfig   GitHooksSource = "worktreeConfig"
	GitHooksSourceUnknown          GitHooksSource = "unknown"
)

// GitHookStatus describes the observed execution state of one hook file.
type GitHookStatus string

const (
	GitHookStatusActive               GitHookStatus = "active"
	GitHookStatusDisabledByPermission GitHookStatus = "disabledByPermission"
	GitHookStatusDisabledBySuffix     GitHookStatus = "disabledBySuffix"
	GitHookStatusSample               GitHookStatus = "sample"
)

// GitHook is one hook file discovered in a repository's effective hooks directory.
type GitHook struct {
	Name       string        `json:"name"`
	Path       string        `json:"path"`
	Status     GitHookStatus `json:"status"`
	Executable bool          `json:"executable"`
	Enabled    bool          `json:"enabled"`
	Toggleable bool          `json:"toggleable"`
	Standard   bool          `json:"standard"`
	SizeBytes  uint64        `json:"sizeBytes"`
}

// GitHooksSnapshot is the repository's effective hooks directory, provenance, and hook entries.
type GitHooksSnapshot struct {
	Directory       string         `json:"directory"`
	DirectoryExists bool           `json:"directoryExists"`
	Source          GitHooksSource `json:"source"`
	ConfiguredPath  string         `json:"configuredPath"`
	Editable        bool           `json:"editable"`
	ReadOnlyReason  string         `json:"readOnlyReason"`
	Hooks           []GitHook      `json:"hooks"`
}

// GitHooks reads the effective hooks directory and discovered hooks of root.
//
// GitHooks starts git and blocks; call it from a background goroutine.
func (c *Client) GitHooks(ctx context.Context, root string) (GitHooksSnapshot, error) {
	var snapshot GitHooksSnapshot
	if err := c.Execute(ctx, "git.hooks", struct {
		Root string `json:"root"`
	}{Root: root}, &snapshot); err != nil {
		return GitHooksSnapshot{}, err
	}
	snapshot.Hooks = nonNil(snapshot.Hooks)
	return snapshot, nil
}

// GitSetHookEnabled enables or disables one hook in root's default hooks directory.
//
// GitSetHookEnabled starts git and blocks; call it from a background goroutine.
func (c *Client) GitSetHookEnabled(ctx context.Context, root, name string, enabled bool) (GitHook, error) {
	var hook GitHook
	if err := c.Execute(ctx, "git.setHookEnabled", struct {
		Root    string `json:"root"`
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}{Root: root, Name: name, Enabled: enabled}, &hook); err != nil {
		return GitHook{}, err
	}
	return hook, nil
}
