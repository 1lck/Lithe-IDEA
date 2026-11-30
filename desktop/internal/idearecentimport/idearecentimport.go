// Package idearecentimport reads the recent projects IntelliJ IDEA left on this machine,
// for a one-time import the user starts from the welcome page or the settings menu.
// IDEA is still installed and used: this package only reads its configuration, never
// writes, moves or deletes it, and the caller decides what to keep.
//
// Sources, read-only: the options/recentProjects.xml of each IntelliJIdea (Ultimate) and
// IdeaIC (Community) configuration directory under the platform's JetBrains config root
// (macOS ~/Library/Application Support/JetBrains, Windows %APPDATA%\JetBrains, Linux
// ~/.config/JetBrains); macOS also scans ~/Library/Preferences for pre-2020 versions.
//
// Parsing IDEA's XML here is an explicit task exception to the plugin-ownership rule,
// approved by the user on 2026-12-01 like the built-in keymap import; see
// .agents/notes/implemented/feature/2026-12-01-idea-recent-projects-import.md.
//
// Not imported: IDEA settings, keymaps, plugins or credentials; entries whose path uses
// an unknown macro, holds no usable timestamp, or whose directory no longer exists.
package idearecentimport

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// Recent is one importable project: its expanded local root and when IDEA last activated
// or opened it, in Unix milliseconds.
type Recent struct {
	Path     string
	OpenedAt int64
}

// Source is one IDEA configuration directory that held recent projects. Name is the
// product and version shown in the import dialog; Dir is the configuration directory.
// Recent holds the importable entries, newest first; Skipped counts entries left out
// (missing directory, unknown path macro or no usable timestamp).
type Source struct {
	Name    string
	Dir     string
	Recent  []Recent
	Skipped int
}

// Found is what this machine's IDEA installations stored. Sources are ordered by name;
// an empty Found means nothing was found.
type Found struct {
	Sources []Source
}

// Empty says no source held an importable project.
func (f Found) Empty() bool {
	for _, source := range f.Sources {
		if len(source.Recent) > 0 {
			return false
		}
	}
	return true
}

// Skipped totals the entries every source left out.
func (f Found) Skipped() int {
	total := 0
	for _, source := range f.Sources {
		total += source.Skipped
	}
	return total
}

// maxTotalEntries bounds the merged list handed to one workspace.recentProjects.reduce
// request: the kernel rejects more than 1024 entries including the stored list, and the
// stored list keeps up to 200 unpinned entries plus pins.
const maxTotalEntries = 512

// Entries merges the sources into one list for core.ImportRecentEntries: deduplicated by
// path keeping the newest time, newest first, bounded by maxTotalEntries. The kernel
// merges it with the stored list and reports what was added.
func (f Found) Entries() []Recent {
	var all []Recent
	for _, source := range f.Sources {
		all = append(all, source.Recent...)
	}
	slices.SortFunc(all, func(a, b Recent) int {
		if a.OpenedAt != b.OpenedAt {
			if a.OpenedAt > b.OpenedAt {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	seen := make(map[string]bool, len(all))
	merged := make([]Recent, 0, min(len(all), maxTotalEntries))
	for _, recent := range all {
		if seen[recent.Path] {
			continue
		}
		seen[recent.Path] = true
		merged = append(merged, recent)
		if len(merged) == maxTotalEntries {
			break
		}
	}
	return merged
}

// ErrNotFound says this machine has no IDEA configuration with recent projects.
var ErrNotFound = errors.New("no IntelliJ IDEA recent projects were found")

// Read discovers and reads this machine's IDEA recent projects. It returns ErrNotFound
// when there are none, and never changes them.
func Read(ctx context.Context) (Found, error) {
	bases, err := configBases()
	if err != nil {
		return Found{}, err
	}
	return readFrom(ctx, bases)
}
