package core

import "context"

// GitTrackedBranch is where one local branch pulls from and pushes to.
type GitTrackedBranch struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
	// State is tracking, gone, remoteMissing, local or none.
	State string `json:"state"`
	// UpstreamRemote and UpstreamBranch are the configured branch.<name>.remote and merge.
	UpstreamRemote string `json:"upstreamRemote"`
	UpstreamBranch string `json:"upstreamBranch"`
	// Preserve the exact source ref that Git resolved. Short names can collide.
	UpstreamSourceRef string `json:"upstreamSourceRef"`
	// UpstreamRef is the full local destination of the source ref,
	// even before Fetch restores a missing tracking ref.
	UpstreamRef string `json:"upstreamRef"`
	// Upstream is the display name, such as origin/main.
	Upstream string `json:"upstream"`
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	// PushRemote is the configured branch.<name>.pushRemote.
	PushRemote string `json:"pushRemote"`
	// EffectivePushRemote is the remote a plain push uses, chosen by PushSource: branch,
	// default, upstream or fallback. Both are empty without remotes.
	EffectivePushRemote string `json:"effectivePushRemote"`
	PushSource          string `json:"pushSource"`
	// Candidates are remotes with a tracking branch of the upstream's (or the branch's) name.
	Candidates []string `json:"candidates"`
}

// GitTrackingOverview is every local branch's tracking of one repository.
type GitTrackingOverview struct {
	Remotes []string `json:"remotes"`
	// PushDefault is remote.pushDefault, empty when unset.
	PushDefault string             `json:"pushDefault"`
	Branches    []GitTrackedBranch `json:"branches"`
}

// GitTrackingOverview reads where every local branch of the repository at root pulls from
// and pushes to.
//
// GitTrackingOverview starts git and blocks; call it from a background goroutine.
func (c *Client) GitTrackingOverview(ctx context.Context, root string) (GitTrackingOverview, error) {
	var overview GitTrackingOverview
	err := c.Execute(ctx, "git.trackingOverview", gitRootRequest{Root: root}, &overview)
	return overview, err
}

// GitSetPushRemote sets branch.<branch>.pushRemote to remote, or removes it when remote is empty.
//
// GitSetPushRemote starts git and blocks; call it from a background goroutine.
func (c *Client) GitSetPushRemote(ctx context.Context, root, branch, remote string) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "setPushRemote", Name: branch, Remote: remote})
}

// GitSetPushDefault sets remote.pushDefault to remote, or removes it when remote is empty.
//
// GitSetPushDefault starts git and blocks; call it from a background goroutine.
func (c *Client) GitSetPushDefault(ctx context.Context, root, remote string) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "setPushDefault", Remote: remote})
}
