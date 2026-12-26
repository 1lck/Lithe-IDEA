package ui

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
)

// codeLanguage is what the highlighter knows of a language.
type codeLanguage struct {
	words    map[string]components.MarkdownCodeClass
	comments []string // what starts a comment that runs to the end of its line
	blocks   bool     // whether /* */ is a comment
	quotes   string   // what a string on one line stands between
	open     []string // what a string that may run over lines stands between
	keys     bool     // whether a word or string before a colon is a key
}

func language(comments, quotes, open string, blocks, keys bool, keywords, literals string) *codeLanguage {
	l := &codeLanguage{
		words:    map[string]components.MarkdownCodeClass{},
		comments: strings.Fields(comments), blocks: blocks, quotes: quotes, open: strings.Fields(open), keys: keys,
	}
	for _, w := range strings.Fields(keywords) {
		l.words[w] = components.CodeKeyword
	}
	for _, w := range strings.Fields(literals) {
		l.words[w] = components.CodeNumber
	}
	return l
}

var codeLanguages = func() map[string]*codeLanguage {
	const cWords = `auto break case catch class const constexpr continue default delete do else enum explicit extern final
		for friend goto if inline namespace new operator override private protected public return sizeof static struct
		switch template this throw try typedef typename union using virtual volatile while include define ifdef ifndef endif
		void int char bool float double long short unsigned signed`
	const javaWords = `abstract as break by case catch class companion const constructor continue data default do else enum
		extends final finally for fun if implements import in init inner instanceof interface internal is lateinit native new
		object open override package private protected public record return sealed static super suspend switch synchronized
		this throw throws transient try typealias val var void volatile when while yield int long short byte char float double boolean`
	named := map[string]*codeLanguage{
		"go": language(`//`, `"'`, "`", true, false,
			`break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var`,
			`true false nil iota`),
		"js": language(`//`, `"'`, "`", true, false,
			`as async await break case catch class const continue debugger declare default delete do else enum export extends finally for from
			function get if implements import in instanceof interface keyof let namespace new of private protected public readonly return
			satisfies set static super switch this throw try type typeof var void while with yield`,
			`true false null undefined NaN Infinity`),
		"python": language(`#`, `"'`, `""" '''`, false, false,
			`and as assert async await break class continue def del elif else except finally for from global if import in is lambda match
			nonlocal not or pass raise return try while with yield`,
			`True False None self`),
		"rust": language(`//`, `"`, ``, true, false,
			`as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return
			static struct super trait type unsafe use where while`,
			`true false None Some Ok Err self Self`),
		"c":    language(`//`, `"'`, ``, true, false, cWords, `true false NULL nullptr`),
		"java": language(`//`, `"'`, `"""`, true, false, javaWords, `true false null`),
		"swift": language(`//`, `"`, `"""`, true, false,
			`actor as associatedtype async await break case catch class continue default defer deinit do else enum extension fallthrough
			fileprivate final for func guard if import in init inout internal is lazy let mutating nonisolated open operator override private
			protocol public repeat rethrows return some static struct subscript super switch throw throws try typealias var weak where while`,
			`true false nil self Self`),
		"sql": language(`--`, `"'`, ``, true, false,
			`select from where insert into values update set delete create table index view drop alter add join left right inner outer on
			and or not in is as order by group having limit offset union all distinct primary key references default case when then else end
			SELECT FROM WHERE INSERT INTO VALUES UPDATE SET DELETE CREATE TABLE INDEX VIEW DROP ALTER ADD JOIN LEFT RIGHT INNER OUTER ON
			AND OR NOT IN IS AS ORDER BY GROUP HAVING LIMIT OFFSET UNION ALL DISTINCT PRIMARY KEY REFERENCES DEFAULT CASE WHEN THEN ELSE END`,
			`null true false NULL TRUE FALSE`),
		"json": language(`//`, `"`, ``, true, true, ``, `true false null`),
		"yaml": language(`#`, `"'`, ``, false, true, ``, `true false null yes no on off`),
		"toml": language(`#`, `"'`, `""" '''`, false, true, ``, `true false`),
		"css":  language(``, `"'`, ``, true, true, ``, ``),
	}
	for name, others := range map[string]string{
		"go":     "golang",
		"js":     "javascript jsx ts typescript tsx mjs cjs mts cts vue svelte",
		"python": "py python3 pyi",
		"rust":   "rs",
		"c":      "h cc cpp cxx hpp c++ objc m mm cs csharp",
		"java":   "kt kts kotlin scala groovy gradle",
		"json":   "jsonc json5",
		"yaml":   "yml",
		"css":    "scss less",
	} {
		for _, other := range strings.Fields(others) {
			named[other] = named[name]
		}
	}
	return named
}()

