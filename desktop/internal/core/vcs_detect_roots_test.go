package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func vcsDetectTestManifest(pluginID, vcsID, markerName, markerType string) json.RawMessage {
	raw, err := json.Marshal(map[string]any{
		"schemaVersion":    0,
		"id":               pluginID,
		"displayName":      "Test " + vcsID,
		"version":          "1.0.0",
		"pluginAPIVersion": 0,
		"requires":         map[string]any{"vcsProviders": 0},
		"vendor": map[string]any{
			"id":                   "dev.lithe.test",
			"displayName":          "Test",
			"signatureRequirement": "publisherPackage",
		},
		"permissions":      []string{"languageServer.launch", "process.vcs"},
		"activationEvents": []string{"onVcsRoot:" + vcsID},
		"languages":        []any{},
		"vcsProviders": []map[string]any{{
			"id":          vcsID,
			"displayName": "Test " + vcsID,
			"detection": map[string]any{
				"markers": []map[string]any{{
					"name": markerName,
					"type": markerType,
				}},
			},
			"metadataPaths": []string{markerName},
			"launch":        map[string]any{"kind": "packaged", "path": "provider"},
			"mayUseNetwork": false,
		}},
	})
	if err != nil {
		panic(err)
	}
	return raw
}

func canonicalTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	return dir
}

func mkdirAll(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", p, err)
	}
	return p
}

func createSymlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", filepath.Dir(link), err)
	}
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, os.ErrPermission) {
			t.Skipf("symlink creation unavailable on Windows without developer mode/privilege: %v", err)
		}
		t.Fatalf("Symlink(%s -> %s): %v", link, target, err)
	}
}

func assertVcsOwners(t *testing.T, owners []VcsFileOwner, paths []string, want []*string) {
	t.Helper()
	if len(owners) != len(want) {
		t.Fatalf("len(owners) = %d, want %d (%+v)", len(owners), len(want), owners)
	}
	for i, owner := range owners {
		if owner.Path != paths[i] {
			t.Fatalf("owner[%d].Path = %q, want %q", i, owner.Path, paths[i])
		}
		if (owner.Root == nil) != (want[i] == nil) || (want[i] != nil && *owner.Root != *want[i]) {
			t.Fatalf("owner[%d] (%s) = %+v, want root %v", i, owner.Path, owner, want[i])
		}
	}
}

