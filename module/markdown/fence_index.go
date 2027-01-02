package main

import (
	"iter"
	"sort"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/vivaui/viva/markdown"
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
	if content, found := stripQuotePrefix(line); found {
		line, quoted = content, true
	}
	marker, length, rest, ok = parseFenceMarker(line)
	return
}

func parseFenceMarker(line string) (marker byte, length int, rest string, ok bool) {
	line = trimUpToThreeSpaces(line)
	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return 0, 0, "", false
	}
	length = countRun(line, 0, line[0])
	if length < 3 {
		return 0, 0, "", false
	}
	return line[0], length, line[length:], true
}

func firstInfoWord(rest string) string {
	for field := range strings.FieldsSeq(rest) {
		return field
	}
	return ""
}

// Use the same block parser as the preview. In particular, a table consumes
// its data rows before a fence-looking first cell can open a code block.
func scanFenceBlocks(source string) []fenceBlock {
	if !strings.Contains(source, "```") && !strings.Contains(source, "~~~") {
		return nil
	}
	var doc markdown.Document
	markdownhtml.Parse(&doc, source)
	return parsedFences(source, &doc)
}

func parsedFences(source string, doc *markdown.Document) []fenceBlock {
	blocks, _ := mediaFences(source, doc)
	return blocks
}

// The second slice starts at the first fence whose range differs from Viva's.
func mediaFences(source string, doc *markdown.Document) (all, corrected []fenceBlock) {
	var blocks []fenceBlock
	line, prev := 1, 0
	for _, b := range doc.Blocks {
		if b.Kind != markdown.Code {
			continue
		}
		line += strings.Count(source[prev:b.Start], "\n")
		prev = b.Start
		open, _, _ := strings.Cut(source[b.Start:], "\n")
		end := b.End
		// Viva excludes the last line break from its source ranges.
		if end < len(source) && source[end] == '\r' {
			end++
		}
		if end < len(source) && source[end] == '\n' {
			end++
		}
		blocks = append(blocks, fenceBlock{
			Start: b.Start, Body: min(b.Start+len(open)+1, len(source)), End: end,
			Line: line, Lang: firstInfoWord(b.Info),
		})
		if b.Quote > 0 && correctQuotedFence(source, &blocks[len(blocks)-1], b.Quote) {
			all = resumeFences(source, blocks)
			return all, all[len(blocks)-1:]
		}
	}
	return blocks, nil
}

// A quoted example can contain a literal closing marker or end when the
// quote ends. Keep those blocks out of the surrounding Markdown parse so
// the following fences and media start on the same lines in both views.
// Media expansion preserves line numbers and leaves fence bytes untouched.
func parseAroundQuotedFences(doc *markdown.Document, source string, starts []int, fences []fenceBlock) {
	var quoted []markdown.Block
	input := []byte(source)
	for _, f := range fences {
		start := starts[f.Line-1]
		end := start + (f.End - f.Start)
		open := source[start : start+(f.Body-f.Start)]
		_, depth := stripBlockquotePrefixes(open)
		if depth == 0 {
			continue
		}
		var body strings.Builder
		readQuotedFence(strings.Lines(source[start:end]), depth, &body)
		raw := strings.TrimSuffix(strings.TrimSuffix(source[start:end], "\n"), "\r")
		quoted = append(quoted, markdown.Block{
			Kind: markdown.Code, Quote: depth, Info: f.Lang, Text: body.String(),
			Start: start, End: start + len(raw),
		})
		for i := start; i < end; i++ {
			if input[i] != '\n' && input[i] != '\r' {
				input[i] = ' '
			}
		}
	}
	markdownhtml.Parse(doc, string(input))
	blocks := make([]markdown.Block, 0, len(doc.Blocks)+len(quoted))
	for _, b := range doc.Blocks {
		for len(quoted) > 0 && quoted[0].Start < b.Start {
			blocks = append(blocks, quoted[0])
			quoted = quoted[1:]
		}
		blocks = append(blocks, b)
	}
	doc.Blocks = append(blocks, quoted...)
}

func correctQuotedFence(source string, b *fenceBlock, depth int) bool {
	end := b.Start + readQuotedFence(strings.Lines(source[b.Start:]), depth, nil)
	if end == b.End || end == b.Start {
		return false
	}
	b.End = end
	return true
}

// After a correction even non-overlapping blocks can have their openers
// and closers reversed. Resume at the corrected boundary. Parse only through
// each candidate opener so repeated corrections don't reparse the same tail.
func resumeFences(source string, blocks []fenceBlock) []fenceBlock {
	prev := blocks[len(blocks)-1]
	start := prev.End
	line := prev.Line + strings.Count(source[prev.Start:start], "\n")
	var doc markdown.Document
	inTable := false
	for pos := start; pos < len(source); {
		raw, _, _ := strings.Cut(source[pos:], "\n")
		next := min(pos+len(raw)+1, len(source))
		// Only consecutive pipe rows can make an opener a table cell.
		if !strings.Contains(raw, "|") {
			start, inTable = pos, false
		}
		if _, _, depth, ok := parseStatsOpeningFence(raw); ok && !inTable {
			markdownhtml.Parse(&doc, source[start:next])
			last := doc.Blocks[len(doc.Blocks)-1]
			inTable = last.Kind == markdown.Table
			if last.Kind == markdown.Code {
				end := pos + readQuotedFence(strings.Lines(source[pos:]), depth, nil)
				blocks = append(blocks, fenceBlock{
					Start: pos, Body: next, End: end, Line: line, Lang: firstInfoWord(last.Info),
				})
				next = end
			}
			start = next
		}
		line += strings.Count(source[pos:next], "\n")
		pos = next
	}
	return blocks
}

// readQuotedFence counts source bytes in a fence (depth zero for plain code) and optionally
// collects its body. Viva strips all leading quote markers, so literal code
// like "> ~~~" can even end the parsed block early. Stop at the opener's depth.
func readQuotedFence(lines iter.Seq[string], depth int, body *strings.Builder) int {
	var marker byte
	var length, indent, size, rows int
	for raw := range lines {
		line := strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
		for range depth {
			var ok bool
			line, ok = stripQuotePrefix(line)
			if !ok {
				return size
			}
		}
		size += len(raw)
		ch, n, suffix, ok := parseFenceMarker(line)
		if marker == 0 {
			if !ok {
				return 0
			}
			marker, length = ch, n
			indent = len(line) - len(trimUpToThreeSpaces(line))
			continue
		}
		if ch == marker && n >= length && strings.Trim(suffix, " \t") == "" {
			break
		}
		if body != nil {
			if rows > 0 {
				body.WriteByte('\n')
			}
			rows++
			skip := 0
			for skip < indent && skip < len(line) && line[skip] == ' ' {
				skip++
			}
			body.WriteString(line[skip:])
		}
	}
	return size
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
