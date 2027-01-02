package workbench

import "github.com/1lck/Lithe-IDEA/desktop/internal/editorview"

// editorPresentation keeps full-source document views and editable previews on the same settings.
func (a *App) editorPresentation() editorview.Presentation {
	prefs := a.editorPreferences
	presentation := editorview.Presentation{
		HideLineNumbers: !prefs.LineNumbers, ShowWhitespace: prefs.Whitespace,
		CursorStyle: prefs.CursorStyle, DisableCursorBlink: !prefs.CursorBlink,
		IndentGuides: prefs.IndentGuides,
	}
	if prefs.RainbowIndentGuidesEffective {
		presentation.IndentGuideColors = prefs.RainbowLightColors
		if a.colors.Dark {
			presentation.IndentGuideColors = prefs.RainbowDarkColors
		}
	}
	return presentation
}

// documentEditorPresentation adds Markdown-only writing modes to editable
// Markdown source views without affecting code files, diffs, or read-only previews.
func (a *App) documentEditorPresentation(d *document) editorview.Presentation {
	presentation := a.editorPresentation()
	if d != nil && !d.virtual && isMarkdownDocument(d) && d.pageMode != pageOnly {
		presentation.FocusMode = a.settings.MarkdownFocusMode
		presentation.TypewriterMode = a.settings.MarkdownTypewriterMode
	}
	return presentation
}
