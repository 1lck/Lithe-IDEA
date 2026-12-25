package ui

import (
	"context"
	"errors"
	"os"
	"regexp"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"alma-herdr/core"
	"alma-herdr/i18n"
)

// interruptKeys stop the agent and send, as they are written on the keyboard.
var interruptKeys = func() string {
	if goruntime.GOOS == "darwin" {
		return "⌘↩"
	}
	return "Ctrl+Enter"
}()

// interruptPause is what a CLI needs after a stop before it takes a message.
const interruptPause = 300 * time.Millisecond

// composerInput makes the message box behave like a chat: Enter sends and
// Shift+Enter breaks the line, and files or a screenshot can be pasted. It wraps
// the page's text input, whose multi-line fields take every Enter as a new line.
func (a *App) composerInput(page app.TextInputProvider) app.TextInputProvider {
	return func(field app.TextInputContext) *app.TextInput {
		in := page(field)
		if in == nil || in.Editor == nil || !a.OwnsComposer(field.ID) || a.viewMode != ViewChat {
			return in
		}
		sess, ok := a.activeSession()
		if !ok {
			return in
		}
		ps, editor, chat := a.pane(sess.ID), in.Editor, *in
		ps.editor = editor
		chat.Editor = nil
		chat.State = app.TextStateOf(editor)
		chat.Paste = func(text string) bool { return a.pasteFiles(ps, text) }
		chat.OnEvent = func(ev app.TextEvent) (app.TextState, error) {
			// While an input method composes, Enter picks its candidate.
			if ev.Kind == app.TextCommandEvent && !editor.CompositionActive() {
				done := false
				switch ev.Command {
				case app.TextInsertNewline:
					a.composerEnter(sess.ID, ps, editor)
					done = true
				case app.TextInsertLineBreak:
					sel := editor.Selection()
					var next string
					var caret int
					if next, caret, done = continueList(editor.String(), sel.Start, sel.End); done {
						setText(editor, next, caret)
						ps.draft = next
					}
				}
				if done {
					state := app.TextStateOf(editor)
					state.Redraw = true
					return state, nil
				}
			}
			ev.Apply(editor)
			ps.draft = editor.String()
			return app.TextStateOf(editor), nil
		}
		return &chat
	}
}

// setText replaces what is in the field in one step of its undo history.
func setText(editor *text.Editor, value string, caret int) {
	app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}.Apply(editor)
	if value == "" {
		editor.DeleteBackward()
	} else {
		editor.Insert(value)
	}
	editor.SetSelection(text.Range{Start: caret, End: caret})
}

// composerEnter takes the highlighted completion or sends the draft. With nothing
// to send it answers the dialog, but only after explicit navigation or in the
// visible Codex folder picker.
func (a *App) composerEnter(sessionID string, ps *paneState, editor *text.Editor) {
	sess, ok := a.backend.Session(sessionID)
	if !ok {
		return
	}
	ps.draft = editor.String()
	c, completing := a.completion(sess, ps)
	switch {
	case completing:
		ps.complete(c, ps.comp.at)
	case canSend(sess, ps):
		a.submit(sess, ps, false)
	case sess.PendingPrompt != nil && ps.prompt.promptSig == promptSignature(sess.PendingPrompt) &&
		(ps.prompt.moved || folderChoice(sess.PendingPrompt)):
		a.handlePromptKey(sess, ps, gfx.KeyEvent{Key: gfx.KeyEnter})
	}
	if ps.draft != editor.String() {
		setText(editor, ps.draft, utf8.RuneCountInString(ps.draft))
		if ps.draft == "" {
			editor.ClearHistory() // a message sent does not come back by undo
		}
	}
}

// composerKey takes the keys of the message box that are not typing: those of
// the completion panel, of the messages sent before, and the interrupting Enter.
func (a *App) composerKey(sess core.Session, ps *paneState, ev gfx.KeyEvent) gfx.EventResult {
	taken := gfx.EventResult{Handled: true, Repaint: true}
	if ps.editor != nil && ps.editor.CompositionActive() {
		return gfx.EventResult{}
	}
	if ev.Key == gfx.KeyEnter && (ev.Modifiers == gfx.ModifierMeta || ev.Modifiers == gfx.ModifierControl) {
		if canSend(sess, ps) && !ev.Repeat {
			a.submit(sess, ps, true)
		}
		return taken
	}
	if res := a.handleCompletionKey(sess, ps, ev); res.Handled {
		return res
	}
	if ps.draft == "" && sess.PendingPrompt != nil {
		if ev.Key == gfx.KeyEnter {
			return gfx.EventResult{} // see composerEnter
		}
		return a.handlePromptKey(sess, ps, ev)
	}
	by := map[gfx.Key]int{gfx.KeyUp: -1, gfx.KeyDown: 1}[ev.Key]
	if by == 0 || ev.Modifiers != 0 {
		return gfx.EventResult{}
	}
	caret := utf8.RuneCountInString(ps.draft)
	if ps.editor != nil {
		caret = ps.editor.Caret()
	}
	next, ok := ps.nav.step(a.sentBefore(sess, ps), ps.draft, caret, by)
	if !ok {
		return gfx.EventResult{}
	}
	ps.draft = next
	ps.comp.closed = next // a command brought back does not open its panel
	if ps.editor != nil {
		setText(ps.editor, next, utf8.RuneCountInString(next))
	}
	return taken
}

// sentBefore is the messages sent in this conversation, the oldest first.
func (a *App) sentBefore(sess core.Session, ps *paneState) []string {
	key := prefsKey(sess)
	if key == "" {
		return ps.sent
	}
	for _, text := range ps.sent { // written before the CLI said its ID
		a.prefs.addHistory(key, text)
	}
	ps.sent = nil
	return a.prefs.history(key)
}

