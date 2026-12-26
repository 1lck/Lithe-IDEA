package core

import (
	"context"
	"encoding/json"
	"strings"
)

// BuildSyncFingerprintRequest asks Core to hash the files a build model depends
// on (detection markers, static model file, declared sync.watch files, and
// resolved options) and list every workspace-relative path to watch for changes.
type BuildSyncFingerprintRequest struct {
	WorkspaceRoot string                     `json:"workspaceRoot"`
	Root          string                     `json:"root"`
	Projects      []string                   `json:"projects,omitempty"`
	Options       map[string]json.RawMessage `json:"options,omitempty"`
}

// BuildSyncFingerprint is Core's answer to build.syncFingerprint. Watch lists
// every input path, present or not, so hosts notice file creation as well as
// edits and deletion.
type BuildSyncFingerprint struct {
	Fingerprint string   `json:"fingerprint"`
	Watch       []string `json:"watch"`
}

// BuildSyncFingerprint hashes the build model's dependency files and returns
// the watch list for an instance (build.syncFingerprint).
func (c *Client) BuildSyncFingerprint(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildSyncFingerprintRequest) (BuildSyncFingerprint, error) {
	const command = "build.syncFingerprint"
	var result buildOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage             `json:"manifest"`
		BuildSystemID string                      `json:"buildSystemID"`
		Request       BuildSyncFingerprintRequest `json:"request"`
	}{manifest, buildSystemID, request}, &result); err != nil {
		return BuildSyncFingerprint{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildSyncFingerprint{}, err
	}
	if result.Sync == nil {
		return BuildSyncFingerprint{}, newParseError(command, "build sync fingerprint returned no sync payload", "")
	}
	if strings.TrimSpace(result.Sync.Fingerprint) == "" {
		return BuildSyncFingerprint{}, newParseError(command, "build sync fingerprint returned an empty fingerprint", "")
	}
	if result.Sync.Watch == nil {
		return BuildSyncFingerprint{}, newParseError(command, "build sync fingerprint returned no watch list", "")
	}
	return *result.Sync, nil
}