func TestVcsDetectRootsNestedMixedProvidersAmbiguousAndMappings(t *testing.T) {
	ws := canonicalTempDir(t)

	// Root Git working copy, nested provider working copy, and nested worktree/submodule .git file.
	mkdirAll(t, ws, ".git")
	mkdirAll(t, ws, "services", "legacy", ".fakevcs")
	mkdirAll(t, ws, "services", "legacy", "subgit")
	writeFile(t, filepath.Join(ws, "services", "legacy", "subgit", ".git"), "gitdir: ../.git/modules/subgit\n")
	mkdirAll(t, ws, "services", "legacy-other")

	// Ambiguous directory (both .git and .fakevcs) with an unambiguous deeper root using a file marker.
	mkdirAll(t, ws, "mixed", ".git")
	mkdirAll(t, ws, "mixed", ".fakevcs")
	writeFile(t, filepath.Join(ws, "mixed", "inner", ".altvcs"), "alt\n")

	// Child directory named "..repo" sits inside workspace (depth +1), not an enclosing ancestor.
	mkdirAll(t, ws, "..repo", ".fakevcs")

	// Hidden and VCS metadata directories must not be traversed for nested roots.
	mkdirAll(t, ws, ".git", "inside-metadata", ".fakevcs")
	mkdirAll(t, ws, ".worktrees", "hidden", ".fakevcs")

	// Depth limit is 8 subdirectories below workspace root: depth 8 is found, depth 9 is skipped.
	depth8 := mkdirAll(t, ws, "a", "b", "c", "d", "e", "f", "g", "h")
	mkdirAll(t, depth8, ".fakevcs")
	mkdirAll(t, depth8, "i", ".fakevcs")

	manifests := []json.RawMessage{
		vcsDetectTestManifest("dev.lithe.test.fakevcs", "fakevcs", ".fakevcs", "directory"),
		vcsDetectTestManifest("dev.lithe.test.altvcs", "altvcs", ".altvcs", "file"),
	}

	client := NewClient()
	detection, err := client.VcsDetectRoots(testContext(t), ws, manifests, nil)
	if err != nil {
		t.Fatalf("VcsDetectRoots() error = %v", err)
	}
	if detection.Truncated || len(detection.Rejected) != 0 || len(detection.Conflicts) != 0 {
		t.Fatalf("unexpected detection flags: truncated=%v rejected=%+v conflicts=%+v",
			detection.Truncated, detection.Rejected, detection.Conflicts)
	}

	wantRoots := []VcsRoot{
		{ID: "", Vcs: "git", Path: ws},
		{ID: "..repo", Vcs: "fakevcs", Path: filepath.Join(ws, "..repo")},
		{ID: "mixed/inner", Vcs: "altvcs", Path: filepath.Join(ws, "mixed", "inner")},
		{ID: "services/legacy", Vcs: "fakevcs", Path: filepath.Join(ws, "services", "legacy")},
		{ID: "services/legacy/subgit", Vcs: "git", Path: filepath.Join(ws, "services", "legacy", "subgit")},
		{ID: "a/b/c/d/e/f/g/h", Vcs: "fakevcs", Path: filepath.Join(ws, "a", "b", "c", "d", "e", "f", "g", "h")},
	}
	if len(detection.Roots) != len(wantRoots) {
		t.Fatalf("Roots = %+v, want %+v", detection.Roots, wantRoots)
	}
	for i, got := range detection.Roots {
		if got != wantRoots[i] {
			t.Fatalf("Roots[%d] = %+v, want %+v", i, got, wantRoots[i])
		}
	}

	if len(detection.Ambiguous) != 1 || detection.Ambiguous[0].ID != "mixed" ||
		len(detection.Ambiguous[0].Vcs) != 2 || detection.Ambiguous[0].Vcs[0] != "fakevcs" || detection.Ambiguous[0].Vcs[1] != "git" {
		t.Fatalf("Ambiguous = %+v, want [{ID:mixed Vcs:[fakevcs git]}]", detection.Ambiguous)
	}

	rootIDs := make([]string, len(detection.Roots))
	for i, r := range detection.Roots {
		rootIDs[i] = r.ID
	}
	ambigIDs := []string{detection.Ambiguous[0].ID}
	checkPaths := []string{
		"README.md",
		"services/legacy/file.txt",
		"services/legacy/subgit/file.txt",
		"services/legacy-other/file.txt",
		"mixed/file.txt",
		"mixed/inner/file.txt",
		"..repo/file.txt",
		"a/b/c/d/e/f/g/h/file.txt",
		"a/b/c/d/e/f/g/h/i/file.txt",
	}
	owners, err := client.VcsOwnerOf(testContext(t), rootIDs, ambigIDs, checkPaths)
	if err != nil {
		t.Fatalf("VcsOwnerOf() error = %v", err)
	}
	assertVcsOwners(t, owners, checkPaths, []*string{
		ownerRoot(""),
		ownerRoot("services/legacy"),
		ownerRoot("services/legacy/subgit"),
		ownerRoot(""),
		nil, // unmapped ambiguous directory does not fall back to ""
		ownerRoot("mixed/inner"),
		ownerRoot("..repo"),
		ownerRoot("a/b/c/d/e/f/g/h"),
		ownerRoot("a/b/c/d/e/f/g/h"),
	})

	// Mapping the ambiguous directory promotes it to a mapped root and reports unused stale mappings.
	mapped, err := client.VcsDetectRoots(testContext(t), ws, manifests, []VcsMapping{
		{ID: "mixed", Vcs: "fakevcs"},
		{ID: "stale", Vcs: "git"},
	})
	if err != nil {
		t.Fatalf("VcsDetectRoots(mapped) error = %v", err)
	}
	if len(mapped.Ambiguous) != 0 {
		t.Fatalf("mapped.Ambiguous = %+v, want empty", mapped.Ambiguous)
	}
	if len(mapped.UnusedMappings) != 1 || mapped.UnusedMappings[0] != (VcsMapping{ID: "stale", Vcs: "git"}) {
		t.Fatalf("mapped.UnusedMappings = %+v, want [{ID:stale Vcs:git}]", mapped.UnusedMappings)
	}
	foundMixed := false
	mappedRootIDs := make([]string, len(mapped.Roots))
	for i, r := range mapped.Roots {
		mappedRootIDs[i] = r.ID
		if r.ID == "mixed" {
			foundMixed = true
			if r.Vcs != "fakevcs" || !r.Mapped {
				t.Fatalf("mapped mixed root = %+v, want vcs=fakevcs mapped=true", r)
			}
		}
	}
	if !foundMixed {
		t.Fatalf("mapped.Roots missing 'mixed': %+v", mapped.Roots)
	}
	mappedOwners, err := client.VcsOwnerOf(testContext(t), mappedRootIDs, nil, []string{"mixed/file.txt", "mixed/inner/file.txt"})
	if err != nil {
		t.Fatalf("VcsOwnerOf(mapped) error = %v", err)
	}
	assertVcsOwners(t, mappedOwners, []string{"mixed/file.txt", "mixed/inner/file.txt"}, []*string{
		ownerRoot("mixed"),
		ownerRoot("mixed/inner"),
	})
}

