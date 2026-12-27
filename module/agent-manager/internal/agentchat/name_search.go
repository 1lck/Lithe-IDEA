package agentchat

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// searchNames are the indexes of the names query finds, the closest first and equally close ones
// in the order of names: the whole name, its start, the start of a word in it, any part of it,
// then pieces of it in order that each start a word after the first, as "gm" finds "gpt-mini".
// Case does not matter.
func searchNames(query string, names []string) []int {
	type hit struct{ index, distance int }
	var hits []hit
	wanted := []rune(strings.ToLower(strings.TrimSpace(query)))
	for i, name := range names {
		if distance := nameDistance(wanted, name); distance >= 0 {
			hits = append(hits, hit{i, distance})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(a.distance, b.distance) })
	found := make([]int, len(hits))
	for i, hit := range hits {
		found[i] = hit.index
	}
	return found
}

// nameDistance is how far name is from the lowercase query, 0 for the same and -1 for no match.
func nameDistance(query []rune, name string) int {
	text := []rune(name)
	starts := make([]bool, len(text))
	for i, r := range text {
		starts[i] = i == 0 || !unicode.In(text[i-1], unicode.L, unicode.N) ||
			unicode.IsUpper(r) && (!unicode.IsUpper(text[i-1]) || i+1 < len(text) && unicode.IsLower(text[i+1])) ||
			unicode.IsNumber(r) && !unicode.IsNumber(text[i-1])
	}
	for i, r := range text {
		text[i] = unicode.ToLower(r)
	}
	if len(query) == 0 || len(query) > len(text) {
		return -1
	}
	distance := -1
	for at := 0; at+len(query) <= len(text); at++ {
		if !slices.Equal(text[at:at+len(query)], query) {
			continue
		}
		switch {
		case len(query) == len(text):
			return 0
		case at == 0:
			return 1
		case starts[at]:
			return 2
		}
		distance = 3
	}
	if distance >= 0 {
		return distance
	}
	// ends[i] says the query so far can end at text[i].
	ends := make([]bool, len(text))
	for row, wanted := range query {
		next, before := make([]bool, len(text)), false
		for i, r := range text {
			next[i] = r == wanted && (row == 0 || i > 0 && ends[i-1] || starts[i] && before)
			before = before || ends[i]
		}
		ends = next
	}
	if slices.Contains(ends, true) {
		return 4
	}
	return -1
}
