package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

func (w *window) markdownEditingCard() {
	lang := w.marketLanguage()
	values := &w.sess.values
	floating, top := !values.HideMarkdownFloatingBar, values.MarkdownToolbar
	focus, typewriter := values.MarkdownFocusMode, values.MarkdownTypewriterMode
	w.card(i18n.Shared(lang, "settings.editor.markdownEditing"), i18n.Shared(lang, "settings.editor.markdownEditingHelp"), func() {
		ui.Part("markdown-floating")
		changed := ui.Switch(&floating, i18n.Shared(lang, "settings.editor.markdownFloatingBar")).Changed()
		ui.Part("markdown-toolbar")
		if (ui.Switch(&top, i18n.Shared(lang, "settings.editor.markdownToolbar")).Changed() || changed) && !w.sess.finished.Load() {
			values.HideMarkdownFloatingBar, values.MarkdownToolbar = !floating, top
			if set := w.ctrl.opts.SetMarkdownBars; set != nil {
				set(!floating, top)
			}
		}
		ui.Part("markdown-focus-row")
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(6).Children(func() {
			ui.Part("markdown-focus")
			if ui.Switch(&focus, i18n.Shared(lang, "settings.editor.markdownFocusMode")).Changed() && !w.sess.finished.Load() {
				if values.MarkdownFocusMode != focus {
					values.MarkdownFocusMode = focus
					if set := w.ctrl.opts.SetMarkdownWritingModes; set != nil {
						set(focus, values.MarkdownTypewriterMode)
					}
				}
			}
			ui.Part("markdown-focus-info")
			w.infoButton(i18n.Shared(lang, "settings.editor.markdownFocusModeHelp"))
		})
		ui.Part("markdown-typewriter-row")
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(6).Children(func() {
			ui.Part("markdown-typewriter")
			if ui.Switch(&typewriter, i18n.Shared(lang, "settings.editor.markdownTypewriterMode")).Changed() && !w.sess.finished.Load() {
				if values.MarkdownTypewriterMode != typewriter {
					values.MarkdownTypewriterMode = typewriter
					if set := w.ctrl.opts.SetMarkdownWritingModes; set != nil {
						set(values.MarkdownFocusMode, typewriter)
					}
				}
			}
			ui.Part("markdown-typewriter-info")
			w.infoButton(i18n.Shared(lang, "settings.editor.markdownTypewriterModeHelp"))
		})
	})
}

// markdownPreviewCard declares the Markdown preview switches of the General page: native
// rendering replaces the web page of Core's HTML, and the network image switch controls whether
// external http and https images are fetched over the network. Each switch hands its change to
// the settings owner at once.
func (w *window) markdownPreviewCard() {
	language := w.marketLanguage()
	native := w.sess.values.MarkdownNativePreview
	headingNumbers := w.sess.values.MarkdownHeadingNumbers
	loadRemote := !w.sess.values.DisableMarkdownRemoteImages
	w.card(i18n.Shared(language, "settings.editor.markdownPreview"), i18n.Shared(language, "settings.editor.markdownPreviewDescription"), func() {
		ui.Part("markdown-native-preview-row")
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(6).Children(func() {
			ui.Part("markdown-native-preview")
			if ui.Switch(&native, i18n.Shared(language, "settings.editor.markdownNativePreview")).Changed() {
				if !w.sess.finished.Load() && w.sess.values.MarkdownNativePreview != native {
					w.sess.values.MarkdownNativePreview = native
					if w.ctrl.opts.SetMarkdownNativePreview != nil {
						w.ctrl.opts.SetMarkdownNativePreview(native)
					}
				}
			}
			ui.Part("markdown-native-preview-info")
			w.infoButton(i18n.Shared(language, "settings.editor.markdownNativePreviewHelp"))
		})
		ui.Part("markdown-heading-numbers-row")
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(6).Children(func() {
			ui.Part("markdown-heading-numbers")
			if ui.Switch(&headingNumbers, i18n.Shared(language, "settings.editor.markdownHeadingNumbers")).Changed() {
				if !w.sess.finished.Load() && w.sess.values.MarkdownHeadingNumbers != headingNumbers {
					w.sess.values.MarkdownHeadingNumbers = headingNumbers
					if w.ctrl.opts.SetMarkdownHeadingNumbers != nil {
						w.ctrl.opts.SetMarkdownHeadingNumbers(headingNumbers)
					}
				}
			}
			ui.Part("markdown-heading-numbers-info")
			w.infoButton(i18n.Shared(language, "settings.editor.markdownHeadingNumbersHelp"))
		})
		ui.Part("markdown-remote-images-row")
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(6).Children(func() {
			ui.Part("markdown-remote-images")
			if ui.Switch(&loadRemote, i18n.Shared(language, "settings.editor.markdownLoadRemoteImages")).Changed() {
				disabled := !loadRemote
				if !w.sess.finished.Load() && w.sess.values.DisableMarkdownRemoteImages != disabled {
					w.sess.values.DisableMarkdownRemoteImages = disabled
					if w.ctrl.opts.SetDisableMarkdownRemoteImages != nil {
						w.ctrl.opts.SetDisableMarkdownRemoteImages(disabled)
					}
				}
			}
			ui.Part("markdown-remote-images-info")
			w.infoButton(i18n.Shared(language, "settings.editor.markdownLoadRemoteImagesHelp"))
		})
	})
}