func TestVcsDetectRootsEnclosingAncestorsAndDepthPrecedence(t *testing.T) {
	client := NewClient()
	manifests := []json.RawMessage{
		vcsDetectTestManifest("dev.lithe.test.fakevcs", "fakevcs", ".fakevcs", "directory"),
	}

	t.Run("stops_at_nearest_enclosing_ancestor", func(t *testing.T) {
		sandbox := canonicalTempDir(t)
		grandparent := mkdirAll(t, sandbox, "grandparent")
		parent := mkdirAll(t, grandparent, "parent")
		ws := mkdirAll(t, parent, "workspace")
		nested := mkdirAll(t, ws, "nested")
		mkdirAll(t, grandparent, ".git")
		mkdirAll(t, parent, ".fakevcs")
		mkdirAll(t, nested, ".git")

		detection, err := client.VcsDetectRoots(testContext(t), ws, manifests, nil)
		if err != nil {
			t.Fatalf("VcsDetectRoots() error = %v", err)
		}
		want := []VcsRoot{
			{ID: "..", Vcs: "fakevcs", Path: parent},
			{ID: "nested", Vcs: "git", Path: nested},
		}
		if len(detection.Roots) != len(want) || detection.Roots[0] != want[0] || detection.Roots[1] != want[1] {
			t.Fatalf("Roots = %+v, want %+v", detection.Roots, want)
		}
		paths := []string{"README.md", "nested/main.go", "nested-other/main.go"}
		owners, err := client.VcsOwnerOf(testContext(t), []string{"..", "nested"}, nil, paths)
		if err != nil {
			t.Fatalf("VcsOwnerOf() error = %v", err)
		}
		assertVcsOwners(t, owners, paths, []*string{
			ownerRoot(".."),
			ownerRoot("nested"),
			ownerRoot(".."),
		})
	})

	t.Run("grandparent_detected_when_parent_has_no_marker", func(t *testing.T) {
		sandbox := canonicalTempDir(t)
		grandparent := mkdirAll(t, sandbox, "grandparent")
		ws := mkdirAll(t, grandparent, "parent", "workspace")
		mkdirAll(t, grandparent, ".fakevcs")

		detection, err := client.VcsDetectRoots(testContext(t), ws, manifests, nil)
		if err != nil {
			t.Fatalf("VcsDetectRoots() error = %v", err)
		}
		want := []VcsRoot{{ID: "../..", Vcs: "fakevcs", Path: grandparent}}
		if len(detection.Roots) != 1 || detection.Roots[0] != want[0] {
			t.Fatalf("Roots = %+v, want %+v", detection.Roots, want)
		}
	})

	t.Run("workspace_marker_suppresses_enclosing_ancestor_lookup", func(t *testing.T) {
		sandbox := canonicalTempDir(t)
		parent := mkdirAll(t, sandbox, "parent")
		ws := mkdirAll(t, parent, "workspace")
		mkdirAll(t, parent, ".fakevcs")
		mkdirAll(t, ws, ".git")

		detection, err := client.VcsDetectRoots(testContext(t), ws, manifests, nil)
		if err != nil {
			t.Fatalf("VcsDetectRoots() error = %v", err)
		}
		want := []VcsRoot{{ID: "", Vcs: "git", Path: ws}}
		if len(detection.Roots) != 1 || detection.Roots[0] != want[0] {
			t.Fatalf("Roots = %+v, want %+v", detection.Roots, want)
		}
	})
}

