package main

import (
	"regexp"
	"strings"

	"github.com/vivaui/viva/markdown"
	"golang.org/x/net/html"
)

var (
	structureOnly = regexp.MustCompile(`(?i)^(?:</?(?:details|div|center|summary)(?:\s+[^<>]*)?>\s*)+$`)
	emptyAnchor   = regexp.MustCompile(`(?i)^<a\s+[^<>]+>\s*</a>$`)
)

func htmlAnchor(text string) string {
	if !emptyAnchor.MatchString(text) {
		return ""
	}
	z := html.NewTokenizer(strings.NewReader(text))
	if z.Next() != html.StartTagToken {
		return ""
	}
	tag := z.Token()
	return strings.ToLower(firstNonEmpty(htmlAttribute(tag, "id"), htmlAttribute(tag, "name")))
}

// A blank line ends a Markdown paragraph, but not its HTML container. Store
// one alignment byte per open container so an incremental edit can resume
// at the preceding block, including after a nested div closes.
func (b *liveBlock) linkHTML(text string) {
	z := html.NewTokenizer(strings.NewReader(text))
	first := true
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return
		}
		if kind != html.StartTagToken && kind != html.EndTagToken {
			continue
		}
		tag := z.Token()
		container := tag.Data == "div" || tag.Data == "center"
		if kind == html.EndTagToken {
			if container && len(b.containers) > 0 {
				b.containers = b.containers[:len(b.containers)-1]
			}
			continue
		}
		if !first && !container {
			continue
		}
		align := b.align
		switch strings.ToLower(htmlAttribute(tag, "align")) {
		case "center":
			align = markdown.AlignCenter
		case "right":
			align = markdown.AlignRight
		case "left":
			align = markdown.AlignLeft
		}
		if tag.Data == "center" {
			align = markdown.AlignCenter
		}
		if container && len(b.containers) < 32 {
			b.containers += string(rune(align))
		}
		if first {
			b.align = align
			first = false
		}
	}
}

func (w *previewWindow) htmlBlockAlign(startLine int) markdown.Align {
	if b := w.flowBlock(startLine); b != nil {
		return b.align
	}
	return markdown.AlignLeft
}

// Index empty HTML anchors separately from headings. Land on the content
// following the anchor so jumping there doesn't reveal its source tag.
func (w *previewWindow) indexHTMLAnchors() {
	clear(w.htmlAnchors)
	if !strings.Contains(w.source, "<a ") && !strings.Contains(w.source, "<A ") {
		return
	}
	next := len(w.source)
	for i := len(w.parsed.Blocks) - 1; i >= 0; i-- {
		b := w.parsed.Blocks[i]
		if b.Kind == markdown.Paragraph && b.End-b.Start <= maxLiveBlockBytes {
			text := strings.TrimSpace(w.source[b.Start:b.End])
			if strings.HasPrefix(text, "<") {
				if name := htmlAnchor(text); name != "" {
					if w.htmlAnchors == nil {
						w.htmlAnchors = make(map[string]int)
					}
					w.htmlAnchors[name] = next
					continue
				}
				if structureOnly.MatchString(text) {
					continue
				}
			}
		}
		next = b.Start
	}
}
