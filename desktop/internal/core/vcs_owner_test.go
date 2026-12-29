package core

import "testing"

func TestVcsOwnerOfNestedAmbiguousAndEnclosingRoots(t *testing.T) {
	for _, tc := range []struct {
		name             string
		roots, ambiguous []string
		paths            []string
		want             []*string
	}{
		{"nested", []string{"", "services/legacy"}, []string{"mixed"}, []string{"README.md", "services/legacy/a", "mixed/a", "services/legacy-other/a"}, []*string{ownerRoot(""), ownerRoot("services/legacy"), nil, ownerRoot("")}},
		{"multiLevelAndSiblingPrefixes", []string{"", "a", "a/b", "a/b/c"}, nil, []string{"root.txt", "a/b", "a/bc", "a/b/file.txt", "a/b2/x", "a/b/c/deep.txt"}, []*string{ownerRoot(""), ownerRoot("a/b"), ownerRoot("a"), ownerRoot("a/b"), ownerRoot("a"), ownerRoot("a/b/c")}},
		{"enclosing", []string{"../..", ".."}, nil, []string{"", "src/a"}, []*string{ownerRoot(".."), ownerRoot("..")}},
		{"ambiguousEnclosingWithWorkspaceRoot", []string{""}, []string{".."}, []string{"src/a"}, []*string{ownerRoot("")}},
		{"ambiguousEnclosingWithoutWorkspaceRoot", nil, []string{".."}, []string{"src/a"}, []*string{nil}},
		{"dotDotNamedChildVsEnclosing", []string{"..", "..repo"}, nil, []string{"README.md", "..repo/a.txt"}, []*string{ownerRoot(".."), ownerRoot("..repo")}},
		{"nestedInAmbiguous", []string{"", "mixed/known"}, []string{"mixed"}, []string{"mixed/a", "mixed/known/a"}, []*string{nil, ownerRoot("mixed/known")}},
		{"none", nil, nil, []string{"a"}, []*string{nil}},
		{"empty", nil, nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owners, err := NewClient().VcsOwnerOf(testContext(t), tc.roots, tc.ambiguous, tc.paths)
			if err != nil || len(owners) != len(tc.want) {
				t.Fatalf("VcsOwnerOf = %+v, %v", owners, err)
			}
			for i, owner := range owners {
				want := tc.want[i]
				if owner.Path != tc.paths[i] || (owner.Root == nil) != (want == nil) || want != nil && *owner.Root != *want {
					t.Fatalf("owner[%d] = %+v, want root %v", i, owner, want)
				}
			}
		})
	}
}

func ownerRoot(value string) *string { return &value }

func TestVcsOwnerOfRejectsInvalidPaths(t *testing.T) {
	for _, path := range []string{"../outside", "/absolute", "a/../b", "a\\b"} {
		_, err := NewClient().VcsOwnerOf(testContext(t), []string{""}, nil, []string{path})
		requireCode(t, err, CodeInvalidRequest)
	}
	_, err := NewClient().VcsOwnerOf(testContext(t), []string{"a/.."}, nil, []string{"a"})
	requireCode(t, err, CodeInvalidRequest)
}
