package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// branchPopupSectionRefs returns references in display order for flat rows. For a
// folded or grouped section the caller only needs to know whether to draw its
// header; the section owns exactly its kind's refs, so borrow them without DFS.
func branchPopupSectionRefs(s *logSection, headerOnly bool, query string, favoritesOnly bool, favorites map[string]bool) []core.GitReference {
	if favoritesOnly && len(favorites) == 0 {
		return nil
	}
	if headerOnly && query == "" {
		if !favoritesOnly {
			return s.refs
		}
		for i := range s.refs {
			if favorites[s.refs[i].FullName] {
				return s.refs[i : i+1]
			}
		}
		return nil
	}
	if !favoritesOnly && query == "" {
		return collectFlatSectionRefs(s)
	}
	var matches []core.GitReference
	visitSectionRefs(s, func(r *core.GitReference) {
		if favoritesOnly && !favorites[r.FullName] {
			return
		}
		if query == "" || strings.Contains(strings.ToLower(r.ShortName), query) {
			matches = append(matches, *r)
		}
	})
	return matches
}

func branchPopupFavorites(sections *[3]logSection, favorites map[string]bool, collapsed bool) []core.GitReference {
	if len(favorites) == 0 {
		return nil
	}
	var refs []core.GitReference
	for i := range sections {
		s := &sections[i]
		if collapsed {
			if match := branchPopupSectionRefs(s, true, "", true, favorites); len(match) != 0 {
				return match
			}
			continue
		}
		visitSectionRefs(s, func(r *core.GitReference) {
			if favorites[r.FullName] {
				refs = append(refs, *r)
			}
		})
	}
	return refs
}
