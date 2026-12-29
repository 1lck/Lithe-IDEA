package core

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestBuildRunEntrypointSelectionFollowsCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("build/run-entrypoint-selection-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		File         string
		Instances    []BuildEntrypointInstance
		Candidates   struct{ Run, Debug []int }
		Root         string
		ProjectPaths []string
		Result       json.RawMessage
		Selected     struct {
			Run, Debug   string
			ProjectIndex int
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/build-providers/build-provider-run-entrypoints.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Extend the contract provider exactly as the shared Core regression does.
	var plugin map[string]any
	if err := json.Unmarshal(manifest, &plugin); err != nil {
		t.Fatal(err)
	}
	plugin["requires"].(map[string]any)["buildSystems"] = 2
	system := plugin["buildSystems"].([]any)[0].(map[string]any)
	system["run"] = append(system["run"].([]any), map[string]any{
		"id": "debuggable", "name": "Debug", "source": "provider", "entrypoints": true,
		"debug": map[string]string{"configurationType": "java"},
	})
	manifest, err = json.Marshal(plugin)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, tc := range []struct {
		name       string
		debug      bool
		candidates []int
		entry      string
	}{
		{"run", false, fixture.Candidates.Run, fixture.Selected.Run},
		{"debug", true, fixture.Candidates.Debug, fixture.Selected.Debug},
	} {
		t.Run(tc.name, func(t *testing.T) {
			indices, err := client.BuildRunEntrypointCandidates(ctx, fixture.File, tc.debug, fixture.Instances)
			if err != nil || len(indices) == 0 || !slices.Equal(indices, tc.candidates) {
				t.Fatalf("candidates = %v, %v; want %v", indices, err, tc.candidates)
			}
			entries, err := client.DecodeBuildRunEntrypoints(ctx, manifest, "gradle", BuildDecodeRunEntrypointsRequest{
				Root: fixture.Root, Result: fixture.Result,
				Selection: &BuildRunEntrypointSelection{Debug: tc.debug, ProjectPaths: fixture.ProjectPaths},
			})
			if err != nil || len(entries) != 1 || entries[0].Entrypoint != tc.entry || entries[0].ProjectIndex == nil || *entries[0].ProjectIndex != fixture.Selected.ProjectIndex {
				t.Fatalf("selected = %+v, %v; want %q in project %d", entries, err, tc.entry, fixture.Selected.ProjectIndex)
			}
		})
	}
}
