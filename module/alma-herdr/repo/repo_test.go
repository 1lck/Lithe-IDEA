package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

type sandbox struct {
	t   *testing.T
	dir string
}

func (s sandbox) git(args ...string) {
	s.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = s.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		s.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (s sandbox) write(name, text string, at time.Time) {
	s.t.Helper()
	path := filepath.Join(s.dir, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		s.t.Fatal(err)
	}
}

// clone is a repository with one commit, which its remote has too.
func clone(t *testing.T) sandbox {
	t.Helper()
	root := t.TempDir()
	remote := sandbox{t, filepath.Join(root, "remote.git")}
	s := sandbox{t, filepath.Join(root, "work")}
	for _, d := range []string{remote.dir, s.dir} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	remote.git("init", "--bare", "-b", "main")
	s.git("init", "-b", "main")
	s.git("remote", "add", "origin", remote.dir)
	s.write("a.txt", "one line\n", time.Now())
	s.git("add", ".")
	s.git("commit", "-m", "first")
	s.git("push", "-u", "origin", "main")
	return s
}

func (s sandbox) want(r *Repos, state string, ahead, changes int) Folder {
	s.t.Helper()
	f, ok := r.Folder(context.Background(), s.dir)
	if !ok || f.State != state || f.Ahead != ahead || f.Changes != changes || f.Base != "origin/main" {
		s.t.Fatalf("got %+v, %v; want %s, %d ahead, %d changes", f.Landed, ok, state, ahead, changes)
	}
	return f
}

func TestFolder(t *testing.T) {
	s, r := clone(t), New()
	s.want(r, core.LandedIn, 0, 0)

	s.git("switch", "-c", "feature")
	s.write("b.txt", "a new file\n", time.Now())
	s.want(r, core.LandedDirty, 0, 1)
	s.git("add", ".")
	s.git("commit", "-m", "second")
	if f := s.want(r, core.LandedAhead, 1, 0); f.Branch != "feature" {
		t.Fatalf("branch %q", f.Branch)
	}

	// Squashed into main under another name, which then went on.
	s.git("switch", "main")
	s.git("merge", "--squash", "feature")
	s.git("commit", "-m", "squashed")
	s.write("b.txt", "a new file, reworded\n", time.Now())
	s.git("commit", "-am", "third")
	s.git("push")
	s.git("switch", "feature")
	s.want(r, core.LandedIn, 0, 0)

	if _, ok := r.Folder(context.Background(), t.TempDir()); ok {
		t.Fatal("a folder without a repository has a state")
	}
}

func TestChangesBelongToTheConversationThatWasAbout(t *testing.T) {
	s, r := clone(t), New()
	noon := time.Now().Add(-24 * time.Hour)
	s.write("a.txt", "changed at noon\n", noon)
	f := s.want(r, core.LandedDirty, 0, 1)
	for _, c := range []struct {
		name          string
		branch        string
		since, active time.Time
		state         string
	}{
		{"during", "main", noon.Add(-time.Hour), noon.Add(time.Hour), core.LandedDirty},
		{"just after it moved", "", noon.Add(-time.Hour), noon.Add(-time.Minute), core.LandedDirty},
		{"over before", "main", noon.Add(-2 * time.Hour), noon.Add(-time.Hour), core.LandedIn},
		{"begun after", "main", noon.Add(time.Hour), noon.Add(2 * time.Hour), core.LandedIn},
		{"times not known", "main", time.Time{}, time.Time{}, core.LandedDirty},
	} {
		if l, ok := f.For(c.branch, c.since, c.active); !ok || l.State != c.state {
			t.Errorf("%s: %+v, %v", c.name, l, ok)
		}
	}
	if _, ok := f.For("other", time.Time{}, time.Time{}); ok {
		t.Error("a conversation on another branch has the folder's state")
	}
}

func TestParsePullRequest(t *testing.T) {
	const pr = `{"number":5,"url":"https://github.com/o/r/pull/5","title":"T","state":"OPEN","headRefName":"b","headRefOid":"abc","baseRefName":"main","isCrossRepository":%CROSS%,
		"statusCheckRollup":[{"status":"COMPLETED","conclusion":"SUCCESS"},{"state":"PENDING"},{"status":"COMPLETED","conclusion":"%LAST%"}]}`
	parse := func(branch, cross, last string) pullRequest {
		t.Helper()
		raw := []byte(strings.NewReplacer("%CROSS%", cross, "%LAST%", last).Replace(pr))
		got, err := parsePullRequest(raw, branch)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := parse("b", "false", "SKIPPED"); !got.found || got.Number != 5 || got.Checks != core.ChecksPending || got.head != "abc" || got.keep() != 30*time.Second {
		t.Fatalf("%+v", got)
	}
	if got := parse("b", "false", "TIMED_OUT"); got.Checks != core.ChecksFailed {
		t.Fatalf("checks %q", got.Checks)
	}
	if parse("b", "true", "SUCCESS").found || parse("other", "false", "SUCCESS").found {
		t.Fatal("took the pull request of another branch")
	}
}
