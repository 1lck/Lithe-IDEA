package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

func TestAppendIgnoreFileRejectsSymlinks(t *testing.T) {
	for _, when := range []string{"existing", "dangling", "after read", "before creation"} {
		t.Run(when, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), ".gitignore")
			target := filepath.Join(t.TempDir(), "outside")
			if when != "dangling" {
				if err := os.WriteFile(target, []byte("# untouched\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			link := func() {
				t.Helper()
				if err := os.Symlink(target, file); err != nil {
					t.Skipf("cannot create symlink: %v", err)
				}
			}
			switch when {
			case "existing", "dangling":
				link()
			case "after read":
				if err := os.WriteFile(file, []byte("# untouched\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := appendIgnoreFile(file, func([]byte) (string, error) {
				switch when {
				case "existing", "dangling":
					t.Fatal("planned an append through a link")
				case "after read":
					if err := os.Remove(file); err != nil {
						t.Fatal(err)
					}
				}
				link()
				return "/out\n", nil
			})
			if err == nil {
				t.Fatal("accepted a symbolic link")
			}
			if got, err := os.Readlink(file); err != nil || got != target {
				t.Fatalf("link changed: %q, %v", got, err)
			}
			data, err := os.ReadFile(target)
			if when == "dangling" {
				if !os.IsNotExist(err) {
					t.Fatalf("dangling target: %q, %v", data, err)
				}
			} else if err != nil || string(data) != "# untouched\n" {
				t.Fatalf("link target changed: %q, %v", data, err)
			}
		})
	}
}

func TestAppendIgnoreFilePreservesConcurrentEdit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "exclude")
	if err := os.WriteFile(file, []byte("# original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := appendIgnoreFile(file, func([]byte) (string, error) {
		if err := os.WriteFile(file, []byte("# concurrent\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return "/out\n", nil
	})
	if err == nil {
		t.Fatal("accepted a stale ignore plan")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "# concurrent\n" {
		t.Fatalf("concurrent edit changed: %q, %v", got, err)
	}
}

func TestAppendIgnoreFileUsesCorePlan(t *testing.T) {
	commonDir := t.TempDir()
	file := filepath.Join(commonDir, "info", "exclude")
	client := core.NewClient()
	exclude := func(path string) {
		t.Helper()
		if err := appendIgnoreFile(file, func(existing []byte) (string, error) {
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

func TestAddToGitignoreReportsNestedNegation(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	if err := os.Mkdir(filepath.Join(dir, "reports"), 0o755); err != nil {
		t.Fatal(err)
	}
	const nested = "reports/.gitignore"
	const target = "reports/keep.log"
	for name, text := range map[string]string{nested: "!keep.log\n", target: "log\n", ".gitignore": "# kept\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", ".gitignore", nested)
	gitRun(t, dir, "commit", "-m", "keep the report")
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	h.app.addToGitignore(p, core.GitChange{Path: target, Untracked: true})
	h.await("conflicting ignore file named in failure", func() bool {
		for _, n := range h.app.notifications.list {
			if n.kind == ui.ToastError && strings.Contains(n.text, nested) {
				return true
			}
		}
		return false
	})
	h.settle()
	if got := gitRun(t, dir, "diff", "HEAD", "--", ".gitignore", nested); got != "" {
		t.Fatalf("changed ignore files despite negation: %s", got)
	}
	if got := gitRun(t, dir, "ls-files", "--others", "--exclude-standard", "--", target); got != target {
		t.Fatalf("untracked report = %q, want %q", got, target)
	}
}

func TestIgnoreOverridesFollowDirectoryPrecedence(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	client := core.NewClient()
	for _, tc := range []struct {
		name, parent, child string
		blocked             bool
	}{
		{"anchored parent", "!/b/*.log\n", "# unrelated\n", true},
		{"child wins", "!*.log\n", "*.log\n", false},
		{"unrelated negation", "!other.log\n", "!/b/file.log\n", false},
		{"last match wins", "", "!*.log\n/file.log\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for dir, rules := range map[string]string{"a": tc.parent, "a/b": tc.child} {
				if err := os.WriteFile(filepath.Join(root, dir, ".gitignore"), []byte(rules), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			err := checkIgnoreOverrides(t.Context(), client, nil, root, "a/b/file.log", true, false)
			if (err != nil) != tc.blocked || err != nil && !strings.Contains(err.Error(), "a/.gitignore") {
				t.Fatalf("override error = %v, want blocked = %v", err, tc.blocked)
			}
		})
	}
}

// TestAddToGitignoreAppendsToRootGitignore adds an untracked file to the repository's root
// .gitignore once, keeping what the file held, and Git stops listing it.
func TestAddToGitignoreAppendsToRootGitignore(t *testing.T) {
	requireTestGit(t)
	dir := newTestRepository(t)
	ignore := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(ignore, []byte("# kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".gitignore")
	gitRun(t, dir, "commit", "-m", "ignore file")
	if err := os.MkdirAll(filepath.Join(dir, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "out", "build.log"), []byte("log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &gitKernel{Client: core.NewClient()})
	p := h.openCommit(dir)
	add := func() {
		t.Helper()
		generation := p.gitStatusGeneration.Load()
		h.app.addToGitignore(p, core.GitChange{Path: "out/", Untracked: true})
		h.await("the .gitignore append and status reload", func() bool {
			read := p.currentGitStatusRead()
			return p.gitStatusGeneration.Load() > generation && read != nil && read.completed
		})
		h.settle()
	}
	add()
	add()
	data, err := os.ReadFile(ignore)
	if err != nil || string(data) != "# kept\n/out/\n" {
		t.Fatalf(".gitignore is %q, %v; want the old line and /out/ once", data, err)
	}
	if exclude, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); strings.Contains(string(exclude), "/out/") {
		t.Fatal("Add to .gitignore wrote info/exclude")
	}
	if got := gitRun(t, dir, "ls-files", "--others", "--exclude-standard", "--", "out"); got != "" {
		t.Fatalf("Git still lists %q as untracked", got)
	}
}
