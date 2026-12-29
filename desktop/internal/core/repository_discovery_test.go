package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestWorkspaceRepositoryDiscoveryUsesCoreRules(t *testing.T) {
	requireGit(t)
	root := plainDirectory(t)
	for _, name := range []string{"service-b", "service-a", ".cache/hidden"} {
		directory := filepath.Join(root, name)
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		runGit(t, directory, "init", "-q")
	}
	// A stale .git marker is not a usable repository and must not poison the list.
	writeFile(t, filepath.Join(root, "stale", ".git"), "gitdir: absent\n")
	result, err := NewClient().DiscoverWorkspaceRepositories(testContext(t), root)
	if err != nil {
		t.Fatal(err)
	}
	if result.Truncated || result.MaxDirectories == 0 || result.MaxDepth == 0 {
		t.Fatalf("unexpected discovery bounds: %+v", result)
	}
	serviceA := filepath.ToSlash(filepath.Join(root, "service-a"))
	want := []WorkspaceRepository{
		{Path: serviceA, ID: "service-a", Name: "service-a", Role: RepositoryNested},
		{Path: filepath.ToSlash(filepath.Join(root, "service-b")), ID: "service-b", Name: "service-b", Role: RepositoryNested},
	}
	if !reflect.DeepEqual(result.Repositories, want) {
		t.Fatalf("repositories = %#v, want %#v", result.Repositories, want)
	}
	nested := filepath.Join(root, "service-a", "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	result, err = NewClient().DiscoverWorkspaceRepositories(testContext(t), nested)
	containing := []WorkspaceRepository{{Path: serviceA, ID: "..", Name: "service-a", Role: RepositoryWorkspace}}
	if err != nil || !reflect.DeepEqual(result.Repositories, containing) {
		t.Fatalf("nested workspace repositories = %#v, error = %v; want %#v", result.Repositories, err, containing)
	}
}

func TestWorkspaceRepositoriesDecodesSharedFixtureAndTruncation(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("workspace/repositories-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                      `json:"name"`
			Response WorkspaceRepositoriesResult `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("missing workspace/repositories-v1.json cases")
	}
	for _, tc := range fixture.Cases {
		if tc.Response.MaxDirectories != 4096 || tc.Response.MaxDepth != 16 || tc.Response.Truncated {
			t.Fatalf("%s decoded unexpected bounds: %+v", tc.Name, tc.Response)
		}
		if len(tc.Response.Repositories) == 0 {
			t.Fatalf("%s decoded no repositories", tc.Name)
		}
	}

	requireGit(t)
	root := plainDirectory(t)
	deep := filepath.Join(root, "a")
	for range 18 {
		deep = filepath.Join(deep, "d")
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, deep, "init", "-q")

	result, err := NewClient().DiscoverWorkspaceRepositories(testContext(t), root)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated || result.MaxDepth != 16 || result.MaxDirectories != 4096 {
		t.Fatalf("expected truncated discovery beyond depth 16, got %+v", result)
	}
	if len(result.Repositories) != 0 {
		t.Fatalf("expected deep repository past maxDepth to be omitted, got %+v", result.Repositories)
	}
}

func TestWorkspaceRepositoryDiscoveryAppliesIndexingExclusionsAndFixtures(t *testing.T) {
	requireGit(t)
	data, err := os.ReadFile(contractfixture.CoreFixture("workspace/repository-visibility-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		IgnoredExclusionCases []struct {
			Name                    string   `json:"name"`
			Gitignore               string   `json:"gitignore"`
			ExcludedDirectories     []string `json:"excludedDirectories"`
			IndependentRepositories []string `json:"independentRepositories"`
			TrackedSubmodules       []string `json:"trackedSubmodules"`
			ExpectedRepositoryPaths []string `json:"expectedRepositoryPaths"`
		} `json:"ignoredExclusionCases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.IgnoredExclusionCases) == 0 {
		t.Fatal("repository-visibility-v1.json has no ignoredExclusionCases")
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.IgnoredExclusionCases {
		t.Run(tc.Name, func(t *testing.T) {
			base := t.TempDir()
			upstream := filepath.Join(base, "upstream")
			if err := os.MkdirAll(upstream, 0o755); err != nil {
				t.Fatal(err)
			}
			runGit(t, upstream, "init", "-q")
			runGit(t, upstream, "config", "user.name", "Fixture")
			runGit(t, upstream, "config", "user.email", "fixture@example.invalid")
			runGit(t, upstream, "config", "commit.gpgsign", "false")
			writeFile(t, filepath.Join(upstream, "lib.txt"), "submod\n")
			runGit(t, upstream, "add", "lib.txt")
			runGit(t, upstream, "commit", "-qm", "initial submod")

			root := filepath.Join(base, "workspace")
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatal(err)
			}
			runGit(t, root, "init", "-q")
			runGit(t, root, "config", "user.name", "Fixture")
			runGit(t, root, "config", "user.email", "fixture@example.invalid")
			runGit(t, root, "config", "commit.gpgsign", "false")
			writeFile(t, filepath.Join(root, "README.md"), "root\n")
			runGit(t, root, "add", "README.md")
			runGit(t, root, "commit", "-qm", "initial root")

			for _, submod := range tc.TrackedSubmodules {
				runGit(t, root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", upstream, submod)
			}
			if len(tc.TrackedSubmodules) > 0 {
				runGit(t, root, "commit", "-qm", "submodules")
			}

			for _, repo := range tc.IndependentRepositories {
				dir := filepath.Join(root, filepath.FromSlash(repo))
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				runGit(t, dir, "init", "-q")
			}
			if tc.Gitignore != "" {
				writeFile(t, filepath.Join(root, ".gitignore"), tc.Gitignore)
			}
			if len(tc.ExcludedDirectories) > 0 {
				status, err := client.ConfigureIndexing(ctx, root, "discovery-test", IndexingPolicy{
					ManualExcludedDirectories: tc.ExcludedDirectories,
					IncludedDirectories:       []string{},
					GitIgnoreEnabled:          true,
				}, false)
				if err != nil {
					t.Fatal(err)
				}
				defer client.ReleaseIndexing(ctx, root, "discovery-test", status.Revision)
			}

			got, err := client.DiscoverWorkspaceRepositories(ctx, root)
			if err != nil {
				t.Fatal(err)
			}
			gotIDs := make([]string, len(got.Repositories))
			for i, entry := range got.Repositories {
				gotIDs[i] = entry.ID
			}
			if !slices.Equal(gotIDs, tc.ExpectedRepositoryPaths) {
				t.Fatalf("discovered IDs = %v, want %v", gotIDs, tc.ExpectedRepositoryPaths)
			}
		})
	}
}

// The bridge passes discovery entries through and decodes Core's answer; the rules are the
// fixtures' and Core's.
func TestWorkspaceRepositorySelectionUsesCoreFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/workspace-repository-selection-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Repositories []WorkspaceRepository `json:"repositories"`
				Selected     string                `json:"selected"`
				// Chosen is nil when the case picks one repository, not several.
				Chosen *[]string `json:"chosen"`
			} `json:"request"`
			Response struct {
				Active   *string  `json:"active"`
				FellBack bool     `json:"fellBack"`
				Others   []string `json:"others"`
				Chosen   []string `json:"chosen"`
			} `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the selection fixture has no cases")
	}
	client := NewClient()
	for _, item := range fixture.Cases {
		t.Run(item.Name, func(t *testing.T) {
			want := WorkspaceRepositorySelection{FellBack: item.Response.FellBack, Others: item.Response.Others, Chosen: item.Response.Chosen}
			if item.Response.Active != nil {
				want.Active = *item.Response.Active
			}
			var got WorkspaceRepositorySelection
			var err error
			if item.Request.Chosen != nil {
				got, err = client.SelectWorkspaceRepositories(testContext(t), item.Request.Repositories, *item.Request.Chosen)
			} else {
				got, err = client.SelectWorkspaceRepository(testContext(t), item.Request.Repositories, item.Request.Selected)
			}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("selection = %#v, error = %v; want %#v", got, err, want)
			}
		})
	}
	duplicate := []WorkspaceRepository{
		{Path: "/w/a", ID: "a", Name: "a", Role: RepositoryNested},
		{Path: "/w/b", ID: "a", Name: "a", Role: RepositoryNested},
	}
	_, err = client.SelectWorkspaceRepository(testContext(t), duplicate, "")
	requireCode(t, err, CodeInvalidRequest)
}

// The bridge sends each repository's loaded history and decodes Core's merged rows; the order and
// the keys are the fixtures' and Core's.
func TestWorkspaceHistoryMergeUsesCoreFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/workspace-history-merge-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Repositories []WorkspaceHistory `json:"repositories"`
			} `json:"request"`
			Response WorkspaceHistoryMerge `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the merge fixture has no cases")
	}
	client := NewClient()
	for _, item := range fixture.Cases {
		t.Run(item.Name, func(t *testing.T) {
			got, err := client.MergeWorkspaceHistories(testContext(t), item.Request.Repositories)
			if err != nil || !reflect.DeepEqual(got, item.Response) {
				t.Fatalf("merge = %#v, error = %v; want %#v", got, err, item.Response)
			}
		})
	}
	repeated := []WorkspaceHistory{{ID: "a", Complete: true}, {ID: "a", Complete: true}}
	_, err = client.MergeWorkspaceHistories(testContext(t), repeated)
	requireCode(t, err, CodeInvalidRequest)
}

