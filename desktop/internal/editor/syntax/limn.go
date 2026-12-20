package syntax

import (
	"bytes"
	"strings"
	"sync"
	"unsafe"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/ekesti/limn"
	"github.com/ekesti/limn/lang"
)

// Limn tokenizes the bundled languages. It scans a document from a checkpoint, a state it
// emits at the start of each line it can resume at, so a line is lexed by scanning from the
// last checkpoint at or before it. Its tokens have one of a few kinds; limnNamer gives them the
// token names the color schemes are written against, per language family.

const (
	// limnChunkLines and limnChunkBytes bound the lines one scan keeps for the lines after the
	// one asked for, as when a view paints a screen or the worker a segment.
	limnChunkLines = 128
	limnChunkBytes = 256 << 10
	// limnLookahead bounds how much of the line after a chunk a scan reads, so that a token
	// that depends on the next line, as a Markdown setext heading, is named as in the document.
	limnLookahead = 1 << 10
	// limnReplayBytes bounds the text before a line a scan reads to reach it from its
	// checkpoint. Further from any checkpoint, as deep in a comment of a megabyte, the scan
	// starts this far before the line in the initial state, the way guessing a state does.
	limnReplayBytes = 1 << 20
)

// limnRegistry is every Limn grammar, built when a bundled language is first highlighted.
var limnRegistry = sync.OnceValue(lang.All)

// limnAliases maps Lithe bundled language IDs whose names differ from Limn's.
var limnAliases = map[string]string{
	"javascriptreact": "jsx",
	"objective-cpp":   "objcpp",
	"typescriptreact": "tsx",
}

// limnGrammar returns the Limn grammar for a Lithe language ID, or nil when Limn does not
// highlight it (such as plaintext).
func limnGrammar(name string) *limn.Grammar {
	if name == "" || name == "plaintext" {
		return nil
	}
	if alias, ok := limnAliases[name]; ok {
		name = alias
	}
	return limnRegistry().Lookup(name)
}

// limnFlavor is how a language family's tokens are named.
type limnFlavor uint8

const (
	flavorCode limnFlavor = iota
	flavorJava
	flavorHTML
	flavorXML
	flavorMarkdown
	flavorJSON
	flavorYAML
	flavorTOML
	flavorINI
	flavorDotenv
	flavorCSS
)

// limnLanguage is a Limn grammar and how its tokens are named.
type limnLanguage struct {
	grammar *limn.Grammar
	flavor  limnFlavor
	// atVariable says a name that starts with @ is a variable, as in Ruby, not an annotation.
	atVariable bool
}

func newLimnLanguage(id string, grammar *limn.Grammar) *limnLanguage {
	l := &limnLanguage{grammar: grammar}
	switch grammar.Name() {
	case "java":
		l.flavor = flavorJava
	case "html", "php":
		l.flavor = flavorHTML
	case "xml":
		l.flavor = flavorXML
	case "markdown", "md":
		l.flavor = flavorMarkdown
	case "json":
		l.flavor = flavorJSON
	case "yaml":
		l.flavor = flavorYAML
	case "toml":
		l.flavor = flavorTOML
	case "ini":
		l.flavor = flavorINI
	case "dotenv":
		l.flavor = flavorDotenv
	case "css", "scss", "less":
		l.flavor = flavorCSS
	}
	switch id {
	case "ruby", "perl", "powershell":
		l.atVariable = true
	}
	return l
}

// limnSource is the Limn engine for one goroutine. It keeps the lines of its last scan, so the
// lines after the one asked for, which are asked for next, need no scan of their own.
type limnSource struct {
	lang *limnLanguage
	// The chunk: lines first to first+len(offsets)-2 of text, their start states, and their
	// tokens, the pairs of line i from offsets[i] to offsets[i+1] and its candidate tokens from
	// lexOffsets[i] to lexOffsets[i+1].
	text       rope.Rope
	valid      bool
	first      int
	states     []lexState
	offsets    []int32
	lexOffsets []int32
	pairs      []uint32
	lex        []lexToken
	src        []byte
}

func (s *limnSource) hit(text rope.Rope, line int, state lexState) bool {
	return s.valid && s.text.Same(text) && line >= s.first && line < s.first+len(s.states)-1 &&
		s.states[line-s.first] == state
}

