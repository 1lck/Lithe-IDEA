package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

func TestAppendInfoExcludeUsesCorePlan(t *testing.T) {
	commonDir := t.TempDir()
	file := filepath.Join(commonDir, "info", "exclude")
	client := core.NewClient()
	exclude := func(path string) {
		t.Helper()
		if err := appendInfoExclude(commonDir, func(existing []byte) (string, error) {
			return client.GitLocalExcludePlan(t.Context(), path, existing, false)
		}); err != nil {
			t.Fatalf("exclude %q: %v", path, err)
		}
	}
	check := func(want string) {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil || string(data) != want {
			t.Fatalf("read exclude file: %q, %v; want %q", data, err, want)
		}
	}
	exclude("build/")
	check("/build/\n")

	// Keep an older desktop rule and undecodable comment bytes intact.
	previous := "/file with space.txt\r\n# comment \xff"
	if err := os.WriteFile(file, []byte(previous), 0o644); err != nil {
		t.Fatal(err)
	}
	exclude("file with space.txt")
	check(previous)
	exclude("reports/file[1].txt")
	exclude("reports/file[1].txt")
	check(previous + "\n/reports/file\\[1\\].txt\n")
}

func TestExcludeLocallyRespectsRepositoryIgnoreCase(t *testing.T) {
	requireTestGit(t)
	for _, tc := range []struct {
		name        string
		ignoreCase  string
		beforeGit   string
		wantExclude string
	}{
		{
			name:        "ignoreCase=true",
			ignoreCase:  "true",
			beforeGit:   "output.log",
			wantExclude: "/output.log\n!/OUTPUT*.LOG\n/output.log\n",
		},
		{
			name:        "ignoreCase=false",
			ignoreCase:  "false",
			beforeGit:   "",
			wantExclude: "/output.log\n!/OUTPUT*.LOG\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			gitRun(t, dir, "init")
			gitRun(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
			gitRun(t, dir, "config", "core.excludesFile", ".git/no-global-excludes")
			gitRun(t, dir, "config", "core.ignoreCase", tc.ignoreCase)
			if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("init\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitRun(t, dir, "add", "tracked.txt")
			gitRun(t, dir, "commit", "-m", "initial")

			excludePath := filepath.Join(dir, ".git", "info", "exclude")
			if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
				t.Fatal(err)
			}
			initialExclude := "/output.log\n!/OUTPUT*.LOG\n"
			if err := os.WriteFile(excludePath, []byte(initialExclude), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "output.log"), []byte("log\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := gitRun(t, dir, "ls-files", "--others", "--exclude-standard", "--", "output.log"); got != tc.beforeGit {
				t.Fatalf("untracked output.log before exclude = %q, want %q", got, tc.beforeGit)
			}

			h := newHarness(t, &gitKernel{Client: core.NewClient()})
			p := h.openCommit(dir)
			wantNotice := i18n.SharedFormat(h.app.language(), "desktop.git.excludeDone", map[string]string{"path": "output.log"})
			excludeNoticeCount := func() int {
				for _, n := range h.app.notifications.list {
					if n.text == wantNotice && n.kind == ui.ToastSuccess {
						return n.count
					}
				}
				return 0
			}
			runExclude := func() {
				t.Helper()
				countBefore := excludeNoticeCount()
				genBefore := p.gitStatusGeneration.Load()
				h.app.excludeLocally(p, core.GitChange{Path: "output.log"})
				h.await("local exclusion and status reload", func() bool {
					read := p.currentGitStatusRead()
					return excludeNoticeCount() > countBefore && p.gitStatusGeneration.Load() > genBefore && read != nil && read.completed
				})
				h.settle()
			}

			runExclude()
			gotData, err := os.ReadFile(excludePath)
			if err != nil {
				t.Fatal(err)
			}
			if string(gotData) != tc.wantExclude {
				t.Fatalf("info/exclude after excludeLocally = %q, want %q", string(gotData), tc.wantExclude)
			}
			if got := gitRun(t, dir, "ls-files", "--others", "--exclude-standard", "--", "output.log"); got != "" {
				t.Fatalf("untracked output.log after exclude = %q, want empty", got)
			}
			if slices.ContainsFunc(p.git.status.Changes, func(ch core.GitChange) bool { return ch.Path == "output.log" }) {
				t.Fatalf("status still lists output.log after exclude: %+v", p.git.status.Changes)
			}

			// Calling excludeLocally a second time must not duplicate the rule.
			runExclude()
			gotAgain, err := os.ReadFile(excludePath)
			if err != nil {
				t.Fatal(err)
			}
			if string(gotAgain) != tc.wantExclude {
				t.Fatalf("info/exclude after repeated excludeLocally = %q, want %q", string(gotAgain), tc.wantExclude)
			}
		})
	}
}
