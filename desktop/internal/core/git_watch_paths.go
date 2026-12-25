package core

import (
	"context"
	"fmt"
)

// GitMetadataEffectsContext tells Core which Git administrative directories a checkout's metadata
// watches observe.
type GitMetadataEffectsContext struct {
	GitDirectory       string `json:"gitDirectory"`
	GitCommonDirectory string `json:"gitCommonDirectory,omitempty"`
}

// The administrative directories an observed metadata path can lie below.
const (
	GitMetadataBaseGitDirectory       = "gitDirectory"
	GitMetadataBaseGitCommonDirectory = "gitCommonDirectory"
)

// The watched entries an observed metadata path can name below one administrative directory.
const (
	GitMetadataEntryDirect      = "direct"
	GitMetadataEntryInfoExclude = "infoExclude"
)

// GitMetadataBaseMatch is one administrative directory an observed metadata path lies below, and the
// watched entry it names there.
type GitMetadataBaseMatch struct {
	Base  string `json:"base"`
	Entry string `json:"entry"`
}

// GitMetadataPathEffects is Core's reading of one observed Git metadata path: whether it can change
// the checkout's repositories or Git's ignore evaluation, and which watched entries it names.
type GitMetadataPathEffects struct {
	AffectsRepositories bool                   `json:"affectsRepositories"`
	AffectsIgnoreRules  bool                   `json:"affectsIgnoreRules"`
	Matches             []GitMetadataBaseMatch `json:"matches"`
}

// GitWorkspacePath is Core's reading of one watched workspace path: the cleaned `/`-separated path
// and what a change to it can change.
type GitWorkspacePath struct {
	Path   string `json:"path"`
	Effect string `json:"effect"`
}

// What a watched workspace path can change.
const (
	GitWorkspacePathRoot          = "root"
	GitWorkspacePathIgnoreRule    = "ignoreRule"
	GitWorkspacePathGitStructural = "gitStructural"
	GitWorkspacePathGitChurn      = "gitChurn"
	GitWorkspacePathRepository    = "repository"
	GitWorkspacePathOther         = "other"
)

// maxWatchPaths is the most paths one git.classifyMetadataEffects or git.classifyWorkspacePaths
// call takes.
const maxWatchPaths = 1024

// MaxWatchRepositories is the most repositories one git.classifyWorkspacePaths call takes.
// A caller with more repositories must not ask a call Core must refuse.
const MaxWatchRepositories = 1024

// GitClassifyMetadataEffects reports what each observed Git metadata path can change, in order.
// platform is the path syntax of the workspace that was observed ("posix" or "windows"). It reads no
// file; a failure means the caller must conservatively rescan.
func (c *Client) GitClassifyMetadataEffects(ctx context.Context, metadata GitMetadataEffectsContext, paths []string, platform string) ([]GitMetadataPathEffects, error) {
	effects := make([]GitMetadataPathEffects, 0, len(paths))
	for start := 0; start < len(paths); start += maxWatchPaths {
		end := min(start+maxWatchPaths, len(paths))
		var response struct {
			Paths []GitMetadataPathEffects `json:"paths"`
		}
		payload := struct {
			Context  GitMetadataEffectsContext `json:"context"`
			Paths    []string                  `json:"paths"`
			Platform string                    `json:"platform"`
		}{metadata, paths[start:end], platform}
		if err := c.Execute(ctx, "git.classifyMetadataEffects", payload, &response); err != nil {
			return nil, err
		}
		if len(response.Paths) != end-start {
			return nil, newParseError("git.classifyMetadataEffects", "Core answered a different number of watched paths", "")
		}
		effects = append(effects, response.Paths...)
	}
	return effects, nil
}

// GitClassifyWorkspacePaths reports what each watched workspace path can change, in order, given the
// identifiers of the repositories Core discovered in the workspace. platform is the path syntax of
// the workspace that was observed ("posix" or "windows"). It reads no file; a failure means the
// caller must conservatively rescan.
func (c *Client) GitClassifyWorkspacePaths(ctx context.Context, platform string, paths, repositories []string) ([]GitWorkspacePath, error) {
	if len(repositories) > MaxWatchRepositories {
		return nil, fmt.Errorf("git.classifyWorkspacePaths takes at most %d repositories, got %d", MaxWatchRepositories, len(repositories))
	}
	classified := make([]GitWorkspacePath, 0, len(paths))
	for start := 0; start < len(paths); start += maxWatchPaths {
		end := min(start+maxWatchPaths, len(paths))
		var response struct {
			Paths []GitWorkspacePath `json:"paths"`
		}
		payload := struct {
			Paths        []string `json:"paths"`
			Repositories []string `json:"repositories"`
			Platform     string   `json:"platform"`
		}{paths[start:end], nonNil(repositories), platform}
		if err := c.Execute(ctx, "git.classifyWorkspacePaths", payload, &response); err != nil {
			return nil, err
		}
		if len(response.Paths) != end-start {
			return nil, newParseError("git.classifyWorkspacePaths", "Core answered a different number of watched paths", "")
		}
		classified = append(classified, response.Paths...)
	}
	return classified, nil
}
