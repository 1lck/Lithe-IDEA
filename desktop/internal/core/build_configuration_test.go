package core

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestBuildConfigurationPlanAndTrust(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	manifest := readBuildFixture(t, "build-provider-configuration.plugin.json")

	plan, err := client.PlanBuildConfiguration(ctx, manifest, "gradle", BuildPlanRequest{
		Root:               ".",
		WorkspaceRoot:      root,
		Options:            map[string]json.RawMessage{"offline": json.RawMessage("true")},
		ProjectCodeAllowed: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Provider == nil || plan.Provider.Method != "lithe/build/configuration" || len(plan.Arguments) != 0 {
		t.Fatalf("plan = %+v, want provider lithe/build/configuration", plan)
	}

	var rejection *MarketplaceRejection
	_, err = client.PlanBuildConfiguration(ctx, manifest, "gradle", BuildPlanRequest{
		Root:               ".",
		WorkspaceRoot:      root,
		ProjectCodeAllowed: false,
	})
	if !errors.As(err, &rejection) || rejection.Code != BuildUntrustedWorkspace {
		t.Fatalf("untrusted plan err = %v, want %s", err, BuildUntrustedWorkspace)
	}

	if _, err = client.PlanBuildConfiguration(ctx, manifest, "gradle", BuildPlanRequest{
		Root:               ".",
		WorkspaceRoot:      root,
		OutputFile:         filepath.Join(root, "out.json"),
		ProjectCodeAllowed: true,
	}); !errors.As(err, &rejection) {
		t.Fatalf("outputFile plan err = %v, want rejection", err)
	}

	if _, err = client.PlanBuildConfiguration(ctx, manifest, "gradle", BuildPlanRequest{
		Root:               ".",
		WorkspaceRoot:      root,
		Project:            &BuildSelection{Name: "app", Path: "."},
		ProjectCodeAllowed: true,
	}); !errors.As(err, &rejection) {
		t.Fatalf("project plan err = %v, want rejection", err)
	}

	withoutConfig := readBuildFixture(t, "build-provider-execution.plugin.json")
	if _, err = client.PlanBuildConfiguration(ctx, withoutConfig, "gradle", BuildPlanRequest{
		Root:               ".",
		WorkspaceRoot:      root,
		ProjectCodeAllowed: true,
	}); !errors.As(err, &rejection) {
		t.Fatalf("manifest without configuration err = %v, want rejection", err)
	}
}

func TestBuildConfigurationDecodeAndValidation(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	manifest := readBuildFixture(t, "build-provider-configuration.plugin.json")
	fixture := readBuildFixture(t, "build-configuration.json")

	snapshot, err := client.DecodeBuildConfiguration(ctx, manifest, "gradle", fixture)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Format != BuildConfigurationFormat || snapshot.Version != BuildConfigurationVersion || len(snapshot.Sources) != 1 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	source := snapshot.Sources[0]
	if source.ID != "user" || source.Scope != BuildConfigurationScopeUser || !source.Writable || len(source.Fields) != 2 {
		t.Fatalf("source = %+v", source)
	}
	if string(source.Fields[0].Value) != "null" || source.Fields[0].Kind != BuildConfigurationFieldDirectory {
		t.Fatalf("field[0] = %+v", source.Fields[0])
	}

	invalidCases := []struct {
		name string
		body string
	}{
		{
			name: "sensitiveField",
			body: `{"format":"litheBuildConfiguration","version":0,"sources":[{"id":"user","scope":"user","uri":"file:///fixture/settings.xml","revision":"missing","writable":true,"fields":[{"id":"repoPassword","kind":"text","value":null,"effectiveValue":null,"effectiveSource":"default"}]}]}`,
		},
		{
			name: "writableInstallation",
			body: `{"format":"litheBuildConfiguration","version":0,"sources":[{"id":"inst","scope":"installation","uri":"file:///fixture/inst.xml","revision":"missing","writable":true,"fields":[]}]}`,
		},
		{
			name: "writableDuplicateURI",
			body: `{"format":"litheBuildConfiguration","version":0,"sources":[{"id":"a","scope":"user","uri":"file:///fixture/dup.xml","revision":"missing","writable":true,"fields":[]},{"id":"b","scope":"workspace","uri":"file:///fixture/dup.xml","revision":"missing","writable":false,"fields":[]}]}`,
		},
		{
			name: "invalidRevision",
			body: `{"format":"litheBuildConfiguration","version":0,"sources":[{"id":"user","scope":"user","uri":"file:///fixture/settings.xml","revision":"sha256:short","writable":true,"fields":[]}]}`,
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			var rejection *MarketplaceRejection
			if _, err := client.DecodeBuildConfiguration(ctx, manifest, "gradle", json.RawMessage(tc.body)); !errors.As(err, &rejection) {
				t.Fatalf("DecodeBuildConfiguration(%s) err = %v, want rejection", tc.name, err)
			}
		})
	}
}

func TestBuildConfigurationEditPlanAndDecodeReceipt(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	outputFile := filepath.Join(stateDir, "outputs", "config-1.tmp")
	manifest := readBuildFixture(t, "build-provider-configuration.plugin.json")
	fixture := readBuildFixture(t, "build-configuration.json")

	snapshot, err := client.DecodeBuildConfiguration(ctx, manifest, "gradle", fixture)
	if err != nil {
		t.Fatal(err)
	}
	edits := BuildConfigurationEdits{
		SourceID: "user",
		Revision: snapshot.Sources[0].Revision,
		Values: map[string]json.RawMessage{
			"localRepository": json.RawMessage(`"/custom/repo"`),
		},
	}

	plan, err := client.PlanBuildConfigurationEdit(ctx, manifest, "gradle", BuildConfigurationEditPlanRequest{
		BuildPlanRequest: BuildPlanRequest{
			Root:                    ".",
			WorkspaceRoot:           root,
			WorkspaceStateDirectory: stateDir,
			OutputFile:              outputFile,
			ProjectCodeAllowed:      true,
		},
		Snapshot: snapshot,
		Edits:    edits,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Provider == nil || plan.Provider.Method != "lithe/build/editConfiguration" {
		t.Fatalf("edit plan = %+v, want lithe/build/editConfiguration", plan)
	}

	var rejection *MarketplaceRejection
	if _, err = client.PlanBuildConfigurationEdit(ctx, manifest, "gradle", BuildConfigurationEditPlanRequest{
		BuildPlanRequest: BuildPlanRequest{
			Root:                    ".",
			WorkspaceRoot:           root,
			WorkspaceStateDirectory: stateDir,
			OutputFile:              filepath.Join(root, "outside.tmp"),
			ProjectCodeAllowed:      true,
		},
		Snapshot: snapshot,
		Edits:    edits,
	}); !errors.As(err, &rejection) {
		t.Fatalf("outside outputFile err = %v, want rejection", err)
	}

	if _, err = client.PlanBuildConfigurationEdit(ctx, manifest, "gradle", BuildConfigurationEditPlanRequest{
		BuildPlanRequest: BuildPlanRequest{
			Root:               ".",
			WorkspaceRoot:      root,
			OutputFile:         outputFile,
			ProjectCodeAllowed: true,
		},
		Snapshot: snapshot,
		Edits:    edits,
	}); !errors.As(err, &rejection) {
		t.Fatalf("missing stateDir err = %v, want rejection", err)
	}

	const newRev = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	receipt, err := client.DecodeBuildConfigurationEdit(ctx, manifest, "gradle", BuildConfigurationDecodeEditRequest{
		Snapshot: snapshot,
		Edits:    edits,
		Result:   json.RawMessage(`{"format":"litheConfigurationEdit","version":0,"sourceID":"user","revision":"` + newRev + `","changed":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.SourceID != "user" || receipt.Revision != newRev || !receipt.Changed {
		t.Fatalf("receipt = %+v", receipt)
	}

	unchanged, err := client.DecodeBuildConfigurationEdit(ctx, manifest, "gradle", BuildConfigurationDecodeEditRequest{
		Snapshot: snapshot,
		Edits:    edits,
		Result:   json.RawMessage(`{"format":"litheConfigurationEdit","version":0,"sourceID":"user","revision":"` + snapshot.Sources[0].Revision + `","changed":false}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Changed || unchanged.Revision != snapshot.Sources[0].Revision {
		t.Fatalf("unchanged receipt = %+v", unchanged)
	}

	badReceipts := []struct {
		name   string
		edits  BuildConfigurationEdits
		result string
	}{
		{
			name:   "unknownField",
			edits:  edits,
			result: `{"format":"litheConfigurationEdit","version":0,"sourceID":"user","revision":"` + newRev + `","changed":true,"extra":"nope"}`,
		},
		{
			name:   "changedWithMissingRevision",
			edits:  edits,
			result: `{"format":"litheConfigurationEdit","version":0,"sourceID":"user","revision":"missing","changed":true}`,
		},
		{
			name:   "changedWithNoEdits",
			edits:  BuildConfigurationEdits{SourceID: "user", Revision: snapshot.Sources[0].Revision, Values: map[string]json.RawMessage{}},
			result: `{"format":"litheConfigurationEdit","version":0,"sourceID":"user","revision":"` + newRev + `","changed":true}`,
		},
		{
			name:   "unchangedWithMismatchedRevision",
			edits:  edits,
			result: `{"format":"litheConfigurationEdit","version":0,"sourceID":"user","revision":"` + newRev + `","changed":false}`,
		},
	}
	for _, tc := range badReceipts {
		t.Run(tc.name, func(t *testing.T) {
			var rejection *MarketplaceRejection
			if _, err := client.DecodeBuildConfigurationEdit(ctx, manifest, "gradle", BuildConfigurationDecodeEditRequest{
				Snapshot: snapshot,
				Edits:    tc.edits,
				Result:   json.RawMessage(tc.result),
			}); !errors.As(err, &rejection) {
				t.Fatalf("DecodeBuildConfigurationEdit(%s) err = %v, want rejection", tc.name, err)
			}
		})
	}
}
