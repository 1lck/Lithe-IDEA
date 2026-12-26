package ui

import (
	"context"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"alma-herdr/catalog"
)

// The files of a folder, for "@" in the composer. They are listed off the
// painting thread; what is known is offered until the new list is there.
type fileIndex struct {
	mu      sync.Mutex
	folders map[string]*folderFiles
}

type folderFiles struct {
	at   time.Time
	busy bool
	list []fileEntry
}

type fileEntry struct {
	path  string // from the folder, with "/" in it
	isDir bool
}

const (
	filesFresh = 10 * time.Second
	filesMax   = 20000
	filesShown = 60
)

// files is what is in dir; changed is called when a newer list is there.
func (x *fileIndex) files(dir string, changed func()) []fileEntry {
	if dir == "" {
		return nil
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	f := x.folders[dir]
	if f == nil {
		f = &folderFiles{}
		if x.folders == nil {
			x.folders = map[string]*folderFiles{}
		}
		x.folders[dir] = f
	}
	if !f.busy && time.Since(f.at) > filesFresh {
		f.busy = true
		go func() {
			list := listFiles(dir)
			x.mu.Lock()
			f.at, f.busy, f.list = time.Now(), false, list
			x.mu.Unlock()
			changed()
		}()
	}
	return f.list
}

// listFiles asks git, which knows what is ignored, and walks a folder that is
// not in a repository.
func listFiles(dir string) []fileEntry {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if cmd := catalog.Command(ctx, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"); cmd != nil {
		cmd.Dir = dir
		if out, err := cmd.Output(); err == nil {
			paths := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
			return withFolders(paths[:min(len(paths), filesMax)])
		}
	}
	var paths []string
	_ = filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err != nil || at == dir {
			return nil // skip what cannot be read
		}
		name := d.Name()
		if d.IsDir() {
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "target" {
				return filepath.SkipDir
			}
			return nil
		}
		if rel, err := filepath.Rel(dir, at); err == nil {
			paths = append(paths, filepath.ToSlash(rel))
		}
		if len(paths) == filesMax {
			return filepath.SkipAll
		}
		return nil
	})
	return withFolders(paths)
}

// withFolders adds the folders the files are in.
func withFolders(paths []string) []fileEntry {
	seen := map[string]bool{}
	var out []fileEntry
	for _, p := range paths {
		if p == "" || seen[p] {
			continue // a file in conflict is listed more than once
		}
		seen[p] = true
		out = append(out, fileEntry{path: p})
		for dir := path.Dir(p); dir != "." && !seen[dir]; dir = path.Dir(dir) {
			seen[dir] = true
			out = append(out, fileEntry{path: dir, isDir: true})
		}
	}
	return out
}

// matchFiles is the files query names, the best first: by the start of the
// name, by a part of it, then by the path. With nothing typed it is what lies at
// the top of the folder.
func matchFiles(files []fileEntry, query string) []fileEntry {
	q := strings.ToLower(query)
	type match struct {
		fileEntry
		rank int
	}
	var found []match
	for _, f := range files {
		p := strings.ToLower(f.path)
		name := path.Base(p)
		rank := -1
		switch {
		case q == "":
			if !strings.Contains(p, "/") {
				rank = 0
			}
		case strings.HasPrefix(name, q):
			rank = 0
		case strings.Contains(name, q):
			rank = 1
		case strings.HasPrefix(p, q):
			rank = 2
		case strings.Contains(p, q):
			rank = 3
		}
		if rank >= 0 {
			found = append(found, match{f, rank})
		}
	}
	slices.SortStableFunc(found, func(a, b match) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		if len(a.path) != len(b.path) {
			return len(a.path) - len(b.path)
		}
		return strings.Compare(a.path, b.path)
	})
	out := make([]fileEntry, 0, min(len(found), filesShown))
	for _, m := range found[:min(len(found), filesShown)] {
		out = append(out, m.fileEntry)
	}
	return out
}
