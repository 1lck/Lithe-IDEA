package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// markdownPreviewCard declares the Markdown rendering switch of the General page: off draws
// Markdown files in the web page of Core's HTML, which shows raw HTML, inline SVG, math and
// diagrams; on draws them natively. The switch hands its change to the settings owner at once.
func (w *window) markdownPreviewCard() {
	language := w.marketLanguage()
	native := w.sess.values.MarkdownNativePreview
	w.card(i18n.Shared(language, "settings.editor.markdownPreview"), i18n.Shared(language, "settings.editor.markdownPreviewDescription"), func() {
		ui.Part("markdown-native-preview-row")
		ui.Row().Items(ui.Center).Gap(6).Children(func() {
			ui.Part("markdown-native-preview")
			if ui.Switch(&native, i18n.Shared(language, "settings.editor.markdownNativePreview")).Changed() {
				if w.sess.finished.Load() || w.sess.values.MarkdownNativePreview == native {
					return
				}
				w.sess.values.MarkdownNativePreview = native
				if w.ctrl.opts.SetMarkdownNativePreview != nil {
					w.ctrl.opts.SetMarkdownNativePreview(native)
				}
			}
			ui.Part("markdown-native-preview-info")
			w.infoButton(i18n.Shared(language, "settings.editor.markdownNativePreviewHelp"))
		})
	})
}
