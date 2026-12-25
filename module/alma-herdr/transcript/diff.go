package transcript

import (
	"regexp"
	"strconv"
	"strings"
)

// DiffHunk represents a structured old/new replacement for a file.
type DiffHunk struct {
	FilePath  string `json:"file_path,omitempty"`
	OldString string `json:"old_string"`
	NewString string `json:"new_string"`
}

var reOmpDiffLine = regexp.MustCompile(`^([ +-])\s*(\d+)\|(.*)$`)

// ParseOmpDiff parses omp's line-numbered diff output (` 1|ctx`, `-2|old`, `+2|new`)
// into structured old/new DiffHunks.
func ParseOmpDiff(diff string) []DiffHunk {
	var hunks []DiffHunk
	var oldLines, newLines []string
	changed := false
	lastOldLine := 0
	flush := func() {
		if changed {
			hunks = append(hunks, DiffHunk{
				OldString: strings.Join(oldLines, "\n"),
				NewString: strings.Join(newLines, "\n"),
			})
		}
		oldLines = nil
		newLines = nil
		changed = false
		lastOldLine = 0
	}
	for _, raw := range strings.Split(diff, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		m := reOmpDiffLine.FindStringSubmatch(line)
		if m == nil {
			flush()
			continue
		}
		op := m[1]
		num, _ := strconv.Atoi(m[2])
		body := m[3]
		if op == " " && lastOldLine > 0 && num > lastOldLine+1 {
			flush()
		}
		switch op {
		case " ":
			oldLines = append(oldLines, body)
			newLines = append(newLines, body)
			lastOldLine = num
		case "-":
			oldLines = append(oldLines, body)
			changed = true
			lastOldLine = num
		default:
			newLines = append(newLines, body)
			changed = true
		}
	}
	flush()
	return hunks
}

// ParseCodexPatch parses Codex's `apply_patch` format (`*** Update File:`,
// `*** Add File:`, `*** Delete File:`) into structured DiffHunks so the UI can
// render clean line-numbered diffs instead of raw patch text or JSON.
func ParseCodexPatch(patch string) []DiffHunk {
	var hunks []DiffHunk
	var curFile string
	var oldLines, newLines []string
	var inFile bool

	flush := func() {
		if inFile && (len(oldLines) > 0 || len(newLines) > 0) {
			hunks = append(hunks, DiffHunk{
				FilePath:  curFile,
				OldString: strings.Join(oldLines, "\n"),
				NewString: strings.Join(newLines, "\n"),
			})
		}
		oldLines = nil
		newLines = nil
	}

	for _, raw := range strings.Split(patch, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		switch {
		case strings.HasPrefix(line, "*** Update File: "):
			flush()
			curFile = strings.TrimSpace(strings.TrimPrefix(line, "*** Update File: "))
			inFile = true
		case strings.HasPrefix(line, "*** Add File: "):
			flush()
			curFile = strings.TrimSpace(strings.TrimPrefix(line, "*** Add File: "))
			inFile = true
		case strings.HasPrefix(line, "*** Delete File: "):
			flush()
			curFile = strings.TrimSpace(strings.TrimPrefix(line, "*** Delete File: "))
			inFile = true
		case strings.HasPrefix(line, "*** Move to: "):
			if p := strings.TrimSpace(strings.TrimPrefix(line, "*** Move to: ")); p != "" {
				curFile = p
			}
		case strings.HasPrefix(line, "*** Begin Patch"), strings.HasPrefix(line, "*** End Patch"), strings.HasPrefix(line, "*** End of File"):
			continue
		case strings.HasPrefix(line, "@@"):
			if len(oldLines) > 0 || len(newLines) > 0 {
				flush()
			}
		case inFile && strings.HasPrefix(line, "-"):
			oldLines = append(oldLines, line[1:])
		case inFile && strings.HasPrefix(line, "+"):
			newLines = append(newLines, line[1:])
		case inFile && strings.HasPrefix(line, " "):
			oldLines = append(oldLines, line[1:])
			newLines = append(newLines, line[1:])
		}
	}
	flush()
	return hunks
}
