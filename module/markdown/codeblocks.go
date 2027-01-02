package main

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

const (
	codeHeaderHeight float32 = 32
	maxCodeCopyBytes         = 4 << 20
)

// codeBlockKey identifies a code block within one document revision even when identical blocks
// share language and body or when an HTML fragment expands into multiple code blocks.
type codeBlockKey struct {
	start   int
	ordinal int
}

type codeBlockInfo struct {
	key      codeBlockKey
	language string
	text     string
	first    int
}

type codeBlockOptions struct {
	folded  bool
	numbers bool
	nowrap  bool
	scrollX float32
}

type fullscreenCodeReader struct {
	open        bool
	key         codeBlockKey
	language    string
	text        string
	savedScroll float32
	view        *editorview.View
	input       ui.Handlers
}

type codeBlocksState struct {
	options    map[codeBlockKey]codeBlockOptions
	blocks     map[int]codeBlockInfo
	openMenu   *codeBlockKey
	fullscreen fullscreenCodeReader
	liveQuoted *codeBlockInfo
	quotedRev  int
}

func (c *codeBlocksState) resetForRevision() {
	c.options = nil
	c.blocks = nil
	c.openMenu = nil
	c.liveQuoted = nil
	c.closeFullscreen()
}

func (c *codeBlocksState) closeFullscreen() {
	if c.fullscreen.view != nil {
		c.fullscreen.view.Close()
	}
	c.fullscreen.open = false
	c.fullscreen.view = nil
	c.fullscreen.text = ""
	c.fullscreen.input = ui.Handlers{}
}

func (w *previewWindow) defaultCodeOptions() codeBlockOptions {
	s := w.m.settings.get()
	return codeBlockOptions{
		numbers: s.CodeLineNumbersByDefault,
		nowrap:  s.DisableCodeWrapByDefault,
	}
}

func (w *previewWindow) codeOptions(key codeBlockKey) codeBlockOptions {
	if opt, ok := w.code.options[key]; ok {
		return opt
	}
	return w.defaultCodeOptions()
}

func (w *previewWindow) setCodeOptions(key codeBlockKey, opt codeBlockOptions) {
	if w.code.options == nil {
		w.code.options = make(map[codeBlockKey]codeBlockOptions)
	}
	prev := w.codeOptions(key)
	w.code.options[key] = opt
	if prev.folded != opt.folded || prev.numbers != opt.numbers || prev.nowrap != opt.nowrap {
		w.laidWidth = -1
		w.wakes.Invalidate()
	}
}

func (w *previewWindow) indexCodeBlocks() {
	if w.code.blocks == nil {
		w.code.blocks = make(map[int]codeBlockInfo)
	} else {
		clear(w.code.blocks)
	}
	var prev codeBlockKey
	var quotedEnd int
	for i, b := range w.doc.Blocks {
		if b.Kind != markdown.Code {
			continue
		}
		fileStart := w.fileByte(b.Start)
		info := codeBlockInfo{
			key:      codeBlockKey{start: fileStart},
			language: firstInfoWord(b.Info),
			text:     b.Text,
			first:    1,
		}
		if b.Quote > 0 && b.Start >= quotedEnd {
			var body strings.Builder
			if size := readQuotedFence(strings.Lines(w.source[b.Start:]), b.Quote, &body); size > 0 {
				quotedEnd = b.Start + size
				info.text = body.String()
			}
		}
		if len(w.code.blocks) > 0 && prev.start == info.key.start {
			info.key.ordinal = prev.ordinal + 1
		}
		prev = info.key
		w.code.blocks[i] = info
	}
}

func (w *previewWindow) codeStyleFor(index int) components.MarkdownCodeStyle {
	info := w.code.blocks[index]
	opt := w.codeOptions(info.key)
	style := components.MarkdownCodeStyle{
		HeaderHeight: codeHeaderHeight,
		Folded:       opt.folded,
		NoWrap:       opt.nowrap,
	}
	if opt.numbers {
		style.FirstLine = info.first
	}
	return style
}

func (w *previewWindow) codeOffsetFor(index int) float32 {
	info := w.code.blocks[index]
	return w.codeOptions(info.key).scrollX
}

