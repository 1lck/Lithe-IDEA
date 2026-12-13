package core

import "context"

// The remote configuration of a repository: Core validates every name and URL before Git runs
// and never touches the network. Git's own refusals, such as a name in use, come back as the
// operation's error. Each call starts git and blocks; call it from a background goroutine.

// GitAddRemote adds the remote name with url to the repository at root.
func (c *Client) GitAddRemote(ctx context.Context, root, name, url string) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "addRemote", Name: name, URL: url})
}

// GitRenameRemote renames the remote from to name, with its remote-tracking branches.
func (c *Client) GitRenameRemote(ctx context.Context, root, from, name string) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "renameRemote", Remote: from, Name: name})
}

// GitSetRemoteURL changes the fetch URL of the remote name.
func (c *Client) GitSetRemoteURL(ctx context.Context, root, name, url string) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "setRemoteUrl", Remote: name, URL: url})
}

// GitRemoveRemote removes the remote name and its remote-tracking branches.
func (c *Client) GitRemoveRemote(ctx context.Context, root, name string) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "removeRemote", Remote: name})
}
