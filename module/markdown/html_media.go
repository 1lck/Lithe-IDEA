// Markdown HTML & Obsidian embed preprocessing for Markdown Studio:
// - Expands Obsidian ![[image.png]] / ![[image.png|width]] embeds into native image syntax.
// - Replaces video embeds (<video>, GitHub user-attachments, .mp4/.mov/.webm) with inline
//   lithe-video:// slots so MarkdownView and live DocBlocks reserve exact mini-player space.
// - Preserves safe relative links (./README.zh-CN.md, #anchor) in HTML <a> tags.
// - Extracts explicit <img width="..."> attributes so icons/QR codes render at intended scale.
// - Applies markdownhtml in both split preview and live-editing blocks.

package main

import (
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/markdownhtml"
	"github.com/vivaui/viva/markdown"
)

var (
	obsidianImgRe   = regexp.MustCompile(`!\[\[([^\]|\r\n]+?)(?:\|([0-9]{2,4}))?\]\]`)
	obsidianPrefix  = regexp.MustCompile("^" + obsidianImgRe.String())
	htmlImgAttrRe   = regexp.MustCompile(`(?i)<img\b[^>]*>`)
	htmlSrcAttrRe   = regexp.MustCompile(`(?i)\bsrc\s*=\s*(?:"([^"]+)"|'([^']+)'|([^\s>]+))`)
	htmlWidthAttrRe = regexp.MustCompile(`(?i)\bwidth\s*=\s*(?:"([0-9]+)(?:px)?"|'([0-9]+)(?:px)?'|([0-9]+))`)
	htmlRelAnchorRe = regexp.MustCompile(`(?i)<a\b([^>]*?)\bhref\s*=\s*(?:"([^"]+)"|'([^']+)')([^>]*)>(.*?)</a>`)
)

func (w *previewWindow) collectImageWidths(source string) {
	if w.imageWidths == nil {
		w.imageWidths = make(map[string]int)
	} else {
		clear(w.imageWidths)
	}
	for _, m := range htmlImgAttrRe.FindAllString(source, -1) {
		sm := htmlSrcAttrRe.FindStringSubmatch(m)
		wm := htmlWidthAttrRe.FindStringSubmatch(m)
		if sm == nil || wm == nil {
			continue
		}
		src := html.UnescapeString(firstNonEmpty(sm[1], sm[2], sm[3]))
		wStr := firstNonEmpty(wm[1], wm[2], wm[3])
		if px, err := strconv.Atoi(wStr); err == nil && px >= 16 && px <= 2048 {
			w.imageWidths[src] = px
		}
	}
	for _, m := range obsidianImgRe.FindAllStringSubmatch(source, -1) {
		if m[2] == "" {
			continue
		}
		if px, err := strconv.Atoi(m[2]); err == nil && px >= 16 && px <= 2048 {
			w.imageWidths[encodeMarkdownPath(strings.TrimSpace(m[1]))] = px
		}
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func containsVideoSyntax(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "<video") ||
		strings.Contains(lower, "github.com/user-attachments/assets/") ||
		strings.Contains(lower, ".mp4") ||
		strings.Contains(lower, ".mov") ||
		strings.Contains(lower, ".webm") ||
		strings.Contains(lower, ".m4v")
}

func videoSlotMarkdown(src string) string {
	return "![video](" + videoSlotScheme + url.QueryEscape(src) + ")"
}

// preprocessRichMarkdown rewrites Obsidian image embeds and inline video blocks
// into forms Viva + markdownhtml lay out cleanly without mutating the user's buffer.
func preprocessRichMarkdown(source string) string {
	videos := containsVideoSyntax(source)
	if !videos && !strings.Contains(source, "![[") && !hasPicture(source) {
		return source
	}
	return expandMediaOutsideFences(source, videos, scanFenceBlocks(source))
}

func expandMediaOutsideFences(source string, videos bool, fences []fenceBlock) string {
	expand := func(text string) string {
		if hasPicture(text) {
			text = expandPictures(text)
		}
		if videos {
			text = preprocessVideoBlocks(text)
		}
		if !strings.Contains(text, "![[") {
			return text
		}
		return obsidianImgRe.ReplaceAllStringFunc(text, func(match string) string {
			sub := obsidianImgRe.FindStringSubmatch(match)
			if len(sub) < 2 {
				return match
			}
			dest := strings.TrimSpace(sub[1])
			if isVideoExtension(dest) {
				return videoSlotMarkdown(dest)
			}
			return "![" + dest + "](" + encodeMarkdownPath(dest) + ")"
		})
	}
	// Keep the same literal code ranges for both image and video embeds.
	var result strings.Builder
	start := 0
	for _, fence := range fences {
		result.WriteString(expand(source[start:fence.Start]))
		result.WriteString(source[fence.Start:fence.End])
		start = fence.End
	}
	if start == 0 {
		return expand(source)
	}
	result.WriteString(expand(source[start:]))
	return result.String()
}

// preprocessVideoBlocks replaces standalone video URLs, video embeds, and <video>
// tags in a non-code fragment with synthetic ![video](lithe-video://...) slots
// while preserving line counts so heading and anchor line numbers stay aligned.
func preprocessVideoBlocks(source string) string {
	lines := strings.Split(source, "\n")
	changed := false
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			continue
		}
		if ghVideoURLRe.MatchString(trimmed) || directVideoRe.MatchString(trimmed) {
			lines[i] = videoSlotMarkdown(trimmed)
			changed = true
			continue
		}
		if sub := mdVideoEmbedRe.FindStringSubmatch(trimmed); sub != nil {
			lines[i] = videoSlotMarkdown(strings.TrimSpace(sub[2]))
			changed = true
			continue
		}
		if sub := obsidianVideoRe.FindStringSubmatch(trimmed); sub != nil {
			lines[i] = videoSlotMarkdown(strings.TrimSpace(sub[1]))
			changed = true
			continue
		}
		if strings.Contains(strings.ToLower(trimmed), "<video") {
			chunk := trimmed
			j := i
			for !strings.Contains(strings.ToLower(chunk), "</video>") && !strings.HasSuffix(trimmed, "/>") && j+1 < len(lines) && j-i < videoLookahead {
				j++
				chunk += "\n" + strings.TrimSpace(strings.TrimSuffix(lines[j], "\r"))
			}
			if src := extractHTMLVideoSrc(chunk); src != "" {
				lines[i] = videoSlotMarkdown(src)
				for k := i + 1; k <= j; k++ {
					lines[k] = ""
				}
				changed = true
				i = j
			}
		}
	}
	if !changed {
		return source
	}
	return strings.Join(lines, "\n")
}