func (s *limnSource) tokenizeLine(t *lineTokenizer, text rope.Rope, line int, state lexState, long bool) (lexState, bool) {
	if !long && !s.hit(text, line, state) {
		s.scan(t, text, line, state, line+1+s.window(text, line), false)
	}
	if long {
		// A long line is scanned on its own and only as far as t.line holds. If it started at
		// a checkpoint (back == 0), the next line starts at that same checkpoint without
		// replaying the long line; if it was inside an open construct from an earlier anchor
		// (back > 0), the next line keeps that anchor so the construct continues after it.
		s.scan(t, text, line, state, line+1, true)
		s.valid = false
		s.copyLine(t, 0)
		end := state
		if end.back > 0 {
			end.back++
		}
		return end, false
	}
	i := line - s.first
	s.copyLine(t, i)
	return s.states[i+1], false
}

// window is how many lines after line one scan keeps: up to limnChunkLines or limnChunkBytes,
// and never a line longer than maxLineBytes, which is scanned on its own.
func (s *limnSource) window(text rope.Rope, line int) int {
	count := text.LineCount()
	limit := min(count, line+limnChunkLines)
	if limit <= line+1 {
		return 0
	}
	start := text.LineStart(line)
	maxEnd := min(text.Len(), start+limnChunkBytes)
	// Fast path: if the full chunk window fits in limnChunkBytes and no line exceeds
	// maxLineBytes, avoid per-line rope.LineStart/LineEnd lookups by scanning newlines in chunks.
	endLine := limit
	if endLine < count {
		if endOff := text.LineStart(endLine); endOff < maxEnd {
			maxEnd = endOff
		}
	}
	n := 0
	lineBytes := 0
	prevCR := false
	lineIndex := line
	text.Chunks(start, maxEnd, func(chunk string) bool {
		for len(chunk) > 0 {
			nl := strings.IndexByte(chunk, '\n')
			if nl < 0 {
				lineBytes += len(chunk)
				prevCR = chunk[len(chunk)-1] == '\r'
				if lineIndex > line && lineBytes > maxLineBytes {
					return false
				}
				return true
			}
			lineBytes += nl
			if nl > 0 && chunk[nl-1] == '\r' || nl == 0 && prevCR {
				lineBytes--
			}
			if lineIndex > line {
				if lineBytes > maxLineBytes {
					return false
				}
				n++
				if n >= limnChunkLines-1 {
					return false
				}
			}
			lineIndex++
			lineBytes = 0
			prevCR = false
			chunk = chunk[nl+1:]
		}
		return true
	})
	if lineIndex > line && lineIndex < count && n < limnChunkLines-1 && maxEnd == text.Len() && lineBytes <= maxLineBytes {
		// Last line without trailing newline.
		if lineIndex == count-1 {
			n++
		}
	}
	return min(n, count-1-line)
}

func (s *limnSource) copyLine(t *lineTokenizer, i int) {
	for k := s.offsets[i]; k < s.offsets[i+1]; k += 2 {
		t.emit(int(s.pairs[k]), Name(s.pairs[k+1]))
	}
	if t.collect {
		t.lex = append(t.lex, s.lex[s.lexOffsets[i]:s.lexOffsets[i+1]]...)
	}
}

