package core

import "context"

// The remote configuration of a repository: Core validates every name and URL before Git runs,
// and only GitTestRemote touches the network. Git's own refusals, such as a name in use, come
// back as the operation's error. Each call starts git and blocks; call it from a background
// goroutine.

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

// GitSetRemoteURLs makes urls the fetch URLs and pushURLs the push URLs of the remote name,
// in order; no push URL makes pushes go to urls again. Core refuses a remote whose URLs are
// configured outside the repository's own configuration file.
func (c *Client) GitSetRemoteURLs(ctx context.Context, root, name string, urls, pushURLs []string) error {
	return c.gitWrite(ctx, gitWriteRequest{Root: root, Operation: "setRemoteUrls", Remote: name, URLs: urls, PushURLs: pushURLs})
}

// GitRemoteTest is how a remote URL answered a connection test.
type GitRemoteTest struct {
	Reachable bool `json:"reachable"`
	// Branches is how many branches a reachable URL has.
	Branches *int `json:"branches"`
	// AuthenticationFailed reports that the URL refused the credentials.
	AuthenticationFailed bool `json:"authenticationFailed"`
	// Message is Git's reason when the URL could not be reached.
	Message *string `json:"message"`
}

// GitTestRemote asks url, resolved from root, for its branches the way a fetch reaches it,
// so a context made by WithGitAuthentication asks for credentials. A URL that cannot be
// reached is an answer, not an error. It reaches the network; call it from a background
// goroutine.
func (c *Client) GitTestRemote(ctx context.Context, root, url string) (GitRemoteTest, error) {
	var out GitRemoteTest
	err := c.Execute(ctx, "git.testRemote", struct {
		Root string `json:"root"`
		URL  string `json:"url"`
	}{root, url}, &out)
	return out, err
}
