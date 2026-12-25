package ui

import (
	"errors"
	"os"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"alma-herdr/core"
)

// composerInput makes the message box behave like a chat: Enter sends and
// Shift+Enter breaks the line, and files or a screenshot can be pasted. It wraps
// the page's text input, whose multi-line fields take every Enter as a new line.
func (a *App) composerInput(page app.TextInputProvider) app.TextInputProvider {
	return func(field app.TextInputContext) *app.TextInput {
		in := page(field)
		// The composer is the only multi-line field.
		if in == nil || in.Editor == nil || !field.Multiline || a.viewMode != ViewChat {
			return in
		}
		sess, ok := a.activeSession()
		if !ok {
			return in
		}
		ps, editor, chat := a.pane(sess.ID), in.Editor, *in
		chat.Editor = nil
		chat.State = app.TextStateOf(editor)
		_, compItems := a.completionItems(sess, ps)
		chat.NavigationKeys = len(compItems) > 0 || (sess.PendingPrompt != nil && editor.String() == "")
		chat.Paste = func(text string) bool { return a.pasteFiles(ps, text) }
		chat.OnEvent = func(ev app.TextEvent) (app.TextState, error) {
			// While an input method composes, Enter picks its candidate.
			if ev.Kind == app.TextCommandEvent && ev.Command == app.TextInsertNewline && !editor.CompositionActive() {
				text := editor.String()
				ps.draft = text
				if trig, items := a.completionItems(sess, ps); len(items) > 0 {
					next := applyCompletion(text, trig, items[ps.compIndex])
					ps.draft = next
					ps.compDismissed = ""
					ps.compIndex = 0
					app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}.Apply(editor)
					app.TextEvent{Kind: app.TextInsert, Text: next}.Apply(editor)
					state := app.TextStateOf(editor)
					state.Redraw = true
					return state, nil
				}
				a.composerEnter(sess.ID, ps, text)
				if text != "" && ps.draft == "" {
					app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}.Apply(editor)
					editor.Backspace()
					editor.ClearHistory()
				}
				state := app.TextStateOf(editor)
				state.Redraw = true
				return state, nil
			}
			ev.Apply(editor)
			ps.draft = editor.String()
			return app.TextStateOf(editor), nil
		}
		return &chat
	}
}

// composerEnter sends the draft. With nothing to send it answers the dialog
// only after explicit navigation, except for the visible Codex folder picker.
func (a *App) composerEnter(sessionID string, ps *paneState, text string) {
	if strings.TrimSpace(text) != "" || len(ps.attachedFiles) > 0 {
		ps.draft = text
		a.sendComposerText(sessionID, ps, text)
		return
	}
	if sess, ok := a.backend.Session(sessionID); ok && sess.PendingPrompt != nil &&
		ps.prompt.promptSig == promptSignature(sess.PendingPrompt) && (ps.prompt.moved || folderChoice(sess.PendingPrompt)) {
		a.handlePromptKey(sess, ps, gfx.KeyEvent{Key: gfx.KeyEnter})
	}
}

// pasteFiles attaches the files or the picture on the clipboard, and leaves text
// to the field. A file manager puts the files' names there as text too.
func (a *App) pasteFiles(ps *paneState, text string) bool {
	if files, err := app.ClipboardFiles(); err == nil && len(files) > 0 {
		ps.attachedFiles = append(ps.attachedFiles, files...)
		return true
	}
	if text != "" {
		return false
	}
	png, err := app.ClipboardImagePNG()
	if err != nil {
		return errors.Is(err, app.ErrNoImage) || !a.report(err)
	}
	path, err := saveImage(png)
	if a.report(err) {
		ps.attachedFiles = append(ps.attachedFiles, path)
	}
	return true
}

// saveImage keeps a pasted picture where the CLI can read it. It stays there:
// the conversation refers to it.
func saveImage(png []byte) (string, error) {
	f, err := os.CreateTemp("", "herdr-paste-*.png")
	if err != nil {
		return "", err
	}
	_, err = f.Write(png)
	return f.Name(), errors.Join(err, f.Close())
}

// canSend reports whether the composer has something the session can take.
func canSend(sess core.Session, ps *paneState) bool {
	return !sess.External && (strings.TrimSpace(ps.draft) != "" || len(ps.attachedFiles) > 0)
}