// scan lexes lines line to end-1 of text, line starting in state, into the chunk. long says
// line is longer than maxLineBytes and only the part of it in t.line is read.
func (s *limnSource) scan(t *lineTokenizer, text rope.Rope, line int, state lexState, end int, long bool) {
	anchor, cp, mode := line-int(state.back), state.cp, state.mode
	lineStart := text.LineStart(line)
	if anchor < 0 || anchor > line {
		anchor, cp, mode = line, limn.Checkpoint{}, 0
	}
	if lineStart-text.LineStart(anchor) > limnReplayBytes {
		anchor = min(line, text.LineOf(lineStart-limnReplayBytes)+1)
		cp, mode = limn.Checkpoint{}, 0
	}
	from := text.LineStart(anchor)
	to := text.Len()
	switch {
	case long:
		to = lineStart + len(t.line)
	case end < text.LineCount():
		next := text.LineStart(end)
		to = min(text.LineEnd(end)+1, next+limnLookahead, text.Len())
	}
	s.src = text.AppendRange(s.src[:0], from, to)
	// The source is only read during the scan and only changed by the next one.
	src := unsafe.String(unsafe.SliceData(s.src), len(s.src))

	count := end - line
	s.text, s.valid, s.first = text, true, line
	if cap(s.states) < count+1 {
		s.states = make([]lexState, count+1)
	} else {
		s.states = s.states[:count+1]
		clear(s.states)
	}
	if cap(s.offsets) < count+1 {
		s.offsets = make([]int32, count+1)
	} else {
		s.offsets = s.offsets[:count+1]
		clear(s.offsets)
	}
	if cap(s.lexOffsets) < count+1 {
		s.lexOffsets = make([]int32, count+1)
	} else {
		s.lexOffsets = s.lexOffsets[:count+1]
		clear(s.lexOffsets)
	}
	s.pairs, s.lex = s.pairs[:0], s.lex[:0]

	namer := limnNamer{lang: s.lang, mode: mode}
	// cur is the line the scan is in, curStart and curEnd the offsets its text starts and ends
	// at, and nextStart the offset the line after it starts at. All computed directly from s.src
	// so scanning never calls rope.LineStart/LineEnd per line.
	lineBounds := func(pos int) (lineEnd, nextLineStart int) {
		rel := pos - from
		if rel < len(s.src) {
			if nl := bytes.IndexByte(s.src[rel:], '\n'); nl >= 0 {
				endOff := pos + nl
				nextOff := endOff + 1
				if endOff > pos && s.src[endOff-1-from] == '\r' {
					endOff--
				}
				return endOff, nextOff
			}
		}
		endOff := from + len(s.src)
		if endOff > pos && s.src[endOff-1-from] == '\r' {
			endOff--
		}
		return endOff, text.Len() + 1
	}
	cur := anchor
	curStart := from
	curEnd, nextStart := lineBounds(curStart)
	// The state of a line is that of its anchor, the last line before it with a checkpoint.
	anchorLine, anchorCP, anchorMode := anchor, cp, mode
	lineFirst := 0
	enter := func(k int) {
		if k > line && k <= end {
			s.offsets[k-line] = int32(len(s.pairs))
			s.lexOffsets[k-line] = int32(len(s.lex))
			s.states[k-line] = lexState{cp: anchorCP, back: int32(k - anchorLine), mode: anchorMode}
		}
		lineFirst = len(s.pairs)
	}
	advance := func(offset int) {
		for offset >= nextStart && cur < end {
			cur++
			curStart = nextStart
			curEnd, nextStart = lineBounds(curStart)
			enter(cur)
		}
	}
	if anchor == line {
		lineFirst = 0
	}
	limn.ScanFrom(src, from, cp, s.lang.grammar, limnRegistry(),
		func(token limn.Token) {
			start, stop := int(token.Start), int(token.End)
			word := src[start-from : stop-from]
			name := namer.name(token.Kind, word)
			class := namer.class(token.Kind, word)
			for at := start; at < stop; {
				advance(at)
				if cur >= end {
					return
				}
				if cur >= line && at < curEnd {
					column := uint32(at - curStart)
					if len(s.pairs) == lineFirst || s.pairs[len(s.pairs)-1] != uint32(name) {
						s.pairs = append(s.pairs, column, uint32(name))
					}
					s.lex = append(s.lex, lexToken{Start: int32(column), Class: class})
				}
				at = min(stop, nextStart)
			}
		},
		func(offset int, checkpoint limn.Checkpoint) bool {
			if t.ctx != nil && t.ctx.Err() != nil {
				s.valid = false
				return false
			}
			advance(offset)
			if offset == curStart {
				anchorLine, anchorCP, anchorMode = cur, checkpoint, namer.mode
				if cur > line && cur <= end {
					s.states[cur-line] = lexState{cp: checkpoint, mode: namer.mode}
				}
			}
			return cur < end
		})
	advance(nextStart)
	for k := cur + 1; k <= end; k++ {
		enter(k)
	}
	s.offsets[count] = int32(len(s.pairs))
	s.lexOffsets[count] = int32(len(s.lex))
	s.states[0] = state
	if cap(s.src) > limnReplayBytes {
		s.src = nil
	}
}

