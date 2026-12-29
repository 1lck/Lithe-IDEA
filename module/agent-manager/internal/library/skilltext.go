package library

import (
	"strings"
)

// frontMatter are the fields of a SKILL.md Lithe reads. The CLIs take texts that are no valid YAML,
// such as a plain description with a ": ", so this reads only what a line can say.
type frontMatter struct {
	name, description string
	// closed says that the front matter has an end.
	closed bool
}

func parseFrontMatter(text string) frontMatter {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var matter frontMatter
	if strings.TrimRight(lines[0], " \t") != "---" {
		return matter
	}
	values := map[string]string{}
	for i := 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimRight(line, " \t") == "---" {
			matter.closed = true
			break
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !strings.HasPrefix(value, "|") && !strings.HasPrefix(value, ">") {
			values[key] = scalar(value)
			continue
		}
		// The indented lines after it are the value.
		folded := value[0] == '>'
		var parts []string
		for ; i+1 < len(lines); i++ {
			next := lines[i+1]
			part := strings.TrimSpace(next)
			if part != "" && next[0] != ' ' && next[0] != '\t' {
				break
			}
			if part != "" || !folded {
				parts = append(parts, part)
			}
		}
		separator := "\n"
		if folded {
			separator = " "
		}
		values[key] = strings.TrimSpace(strings.Join(parts, separator))
	}
	matter.name, matter.description = values["name"], values["description"]
	return matter
}

// scalar is the value of a line, without quotes and a comment.
func scalar(value string) string {
	if value == "" {
		return ""
	}
	if quote := value[0]; quote == '\'' || quote == '"' {
		if text, rest, ok := unquote(value[1:], quote); ok {
			after := strings.TrimLeft(rest, " \t")
			if after == "" || len(after) < len(rest) && after[0] == '#' {
				return text
			}
		}
		return value
	}
	for i := range value {
		if value[i] == '#' && (i == 0 || value[i-1] == ' ' || value[i-1] == '\t') {
			return strings.TrimRight(value[:i], " \t")
		}
	}
	return value
}

// unquote reads up to the quote that ends the text; rest is what follows it.
func unquote(value string, quote byte) (text, rest string, ok bool) {
	var read strings.Builder
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case c == quote && quote == '\'' && strings.HasPrefix(value[i+1:], "'"):
			read.WriteByte(quote)
			i++
		case c == quote:
			return read.String(), value[i+1:], true
		case c == '\\' && quote == '"' && i+1 < len(value):
			i++
			switch value[i] {
			case '\\', '"', '/':
				read.WriteByte(value[i])
			case 't':
				read.WriteByte('\t')
			case 'n':
				read.WriteByte('\n')
			default:
				read.WriteByte('\\')
				read.WriteByte(value[i])
			}
		default:
			read.WriteByte(c)
		}
	}
	return "", "", false
}

// quoted is text as a YAML value of one line, with quotes only when it needs them.
func quoted(text string) string {
	plain := text != "" && (text[0]|0x20) >= 'a' && (text[0]|0x20) <= 'z' && !strings.Contains(text, ": ") && !strings.Contains(text, " #") &&
		!strings.HasSuffix(text, ":") && !hasControl(text)
	switch strings.ToLower(text) {
	case "y", "n", "yes", "no", "on", "off", "true", "false", "null":
		plain = false
	}
	if plain {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}