func TestWorkspaceChangeGroupsUseCoreFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/workspace-change-groups-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Repositories []WorkspaceRepositoryChanges `json:"repositories"`
			} `json:"request"`
			Response WorkspaceChangeGroups `json:"response"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the change group fixture has no cases")
	}
	client := NewClient()
	for _, item := range fixture.Cases {
		t.Run(item.Name, func(t *testing.T) {
			got, err := client.GroupWorkspaceChanges(testContext(t), item.Request.Repositories)
			if err != nil || !reflect.DeepEqual(got, item.Response) {
				t.Fatalf("groups = %#v, error = %v; want %#v", got, err, item.Response)
			}
		})
	}
}

func TestRepositoryColorAssignmentsUseCoreFixtures(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/repository-colors-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string                 `json:"name"`
			Request  RepositoryColorRequest `json:"request"`
			Expected RepositoryColors       `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	for _, item := range fixture.Cases {
		t.Run(item.Name, func(t *testing.T) {
			result, err := client.AssignRepositoryColors(testContext(t), item.Request)
			if err != nil || !reflect.DeepEqual(result, item.Expected) {
				t.Fatalf("assignments = %#v, error = %v; want %#v", result, err, item.Expected)
			}
		})
	}
	_, err = client.AssignRepositoryColors(testContext(t), RepositoryColorRequest{TotalCount: 2, RepositoryIDs: []string{"same", "same"}})
	requireCode(t, err, CodeInvalidRequest)
}
