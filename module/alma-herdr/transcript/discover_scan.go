package transcript

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// scanFile is one transcript found by directory listing, before it is opened.
type scanFile struct {
	path string
	id   string
	mod  time.Time
	size int64
}

// finishScan turns listed files into sessions, newest first. It opens a file
// only when it can still make the result: files older than opts.Since are
// dropped, and opts.Limit stops the reading. read fills in what the file itself
// says (cwd, title, start time) and returns false for one that is not a
// conversation of its own; cwd filtering happens after it.
func finishScan(files []scanFile, opts DiscoverOptions, read func(f scanFile, ds *DiscoveredSession) bool) []DiscoveredSession {
	sort.SliceStable(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	seen := make(map[string]bool, len(files))
	var out []DiscoveredSession
	for _, f := range files {
		if opts.Limit > 0 && len(out) >= opts.Limit {
			break
		}
		if !opts.Since.IsZero() && f.mod.Before(opts.Since) {
			break
		}
		if seen[f.path] {
			continue
		}
		seen[f.path] = true
		ds := DiscoveredSession{SessionID: f.id, Path: f.path, UpdatedAt: f.mod, Size: f.size}
		if !read(f, &ds) {
			continue
		}
		if opts.Cwd != "" && ds.Cwd != "" && !sameCleanPath(opts.Cwd, ds.Cwd) {
			continue
		}
		out = append(out, ds)
	}
	return out
}

// firstTimestamp returns the first value of field in a JSONL head.
func firstTimestamp(head []byte, field string) time.Time {
	var at time.Time
	key := []byte(`"` + field + `"`)
	eachLine(head, func(line []byte, _ int) {
		if !at.IsZero() || !strings.Contains(string(line), string(key)) {
			return
		}
		var e map[string]any
		if json.Unmarshal(line, &e) == nil {
			at = parseTime(strField(e, field))
		}
	})
	return at
}

// agyWorkspaces maps conversation IDs to the folder they were started in. agy
// keeps that beside its transcripts, in the prompt history of its data folder.
func agyWorkspaces(root string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(filepath.Join(root, "history.jsonl"))
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 8*mb)
	for sc.Scan() {
		var e struct {
			ConversationID string `json:"conversationId"`
			Workspace      string `json:"workspace"`
		}
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.ConversationID != "" && e.Workspace != "" {
			out[e.ConversationID] = e.Workspace
		}
	}
	return out
}