// class returns the candidate class of a Limn token, tracking lightweight context such as
// Go/Java package declarations so package names are not treated as variables.
func (n *limnNamer) class(kind limn.TokenKind, text string) uint8 {
	afterPkg := n.afterPackage
	if strings.TrimSpace(text) != "" && kind != limn.Comment {
		n.afterPackage = kind == limn.Keyword && strings.TrimSpace(text) == "package"
	}
	if afterPkg && kind == limn.Variable {
		return lexCode
	}
	return limnClass(kind, text)
}

// limnClass is the candidate class of a Limn token.
func limnClass(kind limn.TokenKind, text string) uint8 {
	switch kind {
	case limn.Comment, limn.String, limn.Escape:
		return lexLiteral
	case limn.Variable:
		return lexVariable
	case limn.Keyword:
		// The delimiters of an interpolation, as ${ of a template literal.
		if strings.ContainsAny(text, "()[]{}") {
			return lexLiteral
		}
	case limn.Punctuation, limn.Operator:
		text = strings.TrimRight(text, " \t")
		if strings.HasSuffix(text, "?.") || strings.HasSuffix(text, "->") ||
			strings.HasSuffix(text, ".") && !strings.HasSuffix(text, "..") {
			return lexAccessor
		}
	}
	return lexCode
}

// The modes limnNamer tracks across tokens. Markup ones:
const (
	// modeTagOpen: after < the next name is an opening tag's.
	modeTagOpen uint8 = 1 << iota
	// modeTagClose: after </ the next name is a closing tag's.
	modeTagClose
	// modeInTag: inside a tag, names are attributes.
	modeInTag
	// modeScriptTag and modeStyleTag: the opening tag is a script or style element's.
	modeScriptTag
	modeStyleTag
	// modeScript and modeStyle: inside a script or style element.
	modeScript
	modeStyle
	// modePHP: inside <?php and ?>.
	modePHP
)

// Markdown ones:
const (
	// modeFence: inside a fenced code block.
	modeFence uint8 = 1 << iota
	// modeFenceInfo: after the opening fence, before its language.
	modeFenceInfo
	// modeFrontMatter: inside the front matter.
	modeFrontMatter
	// modeHTMLTag: after < of inline HTML.
	modeHTMLTag
	// modeStarted: after the first token.
	modeStarted
)

// limnNamer names Limn tokens for a language family. Its mode is what the naming of a token
// depends on before it, such as being in an HTML tag; it is part of a line's lexState.
type limnNamer struct {
	lang         *limnLanguage
	mode         uint8
	afterPackage bool
}

func (n *limnNamer) name(kind limn.TokenKind, text string) Name {
	switch n.lang.flavor {
	case flavorJava:
		return javaName(n.codeName(kind, text))
	case flavorHTML:
		return n.markupName(kind, text, &htmlNames)
	case flavorXML:
		return n.markupName(kind, text, &xmlNames)
	case flavorMarkdown:
		return n.markdownName(kind, text)
	case flavorJSON:
		if kind == limn.Comment {
			return nameJSONComment
		}
		if kind == limn.Punctuation {
			switch strings.TrimSpace(text) {
			case "{", "}":
				return nameJSONBracket
			case "[", "]":
				return nameJSONArray
			case ":":
				return nameJSONColon
			case ",":
				return nameJSONComma
			}
		}
		return n.tableName(kind, text, &jsonNames)
	case flavorYAML:
		trimmed := strings.TrimSpace(text)
		if kind == limn.Section && trimmed == "---" {
			return nameYAMLDirectivesEnd
		}
		if kind == limn.String && strings.HasPrefix(trimmed, "%") {
			return nameYAMLDirective
		}
		if kind == limn.String && !strings.HasPrefix(text, `"`) && !strings.HasPrefix(text, "'") {
			return nameYAMLPlain
		}
		if kind == limn.Punctuation && trimmed == ":" {
			return nameYAMLOperator
		}
		return n.tableName(kind, text, &yamlNames)
	case flavorTOML:
		if kind == limn.Punctuation {
			switch strings.TrimSpace(text) {
			case "[", "]", "[[", "]]":
				return nameTOMLType
			}
		}
		return n.tableName(kind, text, &tomlNames)
	case flavorINI:
		if kind == limn.Punctuation {
			switch strings.TrimSpace(text) {
			case "[", "]":
				return nameINIMetatag
			}
		}
		return n.tableName(kind, text, &iniNames)
	case flavorDotenv:
		return n.tableName(kind, text, &dotenvNames)
	case flavorCSS:
		return cssName(kind, text)
	}
	return n.codeName(kind, text)
}

