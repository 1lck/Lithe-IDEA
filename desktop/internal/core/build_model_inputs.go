package core

import (
	"context"
	"encoding/json"
	"slices"
)

const (
	// BuildModelInputStateReady reports a complete loaded producer model.
	BuildModelInputStateReady = "ready"
	// BuildModelInputStateLoading reports a producer model load currently in flight.
	BuildModelInputStateLoading = "loading"
	// BuildModelInputStateStale reports an unloaded, outdated, pending-option, or truncated producer model.
	BuildModelInputStateStale = "stale"
	// BuildModelInputStateFailed reports a producer model that failed, stopped, or was left untrusted.
	BuildModelInputStateFailed = "failed"

	// BuildModelInputSlotAvailable marks an enabled sharing producer (possibly with zero instances).
	BuildModelInputSlotAvailable = "available"
	// BuildModelInputSlotUnavailable marks a missing, disabled, non-public, or mismatched producer.
	BuildModelInputSlotUnavailable = "unavailable"

	// MaxBuildModelInputRevision is the largest snapshot revision accepted by Core (2^53 - 1).
	MaxBuildModelInputRevision uint64 = 9_007_199_254_740_991
)

// BuildModelInputSlot identifies an optional read-only producer declared by a consumer build system.
type BuildModelInputSlot struct {
	PluginID      string `json:"pluginID"`
	BuildSystemID string `json:"buildSystemID"`
}

// BuildModelInputSource carries one enabled producer plugin's manifest and current instances.
type BuildModelInputSource struct {
	Manifest  json.RawMessage           `json:"manifest"`
	Instances []BuildModelInputInstance `json:"instances"`
}

// BuildModelInputInstance reports one producer instance's state and optional loaded model/options.
type BuildModelInputInstance struct {
	BuildSystemID string                     `json:"buildSystemID"`
	Root          string                     `json:"root"`
	State         string                     `json:"state"`
	Model         json.RawMessage            `json:"model,omitempty"`
	Options       map[string]json.RawMessage `json:"options,omitempty"`
}

// BuildResolveModelInputsRequest is the request payload of build.resolveModelInputs.
type BuildResolveModelInputsRequest struct {
	Revision uint64                  `json:"revision"`
	Sources  []BuildModelInputSource `json:"sources"`
}

// BuildModelInputsSnapshot is the decoded view of a Core-resolved modelInputs snapshot.
type BuildModelInputsSnapshot struct {
	Version  uint64                        `json:"version"`
	Revision uint64                        `json:"revision"`
	Inputs   []BuildModelInputSlotSnapshot `json:"inputs"`
}

// BuildModelInputSlotSnapshot is one producer slot inside a resolved modelInputs snapshot.
type BuildModelInputSlotSnapshot struct {
	PluginID      string                            `json:"pluginID"`
	BuildSystemID string                            `json:"buildSystemID"`
	State         string                            `json:"state"`
	Instances     []BuildModelInputInstanceSnapshot `json:"instances"`
}

// BuildModelInputInstanceSnapshot is one producer instance inside a resolved modelInputs snapshot.
type BuildModelInputInstanceSnapshot struct {
	Root                     string                      `json:"root"`
	State                    string                      `json:"state"`
	Model                    *BuildModelInputPublicModel `json:"model,omitempty"`
	ConfigurationFingerprint string                      `json:"configurationFingerprint,omitempty"`
	Options                  map[string]json.RawMessage  `json:"options,omitempty"`
}

// BuildModelInputPublicModel contains only the public normalized facts Core shares between plugins.
type BuildModelInputPublicModel struct {
	Projects     []BuildProject    `json:"projects"`
	Targets      []BuildTarget     `json:"targets"`
	ContentRoots []json.RawMessage `json:"contentRoots"`
}

type buildModelInputsOutcome struct {
	Status      string                `json:"status"`
	Error       *MarketplaceRejection `json:"error"`
	ModelInputs json.RawMessage       `json:"modelInputs"`
}

func (o buildModelInputsOutcome) failure(command string) error {
	return (buildOutcome{Status: o.Status, Error: o.Error}).failure(command)
}

