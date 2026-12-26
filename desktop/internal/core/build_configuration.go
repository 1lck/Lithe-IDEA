package core

import (
	"context"
	"encoding/json"
)

const (
	// BuildConfigurationFormat names the litheBuildConfiguration snapshot payload.
	BuildConfigurationFormat = "litheBuildConfiguration"
	// BuildConfigurationEditFormat names the litheConfigurationEdit receipt payload.
	BuildConfigurationEditFormat = "litheConfigurationEdit"
	// BuildConfigurationVersion is the supported version for both configuration payloads.
	BuildConfigurationVersion uint32 = 0

	// BuildConfigurationScopeInstallation is a read-only installation-level native source.
	BuildConfigurationScopeInstallation = "installation"
	// BuildConfigurationScopeUser is a user-level native source.
	BuildConfigurationScopeUser = "user"
	// BuildConfigurationScopeWorkspace is a workspace-level native source.
	BuildConfigurationScopeWorkspace = "workspace"

	// BuildConfigurationFieldText is a single-line non-sensitive string field.
	BuildConfigurationFieldText = "text"
	// BuildConfigurationFieldFile is a file path field.
	BuildConfigurationFieldFile = "file"
	// BuildConfigurationFieldDirectory is a directory path field.
	BuildConfigurationFieldDirectory = "directory"
	// BuildConfigurationFieldBoolean is a boolean field.
	BuildConfigurationFieldBoolean = "boolean"
	// BuildConfigurationFieldStringList is a bounded list of single-line strings.
	BuildConfigurationFieldStringList = "stringList"

	// BuildConfigurationRevisionMissing marks a native configuration source that does not exist yet.
	BuildConfigurationRevisionMissing = "missing"
)

// BuildConfigurationSnapshot is Core's validated projection of a build provider's
// non-sensitive native configuration sources and fields.
type BuildConfigurationSnapshot struct {
	Format  string                     `json:"format"`
	Version uint32                     `json:"version"`
	Sources []BuildConfigurationSource `json:"sources"`
}

// BuildConfigurationSource is one native configuration source addressed by opaque ID.
type BuildConfigurationSource struct {
	ID       string                    `json:"id"`
	Scope    string                    `json:"scope"`
	URI      string                    `json:"uri"`
	Revision string                    `json:"revision"`
	Writable bool                      `json:"writable"`
	Fields   []BuildConfigurationField `json:"fields"`
}

// BuildConfigurationField holds a native override value (JSON null when unset) and its
// distinct effective value as reported by the owning build engine.
type BuildConfigurationField struct {
	ID              string          `json:"id"`
	Kind            string          `json:"kind"`
	Value           json.RawMessage `json:"value"`
	EffectiveValue  json.RawMessage `json:"effectiveValue"`
	EffectiveSource string          `json:"effectiveSource"`
}

// BuildConfigurationEdits binds user-confirmed field overrides to a source ID and revision.
type BuildConfigurationEdits struct {
	SourceID string                     `json:"sourceID"`
	Revision string                     `json:"revision"`
	Values   map[string]json.RawMessage `json:"values"`
}

// BuildConfigurationEditPlanRequest flattens BuildPlanRequest alongside the snapshot and
// confirmed edits, matching Core's serde(flatten) contract for build.configurationEditPlan.
type BuildConfigurationEditPlanRequest struct {
	BuildPlanRequest
	Snapshot BuildConfigurationSnapshot `json:"snapshot"`
	Edits    BuildConfigurationEdits    `json:"edits"`
}

// BuildConfigurationDecodeEditRequest validates a provider's edit receipt against the same
// snapshot and confirmed edits used to plan the edit.
type BuildConfigurationDecodeEditRequest struct {
	Snapshot BuildConfigurationSnapshot `json:"snapshot"`
	Edits    BuildConfigurationEdits    `json:"edits"`
	Result   json.RawMessage            `json:"result"`
}