// tableName names a token of a configuration language by its kind, a comment as in code.
func (n *limnNamer) tableName(kind limn.TokenKind, text string, table *[limn.KindCount]Name) Name {
	if name := table[kind]; name != 0 || kind != limn.Comment {
		return name
	}
	return n.codeName(kind, text)
}

// codeName names a token of a programming language.
func (n *limnNamer) codeName(kind limn.TokenKind, text string) Name {
	switch kind {
	case limn.Comment:
		return commentName(text)
	case limn.Keyword:
		trimmed := strings.TrimSpace(text)
		if trimmed == "=>" || strings.ContainsAny(trimmed, "()[]{}") {
			return nameDelimiter
		}
		return nameKeyword
	case limn.Constant:
		if constantKeywords[strings.ToLower(text)] {
			return nameKeyword
		}
		return nameConstant
	case limn.Variable:
		if strings.HasPrefix(text, "@") && !n.lang.atVariable {
			return nameAnnotation
		}
		return nameVariable
	case limn.Operator:
		if wordOperator(text) {
			return nameKeyword
		}
		return nameDelimiter
	case limn.Punctuation:
		switch strings.TrimSpace(text) {
		case "(", ")":
			return nameDelimiterParen
		case "[", "]":
			return nameDelimiterSquare
		}
		return nameDelimiter
	}
	return codeNames[kind]
}

// commentName names a comment by its opening: a documentation comment, a block or a line.
func commentName(text string) Name {
	text = strings.TrimLeft(text, " \t")
	switch {
	case strings.HasPrefix(text, "/**") && !strings.HasPrefix(text, "/**/"), strings.HasPrefix(text, "/*!"):
		return nameDocComment
	case strings.HasPrefix(text, "///") && !strings.HasPrefix(text, "////"), strings.HasPrefix(text, "//!"):
		return nameDocLineComment
	case strings.HasPrefix(text, "/*"), strings.HasPrefix(text, "<!--"), strings.HasPrefix(text, "{-"),
		strings.HasPrefix(text, "<#"), strings.HasPrefix(text, "--[["), strings.HasPrefix(text, "#|"):
		return nameBlockComment
	}
	return nameLineComment
}

func wordOperator(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if c := text[i]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_') {
			return false
		}
	}
	return true
}

// constantKeywords are the constants the language names, colored as keywords, as their TextMate
// scope constant.language was; other constants, as a Ruby symbol, are constants.
var constantKeywords = map[string]bool{
	"true": true, "false": true, "null": true, "nil": true, "none": true, "undefined": true,
	"nan": true, "infinity": true, "inf": true, "notimplemented": true, "ellipsis": true,
	"iota": true, "nullptr": true, "yes": true, "no": true, "on": true, "off": true,
	"$true": true, "$false": true, "$null": true, "self": true, "this": true, "super": true,
}

// javaName gives Java's comments, strings, numbers, keywords and functions the ".java" suffix
// the color schemes style apart.
func javaName(name Name) Name {
	switch name {
	case nameDocComment, nameDocLineComment:
		return nameJavaDocComment
	case nameBlockComment:
		return nameJavaBlockComment
	case nameLineComment:
		return nameJavaLineComment
	case nameString:
		return nameJavaString
	case nameEscape:
		return nameJavaEscape
	case nameNumber:
		return nameJavaNumber
	case nameKeyword:
		return nameJavaKeyword
	case nameFunction:
		return nameJavaFunction
	}
	return name
}

// markupNames are the names of HTML's or XML's tokens.
type markupNames struct {
	comment, metatag, tag, delimiter, attributeName, attributeValue, escape, text Name
}

