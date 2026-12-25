// Package repo tells what became of the work in a folder: whether its branch is
// in the default branch of the remote, and which pull request it is on. A
// conversation shows it, so that changes nobody committed or merged are not
// forgotten.
//
// It follows Alma's server-go/internal/herdr (landed.go, landed_owner.go and
// prs.go) and asks nothing but git and gh, which the user signed in.
package repo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"alma-herdr/catalog"
	"alma-herdr/core"
)

var errMissing = errors.New("program not found")

func run(ctx context.Context, dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if _, err := os.Stat(dir); err != nil {
		return "", err
	}
	cmd := catalog.Command(ctx, name, args...)
	if cmd == nil {
		return "", errMissing
	}
	cmd.Dir = dir
	cmd.Env = append(cmd.Env, "GH_PROMPT_DISABLED=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	return string(out), err
}

// git takes no optional locks, so that a status never holds the index an agent
// wants to commit with.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	return run(ctx, dir, "git", append([]string{"--no-optional-locks"}, args...)...)
}

// Folder is the state of a folder: its branch against the default branch, and
// when each change that is not committed was written.
type Folder struct {
	core.Landed
	Common string // the git folder that all worktrees of the repository share
	times  []int64
}

// Repos remembers what it was told, by commit, and asks git and gh again only
// for what may have changed.
type Repos struct {
	mu     sync.Mutex
	aheads map[string]int // base and head → commits still missing in base
	prs    map[string]pullRequest
	ghDown time.Time // gh is not signed in or not installed: until when to leave it
}

func New() *Repos {
	return &Repos{aheads: map[string]int{}, prs: map[string]pullRequest{}}
}

// Folder reads dir; ok is false when it is not in a repository with a remote.
func (r *Repos) Folder(ctx context.Context, dir string) (f Folder, ok bool) {
	out, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel", "--abbrev-ref", "HEAD")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if err != nil || len(lines) < 3 {
		return f, false
	}
	top := lines[1]
	f.Common = lines[0]
	if f.Branch = lines[2]; f.Branch == "HEAD" {
		f.Branch = ""
	}
	if f.Base = defaultBranch(ctx, dir); f.Base == "" {
		return f, false
	}
	status, err := git(ctx, dir, "status", "--porcelain")
	if err != nil {
		return f, false
	}
	var changes []string
	for l := range strings.SplitSeq(status, "\n") {
		if strings.TrimSpace(l) != "" {
			changes = append(changes, l)
		}
	}
	f.Changes, f.times = len(changes), landedTimes(top, changes)
	f.Ahead = r.ahead(ctx, dir, f.Base)
	f.State = stateOf(f.Changes, f.Ahead)
	return f, true
}

func stateOf(changes, ahead int) string {
	switch {
	case changes > 0:
		return core.LandedDirty
	case ahead > 0:
		return core.LandedAhead
	}
	return core.LandedIn
}

func defaultBranch(ctx context.Context, dir string) string {
	if out, err := git(ctx, dir, "symbolic-ref", "--short", "-q", "refs/remotes/origin/HEAD"); err == nil {
		if h := strings.TrimSpace(out); strings.HasPrefix(h, "origin/") {
			return h
		}
	}
	for _, ref := range []string{"origin/main", "origin/master"} {
		if _, err := git(ctx, dir, "rev-parse", "--verify", "-q", ref+"^{commit}"); err == nil {
			return ref
		}
	}
	return ""
}

// ahead is how many commits of HEAD are not in base, which is none when they are
// there under other names. The answer follows from the two commits alone.
func (r *Repos) ahead(ctx context.Context, dir, base string) int {
	out, err := git(ctx, dir, "rev-parse", base+"^{commit}", "HEAD^{commit}")
	key := strings.TrimSpace(out)
	if err != nil {
		return 0
	}
	r.mu.Lock()
	n, known := r.aheads[key]
	r.mu.Unlock()
	if known {
		return n
	}
	out, err = git(ctx, dir, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		return 0
	}
	if n, err = strconv.Atoi(strings.TrimSpace(out)); err != nil {
		return 0
	}
	if n > 0 && landedByContent(ctx, dir, base) {
		n = 0
	}
	if ctx.Err() == nil {
		r.mu.Lock()
		if len(r.aheads) > 1000 {
			clear(r.aheads)
		}
		r.aheads[key] = n
		r.mu.Unlock()
	}
	return n
}

// landedByContent reports whether base already says what HEAD does: merging the
// two leaves base as it is, or every line of HEAD is or was in it.
func landedByContent(ctx context.Context, dir, base string) bool {
	if out, err := git(ctx, dir, "merge-tree", "--write-tree", base, "HEAD"); err == nil {
		merged, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
		if tree, err := git(ctx, dir, "rev-parse", base+"^{tree}"); err == nil && merged != "" && merged == strings.TrimSpace(tree) {
			return true
		}
	}
	from, err := git(ctx, dir, "merge-base", base, "HEAD")
	if from = strings.TrimSpace(from); err != nil || from == "" {
		return false
	}
	stat, err := git(ctx, dir, "diff", "--shortstat", from, "HEAD")
	return err == nil && shortstatLines(stat) <= landedContentMax && landsByContent(ctx, dir, base, "HEAD", from)
}

// ownSlack is how far outside a conversation's time a change may have been
// written and still be its.
const ownSlack = 2 * time.Minute

// For is the folder as a conversation has it that ran from since to active.
// Many can share a folder; a change counts only for those that were about when
// it was last written. A conversation on another branch has no state.
func (f Folder) For(branch string, since, active time.Time) (core.Landed, bool) {
	if branch != "" && branch != f.Branch {
		return core.Landed{}, false
	}
	l := f.Landed
	if l.Changes == 0 || since.IsZero() && active.IsZero() || len(f.times) != l.Changes {
		return l, true
	}
	own := 0
	for _, ms := range f.times {
		at := time.UnixMilli(ms)
		if ms <= 0 || (since.IsZero() || !at.Before(since.Add(-ownSlack))) && (active.IsZero() || !at.After(active.Add(ownSlack))) {
			own++
		}
	}
	l.Changes = own
	l.State = stateOf(own, l.Ahead)
	return l, true
}

func stderrOf(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(bytes.TrimSpace(exit.Stderr))
	}
	return ""
}
