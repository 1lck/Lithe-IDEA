package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

// declaredFoldersManifest is the contract's static build system fixture under the fictional
// plugin id, its layout hiding the folders named names.
func declaredFoldersManifest(t *testing.T, id string, names ...string) json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(contractfixture.Path("fixtures/build-systems/build-static-file.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["id"] = id
	systems, _ := manifest["buildSystems"].([]any)
	if len(systems) == 0 {
		t.Fatal("the build system fixture declares no build system")
	}
	system := systems[0].(map[string]any)
	layout, _ := system["layout"].(map[string]any)
	if layout == nil {
		layout = map[string]any{}
	}
	layout["hiddenDirectoryNames"] = names
	system["layout"] = layout
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// matchPaths is the files a search for the needle finds in root.
func matchPaths(t *testing.T, client *Client, ctx context.Context, root string) []string {
	t.Helper()
	matches, err := client.SearchWorkspace(ctx, WorkspaceSearchRequest{Root: root, Query: "distinctive needle", MaxResults: 20})
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{}
	for _, match := range matches {
		paths = append(paths, match.Path)
	}
	return paths
}

// Core skips its own worktree folders and plugin-declared generated folders in workspace search,
// while keeping them browsable as auto-excluded directories in the project tree unless
// IncludeExcluded is false. Metadata-hidden entries such as .git and .DS_Store stay hidden from
// the project tree unless IncludeHidden is true. A manifest Core rejects hides nothing, and an
// empty call clears auto-exclusion for plugin-declared folders.
func TestWorkspaceVisibilityHidesTheFoldersPluginsDeclare(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"fixture-out", "nested/Fixture-Out", ".worktrees", ".git", "src"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "hidden.txt"), []byte("distinctive needle"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("meta"), 0o600); err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	ctx := testContext(t)
	t.Cleanup(func() {
		if _, err := client.ConfigureVisibility(context.Background(), nil); err != nil {
			t.Errorf("clearing the hidden folders: %v", err)
		}
	})

	configuration, err := client.ConfigureVisibility(ctx, []json.RawMessage{
		declaredFoldersManifest(t, "dev.lithe.test.declared-folders", "fixture-out"),
		declaredFoldersManifest(t, "dev.lithe.test.invalid-folder-name", "fixture/out"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(configuration.HiddenDirectoryNames, []string{"fixture-out"}) || len(configuration.Rejected) != 1 || configuration.Rejected[0].Index != 1 {
		t.Fatalf("configureVisibility = %+v", configuration)
	}
	// Default project tree hides metadata (.git, .DS_Store) and keeps .worktrees and
	// plugin-declared generated folders browsable as autoExcluded.
	listings, err := client.ListDirectories(ctx, root, []string{"", "nested"})
	if err != nil || len(listings) != 2 {
		t.Fatalf("default listings = %+v, %v", listings, err)
	}
	var rootNames []string
	autoExcluded := map[string]bool{}
	for _, child := range listings[0].Children {
		rootNames = append(rootNames, child.Name)
		if child.AutoExcluded {
			autoExcluded[child.Name] = true
		}
	}
	if !reflect.DeepEqual(rootNames, []string{".worktrees", "fixture-out", "nested", "src"}) {
		t.Fatalf("default root entries = %v", rootNames)
	}
	if !autoExcluded[".worktrees"] || !autoExcluded["fixture-out"] || autoExcluded["src"] {
		t.Fatalf("autoExcluded flags = %v", autoExcluded)
	}
	if len(listings[1].Children) != 1 || listings[1].Children[0].Name != "Fixture-Out" || !listings[1].Children[0].AutoExcluded {
		t.Fatalf("nested entries = %+v, want Fixture-Out marked autoExcluded", listings[1].Children)
	}

	// Hiding excluded directories omits .worktrees and plugin-declared generated folders.
	noExcluded, err := client.ListDirectoriesWithOptions(ctx, root, []string{"", "nested"}, DirectoryListingOptions{
		IncludeHidden:   false,
		IncludeExcluded: false,
	})
	if err != nil || len(noExcluded) != 2 {
		t.Fatalf("no-excluded listings = %+v, %v", noExcluded, err)
	}
	var visibleNames []string
	for _, child := range noExcluded[0].Children {
		visibleNames = append(visibleNames, child.Name)
	}
	if !reflect.DeepEqual(visibleNames, []string{"nested", "src"}) {
		t.Fatalf("no-excluded root entries = %v", visibleNames)
	}
	if len(noExcluded[1].Children) != 0 {
		t.Fatalf("no-excluded nested entries = %+v, want empty", noExcluded[1].Children)
	}

	// Showing hidden entries reveals .git and .DS_Store marked hidden even when excluded folders are hidden.
	withHidden, err := client.ListDirectoriesWithOptions(ctx, root, []string{""}, DirectoryListingOptions{
		IncludeHidden:   true,
		IncludeExcluded: false,
	})
	if err != nil || len(withHidden) != 1 {
		t.Fatalf("with-hidden listings = %+v, %v", withHidden, err)
	}
	hiddenSeen := map[string]bool{}
	for _, child := range withHidden[0].Children {
		if child.Hidden {
			hiddenSeen[child.Name] = true
		}
	}
	if !hiddenSeen[".git"] || !hiddenSeen[".DS_Store"] {
		t.Fatalf("hidden entries = %v, want .git and .DS_Store", hiddenSeen)
	}

	// Workspace search still skips both .worktrees and plugin-declared generated folders.
	if got := matchPaths(t, client, ctx, root); !reflect.DeepEqual(got, []string{"src/hidden.txt"}) {
		t.Fatalf("search matches = %v", got)
	}

	cleared, err := client.ConfigureVisibility(ctx, nil)
	if err != nil || len(cleared.HiddenDirectoryNames) != 0 || len(cleared.Rejected) != 0 {
		t.Fatalf("clearing = %+v, %v", cleared, err)
	}
	afterClear, err := client.ListDirectoriesWithOptions(ctx, root, []string{""}, DirectoryListingOptions{
		IncludeHidden:   false,
		IncludeExcluded: false,
	})
	if err != nil || len(afterClear) != 1 {
		t.Fatalf("after clearing = %+v, %v", afterClear, err)
	}
	var afterNames []string
	for _, child := range afterClear[0].Children {
		afterNames = append(afterNames, child.Name)
	}
	if !reflect.DeepEqual(afterNames, []string{"fixture-out", "nested", "src"}) {
		t.Fatalf("root entries after clearing = %v", afterNames)
	}
	if got := matchPaths(t, client, ctx, root); len(got) != 3 {
		t.Fatalf("search matches after clearing = %v, want the three visible files", got)
	}
}
