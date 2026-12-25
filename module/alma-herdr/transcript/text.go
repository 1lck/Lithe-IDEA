package transcript

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	reANSI             = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][0-9A-Za-z]|\x1b[=>78]`)
	reSystemReminder   = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	reCodexMemCitation = regexp.MustCompile(`(?s)<oai-mem-citation>.*?</oai-mem-citation>`)
	reCommandName      = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	reCommandArgs      = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	reCommandOut       = regexp.MustCompile(`(?s)<local-command-(?:stdout|stderr)>(.*?)</local-command-(?:stdout|stderr)>`)
	reTaskSummary      = regexp.MustCompile(`(?s)<task-notification>.*?<summary>(.*?)</summary>`)
	reAnyTag           = regexp.MustCompile(`^\s*<([a-z][a-z0-9-]*)>`)
	rePiSkill          = regexp.MustCompile(`^<skill name="([^"]+)" location="[^"]*">\r?\n(?s:.*?)\r?\n</skill>(?:\r?\n\r?\n((?s:.+)))?$`)
	reLeadingTag       = regexp.MustCompile(`^\s*<([a-z][a-z0-9_-]*)[\s>]`)
	reTeammateStart    = regexp.MustCompile(`^(?:Another Claude session sent a message:\s*)?<teammate-message[\s>]`)
	reTeammate         = regexp.MustCompile(`(?s)<teammate-message\b([^>]*)>(.*?)</teammate-message>`)
	reAttr             = regexp.MustCompile(`([a-zA-Z_][\w-]*)="([^"]*)"`)
	reSetModel         = regexp.MustCompile("<local-command-stdout>(?:Set model to|Kept model as) (?:`([^`]+)`|([^\\s<]+))")
	reSetEffort        = regexp.MustCompile(`<local-command-stdout>Set effort level to ([A-Za-z]+)`)
	reRecapHint        = regexp.MustCompile(`\s*\(disable recaps in /config\)\s*$`)
	reShell            = regexp.MustCompile(`(^|/)(ba|z)?sh$`)
	reGitDir           = regexp.MustCompile(`(?m)^gitdir:\s*(.+?)\s*$`)
	reHeadRef          = regexp.MustCompile(`^ref:\s*refs/heads/(.+?)\s*$`)
	reHTTPURL          = regexp.MustCompile(`(?i)^https?://`)
	reScriptArg        = regexp.MustCompile(`\b(?:prompt|query|description|url|path)[ \t]*:[ \t]*(?:"((?:[^"\\\n\r]|\\[^\n\r])*)"|'([^'\\\n\r]*)'|` + "`" + `([^` + "`" + `\\$]*)` + "`" + `)`)
	reValidSessionID   = regexp.MustCompile(`^[0-9A-Za-z_-]{1,80}$`)
)

// StripANSI removes terminal escape sequences from s.
func StripANSI(s string) string { return reANSI.ReplaceAllString(s, "") }

func stripReminders(s string) string { return reSystemReminder.ReplaceAllString(s, "") }

func stripCodexCitations(s string) string { return reCodexMemCitation.ReplaceAllString(s, "") }

func trimSpace(s string) string { return strings.TrimSpace(s) }

func collapseWhitespace(s string) string { return strings.Join(strings.Fields(s), " ") }

func truncateText(s string, maxUnits int) string {
	if maxUnits <= 0 {
		return ""
	}
	units := 0
	for i, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > maxUnits {
			return s[:i] + "\n…"
		}
		units += w
	}
	return s
}

func truncateInline(s string, maxUnits int) string {
	if maxUnits <= 0 {
		return ""
	}
	units := 0
	for i, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > maxUnits {
			return s[:i] + "…"
		}
		units += w
	}
	return s
}

func unescapeXML(s string) string {
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&apos;", "'")
	return strings.ReplaceAll(s, "&amp;", "&")
}

func trimLineEnds(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(lines, "\n")
}

func exitCodeFailed(raw string) bool {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if rest, ok := strings.CutPrefix(line, "Exit code: "); ok {
			n := 0
			for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
				n++
			}
			if n > 0 {
				return rest[:n] != "0"
			}
		}
	}
	return false
}

func isMachineMessage(text string) bool {
	m := reLeadingTag.FindStringSubmatch(text)
	return m != nil && m[1] != "pasted_content" && strings.Contains(text, "</"+m[1]+">")
}

func parseTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}

func blockID(base string, idx int) string {
	if idx > 0 {
		return base + ":" + strconv.Itoa(idx)
	}
	return base
}

func gitBranchOf(dir string) string {
	if dir == "" {
		return ""
	}
	d := dir
	for range 64 {
		dotGit := filepath.Join(d, ".git")
		gitDir := ""
		if st, err := os.Stat(dotGit); err == nil {
			if st.IsDir() {
				gitDir = dotGit
			} else if b, err := os.ReadFile(dotGit); err == nil {
				if m := reGitDir.FindStringSubmatch(string(b)); m != nil {
					gitDir = m[1]
					if !filepath.IsAbs(gitDir) {
						gitDir = filepath.Join(d, gitDir)
					}
				}
			}
		}
		if gitDir != "" {
			b, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
			if err != nil {
				return ""
			}
			if m := reHeadRef.FindStringSubmatch(strings.TrimSpace(string(b))); m != nil {
				return m[1]
			}
			return ""
		}
		up := filepath.Dir(d)
		if up == d {
			return ""
		}
		d = up
	}
	return ""
}

// JSON helpers operating on standard Go map[string]any / []any.
func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

func boolField(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func floatField(m map[string]any, key string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	f, ok := m[key].(float64)
	return f, ok
}

func tokenInt(v any) int {
	if f, ok := v.(float64); ok && f > 0 {
		return int(f)
	}
	return 0
}

func anyToString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	default:
		return ""
	}
}

func blocksOf(c any) []any {
	switch x := c.(type) {
	case string:
		return []any{map[string]any{"type": "text", "text": x}}
	case []any:
		return x
	default:
		return nil
	}
}

func capitalizeFirst(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
