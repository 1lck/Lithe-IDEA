package settingswindow

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

func (w *window) editorPresentationCard() {
	lang := w.marketLanguage()

	values := &w.sess.values
	if !w.editorDelayReady {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		resolved, err := core.NewClient().ResolveEditorPreferences(ctx, values.EditorStoredPreferences)
		cancel()
		if err != nil {
			w.editorPrefsError = i18n.Shared(lang, "desktop.editorPrefs.failed")
			w.reportEssentialsFailure("editor_preferences", err)
		} else {
			values.EditorPreferences = resolved
		}
		w.editorDelay.SetText(strconv.FormatUint(values.EditorPreferences.AutoSaveDelayMilliseconds, 10))
		w.loadRainbowPalettes(values.EditorPreferences)
		w.editorDelayReady = true
	}
	current := values.EditorPreferences
	w.card(i18n.Shared(lang, "desktop.editorPrefs.title"), "", func() {
		ui.Part("line-numbers")
		if ui.Switch(&current.LineNumbers, i18n.Shared(lang, "desktop.editorPrefs.lineNumbers")).Changed() {
			w.setEditorPresentation(current)
		}
		ui.Part("whitespace")
		if ui.Switch(&current.Whitespace, i18n.Shared(lang, "desktop.editorPrefs.whitespace")).Changed() {
			w.setEditorPresentation(current)
		}
		ui.Part("indent-guides")
		if ui.Switch(&current.IndentGuides, i18n.Shared(lang, "desktop.editorPrefs.indentGuides")).Changed() {
			w.setEditorPresentation(current)
		}
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Part("inlay-hints")
			if ui.Switch(&current.InlayHints, i18n.Shared(lang, "desktop.editorPrefs.inlayHints")).Changed() {
				w.setEditorPresentation(current)
			}
			ui.Part("inlay-hints-info")
			w.infoButton(i18n.Shared(lang, "desktop.editorPrefs.inlayHintsHelp"))
		})
		// Keep both switches side by side while the card has room and wrap the second onto its
		// own row at narrow widths (such as English at windowMinWidth) without adding extra
		// vertical spacing beyond the card's normal switch rhythm.
		ui.Flow().FillWidth().Items(ui.Center).Gap(20).LineGap(0).Children(func() {
			ui.Part("render-doc-comments-row")
			ui.Row().Items(ui.Center).Gap(6).Children(func() {
				ui.Part("render-doc-comments")
				if ui.Switch(&current.RenderDocComments, i18n.Shared(lang, "desktop.editorPrefs.renderDocComments")).Changed() {
					w.setEditorPresentation(current)
				}
				ui.Part("render-doc-comments-info")
				w.infoButton(i18n.Shared(lang, "desktop.editorPrefs.renderDocCommentsHelp"))
			})
			ui.Part("render-doc-comments-readonly-row")
			ui.Row().Items(ui.Center).Gap(6).Children(func() {
				ui.Part("render-doc-comments-readonly")
				if ui.Switch(&current.RenderDocCommentsInReadOnly, i18n.Shared(lang, "desktop.editorPrefs.renderDocCommentsInReadOnly")).Changed() {
					w.setEditorPresentation(current)
				}
				ui.Part("render-doc-comments-readonly-info")
				w.infoButton(i18n.Shared(lang, "desktop.editorPrefs.renderDocCommentsInReadOnlyHelp"))
			})
		})
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			autoCompletion := !values.DisableAutoCompletion
			ui.Part("auto-completion")
			if ui.Switch(&autoCompletion, i18n.Shared(lang, "desktop.editorPrefs.autoCompletion")).Changed() {
				w.setDisableAutoCompletion(!autoCompletion)
			}
			ui.Part("auto-completion-info")
			w.infoButton(i18n.Shared(lang, "desktop.editorPrefs.autoCompletionHelp"))
		})
		w.settingsRow(i18n.Shared(lang, "desktop.editorPrefs.cursorStyle"), "", func() {
			ui.Part("caret-style")
			if ui.Select(&current.CursorStyle, []string{"line", "block", "underline"}, func(style string) string {
				switch style {
				case "block":
					return i18n.Shared(lang, "desktop.editorPrefs.block")
				case "underline":
					return i18n.Shared(lang, "desktop.editorPrefs.underline")
				default:
					return i18n.Shared(lang, "desktop.editorPrefs.line")
				}
			}).Width(selectWidth).Label(i18n.Shared(lang, "desktop.editorPrefs.cursorStyle")).Changed() {
				w.setEditorPresentation(current)
			}
		})
		ui.Part("cursor-blink")
		if ui.Switch(&current.CursorBlink, i18n.Shared(lang, "desktop.editorPrefs.cursorBlink")).Changed() {
			w.setEditorPresentation(current)
		}
		w.settingsRow(i18n.Shared(lang, "desktop.editorPrefs.saveDelay"), i18n.Shared(lang, "desktop.editorPrefs.saveDelayHelp"), func() {
			ui.Part("autosave-delay")
			ui.TextField(&w.editorDelay, i18n.Shared(lang, "desktop.editorPrefs.saveDelay"), "").Width(105)
			if ui.Button(w.text.Settings.OK).Outline().Small().Clicked() {
				n, err := strconv.ParseUint(w.editorDelay.Text(), 10, 64)
				if err != nil {
					w.editorPrefsError = i18n.Shared(lang, "desktop.editorPrefs.saveDelayHelp")
					w.reportEssentialsFailure("editor_preferences", errors.New("invalid_autosave_delay"))
				} else {
					current.AutoSaveDelayMilliseconds = n
					w.setEditorPresentation(current)
				}
			}
		})
		if w.editorPrefsError != "" {
			ui.Wrap(w.editorPrefsError).Color(w.pal.danger).FontSize(12)
		}
	})
}

