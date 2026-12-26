package ui

import (
	"strconv"
	"strings"

	"alma-herdr/core"
)

// diffLine is one line in a rendered red/green tool edit diff.
type diffLine struct {
	op      byte // ' ', '-', '+'
	oldLine int
	newLine int
	text    string
}

// buildToolDiffLines computes numbered diff lines from a ToolDiff (preferring
// OldString/NewString LCS diff, or parsing Unified diff when only Unified is set).
func buildToolDiffLines(d *core.ToolDiff) []diffLine {
	if d == nil {
		return nil
	}
	if d.OldString != "" || d.NewString != "" {
		return computeLineDiff(d.OldString, d.NewString)
	}
	if d.Unified != "" {
		return parseUnifiedDiff(d.Unified)
	}
	return nil
}

// untab widens tabs, which the text views draw as one space.
func untab(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

// computeLineDiff performs a clean LCS diff between oldS and newS.
func computeLineDiff(oldS, newS string) []diffLine {
	oldLines := splitDiffLines(oldS)
	newLines := splitDiffLines(newS)

	// Guard against pathological huge diffs in LCS DP table.
	if len(oldLines)*len(newLines) > 120_000 {
		out := make([]diffLine, 0, len(oldLines)+len(newLines))
		for i, l := range oldLines {
			out = append(out, diffLine{op: '-', oldLine: i + 1, text: l})
		}
		for i, l := range newLines {
			out = append(out, diffLine{op: '+', newLine: i + 1, text: l})
		}
		return out
	}

	m, n := len(oldLines), len(newLines)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	out := make([]diffLine, 0, m+n)
	i, j := 0, 0
	for i < m && j < n {
		switch {
		case oldLines[i] == newLines[j]:
			out = append(out, diffLine{op: ' ', oldLine: i + 1, newLine: j + 1, text: oldLines[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, diffLine{op: '-', oldLine: i + 1, text: oldLines[i]})
			i++
		default:
			out = append(out, diffLine{op: '+', newLine: j + 1, text: newLines[j]})
			j++
		}
	}
	for i < m {
		out = append(out, diffLine{op: '-', oldLine: i + 1, text: oldLines[i]})
		i++
	}
	for j < n {
		out = append(out, diffLine{op: '+', newLine: j + 1, text: newLines[j]})
		j++
	}
	return out
}

func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func parseUnifiedDiff(unified string) []diffLine {
	raw := strings.Split(strings.ReplaceAll(unified, "\r\n", "\n"), "\n")
	out := make([]diffLine, 0, len(raw))
	oldNum, newNum := 1, 1
	for _, line := range raw {
		if strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "+++ ") {
			continue
		}
		if strings.HasPrefix(line, "@@") {
			if o, n, ok := parseHunkStart(line); ok {
				oldNum, newNum = o, n
			}
			continue
		}
		if line == "" {
			continue
		}
		switch line[0] {
		case '-':
			out = append(out, diffLine{op: '-', oldLine: oldNum, text: line[1:]})
			oldNum++
		case '+':
			out = append(out, diffLine{op: '+', newLine: newNum, text: line[1:]})
			newNum++
		case ' ':
			out = append(out, diffLine{op: ' ', oldLine: oldNum, newLine: newNum, text: line[1:]})
			oldNum++
			newNum++
		default:
			out = append(out, diffLine{op: ' ', oldLine: oldNum, newLine: newNum, text: line})
			oldNum++
			newNum++
		}
	}
	return out
}

func parseHunkStart(header string) (oldStart, newStart int, ok bool) {
	// Parse "@@ -a,b +c,d @@"
	parts := strings.Fields(header)
	if len(parts) < 3 {
		return 0, 0, false
	}
	parseNum := func(tok string) (int, bool) {
		tok = strings.TrimLeft(tok, "-+")
		if comma := strings.IndexByte(tok, ','); comma >= 0 {
			tok = tok[:comma]
		}
		v, err := strconv.Atoi(tok)
		return v, err == nil && v > 0
	}
	o, ok1 := parseNum(parts[1])
	n, ok2 := parseNum(parts[2])
	return o, n, ok1 && ok2
}
