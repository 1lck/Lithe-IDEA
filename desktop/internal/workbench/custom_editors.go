package workbench

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
)

// A plugin can bring an editor of its own for some files (ui.customEditors, plan API-28). A tab of
// such a file has a menu of what it can open in; the text editor stays what it opens in until the
// user chooses another one. Core matches files with editors and keeps the rules of the choices.
//
// The document stays the window's: the custom editor reads and edits it through the plugin
// services, and undo, saving, the unsaved mark and conflicts work as in the text editor. An editor
// that cannot be shown leaves the file in the text editor, and the user's choice as it is.

// customEditorKernel is the Core that matches files with the editors of plugins.
type customEditorKernel interface {
	ResolveCustomEditors(ctx context.Context, path string, editors []core.CustomEditorOffer, choices []core.CustomEditorChoice) (core.CustomEditorResolution, error)
	ChooseCustomEditor(ctx context.Context, path string, editors []core.CustomEditorOffer, choices []core.CustomEditorChoice, editorID string) ([]core.CustomEditorChoice, error)
}

// customEditorState is what an open document keeps of the custom editors.
type customEditorState struct {
	// resolution answers for path, the editors of generation and choices.
	resolution core.CustomEditorResolution
	path       string
	generation uint64
	choices    []core.CustomEditorChoice
	// picked is what the tab was switched to, "" for the text editor; nil follows the choices.
	picked *string
	// refused is the editor that could not open the document, until it is picked again.
	refused  string
	view     *customEditorView
	menuOpen bool
	// A unique token for input lost on replacement, without retaining the view.
	detachedInput *byte
}

// customEditorView is one showing of a custom editor. It lasts until the tab closes or shows the
// document in something else.
type customEditorView struct {
	editor  pluginservice.CustomEditor
	native  *pluginViewState
	process *processViewState
	// focus is the control in the view that had the keyboard in the last paint, zero when none had.
	focus gfx.ID
	input nativeEditorInput
	save  *customEditorSave
}

func (v *customEditorView) close() {
	v.cancelSave()
	if v.input.writes != nil {
		v.input.writes.End()
	}
	if v.native != nil {
		v.native.close()
	}
	if v.process != nil {
		v.process.close()
	}
}

// close ends the showing, if there is one.
func (s *customEditorState) close() {
	if s.view != nil {
		s.view.close()
		s.view = nil
	}
}

// owns reports whether the control focused is in the document's custom editor.
func (s *customEditorState) owns(focused gfx.ID) bool {
	return s.view != nil && !focused.IsZero() && s.view.focus == focused
}

// pick switches the tab to the editor, "" for the text editor.
func (s *customEditorState) pick(editorID string) { s.picked, s.refused = &editorID, "" }

// servesPluginFiles reports whether plugins may work on the files of p.
func (a *App) servesPluginFiles(p *project) bool {
	if p == nil || p.standalone || p.safeMode() || a.plugins == nil || a.plugins.Contexts == nil {
		return false
	}
	workspace, ok := a.plugins.Contexts.ByPath(p.root)
	return ok && workspace.Trusted
}

// pluginFilePath is path as plugin contributions are matched with it: in the workspace, or its
// name alone outside it.
func pluginFilePath(p *project, path string) string {
	if relative, inside := projectRelative(p.root, path); inside {
		return relative
	}
	return filepath.Base(path)
}

// customEditorsOf brings the document's resolution up to date and reports whether there is an
// editor for it besides the text editor.
func (a *App) customEditorsOf(p *project, d *document) bool {
	if d == nil || d.virtual || d.path == "" || len(a.pluginEditors) == 0 || !a.servesPluginFiles(p) {
		return false
	}
	s, choices := &d.custom, a.settings.CustomEditorChoices
	if s.path != d.path || s.generation != a.pluginFilesGeneration || !slices.Equal(s.choices, choices) {
		s.path, s.generation, s.choices, s.refused = d.path, a.pluginFilesGeneration, choices, ""
		s.resolution = core.CustomEditorResolution{}
		if kernel, ok := a.kernel.(customEditorKernel); ok {
			ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
			defer cancel()
			resolution, err := kernel.ResolveCustomEditors(ctx, pluginFilePath(p, d.path), a.customEditorOffers(), choices)
			if err != nil {
				a.backgroundFailed("plugin_custom_editors", err)
			}
			s.resolution = resolution
		}
	}
	return len(s.resolution.Editors) > 0
}

func (a *App) customEditorOffers() []core.CustomEditorOffer {
	offers := make([]core.CustomEditorOffer, len(a.pluginEditors))
	for i := range a.pluginEditors {
		offers[i] = a.pluginEditors[i].CustomEditorOffer
	}
	return offers
}

