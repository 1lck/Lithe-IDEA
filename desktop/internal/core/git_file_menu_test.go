package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitFileMenuDecodesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/file-menu-context-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name     string          `json:"name"`
			Request  json.RawMessage `json:"request"`
			Expected json.RawMessage `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("missing file-menu-context fixture cases")
	}

	assertRoundTrip := func(t *testing.T, label string, raw json.RawMessage, decodeAndEncode func([]byte) ([]byte, error)) {
		t.Helper()
		var want map[string]any
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatalf("%s unmarshal want: %v", label, err)
		}
		want["root"] = "/repo"
		withRoot, err := json.Marshal(want)
		if err != nil {
			t.Fatalf("%s marshal want: %v", label, err)
		}
		encoded, err := decodeAndEncode(withRoot)
		if err != nil {
			t.Fatalf("%s round-trip: %v", label, err)
		}
		var got map[string]any
		if err := json.Unmarshal(encoded, &got); err != nil {
			t.Fatalf("%s unmarshal got: %v", label, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s mismatch:\n  got:  %s\n  want: %s", label, encoded, withRoot)
		}
	}

	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			assertRoundTrip(t, "request", tc.Request, func(input []byte) ([]byte, error) {
				var req gitResolveFileMenuRequest
				if err := json.Unmarshal(input, &req); err != nil {
					return nil, err
				}
				return json.Marshal(req)
			})
			assertRoundTrip(t, "expected", tc.Expected, func(input []byte) ([]byte, error) {
				var resp GitFileMenuContext
				if err := json.Unmarshal(input, &resp); err != nil {
					return nil, err
				}
				return json.Marshal(resp)
			})
		})
	}
}

func TestClientResolveGitFileMenu(t *testing.T) {
	repo := committedRepository(t)
	canonical, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	wantRoot := filepath.ToSlash(canonical)

	writeFile(t, filepath.Join(repo, ".gitignore"), "*.ignored\nignored_dir/\n")
	writeFile(t, filepath.Join(repo, "old.txt"), "rename body\n")
	runGit(t, repo, "add", ".gitignore", "old.txt")
	runGit(t, repo, "commit", "-m", "add ignore rules and old.txt")

	writeFile(t, filepath.Join(repo, "base.txt"), "modified\n")
	writeFile(t, filepath.Join(repo, "root.ignored"), "ignored\n")
	writeFile(t, filepath.Join(repo, "ignored_dir", "sub", "inside.txt"), "ignored\n")
	for i := 1; i <= 105; i++ {
		writeFile(t, filepath.Join(repo, "bulk", fmt.Sprintf("item-%03d.txt", i)), "bulk\n")
	}
	writeFile(t, filepath.Join(repo, "bulk", "a-sub", "deep.txt"), "deep\n")
	writeFile(t, filepath.Join(repo, "bulk", "a-skip.ignored"), "ignored\n")
	runGit(t, repo, "mv", "old.txt", "new.txt")

	client := NewClient()
	ctx := testContext(t)

	modified, err := client.ResolveGitFileMenu(ctx, repo, "base.txt", nil)
	if err != nil || modified == nil || modified.Menu == nil || modified.Menu.Change == nil {
		t.Fatalf("ResolveGitFileMenu(base.txt) = %+v, %v", modified, err)
	}
	if modified.Root != wantRoot || modified.Path != "base.txt" || modified.Ownership != "git" {
		t.Fatalf("base.txt identity = %+v, want root %q", modified, wantRoot)
	}
	wantModifiedActions := GitFileMenuActions{
		StageAndCommit: true, Stage: true, Unstage: false, ShowDiff: true, Annotate: true, Rollback: true,
	}
	if !modified.Menu.Tracked || modified.Menu.Ignored || modified.Menu.Change.Staged || !modified.Menu.Change.Worktree || modified.Menu.Actions != wantModifiedActions {
		t.Fatalf("base.txt menu = %+v, want tracked modified with %+v", modified.Menu, wantModifiedActions)
	}

	pendingModified, err := client.ResolveGitFileMenu(ctx, repo, "base.txt", []GitPendingStaging{{
		Root: repo, Stage: true, Paths: []string{"base.txt"},
	}})
	if err != nil || pendingModified == nil || pendingModified.Menu == nil || pendingModified.Menu.Change == nil {
		t.Fatalf("ResolveGitFileMenu(base.txt pending stage) = %+v, %v", pendingModified, err)
	}
	wantPendingModifiedActions := GitFileMenuActions{
		StageAndCommit: false, Stage: false, Unstage: true, ShowDiff: true, Annotate: true, Rollback: true,
	}
	if !pendingModified.Menu.Change.Staged || pendingModified.Menu.Change.Worktree || pendingModified.Menu.Actions != wantPendingModifiedActions {
		t.Fatalf("base.txt pending menu = %+v, want staged with %+v", pendingModified.Menu, wantPendingModifiedActions)
	}

	for _, ignoredPath := range []string{"root.ignored", "ignored_dir/sub/inside.txt", "bulk/a-skip.ignored"} {
		ignored, err := client.ResolveGitFileMenu(ctx, repo, ignoredPath, nil)
		if err != nil || ignored == nil || ignored.Menu == nil {
			t.Fatalf("ResolveGitFileMenu(%s) = %+v, %v", ignoredPath, ignored, err)
		}
		if ignored.Menu.Tracked || !ignored.Menu.Ignored || ignored.Menu.Change != nil || ignored.Menu.Actions != (GitFileMenuActions{}) {
			t.Fatalf("%s menu = %+v, want ignored with no change and no actions", ignoredPath, ignored.Menu)
		}
	}

	for _, bulkPath := range []string{"bulk/item-001.txt", "bulk/a-sub/deep.txt"} {
		untracked, err := client.ResolveGitFileMenu(ctx, repo, bulkPath, nil)
		if err != nil || untracked == nil || untracked.Menu == nil || untracked.Menu.Change == nil {
			t.Fatalf("ResolveGitFileMenu(%s) = %+v, %v", bulkPath, untracked, err)
		}
		wantUntrackedActions := GitFileMenuActions{
			StageAndCommit: true, Stage: true, Unstage: false, ShowDiff: true, Annotate: false, Rollback: true,
		}
		if untracked.Menu.Tracked || untracked.Menu.Ignored || !untracked.Menu.Change.Untracked || untracked.Menu.Change.Status != "??" || untracked.Menu.Actions != wantUntrackedActions {
			t.Fatalf("%s menu = %+v, want untracked ?? with %+v", bulkPath, untracked.Menu, wantUntrackedActions)
		}
	}

	renamed, err := client.ResolveGitFileMenu(ctx, repo, "new.txt", nil)
	if err != nil || renamed == nil || renamed.Menu == nil || renamed.Menu.Change == nil {
		t.Fatalf("ResolveGitFileMenu(new.txt) = %+v, %v", renamed, err)
	}
	wantRenameActions := GitFileMenuActions{
		StageAndCommit: false, Stage: false, Unstage: true, ShowDiff: true, Annotate: true, Rollback: true,
	}
	if !renamed.Menu.Tracked || renamed.Menu.Ignored || renamed.Menu.Change.Status != "R " || renamed.Menu.Change.OriginalPath != "old.txt" || !renamed.Menu.Change.Staged || renamed.Menu.Actions != wantRenameActions {
		t.Fatalf("new.txt menu = %+v, want staged rename from old.txt with %+v", renamed.Menu, wantRenameActions)
	}

	pendingUnstageRename, err := client.ResolveGitFileMenu(ctx, repo, "new.txt", []GitPendingStaging{{
		Root: repo, Stage: false, Paths: []string{"old.txt"},
	}})
	if err != nil || pendingUnstageRename == nil || pendingUnstageRename.Menu == nil || pendingUnstageRename.Menu.Change == nil {
		t.Fatalf("ResolveGitFileMenu(new.txt pending unstage) = %+v, %v", pendingUnstageRename, err)
	}
	wantPendingRenameActions := GitFileMenuActions{
		StageAndCommit: true, Stage: true, Unstage: false, ShowDiff: true, Annotate: true, Rollback: true,
	}
	if pendingUnstageRename.Menu.Change.Staged || !pendingUnstageRename.Menu.Change.Worktree || pendingUnstageRename.Menu.Actions != wantPendingRenameActions {
		t.Fatalf("new.txt pending unstage menu = %+v, want unstaged with %+v", pendingUnstageRename.Menu, wantPendingRenameActions)
	}

	outsideDir := plainDirectory(t)
	outside, err := client.ResolveGitFileMenu(ctx, outsideDir, "outside.txt", nil)
	if err != nil || outside != nil {
		t.Fatalf("ResolveGitFileMenu(outside) = %+v, %v; want nil, nil", outside, err)
	}
}
