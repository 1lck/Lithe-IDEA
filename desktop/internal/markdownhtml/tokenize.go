package markdownhtml

import (
	"html"
	"strings"
)

// tokenKind says what a token of an HTML fragment is.
type tokenKind uint8

const (
	tokenText tokenKind = iota
	tokenOpen
	tokenClose
	// tokenVoid is a tag that never has content, such as <br> or <img>, or one written as <x/>.
	tokenVoid
	tokenComment
)

// token is one piece of an HTML fragment.
type token struct {
	kind tokenKind
	// name is the lower-case name of a tag.
	name string
	// attrs are the attributes of an open or void tag, their values decoded.
	attrs map[string]string
	// raw is the source text of the token.
	raw string
	// value is the decoded text of a text token.
	value string
}

// voidTags never have content, whether they are written with a slash or not.
var voidTags = map[string]bool{
	"br": true, "img": true, "hr": true, "wbr": true, "input": true, "meta": true, "link": true,
}

// tokenize splits an HTML fragment into text, tags and comments. A "<" that does not start a
// well-formed tag is text. Adjacent text is one token.
func tokenize(s string) []token {
	var out []token
	for len(s) > 0 {
		lt := strings.IndexByte(s, '<')
		if lt < 0 {
			return appendText(out, s)
		}
		if lt > 0 {
			out = appendText(out, s[:lt])
			s = s[lt:]
		}
		t, n := parseTag(s)
		if n == 0 {
			out = appendText(out, s[:1])
			s = s[1:]
			continue
		}
		out = append(out, t)
		s = s[n:]
	}
	return out
}

// appendText adds raw text to out, merging it into a text token that ends out.
func appendText(out []token, raw string) []token {
	if n := len(out); n > 0 && out[n-1].kind == tokenText {
		out[n-1].raw += raw
		out[n-1].value += html.UnescapeString(raw)
		return out
	}
	return append(out, token{kind: tokenText, raw: raw, value: html.UnescapeString(raw)})
}

// parseTag reads the tag or comment at the start of s and returns it with its length. A length
// of zero means s does not start with one.
func parseTag(s string) (token, int) {
	if strings.HasPrefix(s, "<!--") {
		end := strings.Index(s[4:], "-->")
		if end < 0 {
			return token{}, 0
		}
		n := 4 + end + 3
		return token{kind: tokenComment, raw: s[:n]}, n
	}
	closing := strings.HasPrefix(s, "</")
	start := 1
	if closing {
		start = 2
	}
	if start >= len(s) || !isLetter(s[start]) {
		return token{}, 0
	}
	end := start
	for end < len(s) && isNameByte(s[end]) {
		end++
	}
	gt := tagEnd(s, end)
	if gt < 0 {
		return token{}, 0
	}
	n := gt + 1
	t := token{name: strings.ToLower(s[start:end]), raw: s[:n]}
	if closing {
		t.kind = tokenClose
		return t, n
	}
	inside := s[end:gt]
	t.attrs = parseAttrs(inside)
	if voidTags[t.name] || strings.HasSuffix(strings.TrimRight(inside, " \t\r\n"), "/") {
		t.kind = tokenVoid
	} else {
		t.kind = tokenOpen
	}
	return t, n
}

// tagEnd finds the ">" that closes a tag whose attributes start at from, skipping quoted values.
// It returns -1 when the tag is not closed.
func tagEnd(s string, from int) int {
	var quote byte
	for i := from; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i
		}
	}
	return -1
}

// parseAttrs reads the attributes of a tag. Names are lower-cased and values decoded; an
// attribute without a value has the empty value.
func parseAttrs(s string) map[string]string {
	attrs := map[string]string{}
	i := 0
	for i < len(s) {
		for i < len(s) && (isSpace(s[i]) || s[i] == '/') {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		for i < len(s) && !isSpace(s[i]) && s[i] != '=' && s[i] != '/' {
			i++
		}
		if i == start {
			i++
			continue
		}
		key := strings.ToLower(s[start:i])
		j := i
		for j < len(s) && isSpace(s[j]) {
			j++
		}
		if j >= len(s) || s[j] != '=' {
			attrs[key] = ""
			continue
		}
		i = j + 1
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		var value string
		if i < len(s) && (s[i] == '"' || s[i] == '\'') {
			quote := s[i]
			end := strings.IndexByte(s[i+1:], quote)
			if end < 0 {
				value = s[i+1:]
				i = len(s)
			} else {
				value = s[i+1 : i+1+end]
				i = i + 1 + end + 1
			}
		} else {
			vs := i
			for i < len(s) && !isSpace(s[i]) {
				i++
			}
			value = s[vs:i]
		}
		attrs[key] = html.UnescapeString(value)
	}
	return attrs
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isNameByte(c byte) bool {
	return isLetter(c) || c >= '0' && c <= '9' || c == '-'
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