// markupName names a token of HTML, PHP or XML. A < or </ before a name opens a tag; inside
// it, names are attributes, until >. The body of a script or style element, and PHP between
// <?php and ?>, are named as code or CSS.
func (n *limnNamer) markupName(kind limn.TokenKind, text string, names *markupNames) Name {
	trimmed := strings.TrimSpace(text)
	if kind == limn.Keyword && (trimmed == "<?php" || trimmed == "<?=" || trimmed == "<?") {
		n.mode = modePHP
		return nameMetatagPHP
	}
	if n.mode&modePHP != 0 {
		if kind == limn.Keyword && trimmed == "?>" {
			n.mode &^= modePHP
			return nameMetatagPHP
		}
		return n.codeName(kind, text)
	}
	opening := (kind == limn.Punctuation || kind == limn.Operator) &&
		(strings.HasSuffix(trimmed, "<") || strings.HasSuffix(trimmed, "</"))
	if n.mode&(modeScript|modeStyle) != 0 {
		if !opening || !strings.HasSuffix(trimmed, "</") {
			if n.mode&modeStyle != 0 {
				return cssName(kind, text)
			}
			return n.codeName(kind, text)
		}
		n.mode &^= modeScript | modeStyle
	}
	if n.mode&(modeTagOpen|modeTagClose) != 0 {
		isOpen := n.mode&modeTagOpen != 0
		n.mode &^= modeTagOpen | modeTagClose
		if kind == limn.Keyword || kind == limn.Variable && !strings.HasPrefix(text, "$") {
			n.mode |= modeInTag
			if isOpen {
				switch strings.ToLower(trimmed) {
				case "script":
					n.mode |= modeScriptTag
				case "style":
					n.mode |= modeStyleTag
				}
			}
			return names.tag
		}
	}
	switch {
	case opening:
		tagMode := modeTagOpen
		if strings.HasSuffix(trimmed, "</") {
			tagMode = modeTagClose
		}
		n.mode = n.mode&^(modeInTag|modeScriptTag|modeStyleTag) | tagMode
		return names.delimiter
	case kind == limn.Comment:
		return names.comment
	case kind == limn.Section:
		return names.metatag
	case kind == limn.Escape:
		return names.escape
	}
	if n.mode&modeInTag == 0 {
		if kind == limn.String {
			return names.text
		}
		return 0
	}
	switch kind {
	case limn.Property, limn.Variable, limn.Keyword:
		return names.attributeName
	case limn.String:
		return names.attributeValue
	case limn.Punctuation, limn.Operator:
		if strings.HasSuffix(trimmed, ">") {
			closing := strings.HasSuffix(trimmed, "/>")
			switch {
			case closing:
			case n.mode&modeScriptTag != 0:
				n.mode |= modeScript
			case n.mode&modeStyleTag != 0:
				n.mode |= modeStyle
			}
			n.mode &^= modeInTag | modeScriptTag | modeStyleTag
		}
		return names.delimiter
	}
	return 0
}

