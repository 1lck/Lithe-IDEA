package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceSearchWarmBuildsAndReusesIndex(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("alpha.go", "package sample\nconst token = \"alphaNeedle\"\n")
	mustWrite("beta.txt", "betaNeedle visible file\n")
	mustWrite("customdir/hidden.txt", "hiddenNeedle file\n")
	mustWrite("large.txt", strings.Repeat("largeNeedle ", 128)+"\n")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := NewClient()
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if err := client.InvalidateWorkspaceSearch(cleanupCtx, root); err != nil {
			t.Errorf("cleanup InvalidateWorkspaceSearch failed: %v", err)
		}
	})

	base, err := client.WarmWorkspaceSearch(ctx, WorkspaceSearchIndexWarmRequest{Root: root})
	if err != nil {
		t.Fatalf("WarmWorkspaceSearch(default) failed: %v", err)
	}
	if base.FileCount != 4 || base.PostingCount <= 0 || base.SymbolCount != 0 || base.Rebuilt {
		t.Fatalf("base warm status = %+v, want fileCount=4 postingCount>0 symbolCount=0 rebuilt=false", base)
	}

	reused, err := client.WarmWorkspaceSearch(ctx, WorkspaceSearchIndexWarmRequest{Root: root})
	if err != nil {
		t.Fatalf("WarmWorkspaceSearch(reuse) failed: %v", err)
	}
	if reused != base {
		t.Fatalf("reused warm status = %+v, want %+v", reused, base)
	}

	filteredDir, err := client.WarmWorkspaceSearch(ctx, WorkspaceSearchIndexWarmRequest{
		Root:                 root,
		HiddenDirectoryNames: []string{"customdir"},
	})
	if err != nil {
		t.Fatalf("WarmWorkspaceSearch(hiddenDirectoryNames) failed: %v", err)
	}
	if filteredDir.FileCount != 3 {
		t.Fatalf("filteredDir.FileCount = %d, want 3", filteredDir.FileCount)
	}

	capped, err := client.WarmWorkspaceSearch(ctx, WorkspaceSearchIndexWarmRequest{
		Root:         root,
		MaxFileBytes: 128,
	})
	if err != nil {
		t.Fatalf("WarmWorkspaceSearch(maxFileBytes) failed: %v", err)
	}
	// Oversized files stay in the file inventory, while read_trigrams omits their postings.
	if capped.FileCount != 4 || capped.PostingCount >= base.PostingCount {
		t.Fatalf("capped warm status = %+v, want fileCount=4 and postingCount < %d", capped, base.PostingCount)
	}

	withIgnored, err := client.WarmWorkspaceSearch(ctx, WorkspaceSearchIndexWarmRequest{
		Root:           root,
		IncludeIgnored: true,
	})
	if err != nil {
		t.Fatalf("WarmWorkspaceSearch(includeIgnored) failed: %v", err)
	}
	if withIgnored.FileCount != 4 {
		t.Fatalf("withIgnored.FileCount = %d, want 4", withIgnored.FileCount)
	}

	page, err := client.SearchWorkspacePage(ctx, WorkspaceSearchRequest{
		Root:       root,
		Query:      "alphaNeedle",
		PageSize:   20,
		MaxResults: 20,
	})
	if err != nil {
		t.Fatalf("SearchWorkspacePage after warm failed: %v", err)
	}
	if len(page.Matches) != 1 || page.Matches[0].Path != "alpha.go" {
		t.Fatalf("SearchWorkspacePage matches = %+v, want alpha.go", page.Matches)
	}

	missing := filepath.Join(root, "does-not-exist")
	if _, err := client.WarmWorkspaceSearch(ctx, WorkspaceSearchIndexWarmRequest{Root: missing}); err == nil {
		t.Fatal("WarmWorkspaceSearch(missing root) succeeded, want CodeWorkspaceNotFound")
	} else {
		requireCode(t, err, CodeWorkspaceNotFound)
	}
}
