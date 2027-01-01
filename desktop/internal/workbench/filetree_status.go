package workbench

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/gfx"
)

// treeStatus is the Git state the project tree shows beside a path, keyed by a
// project-root-relative path with "/" separators. A folder carries the state of one
// change below it, so a collapsed folder still shows that something changed.
type treeStatus map[string]string

// newTreeStatus indexes the repository's changes for the project tree. Change paths are
// relative to the repository root, so they are rebased onto the project root; a directory
// that is not inside a repository, or one where the repository root cannot be reached from
// the project root, leaves the tree uncolored.
func newTreeStatus(projectRoot string, status core.GitStatus) treeStatus {
	return newTreeStatusWithAliases(projectRoot, gitPathAliases{}, status)
}

func newTreeStatusWithAliases(projectRoot string, aliases gitPathAliases, status core.GitStatus) treeStatus {
	prefix, ok := treeStatusPrefixWithAliases(projectRoot, aliases, status.RepositoryRoot)
	if !ok {
		return nil
	}
	index := make(treeStatus, len(status.Changes))
	for _, change := range status.Changes {
		letter := treeStatusLetter(change)
		rel, inProject := strings.CutPrefix(change.Path, prefix)
		if letter == "" || !inProject || rel == "" {
			continue
		}
		index[rel] = letter
		// Folders summarize what changed below them. An inner folder keeps the state of
		// its own change, because the loop stops at the nearest one first; ignored paths do
		// not mark their parents.
		if vcsTreeStatusPropagates(letter) {
			for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
				if _, seen := index[dir]; !seen {
					index[dir] = letter
				}
			}
		}
	}
	// Ignored paths are direct rows only: an ignored file does not mark its parent folder
	// as ignored, and an ignored directory keeps Git's trailing slash in the response.
	for _, ignored := range status.IgnoredPaths {
		rel, inProject := strings.CutPrefix(ignored, prefix)
		rel = strings.TrimSuffix(rel, "/")
		if !inProject || rel == "" {
			continue
		}
		if _, seen := index[rel]; !seen {
			index[rel] = "I"
		}
	}
	if len(index) == 0 {
		return nil
	}
	return index
}

func treeStatusPrefixWithAliases(projectRoot string, aliases gitPathAliases, repositoryRoot string) (string, bool) {
	if prefix, ok := treeStatusPrefix(projectRoot, repositoryRoot); ok {
		return prefix, true
	}
	if repositoryRoot == "" || !filepath.IsAbs(repositoryRoot) {
		return "", false
	}
	canonicalProject := ""
	if aliases.projectRoot == projectRoot {
		canonicalProject = aliases.canonicalProject
	}
	if canonicalProject != "" && canonicalProject != projectRoot {
		if prefix, ok := treeStatusPrefix(canonicalProject, repositoryRoot); ok {
			return prefix, true
		}
	}
	canonicalRepo := ""
	if aliases.repoRoot == repositoryRoot {
		canonicalRepo = aliases.canonicalRepo
	}
	if canonicalRepo != "" && canonicalRepo != repositoryRoot {
		if prefix, ok := treeStatusPrefix(projectRoot, canonicalRepo); ok {
			return prefix, true
		}
		if canonicalProject != "" && canonicalProject != projectRoot {
			if prefix, ok := treeStatusPrefix(canonicalProject, canonicalRepo); ok {
				return prefix, true
			}
		}
	}
	return "", false
}

// treeStatusPrefix is the prefix that rebases a repository-relative change path onto the
// project root, and false when the tree cannot be colored at all.
func treeStatusPrefix(projectRoot, repositoryRoot string) (string, bool) {
	switch {
	case repositoryRoot == "":
		return "", false
	case repositoryRoot == ".":
		return "", true
	case !filepath.IsAbs(repositoryRoot):
		return "", false
	}
	rel, err := filepath.Rel(repositoryRoot, projectRoot)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	if rel == "." {
		return "", true
	}
	return filepath.ToSlash(rel) + "/", true
}

// treeStatusLetter is the letter the tree colors one change with. A conflict keeps the
// warning color of the change list, a rename keeps its own color, and every other state
// reads whichever side of the change carries it.
func treeStatusLetter(change core.GitChange) string {
	if change.Untracked || change.Status == "??" {
		return "?"
	}
	if change.Status == "!!" {
		return "I"
	}
	letters := strings.TrimSpace(change.Status)
	if letters == "" {
		return ""
	}
	switch {
	case strings.ContainsRune(letters, 'U'), letters == "AA", letters == "DD":
		return "!"
	case strings.ContainsRune(letters, 'R'):
		return "R"
	case strings.ContainsRune(letters, 'A'):
		return "A"
	case strings.ContainsRune(letters, 'D'):
		return "D"
	case strings.ContainsRune(letters, 'M'), strings.ContainsRune(letters, 'T'):
		return "M"
	}
	return ""
}

// treeTextColor is the color of a tree row's name and whether it comes from a Git or loaded
// plugin VCS state rather than the ordinary tree text.
func (a *App) treeTextColor(p *project, n *treeNode) (gfx.Color, bool) {
	if letter, ok := p.treeNodeVcsStatus(n); ok {
		return a.colors.treeStatusColor(letter), true
	}
	return treelist.Text(a.colors.Dark), false
}

// treeDisplayTextColor resolves the rendered row text color after applying directory metadata
// rules: a Git or plugin VCS exclusion uses the ignored yellow, a manual exclusion keeps the
// ordinary tree text like IDEA's excluded icon, whereas Color+TintText only applies when no VCS
// status wins.
func (a *App) treeDisplayTextColor(p *project, n *treeNode, entry core.ResolvedDirectoryEntry, hasMeta bool) gfx.Color {
	textColor, hasVcs := a.treeTextColor(p, n)
	if n.hidden && !hasVcs && (!hasMeta || entry.Role == "plain") {
		return a.colors.Subtle
	}
	if hasMeta {
		if entry.Excluded {
			if entry.Source == "vcs" || entry.Source == "worktree" || entry.Source == "auto" || p.treeVcsExcluded(n.path) {
				return a.colors.GitIgnored
			}
			return textColor
		}
		if !hasVcs && entry.Color != "" && (n.dir || entry.TintText) {
			if tinted, ok := readableTreeTint(entry.Color, a.colors.Dark); ok {
				return tinted
			}
		}
	} else if n.nestedWorktree || n.autoExcluded {
		return a.colors.GitIgnored
	}
	return textColor
}

// treeVcsExcluded reports whether rel is excluded by Git or a plugin VCS provider rather than
// by a user or plugin directory mark. A manual mark on the path or its nearest excluded
// ancestor wins over an outer Git exclusion, matching Core's layer order.
func (p *project) treeVcsExcluded(rel string) bool {
	if p == nil || rel == "" {
		return false
	}
	cleaned := path.Clean(rel)
	if entry, ok := p.indexing.presentation[cleaned]; ok && entry.Excluded && entry.Source == "vcs" {
		return true
	}
	for dir := cleaned; dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
		if reason, ok := p.indexing.status.ExcludedDirectories[dir]; ok {
			return reason == "git"
		}
	}
	return false
}
