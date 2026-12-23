package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// emptyBuildLocal is the local Build document of a project that stores nothing.
var emptyBuildLocal = json.RawMessage(`{"version":1,"document":{"version":1,"systems":{}}}`)

// The ignored paths come from the local document, else the team document, else Core's default of every
// dot-named directory. An edit replaces the local list, an empty list included, or removes it so the
// team's applies again; Core names the first pattern it does not accept.
func TestBuildIgnoredPathsResolveFromTheLayersAndEditTheLocalList(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	noTeam := json.RawMessage(`{"version":1,"systems":{}}`)
	team := json.RawMessage(`{"version":1,"systems":{},"ignoredPaths":["vendor/"]}`)
	resolved := func(document, local json.RawMessage) BuildIgnoredPaths {
		t.Helper()
		storage, err := client.ResolveStoredBuildOptions(ctx, document, local)
		if err != nil {
			t.Fatal(err)
		}
		return storage.IgnoredPaths
	}
	if got := resolved(noTeam, emptyBuildLocal); !slices.Equal(got.Patterns, []string{".*"}) || got.Source != BuildIgnoredPathsDefault {
		t.Fatalf("without a stored list the ignored paths are %+v, want Core's default", got)
	}
	if got := resolved(team, emptyBuildLocal); !slices.Equal(got.Patterns, []string{"vendor/"}) || got.Source != BuildIgnoredPathsTeam {
		t.Fatalf("with the team's list the ignored paths are %+v", got)
	}

	edit, err := client.EditBuildIgnoredPaths(ctx, BuildIgnoredPathsEditRequest{Document: team, Local: emptyBuildLocal, Patterns: []string{".*", "!.config"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := edit.IgnoredPaths; !slices.Equal(got.Patterns, []string{".*", "!.config"}) || got.Source != BuildIgnoredPathsLocal {
		t.Fatalf("after the edit the ignored paths are %+v", got)
	}
	if got := resolved(team, edit.Local); !slices.Equal(got.Patterns, []string{".*", "!.config"}) || got.Source != BuildIgnoredPathsLocal {
		t.Fatalf("the edited local document resolves to %+v", got)
	}

	// No patterns is the choice to ignore nothing, which is kept, not the default.
	none, err := client.EditBuildIgnoredPaths(ctx, BuildIgnoredPathsEditRequest{Document: team, Local: edit.Local})
	if err != nil {
		t.Fatal(err)
	}
	if got := resolved(team, none.Local); got.Patterns == nil || len(got.Patterns) != 0 || got.Source != BuildIgnoredPathsLocal {
		t.Fatalf("an empty local list resolves to %+v, want an empty list from the local document", got)
	}

	inherited, err := client.EditBuildIgnoredPaths(ctx, BuildIgnoredPathsEditRequest{Document: team, Local: none.Local, Inherit: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := inherited.IgnoredPaths; !slices.Equal(got.Patterns, []string{"vendor/"}) || got.Source != BuildIgnoredPathsTeam {
		t.Fatalf("removing the local list leaves %+v, want the team's", got)
	}

	_, err = client.EditBuildIgnoredPaths(ctx, BuildIgnoredPathsEditRequest{Document: team, Local: emptyBuildLocal, Patterns: []string{".*", "# note"}})
	var rejection *MarketplaceRejection
	if !errors.As(err, &rejection) || rejection.Code != "plugin.build.invalidIgnoredPath" || rejection.Field != "ignoredPaths[1]" {
		t.Fatalf("a comment line answered %v, want plugin.build.invalidIgnoredPath at ignoredPaths[1]", err)
	}
}

// Detection skips every dot-named directory unless it is given the list to use; an empty list ignores
// nothing beyond the shared scan policy.
func TestBuildDetectSkipsTheIgnoredPaths(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	for _, dir := range []string{".", ".claude/copy", "tools"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "Cargo.toml"), []byte("[package]\nname = \"app\"\nversion = \"0.1.0\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/build-systems/build-static-file.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	roots := func(ignored []string) []string {
		t.Helper()
		detection, err := client.DetectBuildSystemsWithOptions(ctx, root, []json.RawMessage{manifest}, BuildDetectOptions{IgnoredPaths: ignored})
		if err != nil {
			t.Fatal(err)
		}
		var roots []string
		for _, instance := range detection.Instances {
			roots = append(roots, instance.Root)
		}
		slices.Sort(roots)
		return roots
	}
	if got := roots(nil); !slices.Equal(got, []string{".", "tools"}) {
		t.Fatalf("by default detection finds %q, want the dot-named directory skipped", got)
	}
	if got := roots([]string{}); !slices.Equal(got, []string{".", ".claude/copy", "tools"}) {
		t.Fatalf("ignoring nothing detection finds %q", got)
	}
	if got := roots([]string{"/tools"}); !slices.Equal(got, []string{".", ".claude/copy"}) {
		t.Fatalf("ignoring /tools detection finds %q", got)
	}
}

// Model-supplied multi-select options carry default-active choices and an exclusion prefix from
// the decoded model through ResolveBuildOptions, EditStoredBuildOption and BuildModelTree.
func TestBuildOptionDefaultsAndExclusionsRoundTripThroughStorageAndTree(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	manifest := json.RawMessage(`{
		"schemaVersion": 0,
		"id": "dev.lithe.test.profiles",
		"displayName": "Profiles Fixture",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["process.build"],
		"activationEvents": ["onBuildSystem:fixture-profiles"],
		"languages": [],
		"buildSystems": [{
			"id": "fixture-profiles",
			"displayName": "Fixture Profiles",
			"detection": {"markers": ["fixture.build"]},
			"invocation": {
				"executables": [{"kind": "command", "command": "fixture-profiles"}],
				"globalArguments": ["${optionArguments:profiles}"]
			},
			"options": [{
				"id": "profiles",
				"displayName": "Profiles",
				"kind": "multiSelect",
				"choicesFromModel": true,
				"allowCustom": true,
				"presentation": "tree",
				"arguments": ["-P", "${value}"]
			}],
			"model": {"source": "command", "arguments": ["model"], "decoder": "litheBuildModel", "executesProjectCode": false, "mayUseNetwork": false},
			"tasks": [{"id": "compile", "displayName": "compile", "group": "lifecycle", "category": ["Lifecycle"], "scopes": ["workspace", "project"], "arguments": ["compile"]}]
		}]
	}`)
	decodeRequest := BuildDecodeModelRequest{
		WorkspaceRoot: t.TempDir(),
		Root:          ".",
		Output: `{
			"format": "litheBuildModel",
			"version": 0,
			"projects": [{"path": ".", "name": "shop"}],
			"optionValues": {"profiles": ["dev", "local", "prod"]},
			"optionDefaults": {"profiles": ["dev"]},
			"optionExcludePrefixes": {"profiles": "-"},
			"optionActiveChoices": {"profiles": ["dev"]}
		}`,
	}
	decoded, err := client.DecodeBuildModel(ctx, manifest, "fixture-profiles", decodeRequest)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(decoded.OptionDefaults["profiles"], []string{"dev"}) || decoded.OptionExcludePrefixes["profiles"] != "-" {
		t.Fatalf("decoded model facts = defaults %+v, prefixes %+v", decoded.OptionDefaults, decoded.OptionExcludePrefixes)
	}

	resolved, err := client.ResolveBuildOptions(ctx, manifest, "fixture-profiles", BuildResolveOptionsRequest{
		ModelValues:          decoded.OptionValues,
		ModelDefaults:        decoded.OptionDefaults,
		ModelExcludePrefixes: decoded.OptionExcludePrefixes,
		ModelSelection:       decoded.OptionSelection,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Options) != 1 || !slices.Equal(resolved.Options[0].SelectedChoices, []string{"dev"}) || !resolved.Options[0].Choices[0].DefaultActive {
		t.Fatalf("initial resolved options = %+v", resolved.Options)
	}

	decodeRequest.Options = map[string]json.RawMessage{"profiles": json.RawMessage(`["prod"]`)}
	decodeRequest.Output = strings.Replace(decodeRequest.Output,
		`"optionActiveChoices": {"profiles": ["dev"]}`,
		`"optionActiveChoices": {"profiles": ["dev", "prod"]}`, 1)
	observed, err := client.DecodeBuildModel(ctx, manifest, "fixture-profiles", decodeRequest)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := client.ResolveBuildOptions(ctx, manifest, "fixture-profiles", BuildResolveOptionsRequest{
		Options: decodeRequest.Options, ModelValues: observed.OptionValues,
		ModelDefaults: observed.OptionDefaults, ModelExcludePrefixes: observed.OptionExcludePrefixes,
		ModelSelection: observed.OptionSelection,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(selected.Options[0].SelectedChoices, []string{"dev", "prod"}) {
		t.Fatalf("checked choices after loading the stored options: %+v", selected.Options)
	}

	noTeam := json.RawMessage(`{"version":1,"systems":{}}`)
	switched, err := client.EditStoredBuildOption(ctx, manifest, "fixture-profiles", BuildOptionEditRequest{
		Document:             noTeam,
		Local:                emptyBuildLocal,
		Root:                 ".",
		OptionID:             "profiles",
		SelectedChoices:      []string{"prod"},
		HasSelectedChoices:   true,
		ModelValues:          decoded.OptionValues,
		ModelDefaults:        decoded.OptionDefaults,
		ModelExcludePrefixes: decoded.OptionExcludePrefixes,
		ModelSelection:       decoded.OptionSelection,
	})
	if err != nil {
		t.Fatal(err)
	}
	var states BuildResolvedOptions
	if err := json.Unmarshal(switched.Options, &states); err != nil {
		t.Fatal(err)
	}
	var stored []string
	if err := json.Unmarshal(states.Options[0].Value, &stored); err != nil || !slices.Equal(stored, []string{"-dev", "prod"}) {
		t.Fatalf("stored profile tokens = %q (err %v), want [-dev prod]", stored, err)
	}

	plan, err := client.PlanBuildTask(ctx, manifest, "fixture-profiles", BuildPlanRequest{
		Root:    ".",
		Task:    "compile",
		Options: map[string]json.RawMessage{"profiles": states.Options[0].Value},
		// The task runs the build tool on the workspace, which needs its trust.
		ProjectCodeAllowed: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plan.Arguments, []string{"-P", "-dev,prod", "compile"}) {
		t.Fatalf("task plan arguments = %q, want [-P -dev,prod compile]", plan.Arguments)
	}

	tree, err := client.BuildModelTree(ctx, manifest, "fixture-profiles", BuildModelTreeRequest{
		Model: BuildModelTreeInput{
			Projects:              decoded.Projects,
			OptionValues:          decoded.OptionValues,
			OptionDefaults:        decoded.OptionDefaults,
			OptionExcludePrefixes: decoded.OptionExcludePrefixes,
			OptionSelection:       decoded.OptionSelection,
		},
		Options: map[string]json.RawMessage{"profiles": states.Options[0].Value},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Nodes) == 0 || tree.Nodes[0].Kind != BuildTreeOption || tree.Nodes[0].Detail != "prod" || len(tree.Nodes[0].Children) != 3 {
		t.Fatalf("tree option node = %+v", tree.Nodes)
	}
	choices := tree.Nodes[0].Children
	if choices[0].OptionValue != "dev" || choices[0].Checked || !choices[0].DefaultActive || choices[2].OptionValue != "prod" || !choices[2].Checked {
		t.Fatalf("tree option choices = %+v", choices)
	}

	restored, err := client.EditStoredBuildOption(ctx, manifest, "fixture-profiles", BuildOptionEditRequest{
		Document:             noTeam,
		Local:                switched.Local,
		Root:                 ".",
		OptionID:             "profiles",
		SelectedChoices:      []string{"dev"},
		HasSelectedChoices:   true,
		ModelValues:          decoded.OptionValues,
		ModelDefaults:        decoded.OptionDefaults,
		ModelExcludePrefixes: decoded.OptionExcludePrefixes,
		ModelSelection:       decoded.OptionSelection,
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(restored.Local) != `{"version":1,"document":{"version":1,"systems":{}},"emptySelections":{}}` && !slices.Equal(restored.Local, emptyBuildLocal) {
		t.Fatalf("restoring the default selection left local = %s", restored.Local)
	}
}

func TestBuildLinkedRootsRoundTripAndDetection(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	root := t.TempDir()
	for _, dir := range []string{".", "nested/sub"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "settings.gradle.kts"), []byte("rootProject.name = \"app\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/build-systems/build-command-output-file.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}

	noTeam := json.RawMessage(`{"version":1,"systems":{}}`)
	linked, err := client.EditBuildLinkedRoots(ctx, BuildLinkedRootsEditRequest{
		Document:      noTeam,
		Local:         emptyBuildLocal,
		BuildSystemID: "gradle",
		Root:          "nested/sub",
		Action:        BuildLinkedRootsActionLink,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := linked.LocalLinkedRoots["gradle"]; !slices.Equal(got, []string{"nested/sub"}) {
		t.Fatalf("localLinkedRoots = %v, want [nested/sub]", got)
	}

	storage, err := client.ResolveStoredBuildOptions(ctx, noTeam, linked.Local)
	if err != nil {
		t.Fatal(err)
	}
	if len(storage.TeamLinkedRoots) != 0 {
		t.Fatalf("TeamLinkedRoots = %v, want empty", storage.TeamLinkedRoots)
	}
	teamOnly := json.RawMessage(`{"version":1,"systems":{},"linkedRoots":{"gradle":["team/mod"]}}`)
	withTeam, err := client.ResolveStoredBuildOptions(ctx, teamOnly, linked.Local)
	if err != nil {
		t.Fatal(err)
	}
	if got := withTeam.TeamLinkedRoots["gradle"]; !slices.Equal(got, []string{"team/mod"}) {
		t.Fatalf("TeamLinkedRoots = %v, want [team/mod]", got)
	}
	detection, err := client.DetectBuildSystemsWithOptions(ctx, root, []json.RawMessage{manifest}, BuildDetectOptions{
		IgnoredPaths: storage.IgnoredPaths.Patterns,
		LinkedRoots:  storage.LinkedRoots,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(detection.Instances) != 2 || detection.Instances[0].Root != "." || detection.Instances[1].Root != "nested/sub" || !detection.Instances[1].Linked {
		t.Fatalf("detected instances = %+v, want . and linked nested/sub", detection.Instances)
	}
	if len(detection.Systems) != 1 || detection.Systems[0].BuildSystemID != "gradle" || !slices.Contains(detection.Systems[0].Markers, "settings.gradle.kts") {
		t.Fatalf("detected systems = %+v, want gradle summary with markers", detection.Systems)
	}

	unlinked, err := client.EditBuildLinkedRoots(ctx, BuildLinkedRootsEditRequest{
		Document:      noTeam,
		Local:         linked.Local,
		BuildSystemID: "gradle",
		Root:          "nested/sub",
		Action:        BuildLinkedRootsActionUnlink,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(unlinked.LocalLinkedRoots) != 0 || len(unlinked.LinkedRoots) != 0 {
		t.Fatalf("after unlink roots remained: %+v", unlinked)
	}
}

func TestBuildLinkedRootsRelocate(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	noTeam := json.RawMessage(`{"version":1,"systems":{}}`)
	linked, err := client.EditBuildLinkedRoots(ctx, BuildLinkedRootsEditRequest{
		Document:      noTeam,
		Local:         emptyBuildLocal,
		BuildSystemID: "alpha",
		Root:          "nested/group/sub",
		Action:        BuildLinkedRootsActionLink,
	})
	if err != nil {
		t.Fatal(err)
	}

	noop, err := client.RelocateBuildLinkedRoots(ctx, BuildLinkedRootsRelocateRequest{
		Document: noTeam,
		Local:    linked.Local,
		From:     "other/group",
		To:       "moved/group",
	})
	if err != nil {
		t.Fatal(err)
	}
	if noop.Changed {
		t.Fatalf("expected no-op relocation for unrelated folder, got %+v", noop)
	}

	relocated, err := client.RelocateBuildLinkedRoots(ctx, BuildLinkedRootsRelocateRequest{
		Document: noTeam,
		Local:    linked.Local,
		From:     "nested/group",
		To:       "archive/renamed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !relocated.Changed {
		t.Fatalf("expected Changed=true for ancestor relocation, got %+v", relocated)
	}
	if got := relocated.LocalLinkedRoots["alpha"]; !slices.Equal(got, []string{"archive/renamed/sub"}) {
		t.Fatalf("relocated LocalLinkedRoots = %v, want [archive/renamed/sub]", got)
	}
}

func TestValidateBuildProjectOptionsFollowsContractFixtures(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	rawValidation, err := os.ReadFile(contractfixture.CoreFixture("build-project-options/validation.json"))
	if err != nil {
		t.Fatal(err)
	}
	var validation struct {
		Cases []struct {
			Name     string          `json:"name"`
			Valid    bool            `json:"valid"`
			Document json.RawMessage `json:"document"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(rawValidation, &validation); err != nil {
		t.Fatal(err)
	}
	if len(validation.Cases) != 20 {
		t.Fatalf("validation.json cases = %d, want 20", len(validation.Cases))
	}
	for _, tc := range validation.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			normalized, err := client.ValidateBuildProjectOptions(ctx, tc.Document)
			if !tc.Valid {
				var rejection *MarketplaceRejection
				if !errors.As(err, &rejection) || rejection.Code != "plugin.build.invalidOptionsDocument" {
					t.Fatalf("case %q err = %v, want plugin.build.invalidOptionsDocument", tc.Name, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("case %q unexpected error: %v", tc.Name, err)
			}
			var decoded struct {
				Version int             `json:"version"`
				Systems json.RawMessage `json:"systems"`
			}
			if err := json.Unmarshal(normalized, &decoded); err != nil {
				t.Fatalf("case %q invalid normalized JSON %s: %v", tc.Name, normalized, err)
			}
			if decoded.Version != 1 {
				t.Fatalf("case %q normalized version = %d, want 1", tc.Name, decoded.Version)
			}
			second, err := client.ValidateBuildProjectOptions(ctx, normalized)
			if err != nil {
				t.Fatalf("case %q second validation failed: %v", tc.Name, err)
			}
			var redecoded struct {
				Systems json.RawMessage `json:"systems"`
			}
			if err := json.Unmarshal(second, &redecoded); err != nil {
				t.Fatalf("case %q invalid second JSON %s: %v", tc.Name, second, err)
			}
			if string(decoded.Systems) != string(redecoded.Systems) {
				t.Fatalf("case %q systems changed on second pass: %s -> %s", tc.Name, decoded.Systems, redecoded.Systems)
			}
			if tc.Name == "unknown system retained" && !strings.Contains(string(decoded.Systems), `"future-tool"`) {
				t.Fatalf("case %q dropped unknown system: %s", tc.Name, decoded.Systems)
			}
			if tc.Name == "per root empty selection and inactive custom choice" && !strings.Contains(string(decoded.Systems), `"savedChoices"`) {
				t.Fatalf("case %q dropped savedChoices: %s", tc.Name, decoded.Systems)
			}
		})
	}

	rawDefaults, err := os.ReadFile(contractfixture.CoreFixture("build-project-options/shared-defaults.json"))
	if err != nil {
		t.Fatal(err)
	}
	normalizedDefaults, err := client.ValidateBuildProjectOptions(ctx, rawDefaults)
	if err != nil {
		t.Fatalf("shared-defaults.json validation failed: %v", err)
	}
	var defaults struct {
		Systems map[string]struct {
			Instances map[string]struct {
				Offline bool `json:"offline"`
			} `json:"instances"`
			SavedChoices map[string][]string `json:"savedChoices"`
		} `json:"systems"`
	}
	if err := json.Unmarshal(normalizedDefaults, &defaults); err != nil {
		t.Fatal(err)
	}
	if got := defaults.Systems["make"].SavedChoices["profiles"]; !slices.Equal(got, []string{"ci", "manual"}) {
		t.Fatalf("shared-defaults savedChoices.profiles = %v, want [ci manual]", got)
	}
	if !defaults.Systems["make"].Instances["services/a"].Offline {
		t.Fatalf("shared-defaults instances[services/a].offline = false, want true")
	}
}

func TestValidateBuildProjectOptionsBoundsAndPayloadOnly(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	assertRejected := func(name string, doc json.RawMessage) {
		t.Helper()
		_, err := client.ValidateBuildProjectOptions(ctx, doc)
		var rejection *MarketplaceRejection
		if !errors.As(err, &rejection) || rejection.Code != "plugin.build.invalidOptionsDocument" {
			t.Fatalf("%s err = %v, want plugin.build.invalidOptionsDocument", name, err)
		}
	}

	assertRejected("nil document", nil)
	assertRejected("empty document", json.RawMessage{})
	assertRejected("invalid ignoredPaths", json.RawMessage(`{"version":1,"systems":{},"ignoredPaths":["!"]}`))

	systems := make(map[string]any, 33)
	for i := range 33 {
		systems["tool-"+strconv.Itoa(i)] = map[string]any{}
	}
	tooManySystems, err := json.Marshal(map[string]any{"version": 1, "systems": systems})
	if err != nil {
		t.Fatal(err)
	}
	assertRejected("33 systems", tooManySystems)

	options := make(map[string]bool, 257)
	for i := range 257 {
		options["option-"+strconv.Itoa(i)] = true
	}
	tooManyOptions, err := json.Marshal(map[string]any{"version": 1, "systems": map[string]any{"tool": map[string]any{"options": options}}})
	if err != nil {
		t.Fatal(err)
	}
	assertRejected("257 options", tooManyOptions)

	instances := make(map[string]any, 257)
	for i := range 257 {
		instances["root-"+strconv.Itoa(i)] = map[string]any{}
	}
	tooManyRoots, err := json.Marshal(map[string]any{"version": 1, "systems": map[string]any{"tool": map[string]any{"instances": instances}}})
	if err != nil {
		t.Fatal(err)
	}
	assertRejected("257 roots", tooManyRoots)

	// linkedRoots are normalized (sorted, deduplicated, empty entries removed).
	linkedDoc := json.RawMessage(`{"version":1,"systems":{},"linkedRoots":{"beta":["z","a","z"],"empty":[]}}`)
	normalized, err := client.ValidateBuildProjectOptions(ctx, linkedDoc)
	if err != nil {
		t.Fatalf("linkedRoots normalization failed: %v", err)
	}
	var decoded struct {
		LinkedRoots map[string][]string `json:"linkedRoots"`
	}
	if err := json.Unmarshal(normalized, &decoded); err != nil {
		t.Fatal(err)
	}
	if got := decoded.LinkedRoots["beta"]; !slices.Equal(got, []string{"a", "z"}) {
		t.Fatalf("linkedRoots[beta] = %v, want [a z]", got)
	}
	if _, ok := decoded.LinkedRoots["empty"]; ok {
		t.Fatalf("expected empty linkedRoots entry to be omitted, got %v", decoded.LinkedRoots)
	}

	// Disconnected remote workspace context still validates locally without a session.
	remoteCtx := WithRemoteWorkspace(context.Background(), NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil))
	if _, err := client.ValidateBuildProjectOptions(remoteCtx, json.RawMessage(`{"version":1.0,"systems":{}}`)); err != nil {
		t.Fatalf("disconnected remote workspace validation failed: %v", err)
	}
}
