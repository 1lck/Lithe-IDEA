package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func readExecutionFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(contractfixture.CoreFixture("execution/" + name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestResolveSearchPathFollowsTheContractFixture(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Existing        []string              `json:"existing"`
				Candidates      []SearchPathCandidate `json:"candidates"`
				CaseInsensitive bool                  `json:"caseInsensitive"`
			} `json:"request"`
			Expected []string `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(readExecutionFixture(t, "search-path-v1.json"), &fixture); err != nil {
		t.Fatal(err)
	}
	ctx := debugContext(t)
	for _, test := range fixture.Cases {
		t.Run(test.Name, func(t *testing.T) {
			got, err := NewClient().ResolveSearchPath(ctx, test.Request.Existing, test.Request.Candidates, test.Request.CaseInsensitive)
			if err != nil || !reflect.DeepEqual(got, test.Expected) {
				t.Fatalf("got %v, %v; want %v", got, err, test.Expected)
			}
		})
	}
}

func TestResolveExecutionEnvironmentFollowsTheContractFixture(t *testing.T) {
	var fixture struct {
		Cases []struct {
			Name     string                      `json:"name"`
			Request  ExecutionEnvironmentRequest `json:"request"`
			Expected struct {
				Environment map[string]string `json:"environment"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(readExecutionFixture(t, "launch-environment-v1.json"), &fixture); err != nil {
		t.Fatal(err)
	}
	ctx := debugContext(t)
	for _, test := range fixture.Cases {
		t.Run(test.Name, func(t *testing.T) {
			got, err := NewClient().ResolveExecutionEnvironment(ctx, test.Request)
			if err != nil || !reflect.DeepEqual(got, test.Expected.Environment) {
				t.Fatalf("got %v, %v; want %v", got, err, test.Expected.Environment)
			}
		})
	}
}

// TestGenerateRunConfigurationsNeverWritesTheWorkspace generates the run one
// provider declares and shows the folder holds nothing new.
func TestGenerateRunConfigurationsNeverWritesTheWorkspace(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	reference := RunProviderReference{PluginID: "dev.example.engine", BuildSystemID: "engine", Root: "app", Run: "application",
		ProjectID: "app", TargetID: "main", UserArguments: []string{}}
	runs, err := json.Marshal([]RunProviderRun{{ProjectPath: "app", Name: "Run Main", Reference: &reference}})
	if err != nil {
		t.Fatal(err)
	}
	generation, err := NewClient().GenerateRunConfigurations(debugContext(t), root, runs)
	if err != nil {
		t.Fatal(err)
	}
	if generation.EntryCount != 1 || len(generation.Generated.Configurations) != 1 {
		t.Fatalf("generated %d entries, %d configurations; want 1", generation.EntryCount, len(generation.Generated.Configurations))
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != "app" {
		t.Fatalf("the workspace gained files: %v %v", entries, err)
	}
}

func TestInspectRunConfigurationsReportsLifecycleAndStaleness(t *testing.T) {
	client := NewClient()
	ctx := debugContext(t)

	// 1. Fresh workspace without saved or generated configs -> missing + requiresGeneration.
	freshRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(freshRoot, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	inspected, err := client.InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: freshRoot})
	if err != nil {
		t.Fatalf("inspect fresh workspace: %v", err)
	}
	if inspected.Status != RunConfigStatusMissing || !inspected.RequiresGeneration || inspected.Generated != nil || !inspected.NeedsGeneration() {
		t.Fatalf("fresh inspection = %+v, want missing + requiresGeneration + nil generated", inspected)
	}
	if inspected.Paths.Configurations == "" || inspected.Paths.Local == "" || inspected.Paths.Plugins == "" {
		t.Fatalf("fresh inspection paths incomplete: %+v", inspected.Paths)
	}
	if inspected.Diagnostics == nil || len(inspected.Diagnostics) != 0 {
		t.Fatalf("fresh diagnostics = %#v, want empty non-nil slice", inspected.Diagnostics)
	}
	if entries, err := os.ReadDir(freshRoot); err != nil || len(entries) != 1 || entries[0].Name() != "app" {
		t.Fatalf("inspect mutated fresh workspace: %v, %v", entries, err)
	}

	// 2. Saved runnable config before any generation -> ready, yet requiresGeneration stays true.
	savedRoot := t.TempDir()
	form, err := client.RunEditorForm(ctx, RunEditorFormRequest{Root: savedRoot, Provider: "process.shell"})
	if err != nil {
		t.Fatalf("editor form: %v", err)
	}
	values := form.Values
	values["source"] = json.RawMessage(`"text"`)
	values["name"] = json.RawMessage(`"Greet"`)
	values["text"] = json.RawMessage(`"echo hello"`)
	values["storeAsProjectFile"] = json.RawMessage(`true`)
	saved, err := client.SaveRunConfiguration(ctx, RunConfigurationSave{Root: savedRoot, Provider: "process.shell", Values: values})
	if err != nil || saved.Status != "saved" {
		t.Fatalf("save process config = %+v, %v", saved, err)
	}
	writeRunConfigChanges(t, savedRoot, saved.Changes)
	savedInspect, err := client.InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: savedRoot})
	if err != nil {
		t.Fatalf("inspect saved-only workspace: %v", err)
	}
	if savedInspect.Status != RunConfigStatusReady || !savedInspect.RequiresGeneration || !savedInspect.NeedsGeneration() {
		t.Fatalf("saved-only inspection = %+v, want ready + requiresGeneration", savedInspect)
	}

	// 3. After generation, matching snapshot is fresh; changed or empty snapshot is stale.
	refA := RunProviderReference{
		PluginID: "dev.lithe.test.runinspect", BuildSystemID: "engine", Root: "app",
		Run: "application", ProjectID: "app", TargetID: "main", UserArguments: []string{},
	}
	runsA, err := json.Marshal([]RunProviderRun{{ProjectPath: "app", Name: "Run Main", Reference: &refA}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.GenerateRunConfigurations(ctx, freshRoot, runsA); err != nil {
		t.Fatalf("generate runsA: %v", err)
	}
	freshAfterGen, err := client.InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: freshRoot, ProviderRuns: runsA})
	if err != nil {
		t.Fatalf("inspect matching snapshot: %v", err)
	}
	if freshAfterGen.Status != RunConfigStatusReady || freshAfterGen.RequiresGeneration || freshAfterGen.NeedsGeneration() {
		t.Fatalf("matching inspection = %+v, want ready + fresh", freshAfterGen)
	}
	if freshAfterGen.Generated == nil || freshAfterGen.Generated.Generator == nil || freshAfterGen.Generated.Generator.ProviderRunFingerprint == "" {
		t.Fatalf("generated metadata missing fingerprint: %+v", freshAfterGen.Generated)
	}

	refB := refA
	refB.TargetID = "worker"
	runsB, err := json.Marshal([]RunProviderRun{{ProjectPath: "app", Name: "Run Worker", Reference: &refB}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		runs json.RawMessage
	}{
		{"changed target", runsB},
		{"empty snapshot", json.RawMessage(`[]`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stale, err := client.InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: freshRoot, ProviderRuns: tc.runs})
			if err != nil {
				t.Fatalf("inspect stale snapshot: %v", err)
			}
			if !stale.HasDiagnostic(RunConfigDiagnosticStaleProviderModel) || !stale.NeedsGeneration() {
				t.Fatalf("stale inspection = %+v, want %s", stale, RunConfigDiagnosticStaleProviderModel)
			}
		})
	}

	// 4. LocalDocument toolchain is returned without writing .lithe to disk.
	localRoot := t.TempDir()
	localDoc := json.RawMessage(`{"version":2,"toolchain":{"mode":"auto"},"configurations":[]}`)
	localInspect, err := client.InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: localRoot, LocalDocument: localDoc})
	if err != nil {
		t.Fatalf("inspect localDocument: %v", err)
	}
	if string(localInspect.Toolchain) != `{"mode":"auto"}` {
		t.Fatalf("toolchain = %s, want %s", localInspect.Toolchain, `{"mode":"auto"}`)
	}
	if entries, err := os.ReadDir(localRoot); err != nil || len(entries) != 0 {
		t.Fatalf("localDocument inspect wrote files: %v, %v", entries, err)
	}

	// 5. Missing root and malformed providerRuns fail with structured Core errors.
	var coreErr *Error
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := client.InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: missingDir}); !errors.As(err, &coreErr) || coreErr.Code != CodeWorkspaceNotFound {
		t.Fatalf("missing root err = %v, want %s", err, CodeWorkspaceNotFound)
	}
	coreErr = nil
	if _, err := client.InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: freshRoot, ProviderRuns: json.RawMessage(`[{"bad":true}]`)}); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("invalid providerRuns err = %v, want %s", err, CodeInvalidRequest)
	}
}

