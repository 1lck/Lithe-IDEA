// Package pathset answers questions about a batch of slash-separated paths in the depth of one
// path instead of the size of the batch, so an action on thousands of selected rows does not
// compare every row with every change.
package pathset

import "strings"

// Of indexes paths for HeldBy.
func Of(paths []string) map[string]struct{} {
	set := make(map[string]struct{}, len(paths))
	for _, at := range paths {
		set[at] = struct{}{}
	}
	return set
}

// HeldBy reports whether at is a path of set or lies below one. The empty path is the root and
// holds every path.
func HeldBy[V any](set map[string]V, at string) bool {
	if len(set) == 0 {
		return false
	}
	if _, root := set[""]; root {
		return true
	}
	for {
		if _, ok := set[at]; ok {
			return true
		}
		cut := strings.LastIndexByte(at, '/')
		if cut < 0 {
			return false
		}
		at = at[:cut]
	}
}

// Unique returns the values without repeats, in the order they first appear.
func Unique[T comparable](values []T) []T {
	seen := make(map[T]struct{}, len(values))
	var out []T
	for _, value := range values {
		if _, repeated := seen[value]; !repeated {
			seen[value] = struct{}{}
			out = append(out, value)
		}
	}
	return out
}
