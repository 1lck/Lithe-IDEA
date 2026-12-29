//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestVisualGitLogStatusError captures the Git Log panel when git.status fails,
// confirming it shows the failure message and Retry button instead of NotRepository.
func TestVisualGitLogStatusError(t *testing.T) {
	statusErr := &core.Error{
		Command: "git.status",
		Code:    core.CodeProcessStartFailed,
		Message: "Could not inspect Git executable",
	}
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			requireTestGit(t)
			dir := t.TempDir()
			gitRun(t, dir, "init", "-b", "main")
			if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("hello\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, dir, "add", "readme.txt")
			gitRun(t, dir, "commit", "-m", "initial log commit")

			kernel := &toggleGitStatusKernel{
				gitKernel: gitKernel{Client: core.NewClient()},
				err:       statusErr,
			}
			h, _, shot := ellipsisVisual(t, kernel, look.theme, look.language, "gitlog-error")
			h.app.delays = logDelays{}
			h.open(dir)
			h.app.layout.gitTab = gitTabLog
			if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
				h.click(center(h.button(itemGit)))
			}
			h.await("loaded git status error", func() bool {
				p := h.app.project
				return p != nil && p.git.loaded && p.git.err != nil
			})
			h.settle()
			if !h.shows(h.app.text.Git.Retry) {
				t.Fatalf("expected Retry button %q", h.app.text.Git.Retry)
			}
			shot("status-failed")
		})
	}
}
