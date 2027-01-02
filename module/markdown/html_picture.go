package main

import (
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

const pictureScheme = "lithe-picture:"

var pictureRe = regexp.MustCompile(`(?is)<picture\b[^>]*>.*?</picture\s*>`)

func hasPicture(text string) bool {
	return strings.Contains(text, "<") && pictureRe.MatchString(text)
}

// Skip literal examples between matching backtick runs. Fenced blocks
// have already been excluded by expandMediaOutsideFences.
func expandPictures(text string) string {
	if !strings.Contains(text, "`") {
		return pictureRe.ReplaceAllStringFunc(text, expandPicture)
	}
	var out strings.Builder
	start := 0
	for i := 0; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		end := i + 1
		for end < len(text) && text[end] == '`' {
			end++
		}
		close := findClosingBackticks(text, end, end-i)
		if close < 0 {
			i = end
			continue
		}
		out.WriteString(pictureRe.ReplaceAllStringFunc(text[start:i], expandPicture))
		start = close + end - i
		out.WriteString(text[i:start])
		i = start
	}
	out.WriteString(pictureRe.ReplaceAllStringFunc(text[start:], expandPicture))
	return out.String()
}

func htmlAttribute(tag html.Token, key string) string {
	for _, a := range tag.Attr {
		if a.Key == key {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

// Keep the fallback image's attributes and the enclosing link. Carry both
// variants to layout so a theme change needs no document reparse.
func expandPicture(raw string) string {
	z := html.NewTokenizer(strings.NewReader(raw))
	var light, dark string
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return raw
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag := z.Token()
		switch tag.Data {
		case "source":
			media := strings.Join(strings.Fields(strings.ToLower(htmlAttribute(tag, "media"))), "")
			candidate, _, _ := strings.Cut(htmlAttribute(tag, "srcset"), ",")
			parts := strings.Fields(candidate)
			if len(parts) == 0 {
				continue
			}
			src := parts[0]
			if !isRemoteHTTPURL(src) && !isSafeRelativeHref(src) {
				continue
			}
			if media == "" || media == "(prefers-color-scheme:light)" {
				light = firstNonEmpty(light, src)
			}
			if media == "" || media == "(prefers-color-scheme:dark)" {
				dark = firstNonEmpty(dark, src)
			}
		case "img":
			for i, a := range tag.Attr {
				if a.Key != "src" {
					continue
				}
				if light != "" || dark != "" {
					tag.Attr[i].Val = pictureScheme + url.QueryEscape(light) + ":" + url.QueryEscape(dark) + ":" + url.QueryEscape(a.Val)
				}
				// Keep one nonblank HTML line per input line, including in tables.
				img := strings.ReplaceAll(tag.String(), "\n", "&#10;")
				return img + strings.Repeat("\n<!---->", strings.Count(raw, "\n"))
			}
			return raw
		}
	}
}

func pictureSource(value string, dark bool) (src, fallback string) {
	light, rest, _ := strings.Cut(value, ":")
	night, other, _ := strings.Cut(rest, ":")
	if dark {
		light = night
	}
	src, _ = url.QueryUnescape(light)
	fallback, _ = url.QueryUnescape(other)
	return firstNonEmpty(src, fallback), fallback
}
