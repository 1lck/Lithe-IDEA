package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
)

// pairs are the brackets and quotes typed together. Typora leaves Markdown's
// own marks and full width brackets single.
var pairs = map[rune]rune{'(': ')', '[': ']', '{': '}', '"': '"', '\'': '\''}

// autoPair adds the second half of a typed bracket or quote, and types over
// one that is already there.
func (w *previewWindow) autoPair(event app.TextEvent) bool {
	if event.Kind != app.TextInsert || w.mode != modePreview {
		return false
	}
	r, size := utf8.DecodeRuneInString(event.Text)
	if size != len(event.Text) || size == 0 {
		return false
	}
	p, ok := w.editPoint()
	if !ok || p.start != p.end {
		return false
	}
	col := p.start - p.from
	before, _ := utf8.DecodeLastRuneInString(p.text[:col])
	after, next := utf8.DecodeRuneInString(p.text[col:])
	if col == 0 {
		before = 0
	}
	if col == len(p.text) {
		after = 0
	}
	if after == r && strings.ContainsRune(`)]}"'`, r) {
		return w.sourceView.SetSelection(p.start+next, p.start+next)
	}
	closer, ok := pairs[r]
	if !ok || before == '\\' {
		return false
	}
	if closer == r {
		from := p.from
		if p.block != nil {
			from = p.src.LineStart(p.block.first)
		}
		text, _ := p.src.Substring(from, p.start)
		// An apostrophe and a closing quote stay single.
		if before == r || isQuotedWordRune(before) || isQuotedWordRune(after) || strings.ContainsRune(".?,!:~)]", before) || closesQuote(text, r) {
			return false
		}
	} else if after != 0 && !unicode.IsSpace(after) && !strings.ContainsRune("[]{}()\"'`>$", after) {
		// Brackets typed in front of text are to go around it.
		return false
	}
	return w.replaceSource(p.start, p.start, string(r)+string(closer), p.start+size, p.start+size)
}

func isQuotedWordRune(r rune) bool {
	return r == '_' || r < 0x2E80 && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

// closesQuote reports whether text leaves a quote of this kind open.
func closesQuote(text string, quote rune) bool {
	var open, outer, before rune
	for _, r := range text {
		if r == '"' || r == '\'' && (open != 0 || !isQuotedWordRune(before)) {
			switch {
			case open == 0:
				open = r
			case open == r:
				open, outer = 0, 0
			case outer != 0:
				outer = 0
			default:
				outer = r
			}
		}
		before = r
	}
	return open == quote || outer == quote
}
