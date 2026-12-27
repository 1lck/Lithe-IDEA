package sessions

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SQLite's tokenizers split on spaces, which Chinese, Japanese and Korean text rarely has. Text is
// therefore split here before it reaches the index: a run of letters and digits of other scripts
// is one lowercase word, and a run of characters of those scripts becomes every pair of adjacent
// characters plus its last character alone. Every character then starts a term, so a query of one
// character, which matches as a prefix, finds the run wherever the character is.
//
// Terms hold only letters and digits, and the index splits on ASCII punctuation and spaces only, so
// a quoted term never becomes a phrase, which an index without positions rejects.

const (
	// maxTermBytes cuts longer words, in the index and in queries alike, so a long identifier
	// still matches by its start and an encoded blob does not bloat the index.
	maxTermBytes  = 64
	maxQueryTerms = 32

	snippetBefore = 36
	snippetAfter  = 120
	previewLength = 120
)

type termKind int

const (
	// termWord is matched as a prefix, termPair exactly, and termSingle as a prefix of pairs.
	termWord termKind = iota
	termPair
	termSingle
	// termTail is the last character of a longer run. A query leaves it out, as the pairs cover it.
	termTail
)

type term struct {
	text string
	kind termKind
}

// indexTerms are the index terms of text, joined by spaces.
func indexTerms(text string) string {
	var joined strings.Builder
	for _, term := range splitTerms(text) {
		if joined.Len() != 0 {
			joined.WriteByte(' ')
		}
		joined.WriteString(term.text)
	}
	return joined.String()
}

// matchExpression is the FTS5 query for text that holds every term of query, "" when it has none.
func matchExpression(query string) string {
	var expression strings.Builder
	for _, term := range queryTerms(query) {
		if expression.Len() != 0 {
			expression.WriteByte(' ')
		}
		expression.WriteString(`"` + term.text + `"`)
		if term.kind != termPair {
			expression.WriteByte('*')
		}
	}
	return expression.String()
}

func queryTerms(query string) []term {
	var chosen []term
	for _, candidate := range splitTerms(query) {
		if candidate.kind == termTail || slices.ContainsFunc(chosen, func(seen term) bool { return seen.text == candidate.text }) {
			continue
		}
		if len(chosen) == maxQueryTerms {
			break
		}
		chosen = append(chosen, candidate)
	}
	return chosen
}

// Snippet is a piece of a search hit's text on one line, with "…" where it was cut. Matches are the
// UTF-8 byte ranges of Text the query's terms occur at, in order and merged.
type Snippet struct {
	Text    string   `json:"text"`
	Matches [][2]int `json:"matches"`
}

// SnippetOf cuts a snippet from the first of texts in which a term of query occurs, or else from
// the start of the first that has any text. It is nil when none has.
func SnippetOf(texts []string, query string) *Snippet {
	terms := queryTerms(query)
	var first []rune
	for _, text := range texts {
		characters := oneLine(text)
		if len(characters) == 0 {
			continue
		}
		if ranges := matchRanges(characters, terms); len(ranges) != 0 {
			start, end := max(ranges[0][0]-snippetBefore, 0), min(ranges[0][1]+snippetAfter, len(characters))
			found := cutSnippet(characters, start, end, ranges)
			return &found
		}
		if first == nil {
			first = characters
		}
	}
	if first == nil {
		return nil
	}
	start := cutSnippet(first, 0, min(snippetAfter, len(first)), nil)
	return &start
}

// PreviewOf joins texts on one line and keeps the start, "" when none has any text.
func PreviewOf(texts []string) string {
	var characters []rune
	for _, text := range texts {
		if len(characters) > previewLength {
			break
		}
		line := oneLine(text)
		if len(line) == 0 {
			continue
		}
		if len(characters) != 0 {
			characters = append(characters, ' ')
		}
		characters = append(characters, line...)
	}
	return cutSnippet(characters, 0, min(previewLength, len(characters)), nil).Text
}

// oneLine turns runs of white space into one space and drops control characters, and the
// replacement characters invalid UTF-8 leaves.
func oneLine(text string) []rune {
	var characters []rune
	space := false
	for _, character := range text {
		switch {
		case unicode.IsSpace(character):
			space = len(characters) != 0
		case unicode.IsControl(character) || character == utf8.RuneError:
		default:
			if space {
				characters = append(characters, ' ')
				space = false
			}
			characters = append(characters, character)
		}
	}
	return characters
}