func TestRunConfigInspectionNeedsGeneration(t *testing.T) {
	tests := []struct {
		name string
		in   RunConfigInspection
		want bool
	}{
		{"ready and fresh", RunConfigInspection{Status: RunConfigStatusReady, Diagnostics: []RunConfigDiagnostic{}}, false},
		{"requires generation", RunConfigInspection{Status: RunConfigStatusReady, RequiresGeneration: true}, true},
		{"missing status", RunConfigInspection{Status: RunConfigStatusMissing}, true},
		{"empty status", RunConfigInspection{}, true},
		{"stale provider model", RunConfigInspection{Status: RunConfigStatusReady, Diagnostics: []RunConfigDiagnostic{{Code: RunConfigDiagnosticStaleProviderModel}}}, true},
		{"unrelated diagnostic", RunConfigInspection{Status: RunConfigStatusReady, Diagnostics: []RunConfigDiagnostic{{Code: "legacyDocumentIgnored"}}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.in.NeedsGeneration(); got != tc.want {
				t.Fatalf("NeedsGeneration() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestInspectRunConfigurationsCarriesRemoteWorkspaceBinding(t *testing.T) {
	if payloadOnlyCommands["runConfig.inspect"] {
		t.Fatal("runConfig.inspect must not be in payloadOnlyCommands")
	}
	binding := NewRemoteWorkspace(t.TempDir(), "/srv/repo", nil)
	ctx := WithRemoteWorkspace(debugContext(t), binding)

	var coreErr *Error
	if _, err := NewClient().InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: binding.LocalRoot()}); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("unattached remote inspect = %v, want %s", err, CodeConnectionClosed)
	}

	binding.Attach("session-run-inspect")
	wire, owner, session, err := remoteWorkspaceRequest(ctx, "runConfig.inspect")
	if err != nil || owner != binding || session == nil || session.id != "session-run-inspect" || wire == nil {
		t.Fatalf("remoteWorkspaceRequest = (%+v, %v, %v, %v), want attached binding", wire, owner, session, err)
	}

	coreErr = nil
	if _, err := NewClient().InspectRunConfigurations(ctx, RunConfigInspectRequest{Root: binding.LocalRoot()}); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("unknown remote session inspect = %v, want %s", err, CodeConnectionClosed)
	}
}
