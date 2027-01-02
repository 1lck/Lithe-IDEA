package main

import (
	"sort"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (w *previewWindow) codeButton(id, label string, icon gfx.Icon, on, disabled bool, look windowLook) ui.Box {
	ui.Part(id)
	btn := ui.ButtonBase(label).Size(26, 26).Shrink(0).Center().Disabled(disabled).
		Radius(4).
		Hover(ui.Look{}.Background(look.Colors.Hover)).
		Pressed(ui.Look{}.Background(look.Colors.Active)).
		Focus(ui.Look{}.Ring(2, look.Colors.Accent)).
		Tooltip(label)
	ink := look.Colors.Subtle
	if on {
		btn = btn.Background(look.Colors.Active)
		ink = look.Colors.Text
	}
	btn.Children(func() { ui.Icon(icon).Size(15, 15).Color(ink) })
	return btn
}

func (w *previewWindow) codeBlockHeader(info codeBlockInfo, width float32, full bool, look windowLook) {
	opt := w.codeOptions(info.key)
	language := trimCodeDisplayLanguage(info.language, tr(w.lang, "code.plain"))
	narrow := !full && width < 260

	ui.Row().FillWidth().Height(codeHeaderHeight).Gap(2).PadX(4).Items(ui.Center).Clip().Children(func() {
		if !full {
			label, icon := tr(w.lang, "code.fold"), icons.ChevronDown
			if opt.folded {
				label, icon = tr(w.lang, "code.expand"), icons.ChevronRight
			}
			if w.codeButton("fold", label, icon, false, false, look).Clicked() {
				opt.folded = !opt.folded
				w.setCodeOptions(info.key, opt)
			}
		}
		ui.Text(language).FontSize(12).Weight(gfx.WeightMedium).Color(look.Colors.Subtle).Ellipsis().Shrink(1)
		ui.Spacer()

		// Copy is always reachable (even folded or narrow), disabled on empty blocks.
		if w.codeButton("copy", tr(w.lang, "code.copy"), icons.Copy, false, info.text == "", look).Clicked() {
			w.copyCodeBlock(info)
		}

		if full || !opt.folded && !narrow {
			numLabel := tr(w.lang, "code.showNumbers")
			if opt.numbers {
				numLabel = tr(w.lang, "code.hideNumbers")
			}
			if w.codeButton("numbers", numLabel, icons.ScrollText, opt.numbers, false, look).Clicked() {
				opt.numbers = !opt.numbers
				w.setCodeOptions(info.key, opt)
			}

			wrapLabel := tr(w.lang, "code.unwrap")
			if opt.nowrap {
				wrapLabel = tr(w.lang, "code.wrap")
			}
			if w.codeButton("wrap", wrapLabel, icons.WrapText, !opt.nowrap, false, look).Clicked() {
				opt.nowrap = !opt.nowrap
				w.setCodeOptions(info.key, opt)
			}

			if !full {
				if w.codeButton("fullscreen", tr(w.lang, "code.fullscreen"), icons.ExternalLink, false, false, look).Clicked() {
					w.openCodeFullscreen(info)
				}
			}
		} else if !opt.folded && narrow {
			open := w.code.openMenu != nil && *w.code.openMenu == info.key
			moreBtn := w.codeButton("more", tr(w.lang, "code.more"), icons.Ellipsis, open, false, look)
			if moreBtn.Clicked() {
				if open {
					w.code.openMenu = nil
				} else {
					k := info.key
					w.code.openMenu = &k
				}
				w.wakes.Invalidate()
			}
			if open {
				ui.Popover(moreBtn, &open, ui.PopoverSpec{Align: ui.End, Width: 180, ConsumeOutsidePress: true}, func() {
					ui.Column().FillWidth().Pad(4).Gap(2).Children(func() {
						numLabel := tr(w.lang, "code.showNumbers")
						if opt.numbers {
							numLabel = tr(w.lang, "code.hideNumbers")
						}
						if ui.ButtonBase(numLabel).FillWidth().Height(26).PadX(8).Items(ui.Center).
							Radius(4).Hover(ui.Look{}.Background(look.Colors.Hover)).
							Children(func() { ui.Text(numLabel).FontSize(12.5).Color(look.Colors.Text) }).Clicked() {
							opt.numbers = !opt.numbers
							w.code.openMenu = nil
							w.setCodeOptions(info.key, opt)
						}
						wrapLabel := tr(w.lang, "code.unwrap")
						if opt.nowrap {
							wrapLabel = tr(w.lang, "code.wrap")
						}
						if ui.ButtonBase(wrapLabel).FillWidth().Height(26).PadX(8).Items(ui.Center).
							Radius(4).Hover(ui.Look{}.Background(look.Colors.Hover)).
							Children(func() { ui.Text(wrapLabel).FontSize(12.5).Color(look.Colors.Text) }).Clicked() {
							opt.nowrap = !opt.nowrap
							w.code.openMenu = nil
							w.setCodeOptions(info.key, opt)
						}
						fullLabel := tr(w.lang, "code.fullscreen")
						if ui.ButtonBase(fullLabel).FillWidth().Height(26).PadX(8).Items(ui.Center).
							Radius(4).Hover(ui.Look{}.Background(look.Colors.Hover)).
							Children(func() { ui.Text(fullLabel).FontSize(12.5).Color(look.Colors.Text) }).Clicked() {
							w.code.openMenu = nil
							w.openCodeFullscreen(info)
						}
					})
				})
				if !open {
					w.code.openMenu = nil
				}
			}
		}

		if full {
			if w.codeButton("exit", tr(w.lang, "code.exitFullscreen"), icons.X, false, false, look).Clicked() {
				ui.After(w.exitCodeFullscreen)
			}
		}
	})
}

func (w *previewWindow) declareCodeOverlays(look windowLook) {
	if !w.loaded || w.laidSeq != w.docSeq || len(w.code.blocks) == 0 {
		return
	}
	codes := w.view.Codes()
	top := w.scroll - previewPadding
	first := sort.Search(len(codes), func(i int) bool { return codes[i].Bounds.Y+codes[i].Bounds.Height > top })
	originX := w.contentX
	if originX == 0 {
		originX = w.area.X + previewPadding
	}
	for i := first; i < len(codes); i++ {
		code := codes[i]
		bounds := code.Bounds
		if bounds.Y >= top+w.area.Height {
			break
		}
		info, ok := w.code.blocks[code.Block]
		if !ok {
			continue
		}
		bottom := min(bounds.Y+bounds.Height-top, w.area.Height)
		y := max(bounds.Y-top, 0)
		if bottom-y < codeHeaderHeight || bounds.Width <= 0 {
			continue
		}
		name := strconv.Itoa(info.key.start) + "-" + strconv.Itoa(info.key.ordinal)
		ui.Key("md-code-" + name)
		header := ui.Rect{X: originX + bounds.X, Y: w.area.Y + y, Width: bounds.Width, Height: codeHeaderHeight}
		if tools := w.toolsButtonRect; tools.Width > 0 && header.Y < tools.Bottom() && header.Bottom() > tools.Y && tools.X >= header.X {
			header.Width = min(header.Width, max(0, tools.X-4-header.X))
		}
		ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: header}).Background(look.Colors.Editor).Clip().Children(func() {
			w.codeBlockHeader(info, header.Width, false, look)
		})
		if code.ContentWidth > code.Body.Width && code.Body.Width > 0 && bottom-y > codeHeaderHeight+12 {
			ui.Key("md-scroll-" + name)
			ui.Overlay(ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: ui.Rect{
				X: originX + code.Body.X, Y: w.area.Y + bottom - 12, Width: code.Body.Width, Height: 12,
			}}).Children(func() {
				ui.Part("horizontal")
				area := ui.Scroll().Sideways().MinContentWidth(code.ContentWidth).Scrollbars().AlwaysScrollbars().Fill()
				scroll := area.ScrollState()
				opt := w.codeOptions(info.key)
				if scroll.ViewportWidth == 0 {
					scroll.ScrollToX(opt.scrollX)
				} else if scroll.OffsetX != opt.scrollX {
					opt.scrollX = scroll.OffsetX
					w.setCodeOptions(info.key, opt)
				}
			})
		}
	}
}

