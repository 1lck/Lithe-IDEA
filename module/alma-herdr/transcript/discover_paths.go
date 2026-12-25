package transcript

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	reDirSeps       = regexp.MustCompile(`[/\\:]`)
	reLeadSep       = regexp.MustCompile(`^[/\\]`)
	rePiSessionFile = regexp.MustCompile(`^(\d{4}-\d\d-\d\d)T(\d\d)-(\d\d)-(\d\d)-(\d{3})Z_([0-9A-Za-z_-]+)\.jsonl$`)
)

// ClaudeProjectDir encodes a working directory into Claude Code's project
// folder name under ~/.claude/projects/<encoded-cwd> (non-alphanumeric runes
// become '-').
func ClaudeProjectDir(cwd string) string {
	var b strings.Builder
	for _, r := range cwd {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r > 0xFFFF:
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// PiSessionDirName encodes a working directory into pi's session folder name
// (`--a-b--`).
func PiSessionDirName(cwd string) string {
	clean := reLeadSep.ReplaceAllString(cwd, "")
	return "--" + reDirSeps.ReplaceAllString(clean, "-") + "--"
}

// OmpSessionDirName encodes a working directory into omp's session folder name:
// under tmp -> `-tmp-a-b`, under home -> `-a-b` (or `-`), elsewhere `--a-b--`.
func OmpSessionDirName(cwd, home, tmp string) string {
	named := func(prefix, rel string) string {
		e := reDirSeps.ReplaceAllString(rel, "-")
		if e == "" {
			return prefix
		}
		if strings.HasSuffix(prefix, "-") {
			return prefix + e
		}
		return prefix + "-" + e
	}
	if tmp != "" {
		if rel, ok := posixUnderRoot(tmp, cwd); ok {
			return named("-tmp", rel)
		}
	}
	if home != "" {
		if rel, ok := posixUnderRoot(home, cwd); ok {
			return named("-", rel)
		}
	}
	return PiSessionDirName(cwd)
}

func posixUnderRoot(root, p string) (string, bool) {
	r := path.Clean(strings.ReplaceAll(root, `\`, "/"))
	t := path.Clean(strings.ReplaceAll(p, `\`, "/"))
	if r == t {
		return "", true
	}
	prefix := strings.TrimRight(r, "/") + "/"
	if strings.HasPrefix(t, prefix) {
		return t[len(prefix):], true
	}
	return "", false
}

// ParsePiSessionFilename extracts the session ID and start time from a pi or
// omp session file name (`YYYY-MM-DDTHH-MM-SS-mmmZ_<id>.jsonl`).
func ParsePiSessionFilename(name string) (sessionID string, startedAt time.Time, ok bool) {
	m := rePiSessionFile.FindStringSubmatch(name)
	if m == nil {
		return "", time.Time{}, false
	}
	iso := m[1] + "T" + m[2] + ":" + m[3] + ":" + m[4] + "." + m[5] + "Z"
	return m[6], parseTime(iso), true
}

func uniqStrings(list []string) []string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, s := range list {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func resolveHome(home string) string {
	if home != "" {
		return home
	}
	h, _ := os.UserHomeDir()
	return h
}

func sameCleanPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
