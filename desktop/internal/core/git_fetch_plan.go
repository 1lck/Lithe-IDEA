package core

import "context"

// GitFetchPlan is Core's validated fetch options and exact Git argument vector
// returned by git.fetchPlan. Commands is populated only when a repository root
// was supplied, listing each enabled remote's exact command vector.
type GitFetchPlan struct {
	Options   GitFetchOptions `json:"options"`
	Arguments []string        `json:"arguments"`
	Commands  [][]string      `json:"commands,omitempty"`
}

type gitFetchPlanRequest struct {
	Options GitFetchOptions `json:"options"`
	Root    *string         `json:"root,omitempty"`
}

type gitFetchPlanWireResponse struct {
	Options   *GitFetchOptions `json:"options"`
	Arguments []*string        `json:"arguments"`
	Commands  [][]*string      `json:"commands"`
}

// GitFetchPlan validates options through Core (git.fetchPlan) and returns the
// exact argument vector Core will pass to git fetch. When root is non-empty,
// Core also inspects repository remotes and skipFetchAll configuration and
// populates Commands with one argument vector per enabled remote.
//
// Because supplying root inspects repository configuration, git.fetchPlan is
// intentionally not listed in payloadOnlyCommands.
func (c *Client) GitFetchPlan(ctx context.Context, options GitFetchOptions, root string) (GitFetchPlan, error) {
	req := gitFetchPlanRequest{Options: options}
	if root != "" {
		req.Root = &root
	}
	var raw gitFetchPlanWireResponse
	if err := c.Execute(ctx, "git.fetchPlan", req, &raw); err != nil {
		return GitFetchPlan{}, err
	}
	return validateGitFetchPlanResponse(raw, root != "")
}

func validateGitFetchPlanResponse(raw gitFetchPlanWireResponse, withRoot bool) (GitFetchPlan, error) {
	if raw.Options == nil {
		return GitFetchPlan{}, newParseError("git.fetchPlan", "fetch plan omitted options", "")
	}
	if len(raw.Arguments) == 0 {
		return GitFetchPlan{}, newParseError("git.fetchPlan", "fetch plan returned no arguments", "")
	}
	args := make([]string, len(raw.Arguments))
	for i, arg := range raw.Arguments {
		if arg == nil || *arg == "" {
			return GitFetchPlan{}, newParseError("git.fetchPlan", "fetch plan returned an empty argument", "")
		}
		args[i] = *arg
	}
	var cmds [][]string
	if withRoot {
		if len(raw.Commands) == 0 {
			return GitFetchPlan{}, newParseError("git.fetchPlan", "fetch plan for repository returned no remote commands", "")
		}
		cmds = make([][]string, len(raw.Commands))
		for i, rawCmd := range raw.Commands {
			if len(rawCmd) == 0 {
				return GitFetchPlan{}, newParseError("git.fetchPlan", "fetch plan returned an empty remote command", "")
			}
			cmd := make([]string, len(rawCmd))
			for j, part := range rawCmd {
				if part == nil || *part == "" {
					return GitFetchPlan{}, newParseError("git.fetchPlan", "fetch plan returned an empty remote command argument", "")
				}
				cmd[j] = *part
			}
			cmds[i] = cmd
		}
	} else if raw.Commands != nil {
		return GitFetchPlan{}, newParseError("git.fetchPlan", "fetch plan without repository root unexpectedly returned commands", "")
	}
	return GitFetchPlan{
		Options:   *raw.Options,
		Arguments: args,
		Commands:  cmds,
	}, nil
}