// BuildConfigurationEdit is Core's validated edit receipt returned by build.decodeConfigurationEdit.
type BuildConfigurationEdit struct {
	SourceID string `json:"sourceID"`
	Revision string `json:"revision"`
	Changed  bool   `json:"changed"`
}

type buildConfigurationOutcome struct {
	Status        string                      `json:"status"`
	Error         *MarketplaceRejection       `json:"error"`
	Configuration *BuildConfigurationSnapshot `json:"configuration"`
	Edit          *BuildConfigurationEdit     `json:"edit"`
}

func (o buildConfigurationOutcome) failure(command string) error {
	return (buildOutcome{Status: o.Status, Error: o.Error}).failure(command)
}

// PlanBuildConfiguration asks Core to plan a lithe/build/configuration provider request.
func (c *Client) PlanBuildConfiguration(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildPlanRequest) (BuildPlan, error) {
	const command = "build.configurationPlan"
	var result buildOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage  `json:"manifest"`
		BuildSystemID string           `json:"buildSystemID"`
		Request       BuildPlanRequest `json:"request"`
	}{manifest, buildSystemID, request}, &result); err != nil {
		return BuildPlan{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildPlan{}, err
	}
	if result.Plan == nil {
		return BuildPlan{}, newParseError(command, "build configuration plan returned no plan", "")
	}
	return *result.Plan, nil
}

// DecodeBuildConfiguration asks Core to validate a provider's litheBuildConfiguration snapshot.
func (c *Client) DecodeBuildConfiguration(ctx context.Context, manifest json.RawMessage, buildSystemID string, rawResult json.RawMessage) (BuildConfigurationSnapshot, error) {
	const command = "build.decodeConfiguration"
	var result buildConfigurationOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage `json:"manifest"`
		BuildSystemID string          `json:"buildSystemID"`
		Request       struct {
			Result json.RawMessage `json:"result"`
		} `json:"request"`
	}{
		Manifest:      manifest,
		BuildSystemID: buildSystemID,
		Request: struct {
			Result json.RawMessage `json:"result"`
		}{Result: rawResult},
	}, &result); err != nil {
		return BuildConfigurationSnapshot{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildConfigurationSnapshot{}, err
	}
	if result.Configuration == nil {
		return BuildConfigurationSnapshot{}, newParseError(command, "build configuration decode returned no snapshot", "")
	}
	return *result.Configuration, nil
}

// PlanBuildConfigurationEdit asks Core to plan a lithe/build/editConfiguration provider request.
func (c *Client) PlanBuildConfigurationEdit(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildConfigurationEditPlanRequest) (BuildPlan, error) {
	const command = "build.configurationEditPlan"
	var result buildOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage                   `json:"manifest"`
		BuildSystemID string                            `json:"buildSystemID"`
		Request       BuildConfigurationEditPlanRequest `json:"request"`
	}{manifest, buildSystemID, request}, &result); err != nil {
		return BuildPlan{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildPlan{}, err
	}
	if result.Plan == nil {
		return BuildPlan{}, newParseError(command, "build configuration edit plan returned no plan", "")
	}
	return *result.Plan, nil
}

// DecodeBuildConfigurationEdit asks Core to validate a provider's litheConfigurationEdit receipt.
func (c *Client) DecodeBuildConfigurationEdit(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildConfigurationDecodeEditRequest) (BuildConfigurationEdit, error) {
	const command = "build.decodeConfigurationEdit"
	var result buildConfigurationOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage                     `json:"manifest"`
		BuildSystemID string                              `json:"buildSystemID"`
		Request       BuildConfigurationDecodeEditRequest `json:"request"`
	}{manifest, buildSystemID, request}, &result); err != nil {
		return BuildConfigurationEdit{}, err
	}
	if err := result.failure(command); err != nil {
		return BuildConfigurationEdit{}, err
	}
	if result.Edit == nil {
		return BuildConfigurationEdit{}, newParseError(command, "build configuration edit decode returned no receipt", "")
	}
	return *result.Edit, nil
}