// codeState is what a line of code leaves open for the next one.
type codeState struct {
	quote   string // what ends the string or the comment
	comment bool
	heredoc string // the line that ends the text a shell command is given
	goesOn  bool   // whether the command goes on in the next line
}

// highlightCodeLine colors a line of code on its own, for components.MarkdownStyle.
func highlightCodeLine(name, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	var state codeState
	return state.highlight(name, line, dst)
}

// highlight colors the next line of code in the language called name.
func (s *codeState) highlight(name, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	if line == "" {
		return dst
	}
	switch name = strings.ToLower(strings.TrimSpace(name)); name {
	case "diff", "patch":
		class := map[byte]components.MarkdownCodeClass{'+': components.CodeAdded, '-': components.CodeRemoved, '@': components.CodeKeyword}[line[0]]
		if class != 0 {
			dst = append(dst, components.MarkdownCodeRun{End: len(line), Class: class})
		}
		return dst
	case "bash", "sh", "shell", "zsh", "console", "shellscript", "fish":
		return s.shell(line, dst)
	}
	if l := codeLanguages[name]; l != nil {
		return s.code(l, line, dst)
	}
	return dst
}

// closing is where the string or comment that line begins in the middle of ends,
// from i on.
func (s *codeState) closing(line string, i int) int {
	for i < len(line) {
		if strings.HasPrefix(line[i:], s.quote) {
			i += len(s.quote)
			*s = codeState{}
			return i
		}
		if line[i] == '\\' && !s.comment && s.quote != "`" && s.quote != "'" {
			i++
		}
		i++
	}
	return len(line)
}

// left colors what the line before left open and says where line goes on.
func (s *codeState) left(line string, dst []components.MarkdownCodeRun) (int, []components.MarkdownCodeRun) {
	if s.quote == "" {
		return 0, dst
	}
	class := components.CodeString
	if s.comment {
		class = components.CodeComment
	}
	end := s.closing(line, 0)
	return end, append(dst, components.MarkdownCodeRun{End: end, Class: class})
}

func (s *codeState) code(l *codeLanguage, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	i, dst := s.left(line, dst)
	run := func(from, to int, class components.MarkdownCodeClass) {
		if class != 0 {
			dst = append(dst, components.MarkdownCodeRun{Start: from, End: to, Class: class})
		}
		i = to
	}
	// key says whether what ends at end is the name of what comes after a colon.
	key := func(end int) bool {
		rest := strings.TrimLeft(line[end:], " \t")
		return l.keys && (strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, "=")) && !strings.HasPrefix(rest, "://")
	}
next:
	for i < len(line) {
		rest := line[i:]
		for _, mark := range l.comments {
			if strings.HasPrefix(rest, mark) && (mark != "#" || i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
				run(i, len(line), components.CodeComment)
				return dst
			}
		}
		if l.blocks && strings.HasPrefix(rest, "/*") {
			*s = codeState{quote: "*/", comment: true}
			run(i, s.closing(line, i+2), components.CodeComment)
			continue
		}
		for _, mark := range l.open {
			if strings.HasPrefix(rest, mark) {
				*s = codeState{quote: mark}
				run(i, s.closing(line, i+len(mark)), components.CodeString)
				continue next
			}
		}
		ch, size := utf8.DecodeRuneInString(rest)
		switch {
		case ch < utf8.RuneSelf && strings.IndexByte(l.quotes, byte(ch)) >= 0:
			end := i + 1
			for end < len(line) && line[end] != byte(ch) {
				if line[end] == '\\' {
					end++
				}
				end++
			}
			end = min(end+1, len(line))
			class := components.CodeString
			if key(end) {
				class = components.CodeKey
			}
			run(i, end, class)
		case ch >= '0' && ch <= '9':
			end := i + 1
			for end < len(line) && (line[end] == '.' || line[end] == '_' || isWordByte(line[end])) {
				end++
			}
			run(i, end, components.CodeNumber)
		case ch == '_' || unicode.IsLetter(ch):
			end := i + size
			for end < len(line) {
				r, n := utf8.DecodeRuneInString(line[end:])
				if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) && !(l.keys && r == '-') {
					break
				}
				end += n
			}
			class := l.words[line[i:end]]
			switch {
			case i > 0 && line[i-1] == '.':
				class = 0
			case key(end):
				class = components.CodeKey
			}
			if class == 0 && !l.keys && strings.HasPrefix(line[end:], "(") {
				class = components.CodeFunction
			}
			run(i, end, class)
		default:
			i += size
		}
	}
	return dst
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// shellWords are the words of a shell that a command follows, and the ones none
// does.
var shellWords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "do": true, "while": true, "until": true, "!": true, "time": true, "{": true, "}": true,
	"for": false, "in": false, "case": false, "esac": false, "fi": false, "done": false, "function": false, "select": false,
}