// matchRanges finds terms the way the index does: a word wherever it starts a word, a pair where
// both characters are next to each other, and a single character anywhere in a run.
func matchRanges(characters []rune, terms []term) [][2]int {
	var ranges [][2]int
	for at := 0; at < len(characters); {
		start := at
		switch {
		case isUnspaced(characters[at]):
			for at < len(characters) && isUnspaced(characters[at]) {
				at++
			}
			for _, term := range terms {
				if term.kind != termPair && term.kind != termSingle {
					continue
				}
				text := []rune(term.text)
				for from := start; from+len(text) <= at; from++ {
					if slices.Equal(characters[from:from+len(text)], text) {
						ranges = append(ranges, [2]int{from, from + len(text)})
					}
				}
			}
		case isAlphanumeric(characters[at]):
			// lengths tell how many characters of the word a prefix covers.
			var word []byte
			var lengths []int
			for at < len(characters) && isAlphanumeric(characters[at]) && !isUnspaced(characters[at]) {
				word = appendLower(word, characters[at])
				lengths = append(lengths, len(word))
				at++
			}
			for _, term := range terms {
				if term.kind == termWord && strings.HasPrefix(string(word), term.text) {
					covered, _ := slices.BinarySearch(lengths, len(term.text))
					ranges = append(ranges, [2]int{start, start + min(covered+1, len(lengths))})
				}
			}
		default:
			at++
		}
	}
	slices.SortFunc(ranges, func(a, b [2]int) int { return slices.Compare(a[:], b[:]) })
	merged := ranges[:0]
	for _, found := range ranges {
		if last := len(merged) - 1; last >= 0 && found[0] <= merged[last][1] {
			merged[last][1] = max(merged[last][1], found[1])
		} else {
			merged = append(merged, found)
		}
	}
	return merged
}

func cutSnippet(characters []rune, start, end int, ranges [][2]int) Snippet {
	var text strings.Builder
	if start > 0 {
		text.WriteRune('…')
	}
	offsets := make([]int, 0, end-start+1)
	for _, character := range characters[start:end] {
		offsets = append(offsets, text.Len())
		text.WriteRune(character)
	}
	offsets = append(offsets, text.Len())
	if end < len(characters) {
		text.WriteRune('…')
	}
	matches := [][2]int{}
	for _, found := range ranges {
		if from, to := max(found[0], start), min(found[1], end); from < to {
			matches = append(matches, [2]int{offsets[from-start], offsets[to-start]})
		}
	}
	return Snippet{Text: text.String(), Matches: matches}
}

func appendLower(word []byte, character rune) []byte {
	lowered := [2]rune{unicode.ToLower(character)}
	count := 1
	if character == 'İ' {
		// The only character whose lowercase form is two characters.
		lowered, count = [2]rune{'i', '\u0307'}, 2
	}
	for _, lower := range lowered[:count] {
		if len(word)+utf8.RuneLen(lower) <= maxTermBytes {
			word = utf8.AppendRune(word, lower)
		}
	}
	return word
}

func splitTerms(text string) []term {
	var terms []term
	var word []byte
	var run []rune
	flush := func() {
		if len(word) != 0 {
			terms = append(terms, term{string(word), termWord})
			word = word[:0]
		}
		for at := 1; at < len(run); at++ {
			terms = append(terms, term{string(run[at-1 : at+1]), termPair})
		}
		if len(run) != 0 {
			kind := termTail
			if len(run) == 1 {
				kind = termSingle
			}
			terms = append(terms, term{string(run[len(run)-1:]), kind})
			run = run[:0]
		}
	}
	for _, character := range text {
		switch {
		case isUnspaced(character):
			if len(word) != 0 {
				flush()
			}
			run = append(run, character)
		case isAlphanumeric(character):
			if len(run) != 0 {
				flush()
			}
			word = appendLower(word, character)
		default:
			flush()
		}
	}
	flush()
	return terms
}

func isAlphanumeric(character rune) bool {
	return unicode.IsLetter(character) || unicode.IsNumber(character) ||
		unicode.In(character, unicode.Other_Alphabetic, unicode.Other_Lowercase, unicode.Other_Uppercase)
}

// isUnspaced tells the characters of scripts written without spaces between words: kana, Han
// ideographs with their extensions, and Hangul syllables.
func isUnspaced(character rune) bool {
	switch {
	case character < 0x3040:
		return false
	case character <= 0x30FF,
		0x3400 <= character && character <= 0x4DBF,
		0x4E00 <= character && character <= 0x9FFF,
		0xAC00 <= character && character <= 0xD7AF,
		0xF900 <= character && character <= 0xFAFF,
		0x20000 <= character && character <= 0x323AF:
		return true
	}
	return false
}