// canSend reports whether the composer has something the session can take.
func canSend(sess core.Session, ps *paneState) bool {
	return !sess.External && (strings.TrimSpace(ps.draft) != "" || len(ps.attachedFiles) > 0)
}

// submit sends the draft with its files. interrupt stops the turn first.
func (a *App) submit(sess core.Session, ps *paneState, interrupt bool) {
	if !canSend(sess, ps) {
		return
	}
	draft, files := ps.draft, ps.attachedFiles
	clear := func() {
		ps.sent = append(ps.sent, draft)
		a.sentBefore(sess, ps)
		ps.draft, ps.attachedFiles, ps.nav = "", nil, historyNav{}
	}
	msg := joinMessage(files, draft)
	if !interrupt || !sess.Attached || sess.Status != core.StatusWorking {
		if a.send(sess, ps, msg) {
			clear()
		}
		return
	}
	if a.blocked(sess, ps) {
		return
	}
	clear()
	ps.stopAt = time.Now()
	a.background(func(ctx context.Context) error {
		if err := a.backend.StopTurn(ctx, sess.ID); err != nil {
			return err
		}
		time.Sleep(interruptPause)
		return a.backend.SendMessage(ctx, sess.ID, msg)
	}, func(err error) {
		ps.stopAt = time.Time{}
		if err == nil {
			ps.scrollToEnd = true
			return
		}
		// Back into the box, before what was typed since.
		if later := ps.draft; strings.TrimSpace(later) != "" {
			draft += "\n\n" + later
		}
		ps.draft, ps.attachedFiles = draft, append(files, ps.attachedFiles...)
		ps.fail(err.Error())
	})
}

// send gives the CLI a message, and tells whether it was taken.
func (a *App) send(sess core.Session, ps *paneState, msg string) bool {
	if a.blocked(sess, ps) {
		return false
	}
	if err := a.backend.SendMessage(context.Background(), sess.ID, msg); err != nil {
		ps.fail(err.Error())
		return false
	}
	ps.failure = ""
	ps.scrollToEnd, ps.settleFrames = true, 3
	return true
}

// blocked reports, and says, that the CLI waits for an answer and takes no
// message before it.
func (a *App) blocked(sess core.Session, ps *paneState) bool {
	if sess.PendingPrompt == nil {
		return false
	}
	ps.fail(i18n.T("herdr.composer.blocked", "{{name}} is waiting for you to confirm an action. Answer it above first.", "name", sess.Agent.DisplayName()))
	ps.failedOn = promptSignature(sess.PendingPrompt)
	return true
}

// fail says over the box why the draft is still in it.
func (ps *paneState) fail(msg string) {
	first, n := utf8.DecodeRuneInString(msg)
	ps.failure, ps.failedOn = strings.ToUpper(string(first))+msg[n:], ""
}

// joinMessage puts the files before the text, as their paths: the CLIs read files
// by path. Quotes keep a path with a space in it one.
func joinMessage(files []string, text string) string {
	var parts []string
	for _, path := range files {
		if strings.Contains(path, " ") {
			path = `"` + path + `"`
		}
		parts = append(parts, path)
	}
	if text = strings.TrimSpace(text); text != "" {
		parts = append(parts, text)
	}
	return strings.Join(parts, " ")
}

func (a *App) attachFiles(ps *paneState) {
	title := i18n.T("herdr.composer.attach", "Attach files")
	err := desktop.OpenFiles(desktop.OpenFileOptions{Title: title, AllowMultiple: true}, func(files []gfx.FileDropFile, err error) {
		if errors.Is(err, desktop.ErrOpenCanceled) || !a.report(err) {
			return
		}
		for _, f := range files {
			if path := ui.FilePath(f); path != "" {
				ps.attachedFiles = append(ps.attachedFiles, path)
			}
		}
	})
	a.report(err)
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

var (
	taskLine    = regexp.MustCompile(`^([ \t]*[-*+][ \t]+)\[[ xX]\][ \t]+(.*)$`)
	orderedLine = regexp.MustCompile(`^([ \t]*)(\d+)([.)])[ \t]+(.*)$`)
	bulletLine  = regexp.MustCompile(`^([ \t]*[-*+][ \t]+)(.*)$`)
)

// continueList breaks the line inside an item of a Markdown list and starts the
// next one, or ends the list on an item with nothing in it. start and end are the
// selection in runes; ok is false outside a list.
func continueList(value string, start, end int) (next string, caret int, ok bool) {
	runes := []rune(value)
	if start < 0 || end < start || end > len(runes) {
		return "", 0, false
	}
	from, to := start, end
	for from > 0 && runes[from-1] != '\n' {
		from--
	}
	for to < len(runes) && runes[to] != '\n' {
		to++
	}
	before := string(runes[from:start])
	var marker, body string
	if m := taskLine.FindStringSubmatch(before); m != nil {
		marker, body = strings.TrimRight(m[1], " \t")+" [ ] ", m[2]
	} else if m := orderedLine.FindStringSubmatch(before); m != nil {
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return "", 0, false
		}
		marker, body = m[1]+strconv.Itoa(n+1)+m[3]+" ", m[4]
	} else if m := bulletLine.FindStringSubmatch(before); m != nil {
		marker, body = strings.TrimRight(m[1], " \t")+" ", m[2]
	} else {
		return "", 0, false
	}
	if start == end && strings.TrimSpace(body+string(runes[end:to])) == "" {
		return string(runes[:from]) + string(runes[to:]), from, true
	}
	insert := "\n" + marker
	return string(runes[:start]) + insert + string(runes[end:]), start + utf8.RuneCountInString(insert), true
}