func (w *previewWindow) declareCodeFullscreen(look windowLook) {
	fs := &w.code.fullscreen
	if !fs.open || fs.view == nil {
		return
	}
	// Toolbar buttons can take focus away from the reader's key handler.
	if ui.Shortcut(0, "escape") {
		w.exitCodeFullscreen()
		return
	}
	view := fs.view
	info := codeBlockInfo{key: fs.key, language: fs.language, text: fs.text}
	ui.Column().Fill().Background(look.Colors.Editor).Clip().Children(func() {
		ui.Row().FillWidth().Height(codeHeaderHeight + 4).Background(look.Colors.Panel).
			PadX(6).Items(ui.Center).Children(func() {
			w.codeBlockHeader(info, w.area.Width, true, look)
		})
		ui.Row().FillWidth().Height(1).Background(look.Colors.Line)
		label := tr(w.lang, "code.fullscreen")
		ui.Part("fullscreen-code")
		reader := ui.Control(label, &fs.input).Fill().AutoFocus()
		hit := reader.N().ID
		// View.Paint registers the focusable text area with this same ID.
		reader.HitWith(hit, label, gfx.HitOptions{Role: gfx.RoleTerminal, SkipFocus: true}).Draw(func(dc *ui.DrawContext) {
			opt := w.codeOptions(info.key)
			view.BindWithoutMinimap(hit, fs.input.Parts())
			view.SetPresentation(editorview.Presentation{HideLineNumbers: !opt.numbers})
			view.SetWrap(!opt.nowrap)
			view.Paint(dc.Canvas, dc.Rect, look.editorLook())
		})
	})
}
