package idearecentimport

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// maxFileBytes bounds one recentProjects.xml read into memory; IDEA's file holds a
	// few dozen entries and stays far below this.
	maxFileBytes = 1 << 20
	// maxSources bounds the configuration directories read, newest versions first.
	maxSources = 8
	// maxRecentPerSource bounds the importable entries kept per configuration directory.
	maxRecentPerSource = 128
	// maxCandidates bounds the product directories examined per config root.
	maxCandidates = 64
)

// errTooLarge says a recent projects file is bigger than IDEA ever wrote.
var errTooLarge = errors.New("the recent projects file is too large to read")

// readFrom scans the config roots for IDEA product directories and reads each one's
// options/recentProjects.xml. Roots and files that do not exist are skipped; any other
// failure aborts the read so the caller can report it. Nothing is ever written.
func readFrom(ctx context.Context, bases []string) (Found, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Found{}, err
	}
	var found Found
	for _, base := range bases {
		if err := ctx.Err(); err != nil {
			return Found{}, err
		}
		dirs, err := productDirs(base)
		if err != nil {
			return Found{}, err
		}
		for _, dir := range dirs {
			if len(found.Sources) == maxSources {
				break
			}
			if err := ctx.Err(); err != nil {
				return Found{}, err
			}
			source, ok, err := readSource(dir, home)
			if err != nil {
				return Found{}, err
			}
			if ok {
				found.Sources = append(found.Sources, source)
			}
		}
	}
	slices.SortFunc(found.Sources, func(a, b Source) int { return strings.Compare(a.Name, b.Name) })
	if found.Empty() {
		return Found{}, ErrNotFound
	}
	return found, nil
}

// productDirs lists the IDEA configuration directories under one config root, newest
// version first so the source cap keeps the most relevant installations. Symlinked
// directories are not followed.
func productDirs(base string) ([]string, error) {
	entries, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// log-exempt: 预期的缺失：未安装 IDEA 时配置根目录不存在。
			return nil, nil
		}
		return nil, err
	}
	var dirs []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "IntelliJIdea") && !strings.HasPrefix(name, "IdeaIC") {
			continue
		}
		dirs = append(dirs, filepath.Join(base, name))
		if len(dirs) == maxCandidates {
			break
		}
	}
	slices.SortFunc(dirs, func(a, b string) int { return strings.Compare(filepath.Base(b), filepath.Base(a)) })
	return dirs, nil
}

// readSource reads one configuration directory's recent projects. ok is false when the
// file does not exist or holds no importable entry; a read or parse failure is returned
// so the import boundary reports it instead of silently dropping a source.
func readSource(dir, home string) (Source, bool, error) {
	path := filepath.Join(dir, "options", "recentProjects.xml")
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// log-exempt: 预期的缺失：该 IDEA 版本从未打开过项目时没有最近项目文件。
			return Source{}, false, nil
		}
		return Source{}, false, err
	}
	if !info.Mode().IsRegular() {
		// Symlinks, FIFOs and directories are refused, not followed.
		return Source{}, false, ErrDocument
	}
	file, err := openRecentFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// log-exempt: 预期的缺失：文件在列表后被移除按未安装处理。
			return Source{}, false, nil
		}
		return Source{}, false, err
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil {
		return Source{}, false, err
	}
	if !info.Mode().IsRegular() {
		return Source{}, false, ErrDocument
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return Source{}, false, err
	}
	if len(data) > maxFileBytes {
		return Source{}, false, errTooLarge
	}
	entries, skipped, err := parseRecentProjects(data, home)
	if err != nil {
		return Source{}, false, err
	}
	slices.SortFunc(entries, func(a, b Recent) int {
		if a.OpenedAt != b.OpenedAt {
			if a.OpenedAt > b.OpenedAt {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	source := Source{Name: displayName(dir), Dir: dir, Skipped: skipped}
	for _, entry := range entries {
		if len(source.Recent) == maxRecentPerSource {
			break
		}
		info, err := os.Stat(entry.Path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			// A project IDEA remembers may be long gone; importing it would only add a
			// dead row to the welcome list.
			source.Skipped++
			continue
		case err != nil:
			return Source{}, false, err
		case !info.IsDir():
			source.Skipped++
			continue
		}
		source.Recent = append(source.Recent, entry)
	}
	return source, len(source.Recent) > 0, nil
}

// displayName names the product and version from the configuration directory name:
// IntelliJIdea is Ultimate, IdeaIC is Community.
func displayName(dir string) string {
	base := filepath.Base(dir)
	if rest, ok := strings.CutPrefix(base, "IntelliJIdea"); ok {
		return strings.TrimSpace("IntelliJ IDEA " + rest)
	}
	if rest, ok := strings.CutPrefix(base, "IdeaIC"); ok {
		return strings.TrimSpace("IntelliJ IDEA Community " + rest)
	}
	return base
}
