package repo

// Whether a branch that was squashed or rebased into another is in it, by what
// it says rather than by its commits. From Alma's
// server-go/internal/herdr/landed_owner.go (see LICENSE.alma in catalog).

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// landedMaxStat is how many changes landedTimes looks at; the rest count on
// every chat.
const landedMaxStat = 1000

// landedTimes is when each change git status --porcelain listed was last
// written (ms), from top, the work tree's top folder: a deleted file's
// folder's time. 0 when it can't tell.
func landedTimes(top string, lines []string) []int64 {
	out := make([]int64, len(lines))
	for i, l := range lines {
		if i >= landedMaxStat || len(l) < 4 {
			continue
		}
		p := l[3:]
		if l[0] == 'R' || l[0] == 'C' {
			if _, after, ok := strings.Cut(p, " -> "); ok {
				p = after
			}
		}
		p = gitUnquote(p)
		if p == "" {
			continue
		}
		at := filepath.Join(top, filepath.FromSlash(strings.TrimSuffix(p, "/")))
		for {
			if fi, err := os.Lstat(at); err == nil {
				out[i] = fi.ModTime().UnixMilli()
				break
			}
			up := filepath.Dir(at)
			if up == at || len(up) < len(top) {
				break
			}
			at = up
		}
	}
	return out
}

// gitUnquote is a path as git quotes one with unusual characters in it:
// "a\tb" and octal bytes ("\303\251").
func gitUnquote(p string) string {
	if len(p) < 2 || p[0] != '"' || p[len(p)-1] != '"' {
		return p
	}
	if s, err := strconv.Unquote(p); err == nil {
		return s
	}
	return ""
}

// landedContentMax is the most lines changed on a branch that
// landsByContent reads; a bigger branch keeps merge-tree's answer.
const landedContentMax = 50_000

// landsByContent is whether every line HEAD added or removed since it left
// base is so in base too, or was so there once (base changed it again
// after a squash or rebase). A handful of lines out of a thousand may
// differ: main took the change and reworded a line of it.
func landsByContent(ctx context.Context, cwd, base, head, mb string) bool {
	diff := []string{"--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "-U0"}
	out, err := git(ctx, cwd, append(append([]string{"diff"}, diff...), mb, head)...)
	if err != nil {
		return false
	}
	ours := diffLineSet(out)
	if len(ours) == 0 {
		return false
	}
	if out, err = git(ctx, cwd, append(append([]string{"diff"}, diff...), base, head)...); err != nil {
		return false
	}
	missing := map[diffLine]bool{}
	paths := map[string]bool{}
	for k := range diffLineSet(out) {
		if ours[k] {
			missing[k] = true
			paths[k.path] = true
		}
	}
	if len(missing) == 0 {
		return true
	}
	if len(paths) > 200 {
		return false
	}
	args := append(append([]string{"log"}, diff...), "-p", "--format=", mb+".."+base, "--")
	for p := range paths {
		args = append(args, ":(literal)"+p)
	}
	if out, err = git(ctx, cwd, args...); err != nil {
		return false
	}
	was := diffLineSet(out)
	left := 0
	for k := range missing {
		if !was[k] {
			left++
		}
	}
	return left == 0 || (left <= 3 && left*1000 <= len(ours))
}

// shortstatLines is the insertions and deletions git diff --shortstat
// counts.
func shortstatLines(s string) int {
	n := 0
	for _, part := range strings.Split(strings.TrimSpace(s), ",") {
		f := strings.Fields(part)
		if len(f) >= 2 && (strings.HasPrefix(f[1], "insertion") || strings.HasPrefix(f[1], "deletion")) {
			v, _ := strconv.Atoi(f[0])
			n += v
		}
	}
	return n
}

// diffLine is a line a diff adds (+) or removes (-) in a file, trimmed.
type diffLine struct {
	path string
	sign byte
	text string
}

// diffLineSet is the lines a -U0 patch (git diff or git log -p) adds and
// removes, leaving out those too short to tell one change from another
// (fewer than four characters besides spaces).
func diffLineSet(patch string) map[diffLine]bool {
	out := map[diffLine]bool{}
	path, minus := "", ""
	header := false
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			header, path, minus = true, "", ""
			continue
		case header && strings.HasPrefix(l, "--- "):
			minus = diffPath(l[4:], "a/")
			continue
		case header && strings.HasPrefix(l, "+++ "):
			path = diffPath(l[4:], "b/")
			if path == "" {
				path = minus
			}
			continue
		case strings.HasPrefix(l, "@@"):
			header = false
			continue
		}
		if header || path == "" || l == "" || (l[0] != '+' && l[0] != '-') {
			continue
		}
		text := strings.TrimSpace(l[1:])
		n := 0
		for _, r := range text {
			if !unicode.IsSpace(r) {
				n++
			}
		}
		if n >= 4 {
			out[diffLine{path, l[0], text}] = true
		}
	}
	return out
}

// diffPath is a ---/+++ line's path without its a/ or b/; "" for /dev/null.
func diffPath(s, prefix string) string {
	s = gitUnquote(strings.TrimRight(s, "\t"))
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(s, prefix)
}