func (w *window) setDisableAutoCompletion(value bool) {
	if w.sess.finished.Load() || w.sess.values.DisableAutoCompletion == value {
		return
	}
	w.sess.values.DisableAutoCompletion = value
	if set := w.ctrl.opts.SetDisableAutoCompletion; set != nil {
		set(value)
	}
}

func (w *window) setEditorPresentation(value core.EditorPreferences) {
	stored := w.sess.values.EditorStoredPreferences
	stored.LineNumbers = &value.LineNumbers
	stored.Whitespace = &value.Whitespace
	stored.InlayHints = &value.InlayHints
	stored.CursorStyle = value.CursorStyle
	stored.CursorBlink = &value.CursorBlink
	stored.AutoSaveDelayMilliseconds = &value.AutoSaveDelayMilliseconds
	if value.RainbowBrackets != w.sess.values.EditorPreferences.RainbowBrackets {
		stored.RainbowBrackets = &value.RainbowBrackets
	}
	if value.RainbowVariables != w.sess.values.EditorPreferences.RainbowVariables {
		stored.RainbowVariables = &value.RainbowVariables
	}
	if value.IndentGuides != w.sess.values.EditorPreferences.IndentGuides {
		stored.IndentGuides = &value.IndentGuides
	}
	if value.RainbowIndentGuides != w.sess.values.EditorPreferences.RainbowIndentGuides {
		stored.RainbowIndentGuides = &value.RainbowIndentGuides
	}
	if value.RenderDocComments != w.sess.values.EditorPreferences.RenderDocComments {
		stored.RenderDocComments = &value.RenderDocComments
	}
	if value.RenderDocCommentsInReadOnly != w.sess.values.EditorPreferences.RenderDocCommentsInReadOnly {
		stored.RenderDocCommentsInReadOnly = &value.RenderDocCommentsInReadOnly
	}
	if value.FoldImportsByDefault != w.sess.values.EditorPreferences.FoldImportsByDefault {
		stored.FoldImportsByDefault = &value.FoldImportsByDefault
	}
	if value.FoldMethodsByDefault != w.sess.values.EditorPreferences.FoldMethodsByDefault {
		stored.FoldMethodsByDefault = &value.FoldMethodsByDefault
	}
	if value.FoldNestedTypesByDefault != w.sess.values.EditorPreferences.FoldNestedTypesByDefault {
		stored.FoldNestedTypesByDefault = &value.FoldNestedTypesByDefault
	}
	if value.FoldTypesInFunctionsByDefault != w.sess.values.EditorPreferences.FoldTypesInFunctionsByDefault {
		stored.FoldTypesInFunctionsByDefault = &value.FoldTypesInFunctionsByDefault
	}
	if resolved, ok := w.resolveEditorPresentation(stored); ok {
		stored.AutoSaveDelayMilliseconds = &resolved.AutoSaveDelayMilliseconds
		w.publishEditorPresentation(stored, resolved)
	}
}

// setEditorFolding stores only the default-folding choices the user changed, so the other
// editor preferences keep inheriting Core's defaults.
func (w *window) setEditorFolding(value core.EditorPreferences) {
	stored := w.sess.values.EditorStoredPreferences
	previous := w.sess.values.EditorPreferences
	if value.FoldImportsByDefault != previous.FoldImportsByDefault {
		stored.FoldImportsByDefault = &value.FoldImportsByDefault
	}
	if value.FoldMethodsByDefault != previous.FoldMethodsByDefault {
		stored.FoldMethodsByDefault = &value.FoldMethodsByDefault
	}
	if value.FoldNestedTypesByDefault != previous.FoldNestedTypesByDefault {
		stored.FoldNestedTypesByDefault = &value.FoldNestedTypesByDefault
	}
	if value.FoldTypesInFunctionsByDefault != previous.FoldTypesInFunctionsByDefault {
		stored.FoldTypesInFunctionsByDefault = &value.FoldTypesInFunctionsByDefault
	}
	if resolved, ok := w.resolveEditorPresentation(stored); ok {
		w.publishEditorPresentation(stored, resolved)
	}
}

func (w *window) resolveEditorPresentation(stored core.EditorStoredPreferences) (core.EditorPreferences, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resolved, err := core.NewClient().ResolveEditorPreferences(ctx, stored)
	if err != nil {
		w.editorPrefsError = i18n.Shared(w.marketLanguage(), "desktop.editorPrefs.failed")
		w.reportEssentialsFailure("editor_preferences", err)
	}
	return resolved, err == nil
}

func (w *window) publishEditorPresentation(stored core.EditorStoredPreferences, resolved core.EditorPreferences) {
	w.sess.values.EditorStoredPreferences, w.sess.values.EditorPreferences = stored, resolved
	w.editorDelay.SetText(strconv.FormatUint(resolved.AutoSaveDelayMilliseconds, 10))
	w.editorPrefsError = ""
	if set := w.ctrl.opts.SetEditorPreferences; set != nil {
		set(stored, resolved)
	}
}

func (w *window) resetEditorPresentation() {
	stored := core.EditorStoredPreferences{SyntaxColors: w.sess.values.EditorStoredPreferences.SyntaxColors}
	if value, ok := w.resolveEditorPresentation(stored); ok {
		w.publishEditorPresentation(stored, value)
		w.loadRainbowPalettes(value)
	}
}
