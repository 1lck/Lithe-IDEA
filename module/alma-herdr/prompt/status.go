package prompt

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"alma-herdr/core"
)

var (
	// Claude idle suggestion: dim text immediately after the empty prompt glyph "❯ ".
	// Matches both "\x1b[2m..." and "\x1b[0;2m...".
	reSuggestion = regexp.MustCompile(`^(?:\x1b\[0m)?\x1b\[(?:0;)?2m([^\x1b]+)\x1b\[0m\s*$`)

	reMdLink   = regexp.MustCompile(`\[([^\]\n]*)\]\([^)\n]*\)`)
	reMdCode   = regexp.MustCompile("`([^`\n]*)`")
	reMdStrong = regexp.MustCompile(`\*\*(.+?)\*\*|__(.+?)__|~~(.+?)~~`)
	reMdEm     = regexp.MustCompile(`(^|[^\w*])\*([^\s*][^*\n]*?)\*`)

	reCounters       = regexp.MustCompile(`\s*\(([^()]*)\)?\s*$`)
	reCounted        = regexp.MustCompile(`\d+s|interrupt|tokens|to cancel`)
	reClosedCounters = regexp.MustCompile(`\([^()]*(?:\d+s|interrupt|tokens|to cancel)[^()]*\)`)
	reWideGap        = regexp.MustCompile(`\s{3,}`)
	reCounter        = regexp.MustCompile(`(?:(\d+)h\s*)?(?:(\d+)m\s*)?(?:(\d+)s)`)
	reTokenMetric    = regexp.MustCompile(`(?i)\b(\d+(?:\.\d+)?[kKmM]?)\s*tokens?\b`)

	spinners    = "·✢✳✶✻✽*•"
	ompSpinners = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏◜◠◝◞◡◟"
	agySpinners = "⣷⣯⣟⡿⢿⣻⣽⣾"
)

// PlainInline strips inline Markdown markers (`code`, **bold**, *italic*,
// ~~strike~~, [label](url)) while keeping snake_case intact.
func PlainInline(s string) string {
	s = reMdCode.ReplaceAllString(s, "$1")
	s = reMdLink.ReplaceAllString(s, "$1")
	s = reMdStrong.ReplaceAllString(s, "$1$2$3")
	return reMdEm.ReplaceAllString(s, "$1$2")
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Split(s, "\n")
}

// ClaudeSuggestion extracts Claude Code's dim idle suggestion from an ANSI
// terminal snapshot (e.g. "❯ \x1b[2mrun the test suite\x1b[0m").
func ClaudeSuggestion(ansi string) string {
	lines := splitLines(ansi)
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if !strings.HasPrefix(line, "❯ ") && !strings.HasPrefix(line, "❯\u00a0") {
			continue
		}
		_, sz := utf8.DecodeRuneInString(line)
		rest := line[sz:]
		_, sz2 := utf8.DecodeRuneInString(rest)
		rest = rest[sz2:]
		m := reSuggestion.FindStringSubmatch(rest)
		if m == nil {
			return ""
		}
		return PlainInline(strings.TrimSpace(m[1]))
	}
	return ""
}

// ParseSuggestion is an alias for ClaudeSuggestion for callers that parse
// idle suggestions generically from ANSI screen output.
func ParseSuggestion(ansi string) string {
	return ClaudeSuggestion(ansi)
}

func ompWorkingText(line string) (string, bool) {
	var rest string
	switch {
	case strings.HasPrefix(line, "⎋ "):
		rest = strings.TrimSpace(line[len("⎋ "):])
	case strings.HasPrefix(line, "Esc "):
		rest = strings.TrimSpace(line[len("Esc "):])
		low := strings.ToLower(rest)
		if strings.HasPrefix(low, "to ") || strings.HasPrefix(low, "again") || strings.HasPrefix(low, ":") {
			return "", false
		}
	default:
		return "", false
	}
	if rest == "" {
		return "", false
	}
	return rest, true
}

func parseElapsedDuration(c string) (time.Duration, bool) {
	m := reCounter.FindStringSubmatch(c)
	if m == nil || (m[1] == "" && m[2] == "" && m[3] == "") {
		return 0, false
	}
	num := func(s string) int64 {
		v, _ := strconv.ParseInt(s, 10, 64)
		return v
	}
	secs := (num(m[1])*60+num(m[2]))*60 + num(m[3])
	return time.Duration(secs) * time.Second, true
}

func trimEdge(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return r == '│' || r == '\u00a0' || unicode.IsSpace(r)
	})
}

