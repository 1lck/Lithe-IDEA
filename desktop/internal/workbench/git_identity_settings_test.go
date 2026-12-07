package workbench

import (
	"context"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func initWorkbenchGitRepo(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v (%s)", err, out)
	}
}

func TestAppGitIdentityPropagatesTrustAndAtomicProjectSnapshot(t *testing.T) {
	repo := t.TempDir()
	initWorkbenchGitRepo(t, repo)

	a := &App{
		kernel: &testKernel{Client: core.NewClient()},
		store:  store.At(t.TempDir()),
	}
	var allowed atomic.Bool
	allowed.Store(false)
	a.gitProject.Store(&gitSettingsProject{
		root:    repo,
		remote:  false,
		allowed: allowed.Load,
	})

	src := appGitIdentity{app: a}
	untrustedCtx, cancelUntrusted := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelUntrusted()

	// Safe Mode (untrusted workspace) must reject repository inspection.
	if _, err := src.Inspect(untrustedCtx, core.GitIdentityLocal); !core.IsGitUntrustedWorkspace(err) {
		t.Fatalf("untrusted Inspect err = %v, want IsGitUntrustedWorkspace", err)
	}

	// Storing executable path immediately updates lock-free atomic snapshot.
	if got := a.storeGitExecutable("/custom/git"); got != "/custom/git" || a.gitExecutablePath() != "/custom/git" {
		t.Fatalf("gitExecutablePath() = %q, want /custom/git", a.gitExecutablePath())
	}
	a.storeGitExecutable("")

	// Trusting the project allows inspection to succeed; verify lock-free snapshot stays race-free
	// under concurrent open/close stores.
	allowed.Store(true)
	var wg sync.WaitGroup
	otherRepo := t.TempDir()
	initWorkbenchGitRepo(t, otherRepo)
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				a.gitProject.Store(&gitSettingsProject{root: filepath.Clean(repo), allowed: allowed.Load})
				a.gitProject.Store(&gitSettingsProject{root: filepath.Clean(otherRepo), allowed: allowed.Load})
			}
		}
	}()
	for i := 0; i < 2; i++ {
		callCtx, cancelCall := context.WithTimeout(t.Context(), 10*time.Second)
		_, err := src.Inspect(callCtx, core.GitIdentityLocal)
		cancelCall()
		if err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("concurrent Inspect failed: %v", err)
		}
	}
	close(stop)
	wg.Wait()
}