// markdownName names a token of Markdown: headings, emphasis, code, links and lists as the
// previous editor's Markdown tokenizer named them, a code block's code as its language's.
func (n *limnNamer) markdownName(kind limn.TokenKind, text string) Name {
	started := n.mode&modeStarted != 0
	n.mode |= modeStarted
	trimmed := strings.TrimSpace(text)
	if kind == limn.Keyword && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
		if n.mode&modeFence != 0 {
			n.mode &^= modeFence | modeFenceInfo
		} else {
			n.mode |= modeFence | modeFenceInfo
		}
		return nameMDKeyword
	}
	if n.mode&modeFence != 0 {
		if n.mode&modeFenceInfo != 0 {
			n.mode &^= modeFenceInfo
			if kind == limn.Type {
				return nameMDString
			}
		}
		return n.codeName(kind, text)
	}
	if kind == limn.Section && trimmed == "---" {
		if !started {
			n.mode |= modeFrontMatter
		} else {
			n.mode &^= modeFrontMatter
		}
		return nameMDKeyword
	}
	if n.mode&modeFrontMatter != 0 {
		switch kind {
		case limn.Property:
			return nameYAMLKey
		case limn.String:
			return nameYAMLString
		case limn.Punctuation, limn.Operator:
			return nameYAMLOperator
		}
		return n.tableName(kind, text, &yamlNames)
	}
	if n.mode&modeHTMLTag != 0 {
		n.mode &^= modeHTMLTag
		if kind == limn.Keyword {
			return nameHTMLTag
		}
	}
	switch kind {
	case limn.Section:
		return nameMDHeading
	case limn.Keyword:
		return nameStrong
	case limn.Type:
		return nameEmphasis
	case limn.String:
		if strings.HasPrefix(trimmed, "`") {
			return nameMDInline
		}
		return nameMDLinkURL
	case limn.Func:
		return nameMDLink
	case limn.Comment:
		return nameMDComment
	case limn.Escape:
		return nameMDEscape
	case limn.Operator:
		return nameMDKeyword
	case limn.Punctuation:
		switch {
		case trimmed == "|":
			return nameMDTable
		case strings.HasSuffix(trimmed, "<") || strings.HasSuffix(trimmed, "</"):
			n.mode |= modeHTMLTag
			return nameHTMLDelimiter
		case strings.HasSuffix(trimmed, ">"):
			return nameHTMLDelimiter
		}
		return nameMDLinkURL
	case limn.Property:
		return nameYAMLKey
	}
	return 0
}

// cssName names a token of CSS, SCSS or Less: selectors are tags, property names attribute
// names, and the parts of property values attribute values.
func cssName(kind limn.TokenKind, text string) Name {
	switch kind {
	case limn.Number:
		if strings.HasPrefix(text, "#") {
			return nameCSSHex
		}
		return nameCSSNumber
	case limn.Comment:
		return nameCSSComment
	case limn.Punctuation:
		switch strings.TrimSpace(text) {
		case "{", "}":
			return nameCSSBracket
		}
	}
	return cssNames[kind]
}

// kindNames makes a table of names by kind.
func kindNames(pairs map[limn.TokenKind]string) (table [limn.KindCount]Name) {
	for kind, name := range pairs {
		table[kind] = Intern(name)
	}
	return table
}

