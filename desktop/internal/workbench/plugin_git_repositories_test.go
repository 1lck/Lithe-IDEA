package workbench

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func gitRepositories(h *harness, root string) ([]pluginservice.GitRepository, error) {
	return callOnWindow(h, "repositories", func(ctx context.Context) ([]pluginservice.GitRepository, error) {
		return pluginWorkbench{app: h.app}.GitRepositories(ctx, root)
	})
}

// lithe/host/git/repositories finds the repository from a folder inside it, with every worktree,
// reads it again on each call, and keeps out of a workspace the user does not trust.
func TestPluginsReadTheRepositoryAndItsWorktrees(t *testing.T) {
	root, err := filepath.EvalSymlinks(newTestRepository(t))
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "service")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	detached := filepath.Join(filepath.Dir(root), "detached")
	gitRun(t, root, "worktree", "add", "--detach", detached)
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.open(folder)
	p := h.app.project
	h.settleChain()

	want := func(branch string) {
		t.Helper()
		found, err := gitRepositories(h, p.root)
		if err != nil {
			t.Fatal(err)
		}
		if want := []pluginservice.GitRepository{{Root: root, Branch: branch, Worktrees: []pluginservice.GitCheckout{
			{Root: root, Branch: branch}, {Root: detached},
		}}}; !reflect.DeepEqual(found, want) {
			t.Fatalf("repositories = %+v, want %+v", found, want)
		}
	}
	want("main")
	gitRun(t, root, "switch", "-c", "fix/cart")
	want("fix/cart")

	h.app.applyProjectTrust(p, false)
	if _, err := gitRepositories(h, p.root); hostErrorCode(err) != pluginhost.CodePermissionDenied {
		t.Fatalf("an untrusted workspace = %v", err)
	}
	if _, err := gitRepositories(h, t.TempDir()); hostErrorCode(err) != pluginservice.CodeContextExpired {
		t.Fatalf("another workspace = %v", err)
	}
}

func TestPluginsFindNoRepositoryOutsideOne(t *testing.T) {
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	h.settleChain()
	if found, err := gitRepositories(h, h.app.project.root); err != nil || len(found) != 0 {
		t.Fatalf("repositories = %+v, %v", found, err)
	}
}

// Git lists the main worktree of a submodule by its Git directory and a bare repository beside its
// worktrees; neither is a checkout.
func TestAPluginsRepositoryListsCheckouts(t *testing.T) {
	root := func(name string) string { return filepath.FromSlash("/work/" + name) }
	for _, test := range []struct {
		name      string
		checkout  string
		worktrees []core.GitWorktree
		want      pluginservice.GitRepository
	}{
		{"submodule", root("orders/lib"), []core.GitWorktree{{Path: root("orders/.git/modules/lib"), Branch: "refs/heads/main", IsPrimary: true}},
			pluginservice.GitRepository{Root: root("orders/lib"), Branch: "main", Worktrees: []pluginservice.GitCheckout{{Root: root("orders/lib"), Branch: "main"}}}},
		{"beside a bare repository", root("orders"), []core.GitWorktree{{Path: root("orders.git"), IsPrimary: true, IsBare: true}, {Path: root("orders"), Branch: "refs/heads/a/b", IsCurrent: true}},
			pluginservice.GitRepository{Root: root("orders"), Branch: "a/b", Worktrees: []pluginservice.GitCheckout{{Root: root("orders"), Branch: "a/b"}}}},
		{"not listed", root("orders"), nil,
			pluginservice.GitRepository{Root: root("orders"), Worktrees: []pluginservice.GitCheckout{{Root: root("orders")}}}},
	} {
		if got := gitRepositoryOf(test.checkout, test.worktrees); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s = %+v, want %+v", test.name, got, test.want)
		}
	}
}
