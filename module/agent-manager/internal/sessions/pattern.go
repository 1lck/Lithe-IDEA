package sessions

import (
	"errors"
	"regexp"
	"strings"
)

// pattern is a glob of a path with "/" between its components. "*" and "?" stay within a component
// and "**" crosses them; "[a-z]", "[!a]", "{a,b}" and "\" before a character work as in a shell.
type pattern struct {
	whole *regexp.Regexp
	// directories match the components before the last. A nil one is "**", below which every
	// directory is entered. Without open they are left out, and every directory is entered.
	directories []*regexp.Regexp
	open        bool
}

var errPattern = errors.New("unclosed bracket, brace or escape")

func compilePattern(text string) (pattern, error) {
	expression, err := translate(text)
	if err != nil {
		return pattern{}, err
	}
	whole, err := regexp.Compile(expression)
	if err != nil {
		return pattern{}, err
	}
	compiled := pattern{whole: whole}
	if strings.ContainsAny(text, `{}\[`) {
		compiled.open = true
		return compiled, nil
	}
	components := strings.Split(text, "/")
	for at, component := range components {
		if strings.Contains(component, "**") {
			compiled.directories = append(compiled.directories, nil)
			break
		}
		if at < len(components)-1 {
			expression, _ := translate(component)
			compiled.directories = append(compiled.directories, regexp.MustCompile(expression))
		}
	}
	return compiled, nil
}

func (p pattern) matches(path string) bool { return p.whole.MatchString(path) }

// enters reports whether a file below the directory can match.
func (p pattern) enters(directory string) bool {
	if p.open {
		return true
	}
	for at, component := range strings.Split(directory, "/") {
		switch {
		case at >= len(p.directories):
			return false
		case p.directories[at] == nil:
			return true
		case !p.directories[at].MatchString(component):
			return false
		}
	}
	return true
}

func translate(text string) (string, error) {
	var out strings.Builder
	out.WriteString(`(?s)\A(?:`)
	braces := 0
	for at := 0; at < len(text); {
		rest := text[at:]
		start := at == 0 || text[at-1] == '/'
		switch {
		case start && strings.HasPrefix(rest, "**/"):
			out.WriteString(`(?:.*/)?`)
			at += 3
		case start && rest == "**":
			out.WriteString(`.*`)
			at += 2
		case rest[0] == '*':
			out.WriteString(`[^/]*`)
			at++
		case rest[0] == '?':
			out.WriteString(`[^/]`)
			at++
		case rest[0] == '[':
			// A "]" right after the bracket is one of the characters.
			body := strings.TrimLeft(rest[1:], "!^")
			negated := len(body) < len(rest)-1
			if body == "" {
				return "", errPattern
			}
			end := strings.IndexByte(body[1:], ']') + 1
			if end == 0 {
				return "", errPattern
			}
			set := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`, `^`, `\^`).Replace(body[:end])
			if negated {
				out.WriteString(`[^/` + set + `]`)
			} else {
				out.WriteString(`[` + set + `]`)
			}
			at += len(rest) - len(body) + end + 1
		case rest[0] == '{':
			out.WriteString(`(?:`)
			braces++
			at++
		case rest[0] == '}' && braces > 0:
			out.WriteString(`)`)
			braces--
			at++
		case rest[0] == ',' && braces > 0:
			out.WriteString(`|`)
			at++
		case rest[0] == '\\':
			if len(rest) == 1 {
				return "", errPattern
			}
			rest = rest[1:]
			at++
			fallthrough
		default:
			literal := string([]rune(rest)[0])
			out.WriteString(regexp.QuoteMeta(literal))
			at += len(literal)
		}
	}
	if braces > 0 {
		return "", errPattern
	}
	out.WriteString(`)\z`)
	return out.String(), nil
}
