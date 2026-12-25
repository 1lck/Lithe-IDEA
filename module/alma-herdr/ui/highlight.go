package ui

import (
	"strings"
	"unicode"

	"github.com/vivaui/viva/components"
)

var codeKeywords = map[string]bool{
	// Go
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true, "var": true,
	// TS / JS
	"async": true, "await": true, "class": true, "export": true, "extends": true,
	"from": true, "function": true, "implements": true, "let": true, "new": true,
	"private": true, "protected": true, "public": true, "readonly": true, "throw": true,
	"try": true, "catch": true, "finally": true, "typeof": true, "void": true,
	// Python / Shell
	"def": true, "elif": true, "except": true, "in": true, "is": true, "lambda": true,
	"not": true, "or": true, "and": true, "pass": true, "raise": true, "with": true,
	"yield": true, "fi": true, "then": true, "do": true, "done": true, "local": true,
}

var codeLiterals = map[string]bool{
	"true": true, "false": true, "nil": true, "null": true, "undefined": true,
	"None": true, "True": true, "False": true, "iota": true,
}

// highlightCodeLine implements components.MarkdownStyle.Highlight using Herdr's
// calm 3-hue muted syntax palette:
//   - CodeKeyword / CodeFunction: muted blue-violet
//   - CodeString: muted green
//   - CodeNumber: muted amber
//   - CodeComment: neutral grey
//   - CodeAdded / CodeRemoved: Morandi diff green/red for diff blocks
func highlightCodeLine(language, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	if line == "" {
		return dst
	}
	lang := strings.ToLower(strings.TrimSpace(language))
	if lang == "diff" || lang == "patch" {
		switch line[0] {
		case '+':
			return append(dst, components.MarkdownCodeRun{Start: 0, End: len(line), Class: components.CodeAdded})
		case '-':
			return append(dst, components.MarkdownCodeRun{Start: 0, End: len(line), Class: components.CodeRemoved})
		case '@':
			return append(dst, components.MarkdownCodeRun{Start: 0, End: len(line), Class: components.CodeKeyword})
		default:
			return dst
		}
	}

	hashComment := lang == "sh" || lang == "bash" || lang == "zsh" || lang == "shell" || lang == "py" || lang == "python" || lang == "yaml" || lang == "toml"
	n := len(line)
	for i := 0; i < n; {
		ch := line[i]

		// Line comments: // or #
		if ch == '/' && i+1 < n && line[i+1] == '/' {
			dst = append(dst, components.MarkdownCodeRun{Start: i, End: n, Class: components.CodeComment})
			return dst
		}
		if hashComment && ch == '#' {
			dst = append(dst, components.MarkdownCodeRun{Start: i, End: n, Class: components.CodeComment})
			return dst
		}

		// Strings: "...", '...', `...`
		if ch == '"' || ch == '\'' || ch == '`' {
			quote := ch
			start := i
			i++
			for i < n {
				if line[i] == '\\' && quote != '`' && i+1 < n {
					i += 2
					continue
				}
				if line[i] == quote {
					i++
					break
				}
				i++
			}
			dst = append(dst, components.MarkdownCodeRun{Start: start, End: i, Class: components.CodeString})
			continue
		}

		// Numbers
		if ch >= '0' && ch <= '9' && (i == 0 || !isIdentChar(line[i-1])) {
			start := i
			i++
			for i < n && (isIdentChar(line[i]) || line[i] == '.') {
				i++
			}
			dst = append(dst, components.MarkdownCodeRun{Start: start, End: i, Class: components.CodeNumber})
			continue
		}

		// Identifiers & keywords
		if isIdentStart(ch) {
			start := i
			i++
			for i < n && isIdentChar(line[i]) {
				i++
			}
			word := line[start:i]
			if codeKeywords[word] {
				dst = append(dst, components.MarkdownCodeRun{Start: start, End: i, Class: components.CodeKeyword})
			} else if codeLiterals[word] {
				dst = append(dst, components.MarkdownCodeRun{Start: start, End: i, Class: components.CodeNumber})
			}
			continue
		}

		i++
	}
	return dst
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b >= 0x80 && unicode.IsLetter(rune(b))
}

func isIdentChar(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}
