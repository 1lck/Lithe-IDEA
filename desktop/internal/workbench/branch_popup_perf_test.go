package workbench

import (
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestBranchPopupHeaderBorrowsSectionRefs(t *testing.T) {
	const count = 1024
	s := logSection{refs: make([]core.GitReference, count), nodes: make([]core.ReferenceTreeNode, count)}
	for i := range s.nodes {
		idx := count - i - 1
		s.nodes[i].Reference = &idx
	}
	s.refs[count-1].FullName = "refs/heads/topic"
	favorites := map[string]bool{"refs/heads/topic": true}
	refs := branchPopupSectionRefs(&s, true, "", false, favorites)
	if len(refs) != count || &refs[0] != &s.refs[0] {
		t.Fatal("unfiltered header flattened or copied the section")
	}
	sections := [3]logSection{s}
	match := branchPopupFavorites(&sections, favorites, true)
	if len(match) != 1 || &match[0] != &s.refs[count-1] {
		t.Fatal("folded favorites should borrow a single matching reference")
	}
	if got := branchPopupFavorites(&sections, map[string]bool{"deleted": true}, true); len(got) != 0 {
		t.Fatal("a stale favorite displayed an empty section")
	}
}

func TestBranchPopupFilteredOrder(t *testing.T) {
	first, second, invalid := 0, 1, 2
	local := logSection{
		refs: []core.GitReference{
			{FullName: "refs/heads/topic/a", ShortName: "topic/a"},
			{FullName: "refs/heads/topic/B", ShortName: "topic/B"},
		},
		nodes: []core.ReferenceTreeNode{{Children: []core.ReferenceTreeNode{
			{Reference: &second}, {Reference: &invalid}, {Reference: &first},
		}}},
	}
	remote := logSection{refs: []core.GitReference{{FullName: "refs/remotes/origin/topic", ShortName: "origin/topic"}}}
	sections := [3]logSection{local, remote}
	favorites := map[string]bool{"refs/heads/topic/B": true, "refs/remotes/origin/topic": true}
	if got, want := branchPopupFavorites(&sections, favorites, false), []core.GitReference{local.refs[1], remote.refs[0]}; !reflect.DeepEqual(got, want) {
		t.Fatalf("favorites = %v, want %v", got, want)
	}
	for _, query := range []string{"", "topic", "/b", "/a", "missing"} {
		for _, only := range []bool{false, true} {
			want := collectFlatSectionRefs(&local)
			if only {
				want = filterFavoriteReferences(want, favorites)
			}
			if query != "" {
				want = matchingReferences(want, query)
			}
			if got := branchPopupSectionRefs(&local, false, query, only, favorites); !reflect.DeepEqual(got, want) {
				t.Fatalf("query=%q favoritesOnly=%t: got %v, want %v", query, only, got, want)
			}
		}
	}
}