var (
	nameKeyword         = Intern("keyword")
	nameConstant        = Intern("constant")
	nameVariable        = Intern("variable")
	nameAnnotation      = Intern("annotation")
	nameDelimiter       = Intern("delimiter")
	nameDelimiterParen  = Intern("delimiter.parenthesis")
	nameDelimiterSquare = Intern("delimiter.square")
	nameString          = Intern("string")
	nameEscape          = Intern("string.escape")
	nameNumber          = Intern("number")
	nameFunction        = Intern("function")
	nameDocComment      = Intern("comment.documentation")
	nameDocLineComment  = Intern("comment.documentation.line")
	nameBlockComment    = Intern("comment.block")
	nameLineComment     = Intern("comment.line")

	nameJavaDocComment   = Intern("comment.documentation.java")
	nameJavaBlockComment = Intern("comment.block.java")
	nameJavaLineComment  = Intern("comment.line.java")
	nameJavaString       = Intern("string.java")
	nameJavaEscape       = Intern("string.escape.java")
	nameJavaNumber       = Intern("number.java")
	nameJavaKeyword      = Intern("keyword.java")
	nameJavaFunction     = Intern("function.java")

	nameMetatagPHP    = Intern("metatag.php")
	nameHTMLTag       = Intern("tag.html")
	nameHTMLDelimiter = Intern("delimiter.html")

	nameMDKeyword = Intern("keyword.md")
	nameMDHeading = Intern("keyword.md.heading")
	nameMDString  = Intern("string.md")
	nameMDInline  = Intern("variable.md")
	nameMDLinkURL = Intern("string.link.md")
	nameMDLink    = Intern("md.link")
	nameMDComment = Intern("comment.md")
	nameMDEscape  = Intern("string.escape.md")
	nameMDTable   = Intern("keyword.table.md")
	nameStrong    = Intern("strong")
	nameEmphasis  = Intern("emphasis")

	nameYAMLKey           = Intern("type.yaml")
	nameYAMLString        = Intern("string.yaml")
	nameYAMLPlain         = Intern("string.yaml.plain")
	nameYAMLOperator      = Intern("operators.yaml")
	nameYAMLDirectivesEnd = Intern("operators.directivesEnd.yaml")
	nameYAMLDirective     = Intern("meta.directive.yaml")

	nameJSONComment = Intern("comment.line.json")
	nameJSONBracket = Intern("delimiter.bracket.json")
	nameJSONArray   = Intern("delimiter.array.json")
	nameJSONColon   = Intern("delimiter.colon.json")
	nameJSONComma   = Intern("delimiter.comma.json")

	nameTOMLType   = Intern("type.toml")
	nameINIMetatag = Intern("metatag.ini")

	nameCSSHex     = Intern("attribute.value.hex.css")
	nameCSSNumber  = Intern("attribute.value.number.css")
	nameCSSComment = Intern("comment.css")
	nameCSSBracket = Intern("delimiter.bracket.css")

	codeNames = kindNames(map[limn.TokenKind]string{
		limn.Keyword: "keyword", limn.Type: "type.identifier", limn.Number: "number",
		limn.String: "string", limn.Escape: "string.escape", limn.Func: "function",
		limn.Property: "property", limn.Punctuation: "delimiter", limn.Section: "keyword",
	})
	htmlNames = markupNames{
		comment: Intern("comment.html"), metatag: Intern("metatag.html"), tag: nameHTMLTag,
		delimiter: nameHTMLDelimiter, attributeName: Intern("attribute.name.html"),
		attributeValue: Intern("attribute.value.html"), escape: Intern("string.escape.html"),
	}
	xmlNames = markupNames{
		comment: Intern("comment.xml"), metatag: Intern("metatag.xml"), tag: Intern("tag.xml"),
		delimiter: Intern("delimiter.xml"), attributeName: Intern("attribute.name.xml"),
		attributeValue: Intern("attribute.value.xml"), escape: Intern("string.escape.xml"),
	}
	jsonNames = kindNames(map[limn.TokenKind]string{
		limn.Property: "string.key.json", limn.String: "string.value.json", limn.Escape: "string.value.json",
		limn.Constant: "keyword.json", limn.Number: "number.json", limn.Punctuation: "delimiter.json",
	})
	yamlNames = kindNames(map[limn.TokenKind]string{
		limn.Comment: "comment.yaml", limn.Property: "type.yaml", limn.String: "string.yaml",
		limn.Escape: "string.escape.yaml", limn.Variable: "namespace.yaml", limn.Type: "tag.yaml",
		limn.Constant: "keyword.yaml", limn.Number: "number.yaml", limn.Section: "operators.yaml",
		limn.Operator: "operators.yaml", limn.Keyword: "meta.directive.yaml",
	})
	tomlNames = kindNames(map[limn.TokenKind]string{
		limn.Comment: "comment.toml", limn.Section: "type.toml", limn.Property: "key.toml",
		limn.String: "string.toml", limn.Escape: "string.escape.toml", limn.Constant: "keyword.toml",
		limn.Number: "number.toml",
	})
	iniNames = kindNames(map[limn.TokenKind]string{
		limn.Comment: "comment.ini", limn.Section: "metatag.ini", limn.Property: "key.ini",
		limn.String: "string.ini", limn.Escape: "string.escape.ini", limn.Punctuation: "delimiter.ini",
		limn.Operator: "delimiter.ini",
	})
	dotenvNames = kindNames(map[limn.TokenKind]string{
		limn.Comment: "comment.dotenv", limn.Keyword: "keyword.dotenv", limn.Property: "key.dotenv",
		limn.Operator: "delimiter.dotenv", limn.Punctuation: "delimiter.bracket.dotenv",
		limn.Variable: "variable.dotenv", limn.String: "string.dotenv", limn.Escape: "string.escape.dotenv",
	})
	cssNames = kindNames(map[limn.TokenKind]string{
		limn.Keyword: "keyword.css", limn.Type: "tag.css", limn.Property: "attribute.name.css",
		limn.Variable: "attribute.name.css", limn.String: "string.css", limn.Escape: "string.css",
		limn.Func: "attribute.value.css", limn.Constant: "attribute.value.css",
		limn.Punctuation: "delimiter.css", limn.Operator: "delimiter.css",
	})
)