func (a *App) pluginEditor(id string) *pluginservice.CustomEditor {
	for i := range a.pluginEditors {
		if a.pluginEditors[i].ID == id {
			return &a.pluginEditors[i]
		}
	}
	return nil
}

// customEditorObstacle is why the editor cannot show the document now, empty when it can.
func (a *App) customEditorObstacle(p *project, d *document, editor *pluginservice.CustomEditor) string {
	view := editor.View.ProcessView
	switch {
	case d.large:
		return i18n.Shared(a.language(), "desktop.customEditor.tooLarge")
	case view != nil && p.remote != nil:
		return i18n.Shared(a.language(), "desktop.customEditor.remote")
	case view != nil && view.Protocol != remote.Protocol:
		return i18n.SharedFormat(a.language(), "desktop.processView.version", map[string]string{"title": editor.View.Title})
	}
	return ""
}

// customEditorOf is the editor that shows the document, nil for the text editor.
func (a *App) customEditorOf(p *project, d *document) *pluginservice.CustomEditor {
	if !a.customEditorsOf(p, d) {
		return nil
	}
	s := &d.custom
	id := s.resolution.EditorID
	if s.picked != nil {
		id = *s.picked
	}
	if id == "" || id == s.refused || !slices.ContainsFunc(s.resolution.Editors, func(match core.CustomEditorMatch) bool { return match.ID == id }) {
		return nil
	}
	editor := a.pluginEditor(id)
	if editor == nil || a.customEditorObstacle(p, d, editor) != "" {
		return nil
	}
	return editor
}

// settleCustomEditor ends the document's showing when it is not of editor any more, which may be
// nil, and reports whether editor shows it.
func (a *App) settleCustomEditor(d *document, editor *pluginservice.CustomEditor) bool {
	if v := d.custom.view; v != nil && (editor == nil || !sameToolWindow(&v.editor.View, &editor.View) || v.language() != a.language()) {
		unconfirmed := v.native != nil && (v.nativeInputPending() || v.busy())
		d.custom.close()
		if unconfirmed {
			d.custom.detachedInput = new(byte)
			a.customEditorSaveFailed(d, errEditorConflict)
		}
	}
	return editor != nil
}

func (v *customEditorView) language() i18n.Language {
	if v.process != nil {
		return v.process.language
	}
	return v.native.language
}

// closeStaleCustomEditors ends the showings whose editor is gone or comes from another package now,
// also in the tabs nobody looks at.
func (a *App) closeStaleCustomEditors() {
	if a.project == nil {
		return
	}
	for _, d := range a.project.docs.list {
		if d.custom.view != nil {
			a.settleCustomEditor(d, a.pluginEditor(d.custom.view.editor.ID))
		}
	}
}

// editedDocument is d as a plugin is told of it.
func editedDocument(p *project, d *document) pluginservice.EditedDocument {
	return pluginservice.EditedDocument{DocumentID: documentPublicID(d), Path: pluginservice.RelativePath(p.root, d.path)}
}

// customEditorBody declares the body of group id: the document in a plugin's editor.
func (a *App) customEditorBody(id string, p *project, d *document, editor *pluginservice.CustomEditor) {
	d.group = id
	if d.custom.view == nil {
		d.custom.view = a.newCustomEditorView(p, d, *editor)
	}
	v := d.custom.view
	if a.focus == (focusTarget{doc: d.id}) {
		// A native view takes the keyboard with the user's click, as in every place it is shown.
		a.focus = focusTarget{}
		p.docs.group = id
		if v.process != nil {
			v.process.body.Focus()
		}
	}
	var before int
	ui.Key("custom-editor:" + documentPublicID(d) + ":" + editor.ID)
	ui.Column().Grow(1).MinWidth(0).MinHeight(0).Draw(func(dc *ui.DrawContext) {
		before = len(dc.Canvas.Hits())
	}).DrawOver(func(dc *ui.DrawContext) {
		// Draw and DrawOver bracket the controls of the view alone.
		focused := dc.Canvas.Focused()
		v.focus = gfx.ID{}
		if !focused.IsZero() && slices.ContainsFunc(dc.Canvas.Hits()[before:], func(hit gfx.Hit) bool { return hit.ID == focused }) {
			v.focus, p.docs.group = focused, d.group
		}
		if v.native != nil {
			a.noteNativeEditorInput(v, dc.Canvas, dc.Canvas.Hits()[before:])
		}
	}).Children(func() {
		if v.process != nil {
			a.drawProcessView(v.process)
			return
		}
		a.pluginViewStateBody(v.native, v)
	})
}

