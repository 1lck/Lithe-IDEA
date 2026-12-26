package core

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func readBuildSystemFixture(t *testing.T, name string) json.RawMessage {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(contractfixture.Path("fixtures/build-systems"), name))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestMarshalBuildModelForInputNormalizesNilFieldsAndPreservesMetadata(t *testing.T) {
	raw, err := MarshalBuildModelForInput(BuildModel{
		Projects: []BuildProject{{ID: "p1", Path: ".", Name: "root"}},
		Targets:  []BuildTarget{{ID: "t1", ProjectID: "p1", Path: ".", Name: "app"}},
		OptionValues: map[string][]string{
			"empty": nil,
		},
		OptionExcludePrefixes: map[string]string{
			"offline": "offline:",
		},
		Truncated: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if string(decoded["contentRoots"]) != "[]" {
		t.Fatalf("contentRoots = %s, want []", decoded["contentRoots"])
	}
	if string(decoded["optionValues"]) != `{"empty":[]}` {
		t.Fatalf(`optionValues = %s, want {"empty":[]}`, decoded["optionValues"])
	}
	if string(decoded["truncated"]) != "true" {
		t.Fatalf("truncated = %s, want true", decoded["truncated"])
	}
	var projects []map[string]json.RawMessage
	if err := json.Unmarshal(decoded["projects"], &projects); err != nil {
		t.Fatal(err)
	}
	if string(projects[0]["properties"]) != "{}" {
		t.Fatalf("project.properties = %s, want {}", projects[0]["properties"])
	}
	var targets []map[string]json.RawMessage
	if err := json.Unmarshal(decoded["targets"], &targets); err != nil {
		t.Fatal(err)
	}
	if string(targets[0]["tags"]) != "[]" || string(targets[0]["properties"]) != "{}" {
		t.Fatalf("target tags/properties = %s / %s, want [] / {}", targets[0]["tags"], targets[0]["properties"])
	}
	if !bytes.Contains(decoded["optionExcludePrefixes"], []byte(`"offline"`)) {
		t.Fatalf("optionExcludePrefixes = %s, want offline entry", decoded["optionExcludePrefixes"])
	}
}

func TestResolveBuildModelInputsProjectionStatesAndAvailability(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	producer := readBuildSystemFixture(t, "build-model-producer.plugin.json")
	consumer := readBuildSystemFixture(t, "build-model-consumer.plugin.json")

	readyModel, err := MarshalBuildModelForInput(BuildModel{
		Projects: []BuildProject{{ID: "p1", Path: ".", Name: "root"}},
		Targets:  []BuildTarget{{ID: "t1", ProjectID: "p1", Path: ".", Name: "app", Tags: []string{"app"}}},
		ContentRoots: []json.RawMessage{
			json.RawMessage(`{"projectID":"p1","path":"src","kind":"source"}`),
		},
		Tasks: []BuildTask{{ID: "task1", ProjectID: "p1", Name: "secret-task"}},
		Run:   []BuildRunEntry{{ID: "run1", Name: "secret-run"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	resolve := func(revision uint64, sources []BuildModelInputSource) BuildModelInputsSnapshot {
		t.Helper()
		raw, err := client.ResolveBuildModelInputs(ctx, consumer, "gradle", BuildResolveModelInputsRequest{
			Revision: revision,
			Sources:  sources,
		})
		if err != nil {
			t.Fatalf("ResolveBuildModelInputs(rev=%d): %v", revision, err)
		}
		snap, err := DecodeBuildModelInputsSnapshot(raw)
		if err != nil {
			t.Fatalf("DecodeBuildModelInputsSnapshot: %v", err)
		}
		return snap
	}

	snap1 := resolve(1, []BuildModelInputSource{{
		Manifest: producer,
		Instances: []BuildModelInputInstance{{
			BuildSystemID: "source",
			Root:          ".",
			State:         BuildModelInputStateReady,
			Model:         readyModel,
			Options: map[string]json.RawMessage{
				"offline":  json.RawMessage("true"),
				"unshared": json.RawMessage(`"private"`),
			},
		}},
	}})
	if snap1.Revision != 1 || len(snap1.Inputs) != 1 {
		t.Fatalf("snap1 = %+v", snap1)
	}
	slot1 := snap1.Inputs[0]
	if slot1.State != BuildModelInputSlotAvailable || len(slot1.Instances) != 1 {
		t.Fatalf("slot1 = %+v", slot1)
	}
	inst1 := slot1.Instances[0]
	if inst1.State != BuildModelInputStateReady || inst1.Model == nil || len(inst1.Model.Projects) != 1 || len(inst1.Model.Targets) != 1 {
		t.Fatalf("inst1 = %+v", inst1)
	}
	if inst1.ConfigurationFingerprint == "" {
		t.Fatal("expected non-empty configurationFingerprint for ready producer instance")
	}
	if string(inst1.Options["offline"]) != "true" {
		t.Fatalf("expected shared offline option true, got %+v", inst1.Options)
	}
	if _, leaked := inst1.Options["unshared"]; leaked {
		t.Fatalf("unshared option leaked into resolved snapshot: %+v", inst1.Options)
	}

	// Changing only the unshared option leaves both options and fingerprint identical.
	snapUnshared := resolve(2, []BuildModelInputSource{{
		Manifest: producer,
		Instances: []BuildModelInputInstance{{
			BuildSystemID: "source",
			Root:          ".",
			State:         BuildModelInputStateReady,
			Model:         readyModel,
			Options: map[string]json.RawMessage{
				"offline":  json.RawMessage("true"),
				"unshared": json.RawMessage(`"different"`),
			},
		}},
	}})
	instUnshared := snapUnshared.Inputs[0].Instances[0]
	if instUnshared.ConfigurationFingerprint != inst1.ConfigurationFingerprint {
		t.Fatalf("unshared option changed fingerprint: %q vs %q", instUnshared.ConfigurationFingerprint, inst1.ConfigurationFingerprint)
	}

	// Changing the shared offline option changes the fingerprint.
	snapShared := resolve(3, []BuildModelInputSource{{
		Manifest: producer,
		Instances: []BuildModelInputInstance{{
			BuildSystemID: "source",
			Root:          ".",
			State:         BuildModelInputStateReady,
			Model:         readyModel,
			Options: map[string]json.RawMessage{
				"offline": json.RawMessage("false"),
			},
		}},
	}})
	if fp := snapShared.Inputs[0].Instances[0].ConfigurationFingerprint; fp == inst1.ConfigurationFingerprint {
		t.Fatalf("shared option change kept same fingerprint %q", fp)
	}

	// Truncated ready model is downgraded to stale with no public model or options.
	truncatedModel, err := MarshalBuildModelForInput(BuildModel{
		Projects:  []BuildProject{{ID: "p1", Path: ".", Name: "root"}},
		Truncated: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	snapTrunc := resolve(4, []BuildModelInputSource{{
		Manifest: producer,
		Instances: []BuildModelInputInstance{{
			BuildSystemID: "source",
			Root:          ".",
			State:         BuildModelInputStateReady,
			Model:         truncatedModel,
			Options:       map[string]json.RawMessage{"offline": json.RawMessage("true")},
		}},
	}})
	instTrunc := snapTrunc.Inputs[0].Instances[0]
	if instTrunc.State != BuildModelInputStateStale || instTrunc.Model != nil || instTrunc.ConfigurationFingerprint != "" || len(instTrunc.Options) != 0 {
		t.Fatalf("truncated producer instance = %+v, want minimal stale", instTrunc)
	}

	// Non-ready states carry minimal shape.
	for _, state := range []string{BuildModelInputStateLoading, BuildModelInputStateStale, BuildModelInputStateFailed} {
		snap := resolve(5, []BuildModelInputSource{{
			Manifest: producer,
			Instances: []BuildModelInputInstance{{
				BuildSystemID: "source",
				Root:          ".",
				State:         state,
			}},
		}})
		inst := snap.Inputs[0].Instances[0]
		if inst.State != state || inst.Model != nil || inst.ConfigurationFingerprint != "" || len(inst.Options) != 0 {
			t.Fatalf("state %s produced non-minimal instance %+v", state, inst)
		}
	}

	// Installed producer with zero instances is available with empty instances.
	snapZero := resolve(6, []BuildModelInputSource{{Manifest: producer, Instances: nil}})
	if snapZero.Inputs[0].State != BuildModelInputSlotAvailable || len(snapZero.Inputs[0].Instances) != 0 {
		t.Fatalf("zero-instance producer = %+v", snapZero.Inputs[0])
	}

	// Missing producer is unavailable with empty instances.
	snapMissing := resolve(7, nil)
	if snapMissing.Inputs[0].State != BuildModelInputSlotUnavailable || len(snapMissing.Inputs[0].Instances) != 0 {
		t.Fatalf("missing producer = %+v", snapMissing.Inputs[0])
	}

	// Max revision is accepted; Max+1 is rejected.
	if snapMax := resolve(MaxBuildModelInputRevision, nil); snapMax.Revision != MaxBuildModelInputRevision {
		t.Fatalf("max revision = %d, want %d", snapMax.Revision, MaxBuildModelInputRevision)
	}
	if _, err := client.ResolveBuildModelInputs(ctx, consumer, "gradle", BuildResolveModelInputsRequest{
		Revision: MaxBuildModelInputRevision + 1,
	}); err == nil {
		t.Fatal("expected revision above MaxBuildModelInputRevision to be rejected")
	}
}

func TestBuildModelInputsForwardedAndTamperedRejected(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	producer := readBuildSystemFixture(t, "build-model-producer.plugin.json")
	consumer := json.RawMessage(`{
		"schemaVersion": 0,
		"id": "dev.lithe.test.model-consumer-all",
		"displayName": "Model Consumer All",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildProviders": 1, "buildSystems": 1, "buildModelInputs": 0, "debugAdapters": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["languageServer.launch", "process.build", "debug.launch"],
		"activationEvents": ["onBuildSystem:consumer", "onDebug:dbg"],
		"languages": [],
		"debugAdapters": [{
			"id": "dbg",
			"displayName": "Debugger",
			"requests": ["launch"],
			"selectors": [{"targetKinds": ["executable"]}],
			"configurationTypes": ["native"],
			"configurations": {
				"launch": {
					"targetBindings": {
						"program": "target.path",
						"cwd": "target.workingDirectory",
						"args": "target.arguments",
						"env": "target.environment"
					}
				}
			},
			"launch": {
				"process": {"launch": {"kind": "systemCommand", "commands": ["dbg"]}},
				"transport": "stdio"
			}
		}],
		"buildSystems": [{
			"id": "consumer",
			"displayName": "Consumer",
			"detection": {"markers": ["consumer.marker"]},
			"invocation": {"executables": [{"kind": "command", "command": "consumer-tool"}]},
			"provider": {"launch": {"kind": "packaged", "path": "provider"}, "arguments": [], "executesProjectCode": false, "mayUseNetwork": false},
			"model": {"source": "provider"},
			"tasks": [{"id": "build", "displayName": "Build", "group": "build", "scopes": ["workspace"], "source": "provider", "arguments": []}],
			"dependencies": {"source": "provider", "scopes": ["workspace", "project"]},
			"configuration": {"source": "provider"},
			"test": {"source": "provider", "scopes": ["workspace"], "filters": ["suite", "case"], "arguments": [], "discovery": true, "results": {"decoder": "provider"}},
			"run": [{
				"id": "app",
				"name": "App",
				"source": "provider",
				"fromTargets": {"tags": ["app"]},
				"debug": {"adapter": "dbg"}
			}, {
				"id": "entry",
				"name": "Entry",
				"source": "provider",
				"entrypoints": true,
				"execution": "application"
			}],
			"modelInputs": [{"pluginID": "dev.lithe.fixture.model-producer", "buildSystemID": "source"}]
		}]
	}`)

	readyModel, err := MarshalBuildModelForInput(BuildModel{
		Projects: []BuildProject{{ID: "p1", Path: ".", Name: "root"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := client.ResolveBuildModelInputs(ctx, consumer, "consumer", BuildResolveModelInputsRequest{
		Revision: 9,
		Sources: []BuildModelInputSource{{
			Manifest: producer,
			Instances: []BuildModelInputInstance{{
				BuildSystemID: "source",
				Root:          ".",
				State:         BuildModelInputStateReady,
				Model:         readyModel,
				Options:       map[string]json.RawMessage{"offline": json.RawMessage("true")},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("ResolveBuildModelInputs: %v", err)
	}

	assertHasModelInputs := func(name string, plan BuildPlan, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s failed: %v", name, err)
		}
		if plan.Provider == nil {
			t.Fatalf("%s returned no provider plan", name)
		}
		var params struct {
			ModelInputs json.RawMessage `json:"modelInputs"`
		}
		if err := json.Unmarshal(plan.Provider.Params, &params); err != nil {
			t.Fatalf("%s params unmarshal: %v", name, err)
		}
		if !bytes.Equal(compactJSON(t, params.ModelInputs), compactJSON(t, snapshot)) {
			t.Fatalf("%s forwarded modelInputs = %s, want %s", name, params.ModelInputs, snapshot)
		}
	}

	baseReq := BuildPlanRequest{Root: ".", WorkspaceRoot: root, ModelInputs: snapshot, ProjectCodeAllowed: true}
	modelPlan, err := client.PlanBuildModel(ctx, consumer, "consumer", baseReq)
	assertHasModelInputs("PlanBuildModel", modelPlan, err)

	taskReq := baseReq
	taskReq.Task = "build"
	taskPlan, err := client.PlanBuildTask(ctx, consumer, "consumer", taskReq)
	assertHasModelInputs("PlanBuildTask", taskPlan, err)

	depsPlan, err := client.PlanBuildDependencies(ctx, consumer, "consumer", baseReq)
	assertHasModelInputs("PlanBuildDependencies", depsPlan, err)

	cfgPlan, err := client.PlanBuildConfiguration(ctx, consumer, "consumer", baseReq)
	assertHasModelInputs("PlanBuildConfiguration", cfgPlan, err)

	stateDir := t.TempDir()
	editReq := baseReq
	editReq.WorkspaceStateDirectory = stateDir
	editReq.OutputFile = filepath.Join(stateDir, "edit.tmp")
	const cfgRev = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	editPlan, err := client.PlanBuildConfigurationEdit(ctx, consumer, "consumer", BuildConfigurationEditPlanRequest{
		BuildPlanRequest: editReq,
		Snapshot: BuildConfigurationSnapshot{
			Format:  BuildConfigurationFormat,
			Version: BuildConfigurationVersion,
			Sources: []BuildConfigurationSource{{
				ID:       "user",
				Scope:    BuildConfigurationScopeUser,
				URI:      "file:///fixture/user/settings.xml",
				Revision: cfgRev,
				Writable: true,
				Fields: []BuildConfigurationField{{
					ID:              "localRepository",
					Kind:            BuildConfigurationFieldDirectory,
					Value:           json.RawMessage("null"),
					EffectiveValue:  json.RawMessage(`"/fixture/repository"`),
					EffectiveSource: "installation",
				}},
			}},
		},
		Edits: BuildConfigurationEdits{
			SourceID: "user",
			Revision: cfgRev,
			Values:   map[string]json.RawMessage{"localRepository": json.RawMessage(`"/custom/repo"`)},
		},
	})
	assertHasModelInputs("PlanBuildConfigurationEdit", editPlan, err)

	testPlan, err := client.PlanBuildTest(ctx, consumer, "consumer", BuildTestRequest{
		Root:               ".",
		WorkspaceRoot:      root,
		ModelInputs:        snapshot,
		ProjectCodeAllowed: true,
	})
	assertHasModelInputs("PlanBuildTest", testPlan, err)

	discPlan, err := client.PlanBuildTestDiscovery(ctx, consumer, "consumer", baseReq)
	assertHasModelInputs("PlanBuildTestDiscovery", discPlan, err)

	entryReq := baseReq
	entryReq.File = "src/Main.src"
	entryPlan, err := client.PlanBuildRunEntrypoints(ctx, consumer, "consumer", entryReq)
	assertHasModelInputs("PlanBuildRunEntrypoints", entryPlan, err)

	runReq := baseReq
	runReq.Run = "app"
	runReq.Project = &BuildSelection{Name: "root", Path: "."}
	runReq.Target = &BuildSelection{Name: "app", Path: ".", Tags: []string{"app"}}
	runPlan, err := client.PlanBuildRun(ctx, consumer, "consumer", runReq)
	assertHasModelInputs("PlanBuildRun", runPlan, err)

	debugPlan, err := client.PlanBuildDebug(ctx, consumer, "consumer", runReq)
	assertHasModelInputs("PlanBuildDebug", debugPlan, err)

	// Decode test discovery and run entrypoints accept matching modelInputs and reject missing ones.
	discResult := json.RawMessage(`{"format":"litheTestDiscovery","version":0,"tests":[]}`)
	if _, err := client.DecodeBuildTestDiscovery(ctx, consumer, "consumer", BuildDecodeTestDiscoveryRequest{
		Root:        ".",
		Result:      discResult,
		ModelInputs: snapshot,
	}); err != nil {
		t.Fatalf("DecodeBuildTestDiscovery with snapshot: %v", err)
	}
	if _, err := client.DecodeBuildTestDiscovery(ctx, consumer, "consumer", BuildDecodeTestDiscoveryRequest{
		Root:   ".",
		Result: discResult,
	}); err == nil {
		t.Fatal("expected DecodeBuildTestDiscovery without modelInputs to fail")
	}

	entryResult := json.RawMessage(`{"format":"litheRunEntrypoints","version":0,"entrypoints":[]}`)
	if _, err := client.DecodeBuildRunEntrypoints(ctx, consumer, "consumer", BuildDecodeRunEntrypointsRequest{
		Root:        ".",
		Result:      entryResult,
		ModelInputs: snapshot,
	}); err != nil {
		t.Fatalf("DecodeBuildRunEntrypoints with snapshot: %v", err)
	}
	if _, err := client.DecodeBuildRunEntrypoints(ctx, consumer, "consumer", BuildDecodeRunEntrypointsRequest{
		Root:   ".",
		Result: entryResult,
	}); err == nil {
		t.Fatal("expected DecodeBuildRunEntrypoints without modelInputs to fail")
	}

	// Missing, extra-slot, unknown-field, and tampered-state snapshots are rejected.
	if _, err := client.PlanBuildModel(ctx, consumer, "consumer", BuildPlanRequest{Root: ".", WorkspaceRoot: root, ProjectCodeAllowed: true}); err == nil {
		t.Fatal("expected PlanBuildModel without modelInputs to fail")
	}
	extraField := bytes.Replace(snapshot, []byte(`"revision":9`), []byte(`"revision":9,"unexpected":true`), 1)
	if _, err := client.PlanBuildModel(ctx, consumer, "consumer", BuildPlanRequest{Root: ".", WorkspaceRoot: root, ProjectCodeAllowed: true, ModelInputs: extraField}); err == nil {
		t.Fatal("expected PlanBuildModel with unexpected snapshot field to fail")
	}
	extraSlot := bytes.Replace(snapshot, []byte(`"inputs":[`), []byte(`"inputs":[{"pluginID":"dev.lithe.test.extra","buildSystemID":"extra","state":"unavailable","instances":[]},`), 1)
	if _, err := client.PlanBuildModel(ctx, consumer, "consumer", BuildPlanRequest{Root: ".", WorkspaceRoot: root, ProjectCodeAllowed: true, ModelInputs: extraSlot}); err == nil {
		t.Fatal("expected PlanBuildModel with extra modelInputs slot to fail")
	}
	badState := bytes.Replace(snapshot, []byte(`"state":"available"`), []byte(`"state":"bogus"`), 1)
	if _, err := client.PlanBuildModel(ctx, consumer, "consumer", BuildPlanRequest{Root: ".", WorkspaceRoot: root, ProjectCodeAllowed: true, ModelInputs: badState}); err == nil {
		t.Fatal("expected PlanBuildModel with tampered state to fail")
	}
}

func compactJSON(t *testing.T, raw json.RawMessage) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		t.Fatalf("compactJSON(%q): %v", raw, err)
	}
	return buf.Bytes()
}
