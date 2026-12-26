package main

import (
	"sort"
	"strings"
)

// fenceBlock describes one complete fenced code block in UTF-8 byte offsets.
type fenceBlock struct {
	Start int // opening fence line start
	Body  int // first byte of code body (after opening fence line break)
	End   int // exclusive end (after closing fence line break, or EOF if unclosed)
	Line  int // 1-based opening line number
	Lang  string
}

type fenceSpec struct {
	marker byte
	length int
	quoted bool
}

func parseFenceLine(line string) (marker byte, length int, rest string, quoted bool, ok bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i < len(line) && line[i] == '>' {
		quoted = true
		i++
		if i < len(line) && line[i] == ' ' {
			i++
		}
		spaces := 0
		for i < len(line) && spaces < 3 && line[i] == ' ' {
			i++
			spaces++
		}
	}
	if i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return 0, 0, "", quoted, false
	}
	marker = line[i]
	start := i
	for i < len(line) && line[i] == marker {
		i++
	}
	length = i - start
	if length < 3 {
		return 0, 0, "", quoted, false
	}
	return marker, length, line[i:], quoted, true
}

func firstInfoWord(rest string) string {
	for field := range strings.FieldsSeq(rest) {
		return field
	}
	return ""
}

// scanFenceBlocks scans source once in linear time to index all fenced code blocks, supporting
// backtick and tilde fences, blockquote-nested fences, CRLF/LF endings, and unclosed fences.
func scanFenceBlocks(source string) []fenceBlock {
	var blocks []fenceBlock
	var active *fenceSpec
	var current fenceBlock

	lineNum := 1
	i := 0
	for i < len(source) {
		start := i
		for i < len(source) && source[i] != '\n' {
			i++
		}
		next := i
		if next < len(source) {
			next++
		}
		end := i
		if end > start && source[end-1] == '\r' {
			end--
		}
		line := source[start:end]

		if active != nil {
			marker, length, rest, quoted, ok := parseFenceLine(line)
			if active.quoted && !quoted {
				// Blockquote ended before explicit closing fence.
				current.End = start
				blocks = append(blocks, current)
				active = nil
			} else if ok && marker == active.marker && length >= active.length && strings.Trim(rest, " \t") == "" {
				current.End = next
				blocks = append(blocks, current)
				active = nil
				lineNum++
				i = next
				continue
			} else {
				lineNum++
				i = next
				continue
			}
		}

		if marker, length, rest, quoted, ok := parseFenceLine(line); ok {
			if marker != '`' || strings.IndexByte(rest, '`') < 0 {
				active = &fenceSpec{marker: marker, length: length, quoted: quoted}
				current = fenceBlock{
					Start: start,
					Body:  next,
					End:   len(source),
					Line:  lineNum,
					Lang:  firstInfoWord(rest),
				}
			}
		}
		lineNum++
		i = next
	}
	if active != nil {
		current.End = len(source)
		blocks = append(blocks, current)
	}
	return blocks
}

func computeLineStarts(source string) []int {
	starts := []int{0}
	for i := 0; i < len(source); i++ {
		if source[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func lineOfOffset(lineStarts []int, offset int) int {
	if len(lineStarts) == 0 {
		return 0
	}
	return max(sort.SearchInts(lineStarts, offset+1)-1, 0)
}
