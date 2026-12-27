package sessions

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

const (
	// maxDepth is how many directory levels below its root a source enters.
	maxDepth = 16
	// MaxSourceFiles is how many files a source lists.
	MaxSourceFiles = 100_000
)

// Source is a directory and the files in it to read.
type Source struct {
	root     string
	patterns []pattern
}

// NewSource takes patterns of paths below root, with "/" between components on every platform.
func NewSource(root string, include []string) (Source, error) {
	source := Source{root: filepath.Clean(root)}
	for _, text := range include {
		compiled, err := compilePattern(text)
		if err != nil {
			return Source{}, failure(coreapi.CodeInvalidRequest, "A session source has an invalid file pattern", err.Error())
		}
		source.patterns = append(source.patterns, compiled)
	}
	return source, nil
}

// Root is the directory of the source.
func (s Source) Root() string { return s.root }

// Matches reports whether a file is of the source, whether it exists or not.
func (s Source) Matches(path string) bool {
	relative, ok := s.relative(path)
	return ok && s.matches(relative)
}

func (s Source) matches(relative string) bool {
	return slices.ContainsFunc(s.patterns, func(p pattern) bool { return p.matches(relative) })
}

// enters reports whether a directory can hold a file of the source.
func (s Source) enters(relative string) bool {
	return slices.ContainsFunc(s.patterns, func(p pattern) bool { return p.enters(relative) })
}

func (s Source) relative(path string) (string, bool) {
	relative, err := filepath.Rel(s.root, path)
	if err != nil || relative == "." || !filepath.IsLocal(relative) || !utf8.ValidString(relative) {
		return "", false
	}
	return filepath.ToSlash(relative), true
}

// Discovery is the files of a source, sorted.
type Discovery struct {
	Files []string
	// Truncated says that there are more than MaxSourceFiles.
	Truncated bool
	// Unreadable counts directories without permission and names that are not Unicode.
	Unreadable int
}

// Discover lists the files of the source, also those an agent has compressed to .zst or .gz since. A
// root that does not exist has none. Symbolic links are not followed, so nothing outside the root is
// listed, and nothing in the directory cache is.
func (s Source) Discover(cache string) Discovery {
	var found Discovery
	if info, err := os.Stat(s.root); err != nil || !info.IsDir() || len(s.patterns) == 0 || Within(cache, s.root) {
		return found
	}
	// A directory that cannot hold a match is never read: a broad root can hold a whole home.
	var walk func(directory string, depth int) bool
	walk = func(directory string, depth int) bool {
		entries, err := os.ReadDir(directory)
		if err != nil {
			found.Unreadable++
		}
		for _, entry := range entries {
			path := filepath.Join(directory, entry.Name())
			relative, ok := s.relative(path)
			switch {
			case Within(cache, path):
			case !ok:
				if entry.IsDir() || entry.Type().IsRegular() {
					found.Unreadable++
				}
			case entry.IsDir():
				if depth+1 < maxDepth && s.enters(relative) && !walk(path, depth+1) {
					return false
				}
			case entry.Type().IsRegular() && (s.matches(relative) || compressionOf(path) != "" && s.matches(strings.TrimSuffix(relative, string(compressionOf(path))))):
				if len(found.Files) == MaxSourceFiles {
					found.Truncated = true
					return false
				}
				found.Files = append(found.Files, path)
			}
		}
		return true
	}
	walk(s.root, 0)
	slices.Sort(found.Files)
	// While a file is being compressed there are two of it. The first of the live file, .zst and .gz
	// is read.
	selected := func(path string) bool { _, ok := slices.BinarySearch(found.Files, path); return ok }
	files := make([]string, 0, len(found.Files))
	for _, path := range found.Files {
		archive := compressionOf(path)
		plain := strings.TrimSuffix(path, string(archive))
		if archive != "" && selected(plain) || archive == gzipArchive && selected(plain+string(zstdArchive)) {
			continue
		}
		files = append(files, path)
	}
	found.Files = files
	return found
}

// Inputs lists the files of a source that a plugin converts, at most limit. Unlike Discover it fails
// rather than leave something out, as the result replaces everything converted before.
func (s Source) Inputs(cache string, limit int) ([]string, error) {
	failed := failure(coreapi.CodePermissionDenied, "Could not safely list session inputs.", "agentSessions.discoveryFailed")
	tooMany := failure(coreapi.CodeInvalidRequest, "Too many session inputs or directory levels.", "agentSessions.conversionLimit")
	if !filepath.IsAbs(s.root) || Within(cache, s.root) {
		return nil, failed
	}
	switch info, err := os.Lstat(s.root); {
	case os.IsNotExist(err):
		return nil, nil
	case err != nil || !info.IsDir():
		return nil, failed
	}
	var files []string
	visited := 0
	err := filepath.WalkDir(s.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return failed
		}
		if path == s.root {
			return nil
		}
		relative, ok := s.relative(path)
		if Within(cache, path) || ok && entry.IsDir() && !s.enters(relative) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !ok {
			return failed
		}
		if visited++; visited > MaxSourceFiles || entry.IsDir() && strings.Count(relative, "/")+1 >= maxDepth {
			return tooMany
		}
		if entry.IsDir() || !s.matches(relative) {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return failed
		}
		if entry.Type().IsRegular() {
			if len(files) == limit {
				return tooMany
			}
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	return files, nil
}