// ParseStatusLine extracts the active working status row above the CLI's input
// box (spinner glyph, activity text, elapsed duration, and optional token count)
// across claude, codex, agy, pi, and omp. Returns nil when idle.
func ParseStatusLine(screen string) *core.StatusLine {
	st, interruptible := parseStatusRow(screen)
	if !interruptible {
		return st
	}
	if st == nil {
		st = &core.StatusLine{Text: "Working…"}
	}
	st.Working = true
	return st
}

// parseStatusRow reads the row above the input box, and whether the row below
// the box offers to interrupt a turn.
func parseStatusRow(screen string) (st *core.StatusLine, interruptible bool) {
	clean := StripAnsi(screen)
	raw := splitLines(clean)
	lines := make([]string, len(raw))
	for i, l := range raw {
		l = trimEdge(l)
		if k := strings.Index(l, "│"); k >= 0 {
			l = l[:k]
		}
		lines[i] = trimEdge(l)
	}

	input := -1
	ompBand := false
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "❯") || strings.HasPrefix(lines[i], "›") ||
			lines[i] == ">" || strings.HasPrefix(lines[i], "> ") {
			input = i
			break
		}
		if lines[i] == "╰─" || strings.HasPrefix(lines[i], "╰─ ") {
			input = i
			ompBand = true
			break
		}
	}
	if input < 0 {
		return nil, interruptible
	}
	// Claude tells in the row under its input box that a turn runs, also while
	// the row above it is out of view or has no clock yet.
	for _, line := range lines[input+1:] {
		if strings.Contains(line, "· esc to interrupt") {
			interruptible = true
		}
	}

	for i := input - 1; i >= max(0, input-8); i-- {
		line := lines[i]
		if line == "" || strings.HasPrefix(line, "⎿") || strings.Trim(line, "─━═╭╮╰╯") == "" {
			continue
		}
		// omp's band composer puts its status band right above `╰─` and active
		// background-job lines (`└─` / `├─`) under the working row.
		if ompBand && (i == input-1 || strings.HasPrefix(line, "└─") || strings.HasPrefix(line, "├─")) {
			continue
		}
		// agy hangs a tip under its working row.
		if strings.HasPrefix(line, "└ Tip:") {
			continue
		}
		if text, ok := ompWorkingText(line); ok {
			orig := line
			if loc := reWideGap.FindStringIndex(text); loc != nil {
				text = text[:loc[0]]
			}
			text = strings.TrimSpace(text)
			if text == "" {
				return nil, interruptible
			}
			return &core.StatusLine{
				Working: true,
				Text:    text,
				Raw:     orig,
				Spinner: "⎋",
			}, interruptible
		}

		g, sz := utf8.DecodeRuneInString(line)
		isOmpSpin := strings.ContainsRune(ompSpinners, g)
		isAgySpin := strings.ContainsRune(agySpinners, g)
		if !strings.ContainsRune(spinners, g) && !isOmpSpin && !isAgySpin {
			return nil, interruptible
		}
		text := strings.TrimSpace(line[sz:])
		if g == '•' && !strings.Contains(strings.ToLower(text), "interrupt") && !strings.Contains(strings.ToLower(text), "to cancel") {
			return nil, interruptible
		}
		if k := strings.IndexFunc(text, func(r rune) bool { return r >= 0x2500 && r <= 0x257f }); k >= 0 {
			text = strings.TrimRight(text[:k], " \t")
		}
		if loc := reClosedCounters.FindStringIndex(text); loc != nil {
			text = text[:loc[1]]
		}
		if loc := reWideGap.FindStringIndex(text); loc != nil {
			text = text[:loc[0]]
		}

		st = &core.StatusLine{
			Raw:     line,
			Spinner: string(g),
		}
		if loc := reCounters.FindStringSubmatchIndex(text); loc != nil {
			inner := ""
			if loc[2] >= 0 {
				inner = text[loc[2]:loc[3]]
			}
			if reCounted.MatchString(inner) {
				text = text[:loc[0]]
				if d, ok := parseElapsedDuration(inner); ok {
					st.Elapsed = d
				}
				if tm := reTokenMetric.FindStringSubmatch(inner); tm != nil {
					st.Tokens = tm[1]
				}
				st.Working = true
			}
		}
		if isOmpSpin && !st.Working {
			return nil, interruptible
		}
		// agy turns its spinner only while it works: "⣯ Generating...".
		if isAgySpin {
			st.Working = true
			text = strings.TrimSuffix(strings.TrimSpace(text), "...") + "…"
		}
		// "✻ Pondering…" is a turn in its first seconds, "✻ Baked for 12s" one
		// that is over.
		if g != '•' && strings.HasSuffix(strings.TrimSpace(text), "…") {
			st.Working = true
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return nil, interruptible
		}
		st.Text = text
		return st, interruptible
	}
	return nil, interruptible
}
