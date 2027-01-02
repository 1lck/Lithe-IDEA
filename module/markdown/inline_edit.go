package main

import (
	"html"
	"strconv"
	"strings"
)

// inlineTarget is a link, image or formula in a line, as the inspector edits it.
type inlineTarget struct {
	kind  string // "link", "image", "math"
	raw   string // the source between start and end
	start int    // block-local source start byte
	end   int    // block-local source end byte
	label string // link text or image description, as written
	dest  string // URL, image path, or LaTeX formula body
}

// splitInlineLabel cuts "[label](dest)", "[label][ref]" or "[label]" after the
// label. tail is empty for other forms, such as a bare address.
func splitInlineLabel(raw string) (label, tail string) {
	if !strings.HasPrefix(raw, "[") {
		return "", ""
	}
	depth := 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '\\':
			i++
		case '[':
			depth++
		case ']':
			if depth--; depth == 0 {
				return raw[1:i], raw[i:]
			}
		}
	}
	return "", ""
}

// splitInlineTail reads the "](dest "title")" after a label. The title keeps
// its quotes.
func splitInlineTail(tail string) (dest, title string) {
	body, ok := strings.CutPrefix(tail, "](")
	if !ok {
		return "", ""
	}
	body = strings.TrimSpace(strings.TrimSuffix(body, ")"))
	if rest, angled := strings.CutPrefix(body, "<"); angled {
		dest, title, _ = strings.Cut(rest, ">")
		return dest, strings.TrimSpace(title)
	}
	if i := strings.IndexAny(body, " \t\n"); i >= 0 {
		return body[:i], strings.TrimSpace(body[i:])
	}
	return body, ""
}

func inlineDestination(dest string) string {
	depth := 0
	for i := 0; i < len(dest); i++ {
		switch c := dest[i]; {
		case c <= ' ' || c == '<' || c == '>':
			depth = -1
		case c == '(':
			depth++
		case c == ')':
			depth--
		}
		if depth < 0 {
			return "<" + strings.NewReplacer("<", "%3C", ">", "%3E").Replace(dest) + ">"
		}
	}
	if depth != 0 {
		return "<" + dest + ">"
	}
	return dest
}

// rewrite returns the source for new field values. It changes only what the
// user did, so titles, references and autolinks survive. ok is false when a
// value is not usable.
func (t inlineTarget) rewrite(label, dest, width string) (text string, ok bool) {
	label, dest, width = strings.TrimSpace(label), strings.TrimSpace(dest), strings.TrimSpace(width)
	if width != "" {
		if n, err := strconv.Atoi(strings.TrimSuffix(width, "px")); err != nil || n <= 0 || n > 9999 {
			return "", false
		} else {
			width = strconv.Itoa(n)
		}
	}
	if label == strings.TrimSpace(t.label) && dest == t.dest && width == "" {
		return t.raw, true
	}
	switch t.kind {
	case "math":
		if dest == "" {
			return "", true
		}
		return "$" + dest + "$", true
	case "image":
		if dest == "" {
			return "", false
		}
		_, tail := splitInlineLabel(strings.TrimPrefix(t.raw, "!"))
		_, title := splitInlineTail(tail)
		if width != "" {
			text = `<img src="` + html.EscapeString(dest) + `" alt="` + html.EscapeString(label) + `"`
			if len(title) > 2 {
				text += ` title="` + html.EscapeString(title[1:len(title)-1]) + `"`
			}
			return text + ` width="` + width + `">`, true
		}
		return "!" + t.link(label, dest, tail, title), true
	}
	if dest == "" {
		return label, true
	}
	_, tail := splitInlineLabel(t.raw)
	if tail == "" && label == t.label && !strings.ContainsAny(dest, " \t<>") && strings.Contains(dest, ":") {
		// The address is its own text.
		if strings.HasPrefix(t.raw, "<") {
			return "<" + strings.TrimPrefix(dest, "mailto:") + ">", true
		}
		return dest, true
	}
	_, title := splitInlineTail(tail)
	return t.link(label, dest, tail, title), true
}

func (t inlineTarget) link(label, dest, tail, title string) string {
	if dest == t.dest && tail != "" {
		if tail == "]" || tail == "][]" {
			// The old label was also the name of the reference.
			tail = "][" + t.label + "]"
		}
		return "[" + label + tail
	}
	if title != "" {
		title = " " + title
	}
	return "[" + label + "](" + inlineDestination(dest) + title + ")"
}