var heredocStart = regexp.MustCompile(`^<<-?\s*(?:"([^"]+)"|'([^']+)'|\\?([A-Za-z_][A-Za-z0-9_]*))`)

// shell colors a line of a command: the name of what runs as a function, its
// options as flags and what it is given as strings.
func (s *codeState) shell(line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	if s.heredoc != "" {
		if strings.TrimSpace(line) != s.heredoc {
			return dst
		}
		*s = codeState{}
		return append(dst, components.MarkdownCodeRun{End: len(line), Class: components.CodeString})
	}
	i, dst := s.left(line, dst)
	run := func(from, to int, class components.MarkdownCodeClass) {
		if class != 0 {
			dst = append(dst, components.MarkdownCodeRun{Start: from, End: to, Class: class})
		}
	}
	begins := i == 0 && !s.goesOn // whether the next word is the name of a command
	s.goesOn = false
	for i < len(line) {
		ch := line[i]
		switch {
		case ch == ' ' || ch == '\t':
			i++
			continue
		case ch == '#' && (i == 0 || strings.IndexByte(" \t;", line[i-1]) >= 0):
			run(i, len(line), components.CodeComment)
			return dst
		case strings.IndexByte("|&;()", ch) >= 0:
			begins = true
			i++
			continue
		case ch == '<' || ch == '>':
			if word := heredocStart.FindString(line[i:]); word != "" {
				s.heredoc = strings.Trim(strings.TrimLeft(word, "<-\\ \t"), `"'`)
				run(i+2, i+len(word), components.CodeString)
				i += len(word)
				continue
			}
			// Where the output goes: >file, 2>&1.
			for i < len(line) && strings.IndexByte("<>&", line[i]) >= 0 {
				i++
			}
			if i < len(line) && line[i] == '(' {
				begins = true
				i++
				continue
			}
			begins = false
			continue
		}
		// A word runs to the next blank or operator, whatever is quoted in it.
		start, quoted, assigns := i, false, false
		for i < len(line) && strings.IndexByte(" \t|&;()<>", line[i]) < 0 {
			switch line[i] {
			case '\\':
				i = min(i+2, len(line))
			case '"', '\'':
				if i > start && !quoted {
					assigns = begins && strings.Contains(line[start:i], "=")
					run(start, i, shellClass(line[start:i], &begins))
				}
				quoted = true
				start = i
				s.quote = line[i : i+1]
				i = s.closing(line, i+1)
				run(start, i, components.CodeString)
				start, begins = i, assigns
			default:
				i++
			}
		}
		if i > start {
			class := components.CodeString
			if !quoted {
				class = shellClass(line[start:i], &begins)
			}
			run(start, i, class)
		}
	}
	s.goesOn = strings.HasSuffix(line, `\`) && s.quote == "" && !begins
	return dst
}

// shellClass is what a bare word of a command is. begins says whether a command
// may begin with it, and then whether one may with the next.
func shellClass(word string, begins *bool) components.MarkdownCodeClass {
	command, reserved := shellWords[word]
	switch {
	case word == `\`:
		return 0 // the command goes on in the next line
	case *begins && reserved:
		*begins = command
		return components.CodeKeyword
	case strings.HasPrefix(word, "$"):
		*begins = false
		return components.CodeVariable
	case *begins && strings.Contains(word, "="):
		return 0 // a variable for the command after it
	case *begins:
		*begins = false
		return components.CodeFunction
	case word == "in" || word == "do" || word == "then":
		return components.CodeKeyword
	case strings.HasPrefix(word, "-"):
		return components.CodeFlag
	case strings.Contains(word, "="):
		return 0
	}
	return components.CodeString
}
