package mcpcheck

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	redacted = "[redacted]"
	// shortSecret is the length below which a value is only replaced as a whole word: "1" is part
	// of too much else.
	shortSecret     = 4
	maxSummaryLines = 8
	maxSummaryLine  = 256
	maxSummary      = 2048
)

var escapes = regexp.MustCompile("\x1b(\\[[^@-~]*[@-~]?|.)?")

// Summary is the last lines of what the server wrote to its standard error without secrets, the
// values the check passed it, or nil when it wrote nothing.
func (r *Report) Summary(secrets []string) *agents.ServerStderr {
	text := strings.ToValidUTF8(string(r.Stderr), "\uFFFD")
	summary := agents.ServerStderr{Truncated: r.StderrCut}
	if r.StderrCut {
		// The first line lost its start, and maybe that of a secret.
		_, text, _ = strings.Cut(text, "\n")
	}
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, escapes.ReplaceAllString(text, ""))
	secrets = slices.DeleteFunc(slices.Clone(secrets), func(secret string) bool { return secret == "" })
	slices.SortFunc(secrets, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, secret := range secrets {
		text = redact(text, secret)
	}
	var kept []string
	size := 0
	for _, line := range slices.Backward(strings.Split(text, "\n")) {
		if line = strings.TrimRightFunc(line, unicode.IsSpace); line == "" {
			continue
		}
		if utf8.RuneCountInString(line) > maxSummaryLine {
			line = string([]rune(line)[:maxSummaryLine]) + "…"
			summary.Truncated = true
		}
		if size += len(line) + 1; len(kept) == maxSummaryLines || size > maxSummary {
			summary.Truncated = true
			break
		}
		kept = append(kept, line)
	}
	if kept == nil {
		return nil
	}
	slices.Reverse(kept)
	summary.Text = strings.Join(kept, "\n")
	return &summary
}

func redact(text, secret string) string {
	if len(secret) >= shortSecret {
		return strings.ReplaceAll(text, secret, redacted)
	}
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' }
	var out strings.Builder
	for start := 0; ; {
		at := strings.Index(text[start:], secret)
		if at < 0 {
			out.WriteString(text[start:])
			return out.String()
		}
		at += start
		end := at + len(secret)
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[end:])
		out.WriteString(text[start:at])
		if word(before) || word(after) {
			out.WriteString(secret)
		} else {
			out.WriteString(redacted)
		}
		start = end
	}
}