// DecodeBuildModelInputsSnapshot decodes a resolved modelInputs JSON document for typed inspection.
// Callers forwarding snapshots to Core plan requests must still pass the raw JSON returned by
// ResolveBuildModelInputs unchanged.
func DecodeBuildModelInputsSnapshot(raw json.RawMessage) (BuildModelInputsSnapshot, error) {
	var snapshot BuildModelInputsSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return BuildModelInputsSnapshot{}, err
	}
	return snapshot, nil
}

// MarshalBuildModelForInput encodes a loaded BuildModel into the wire shape expected by
// build.resolveModelInputs. Nil slices and maps are normalized to empty JSON arrays/objects so
// Core's strict PublicModel deserializer accepts them, while optionExcludePrefixes and truncated
// are preserved so Core derives the matching configuration fingerprint and stale state.
func MarshalBuildModelForInput(model BuildModel) (json.RawMessage, error) {
	projects := make([]BuildProject, len(model.Projects))
	for i, p := range model.Projects {
		if p.Properties == nil {
			p.Properties = map[string]string{}
		}
		projects[i] = p
	}
	targets := make([]BuildTarget, len(model.Targets))
	for i, t := range model.Targets {
		if t.Tags == nil {
			t.Tags = []string{}
		}
		if t.Properties == nil {
			t.Properties = map[string]string{}
		}
		targets[i] = t
	}
	contentRoots := make([]json.RawMessage, len(model.ContentRoots))
	for i, root := range model.ContentRoots {
		contentRoots[i] = slices.Clone(root)
	}
	optionValues := make(map[string][]string, len(model.OptionValues))
	for key, values := range model.OptionValues {
		if values == nil {
			optionValues[key] = []string{}
		} else {
			optionValues[key] = slices.Clone(values)
		}
	}
	wire := struct {
		Projects              []BuildProject      `json:"projects"`
		Targets               []BuildTarget       `json:"targets"`
		ContentRoots          []json.RawMessage   `json:"contentRoots"`
		OptionValues          map[string][]string `json:"optionValues"`
		OptionExcludePrefixes map[string]string   `json:"optionExcludePrefixes,omitempty"`
		Truncated             bool                `json:"truncated,omitempty"`
	}{
		Projects:              projects,
		Targets:               targets,
		ContentRoots:          contentRoots,
		OptionValues:          optionValues,
		OptionExcludePrefixes: model.OptionExcludePrefixes,
		Truncated:             model.Truncated,
	}
	return json.Marshal(wire)
}

// ResolveBuildModelInputs asks Core to validate enabled producer manifests and project their
// public read-only model facts for one consumer build system. The returned raw JSON snapshot
// must be passed unchanged as ModelInputs on consumer plan and decode requests.
func (c *Client) ResolveBuildModelInputs(ctx context.Context, manifest json.RawMessage, buildSystemID string, request BuildResolveModelInputsRequest) (json.RawMessage, error) {
	const command = "build.resolveModelInputs"
	sources := make([]BuildModelInputSource, len(request.Sources))
	for i, source := range request.Sources {
		instances := make([]BuildModelInputInstance, len(source.Instances))
		copy(instances, source.Instances)
		sources[i] = BuildModelInputSource{
			Manifest:  source.Manifest,
			Instances: instances,
		}
	}
	normalized := BuildResolveModelInputsRequest{
		Revision: request.Revision,
		Sources:  sources,
	}
	var result buildModelInputsOutcome
	if err := c.Execute(ctx, command, struct {
		Manifest      json.RawMessage                `json:"manifest"`
		BuildSystemID string                         `json:"buildSystemID"`
		Request       BuildResolveModelInputsRequest `json:"request"`
	}{manifest, buildSystemID, normalized}, &result); err != nil {
		return nil, err
	}
	if err := result.failure(command); err != nil {
		return nil, err
	}
	if len(result.ModelInputs) == 0 || string(result.ModelInputs) == "null" {
		return nil, newParseError(command, "build.resolveModelInputs returned no snapshot", "")
	}
	return slices.Clone(result.ModelInputs), nil
}