func TestVcsDetectRootsSymlinkBoundaries(t *testing.T) {
	client := NewClient()
	manifests := []json.RawMessage{
		vcsDetectTestManifest("dev.lithe.test.fakevcs", "fakevcs", ".fakevcs", "directory"),
	}

	t.Run("symlinked_workspace_resolves_enclosing_and_nested_roots", func(t *testing.T) {
		sandbox := canonicalTempDir(t)
		realParent := mkdirAll(t, sandbox, "real-parent")
		realSub := mkdirAll(t, realParent, "sub")
		realNested := mkdirAll(t, realSub, "nested")
		mkdirAll(t, realParent, ".fakevcs")
		mkdirAll(t, realNested, ".git")

		decoyParent := mkdirAll(t, sandbox, "decoy-parent")
		mkdirAll(t, decoyParent, ".git")
		linkWS := filepath.Join(decoyParent, "link-ws")
		createSymlinkOrSkip(t, realSub, linkWS)

		detection, err := client.VcsDetectRoots(testContext(t), linkWS, manifests, nil)
		if err != nil {
			t.Fatalf("VcsDetectRoots(linkWS) error = %v", err)
		}
		want := []VcsRoot{
			{ID: "..", Vcs: "fakevcs", Path: realParent},
			{ID: "nested", Vcs: "git", Path: realNested},
		}
		if len(detection.Roots) != len(want) || detection.Roots[0] != want[0] || detection.Roots[1] != want[1] {
			t.Fatalf("Roots = %+v, want %+v", detection.Roots, want)
		}
		paths := []string{"top.txt", "nested/file.txt"}
		owners, err := client.VcsOwnerOf(testContext(t), []string{"..", "nested"}, nil, paths)
		if err != nil {
			t.Fatalf("VcsOwnerOf() error = %v", err)
		}
		assertVcsOwners(t, owners, paths, []*string{ownerRoot(".."), ownerRoot("nested")})
	})

	t.Run("symlinked_subdirectory_and_cycle_are_not_traversed", func(t *testing.T) {
		sandbox := canonicalTempDir(t)
		ws := mkdirAll(t, sandbox, "ws")
		external := mkdirAll(t, sandbox, "external-repo")
		mkdirAll(t, ws, ".git")
		realNested := mkdirAll(t, ws, "real-nested")
		mkdirAll(t, realNested, ".fakevcs")
		mkdirAll(t, external, ".fakevcs")
		mkdirAll(t, ws, "sub")

		createSymlinkOrSkip(t, external, filepath.Join(ws, "linked-external"))
		createSymlinkOrSkip(t, ws, filepath.Join(ws, "sub", "loop"))
		createSymlinkOrSkip(t, ".", filepath.Join(ws, "sub", "self"))

		var detection VcsDetection
		var err error
		finishesWithin(t, "vcs.detectRoots with symlink cycle", testDeadline, func() {
			detection, err = client.VcsDetectRoots(testContext(t), ws, manifests, nil)
		})
		if err != nil {
			t.Fatalf("VcsDetectRoots() error = %v", err)
		}
		if detection.Truncated {
			t.Fatalf("Truncated = true, want false")
		}
		want := []VcsRoot{
			{ID: "", Vcs: "git", Path: ws},
			{ID: "real-nested", Vcs: "fakevcs", Path: realNested},
		}
		if len(detection.Roots) != len(want) || detection.Roots[0] != want[0] || detection.Roots[1] != want[1] {
			t.Fatalf("Roots = %+v, want %+v", detection.Roots, want)
		}
	})

	t.Run("symlinked_markers_follow_target_and_ignore_dangling", func(t *testing.T) {
		sandbox := canonicalTempDir(t)
		ws := mkdirAll(t, sandbox, "ws")
		extDir := mkdirAll(t, sandbox, "ext-targets", "dir")
		extFile := filepath.Join(sandbox, "ext-targets", "gitfile")
		writeFile(t, extFile, "gitdir: /somewhere\n")

		linkedGitDir := mkdirAll(t, ws, "linked-git-dir")
		createSymlinkOrSkip(t, extDir, filepath.Join(linkedGitDir, ".git"))

		linkedGitFile := mkdirAll(t, ws, "linked-git-file")
		createSymlinkOrSkip(t, extFile, filepath.Join(linkedGitFile, ".git"))

		linkedFakeVcs := mkdirAll(t, ws, "linked-fakevcs")
		createSymlinkOrSkip(t, extDir, filepath.Join(linkedFakeVcs, ".fakevcs"))

		// Marker symlink pointing to wrong kind (file instead of directory) must be ignored.
		wrongKind := mkdirAll(t, ws, "wrong-kind-marker")
		createSymlinkOrSkip(t, extFile, filepath.Join(wrongKind, ".fakevcs"))

		// Dangling and self-referential marker symlinks must be ignored without hanging.
		dangling := mkdirAll(t, ws, "dangling-marker")
		createSymlinkOrSkip(t, filepath.Join(sandbox, "does-not-exist"), filepath.Join(dangling, ".git"))
		createSymlinkOrSkip(t, filepath.Join(sandbox, "does-not-exist"), filepath.Join(dangling, ".fakevcs"))

		loopMarker := mkdirAll(t, ws, "loop-marker")
		createSymlinkOrSkip(t, filepath.Join(loopMarker, ".fakevcs"), filepath.Join(loopMarker, ".fakevcs"))

		var detection VcsDetection
		var err error
		finishesWithin(t, "vcs.detectRoots with marker symlinks", testDeadline, func() {
			detection, err = client.VcsDetectRoots(testContext(t), ws, manifests, nil)
		})
		if err != nil {
			t.Fatalf("VcsDetectRoots() error = %v", err)
		}
		want := []VcsRoot{
			{ID: "linked-fakevcs", Vcs: "fakevcs", Path: linkedFakeVcs},
			{ID: "linked-git-dir", Vcs: "git", Path: linkedGitDir},
			{ID: "linked-git-file", Vcs: "git", Path: linkedGitFile},
		}
		if len(detection.Roots) != len(want) {
			t.Fatalf("Roots = %+v, want %+v", detection.Roots, want)
		}
		for i, got := range detection.Roots {
			if got != want[i] {
				t.Fatalf("Roots[%d] = %+v, want %+v", i, got, want[i])
			}
		}
	})
}