func (w *previewWindow) liveCodeInfo(b liveBlock) (codeBlockInfo, bool) {
	v := w.sourceView
	src := v.TextSnapshot()
	start := src.LineStart(b.first)
	cached := w.code.liveQuoted
	if b.quote > 0 && cached != nil && cached.key.start == start && w.code.quotedRev == v.Revision() {
		return *cached, true
	}
	open, _ := stripBlockquotePrefixes(src.Line(b.first))
	_, _, info, ok := parseFenceMarker(open)
	if !ok {
		return codeBlockInfo{}, false
	}
	block := codeBlockInfo{key: codeBlockKey{start: start}, language: firstInfoWord(info)}
	switch strings.ToLower(block.language) {
	case "mermaid", "math", "tex", "latex":
		return codeBlockInfo{}, false
	}
	if b.quote > 0 {
		// Read only through the matching close, even when Viva ended at a
		// deeper quote. Keep one result across repaints of the active block.
		lines := func(yield func(string) bool) {
			for i := b.first; i < src.LineCount(); i++ {
				if !yield(src.Line(i)) {
					return
				}
			}
		}
		var body strings.Builder
		readQuotedFence(lines, b.quote, &body)
		quoted := block
		quoted.text = body.String()
		w.code.liveQuoted, w.code.quotedRev = &quoted, v.Revision()
		return quoted, true
	}
	if p, projected := v.DocProjectionAt(b.first).(*fenceProjection); projected {
		// The projection keeps the parsed body before caret placeholders and fence reveal.
		block.text = p.body
		return block, true
	}
	// Unclosed fences have no editable projection.
	block.text, ok = v.RenderedDocBlockText(b.first)
	return block, ok
}

func (w *previewWindow) copyCodeBlock(info codeBlockInfo) {
	if !w.loaded || info.text == "" {
		return
	}
	if len(info.text) > maxCodeCopyBytes {
		w.m.notifyError(w.ref, tr(w.lang, "code.tooLarge"))
		return
	}
	if err := app.SetClipboardText(info.text); err != nil {
		w.m.notifyError(w.ref, tr(w.lang, "code.copyFailed")+": "+err.Error())
		return
	}
	w.m.notifyInfo(w.ref, tr(w.lang, "code.copied"))
}

func (w *previewWindow) openCodeFullscreen(info codeBlockInfo) {
	if len(info.text) > maxCodeCopyBytes {
		w.m.notifyError(w.ref, tr(w.lang, "code.tooLarge"))
		return
	}
	content := editorview.PrepareText(rope.FromString(info.text))
	v := editorview.New(editorview.Config{
		Label:   info.language,
		Content: content,
		Notify:  w.wakes.Invalidate,
	})
	v.SetReadOnly(true)
	w.code.fullscreen = fullscreenCodeReader{
		open:        true,
		key:         info.key,
		language:    info.language,
		text:        info.text,
		savedScroll: w.scroll,
		view:        v,
		input: ui.Handlers{
			Role: gfx.RoleTerminal,
			Pointer: func(e gfx.PointerEvent) gfx.EventResult {
				result, _ := v.Pointer(e)
				return result
			},
			Scroll: func(e gfx.ScrollEvent) gfx.EventResult {
				result, _ := v.Scroll(e)
				return result
			},
			Key: func(e gfx.KeyEvent) gfx.EventResult {
				if e.Key == gfx.KeyTab && e.Modifiers&^gfx.ModifierShift == 0 {
					// Leave focus traversal to Viva before the editor handles indentation.
					return gfx.EventResult{}
				}
				if !e.Release && e.Key == gfx.KeyEscape {
					w.exitCodeFullscreen()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				result, _ := v.Key(e)
				return result
			},
		},
	}
	w.wakes.Invalidate()
}

func (w *previewWindow) exitCodeFullscreen() {
	if !w.code.fullscreen.open {
		return
	}
	saved := w.code.fullscreen.savedScroll
	w.code.closeFullscreen()
	// An explicit return position takes precedence over the usual anchor
	// compensation when the reader changed wrapping or line numbers.
	w.laidSeq = 0
	w.scroll = w.clampScroll(saved)
	w.focusSource = true
	w.wakes.Invalidate()
}

func trimCodeDisplayLanguage(lang, fallback string) string {
	s := strings.TrimSpace(lang)
	if s == "" {
		return fallback
	}
	return s
}