func (a *App) newCustomEditorView(p *project, d *document, editor pluginservice.CustomEditor) *customEditorView {
	v := &customEditorView{editor: editor}
	document := editedDocument(p, d)
	current := func() bool { return a.project == p && d.custom.view == v }
	refused := func(reason string) {
		if !current() {
			return
		}
		a.settleCustomEditor(d, nil)
		d.custom.refused = editor.ID
		a.notifyError(i18n.SharedFormat(a.language(), "desktop.customEditor.refused",
			map[string]string{"editor": editor.View.Title, "file": d.name, "reason": reason}))
	}
	if editor.View.ProcessView == nil {
		place := pluginViewPlace{
			document: document.NativeDocument(),
			refused:  func(reason string) { a.post(func(*App) { refused(reason) }) },
		}
		if a.plugins != nil && a.plugins.Backend != nil {
			writes := a.plugins.Backend.BeginEditorSave(editor.View.PluginID, document.DocumentID)
			v.input.writes = writes
			place.editorFailed = writes.Reject
		}
		v.native = a.newPluginView(p, &editor.View, place)
		return v
	}
	v.process = a.newProcessView(p, processViewOpening{
		window: editor.View, key: "process", title: editor.View.Title,
		surface: pluginservice.ProcessViewSurface{CustomEditorID: editor.ID, Document: &document},
		closed: func(*processViewState) {
			if current() {
				d.custom.pick("")
				d.custom.close()
			}
		},
		refused:   func(err error) { refused(pluginview.ProcessReason(err)) },
		autofocus: a.editorFocus == d.id || a.focus == focusTarget{doc: d.id},
	})
	return v
}

// focusedCustomEditor is the document whose custom editor has the keyboard, nil when none has.
func (a *App) focusedCustomEditor(focused gfx.ID) *document {
	if a.project == nil {
		return nil
	}
	for _, d := range a.project.docs.list {
		if d.custom.owns(focused) {
			return d
		}
	}
	return nil
}

// customEditorShortcut runs the chords that stay the window's in a custom editor, since they work
// on the window's document: undo, redo and save. They come before the plugin's own.
func (a *App) customEditorShortcut(event gfx.KeyEvent) bool {
	d := a.focusedCustomEditor(event.Target)
	return d != nil && d.view.DocumentShortcut(event)
}

// chooseCustomEditor has files like d open in the editor from now on, "" for the text editor.
func (a *App) chooseCustomEditor(p *project, d *document, editorID string) {
	kernel, ok := a.kernel.(customEditorKernel)
	if !ok {
		return
	}
	a.performed("editor.openWith.default", surfaceMenu)
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	choices, err := kernel.ChooseCustomEditor(ctx, pluginFilePath(p, d.path), a.customEditorOffers(), a.settings.CustomEditorChoices, editorID)
	if err != nil {
		a.operationFailed("plugin_custom_editor_choose", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		return
	}
	a.settings.CustomEditorChoices = choices
	a.queueSettingsSave()
}

// openWithButton declares the button of a strip that switches its document between the text editor
// and the editors of plugins. shown is the one that shows it, nil for the text editor.
func (a *App) openWithButton(p *project, d *document, shown *pluginservice.CustomEditor) {
	s, language := &d.custom, a.language()
	text := i18n.Shared(language, "desktop.customEditor.text")
	current, name := "", text
	if shown != nil {
		current, name = shown.ID, shown.View.Title
	}
	ui.Part("openWith")
	button, clicked := a.gitToolButton(i18n.SharedFormat(language, "desktop.customEditor.openWith", map[string]string{"editor": name}), icons.PanelsTopLeft, s.menuOpen || shown != nil, false)
	if clicked {
		s.menuOpen = !s.menuOpen
	}
	ui.Menu(button, &s.menuOpen, func(menu *ui.MenuItems) {
		menu.WidthRange(220, 380)
		pick := func(id string) {
			ui.After(func() {
				a.performed("editor.openWith", surfaceMenu)
				s.pick(id)
				a.focusDocument(d.id)
			})
		}
		if menu.Item(text).Checked(current == "").Clicked() {
			pick("")
		}
		pattern := s.resolution.Editors[0].Pattern
		for _, match := range s.resolution.Editors {
			editor := a.pluginEditor(match.ID)
			if editor == nil {
				continue
			}
			if match.ID == current || current == "" && match.ID == s.resolution.EditorID {
				pattern = match.Pattern
			}
			item := menu.Item(editor.View.Title).Checked(match.ID == current)
			if obstacle := a.customEditorObstacle(p, d, editor); obstacle != "" {
				item = item.Disabled(true).Description(obstacle)
			}
			if item.Clicked() {
				pick(match.ID)
			}
		}
		menu.Separator()
		always := i18n.SharedFormat(language, "desktop.customEditor.always", map[string]string{"pattern": pattern, "editor": name})
		isDefault := s.resolution.EditorID == current
		if menu.Item(always).Checked(isDefault).Disabled(isDefault).Clicked() {
			ui.After(func() {
				s.pick(current)
				a.chooseCustomEditor(p, d, current)
			})
		}
	})
}