type relHTMLLink struct {
	text string
	href string
}

// applyStudioHTML runs markdownhtml.Apply and additionally preserves safe
// relative / anchor href links (./README.zh-CN.md, #section) inside HTML <a> tags.
func applyStudioHTML(dst, parsed *markdown.Document, source string) {
	markdownhtml.Apply(dst, parsed, source)
	if !strings.Contains(strings.ToLower(source), "<a") {
		return
	}
	// Restore relative / fragment links stripped by markdownhtml.safeLink for
	// untrusted callers; match sequentially in document order so identical link
	// labels pointing to different targets never collide.
	relLinks := extractSafeRelativeHTMLLinks(source)
	if len(relLinks) == 0 {
		return
	}
	targets := make(map[string][]string, len(relLinks))
	for _, link := range relLinks {
		targets[link.text] = append(targets[link.text], link.href)
	}
	assign := func(spans []markdown.Span) {
		for j := range spans {
			if spans[j].Link != "" {
				continue
			}
			label := strings.TrimSpace(spans[j].Text)
			if left := targets[label]; len(left) > 0 {
				spans[j].Link = left[0]
				// Plain text can read the same as a link's label. Keep the last
				// target, so that such text never takes the link's away.
				if len(left) > 1 {
					targets[label] = left[1:]
				}
			}
		}
	}
	for i := range dst.Blocks {
		b := &dst.Blocks[i]
		if b.Kind == markdown.Table {
			for _, cell := range dst.Cells(b) {
				assign(dst.CellSpans(cell))
			}
			continue
		}
		assign(dst.Spans(b))
	}
}

func extractSafeRelativeHTMLLinks(source string) []relHTMLLink {
	matches := htmlRelAnchorRe.FindAllStringSubmatch(source, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]relHTMLLink, 0, len(matches))
	for _, m := range matches {
		href := strings.TrimSpace(firstNonEmpty(m[2], m[3]))
		if !isSafeRelativeHref(href) {
			continue
		}
		inner := strings.TrimSpace(stripSimpleHTMLTags(m[5]))
		if inner != "" {
			out = append(out, relHTMLLink{text: inner, href: href})
		}
	}
	return out
}

func isSafeRelativeHref(href string) bool {
	if href == "" {
		return false
	}
	lower := strings.ToLower(href)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
		return false // already handled by markdownhtml
	}
	if strings.Contains(lower, ":") {
		return false // reject javascript:, data:, vbscript:, file:, etc.
	}
	return strings.HasPrefix(href, "#") || strings.HasPrefix(href, "./") || strings.HasPrefix(href, "../") || !strings.HasPrefix(href, "//")
}

var simpleTagRe = regexp.MustCompile(`<[^>]+>`)

func stripSimpleHTMLTags(s string) string {
	return simpleTagRe.ReplaceAllString(s, "")
}
