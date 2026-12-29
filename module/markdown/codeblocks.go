package main

import (
	"sort"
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
	fence    fenceBlock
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
}

func (c *codeBlocksState) resetForRevision() {
	c.options = nil
	c.blocks = nil
	c.openMenu = nil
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
	fences := scanFenceBlocks(w.source)
	var prev codeBlockKey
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
		idx := sort.Search(len(fences), func(j int) bool { return fences[j].Start >= b.Start })
		if idx < len(fences) && fences[idx].Start == b.Start {
			info.fence = fences[idx]
			if info.language == "" {
				info.language = fences[idx].Lang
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
			Scroll: func(e gfx.ScrollEvent) gfx.EventResult {
				result, _ := v.Scroll(e)
				return result
			},
			Key: func(e gfx.KeyEvent) gfx.EventResult {
				if !e.Release && e.Key == gfx.KeyEscape {
					w.exitCodeFullscreen()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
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
	w.scroll = w.clampScroll(saved)
	w.wakes.Invalidate()
}

func trimCodeDisplayLanguage(lang, fallback string) string {
	s := strings.TrimSpace(lang)
	if s == "" {
		return fallback
	}
	return s
}
