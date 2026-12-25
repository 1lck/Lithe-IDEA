package workbench

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

var _ pluginservice.WorkflowHost = pluginWorkbench{}

type pluginOutput struct {
	id, name string
	buffer   outputBuffer
	view     textview.View
	// scrollToEnd keeps the console at its last line while lines arrive, as a run's console does.
	scrollToEnd bool
	find        outputFind
}

// clear empties the channel's console, dropping the line still being written too.
func (o *pluginOutput) clear() {
	o.buffer.clear()
	o.buffer.open, o.buffer.openCells = styledLine{}, 0
	o.view = textview.View{}
	o.find.invalidate()
}

// Only the window thread owns these presentation resources. The service owns
// their session/context leases and sends removal before a backend is forgotten.
type pluginWorkflowUI struct {
	// outputs are the plugins' output channels, which the Run window's Output tab shows
	// (runOutputTab), selected the channel shown there, and shown that the Run window shows the
	// channels in place of an execution. hidden is that the tab's × put the tab away until a
	// plugin creates or shows a channel again.
	outputs  []*pluginOutput
	selected string
	shown    bool
	hidden   bool
	progress []pluginservice.ProgressUpdate
	status   []pluginservice.StatusUpdate
	menu     bool
}

// removeOutput forgets the output channel id. With the last channel gone, the Run window's
// Output tab goes too, so the next channel does not take the body back from an execution.
func (w *pluginWorkflowUI) removeOutput(id string) {
	for _, item := range w.outputs {
		if item.id == id {
			item.find.dispose()
		}
	}
	w.outputs = slices.DeleteFunc(w.outputs, func(item *pluginOutput) bool { return item.id == id })
	if w.selected == id {
		w.selected = ""
	}
	if len(w.outputs) == 0 {
		w.shown, w.hidden = false, false
	}
}

// outputTab reports whether the Run window has its Output tab: while a channel exists and the
// tab's × has not put it away.
func (w *pluginWorkflowUI) outputTab() bool {
	return len(w.outputs) > 0 && !w.hidden
}

type quickInputProjection struct {
	Indices []int
	Valid   bool
}

type quickInputState struct {
	request pluginservice.QuickInput
	value   string
	indices []int
	list    ui.ListState
	picked  map[string]bool
	filter  *ui.EffectState[quickInputProjection, string]
	invalid bool
	ready   bool
	result  *pluginservice.QuickResult
}

func (w pluginWorkbench) QuickInput(ctx context.Context, root string, request pluginservice.QuickInput) (*pluginservice.QuickResult, error) {
	state := &quickInputState{request: request, value: request.Value, picked: map[string]bool{}}
	for index, item := range request.Items {
		state.indices = append(state.indices, index)
		state.picked[item.ID] = item.Picked
	}
	state.list.Key = func(index int) int { return state.indices[index] + 1 }
	state.list.Label = func(index int) string { return request.Items[state.indices[index]].Label }
	state.filter = ui.NewEffectKeyed(func(effect context.Context, query string) (quickInputProjection, error) {
		bounded, cancel := context.WithTimeout(effect, kernelCallTimeout)
		defer cancel()
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		valid, err := request.Validate(bounded, query)
		result := quickInputProjection{Valid: valid}
		if err == nil && valid && request.Pick {
			result.Indices, err = request.Filter(bounded, query)
		}
		return result, err
	})
	prompt, err := onWindow(w.app, ctx, func(a *App) (*pluginPrompt, error) {
		if _, err := a.projectAt(root); err != nil {
			return nil, err
		}
		language := a.language()
		title := request.Title
		if title == "" {
			title = i18n.SharedFormat(language, "desktop.pluginHost.messageFrom", map[string]string{"plugin": request.PluginID})
		}
		return &pluginPrompt{title: title, quick: state, actions: []string{i18n.Shared(language, "desktop.files.cancel"), i18n.Shared(language, "desktop.pluginHost.messageOK")}}, nil
	})
	if err != nil {
		return nil, err
	}
	choice, err := w.app.askUser(ctx, prompt)
	if err != nil || choice == nil || *choice != 1 {
		return nil, err
	}
	return state.result, nil
}

// quickInputBody uses the framework's secure field and virtualized native list.
// Filtering is a cancellable Core effect; a late result cannot replace a new query.
func (a *App) quickInputBody(s *quickInputState) bool {
	request := s.request
	if request.Prompt != "" {
		ui.Wrap(request.Prompt).Shrink(0)
	}
	ui.Part("input")
	field := ui.TextField(&s.value, request.Title, request.Placeholder).FillWidth().AutoFocus()
	if request.Password {
		field = field.Secure()
	}
	submitted := field.Submitted()
	ui.Effect(s.filter, s.value)
	if result, err, ok := s.filter.Take(); ok {
		if err != nil {
			a.operationFailed("plugin_quick_pick_filter", err)
			s.ready = false
			s.invalid = false
		} else {
			previous := ""
			if at := s.list.Selected(); at >= 0 && at < len(s.indices) {
				previous = request.Items[s.indices[at]].ID
			}
			s.indices = result.Indices
			s.ready = result.Valid
			s.invalid = !result.Valid
			selected := -1
			for row, index := range s.indices {
				if request.Items[index].ID == previous || previous == "" && request.Items[index].Picked {
					selected = row
					break
				}
			}
			if selected < 0 && len(s.indices) > 0 {
				selected = 0
			}
			s.list.Select(selected)
		}
	}
	if field.Changed() {
		s.ready = false
		s.invalid = false
	}
	if s.invalid {
		ui.Text(i18n.Shared(a.language(), "desktop.pluginHost.inputLimit")).Color(a.colors.Subtle)
	}
	if !request.Pick {
		return submitted && s.ready
	}
	ui.Part("items")
	ui.List(&s.list, len(s.indices), func(row ui.ListRow) {
		item := request.Items[s.indices[row.Index]]
		row.Element.Items(ui.Center).Gap(8).Height(48).Children(func() {
			if request.CanPickMany {
				picked := s.picked[item.ID]
				ui.Part("picked")
				if ui.Checkbox(&picked, item.Label).Changed() {
					s.picked[item.ID] = picked
				}
			} else {
				ui.Text(item.Label).Grow(1).Ellipsis()
			}
			ui.Column().Grow(1).Children(func() {
				if item.Description != "" {
					ui.Text(item.Description).Color(a.colors.Subtle).Ellipsis()
				}
				if item.Detail != "" {
					ui.Text(item.Detail).Color(a.colors.Subtle).Ellipsis()
				}
			})
		})
	}).Scrollbars().Grow(1).FillWidth()
	if _, ok := s.list.Submitted(); ok {
		submitted = true
	}
	return submitted && s.ready
}

func (s *quickInputState) accept() {
	result := &pluginservice.QuickResult{Value: s.value, IDs: []string{}}
	if s.request.Pick {
		if s.request.CanPickMany {
			for _, item := range s.request.Items {
				if s.picked[item.ID] {
					result.IDs = append(result.IDs, item.ID)
				}
			}
		} else if row := s.list.Selected(); row >= 0 && row < len(s.indices) {
			result.IDs = append(result.IDs, s.request.Items[s.indices[row]].ID)
		}
	}
	s.result = result
	s.clear()
}

// clear removes input and cancels work even when a queued prompt is dismissed.
func (s *quickInputState) clear() {
	s.value = ""
	s.request.Value = ""
}

func (w pluginWorkbench) OpenPreview(ctx context.Context, root string, request pluginservice.PreviewRequest) (pluginservice.PreviewResult, error) {
	// Core has already checked the source type. Check native availability before
	// opening a document, so a refusal leaves no unrelated editor tab behind.
	if request.Kind == "HTML" {
		_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
			_, supported := a.kernel.(htmlKernel)
			if !supported || !a.previewWeb() || a.previews.siteFailed {
				return struct{}{}, hostError(pluginservice.CodeUnsupportedOption, "HTML preview is unavailable in this window.")
			}
			return struct{}{}, nil
		})
		if err != nil {
			return pluginservice.PreviewResult{}, err
		}
	}
	path := request.Path
	var opened pluginservice.OpenResult
	if path != "" {
		var err error
		opened, err = w.Open(ctx, root, pluginservice.OpenRequest{Path: path})
		if err != nil {
			return pluginservice.PreviewResult{}, err
		}
	} else {
		path = "lithe-plugin-preview://" + url.PathEscape(request.PluginID) + "/" + url.PathEscape(request.Owner) + "/" + url.PathEscape(request.ID)
		content := editorview.Prepare([]byte(request.Text))
		var err error
		opened, err = onWindow(w.app, ctx, func(a *App) (pluginservice.OpenResult, error) {
			p, err := a.projectAt(root)
			if err != nil {
				return pluginservice.OpenResult{}, err
			}
			d := p.docs.byPath(path)
			already := d != nil
			if d != nil {
				if d.previewKind != request.Kind {
					if d.html != nil && d.html.entry != nil {
						d.html.entry.close()
					}
					if d.markdown != nil {
						d.markdown.cancelImages()
						if d.markdown.web != nil {
							d.markdown.web.entry.close()
						}
					}
					d.html, d.markdown = nil, nil
				}
				d.view.ShowContent(content)
				d.name = request.Title
				a.selectDocument(p, d.id)
			} else {
				a.placeDocumentAs(p, path, request.Title, content, nil, "", true)
				d = p.docs.byPath(path)
			}
			if d == nil {
				return pluginservice.OpenResult{}, hostError(pluginservice.CodeLimitExceeded, "The preview tab could not be opened.")
			}
			d.previewKind = request.Kind
			return pluginservice.OpenResult{DocumentSummary: summarize(p, d), WasAlreadyOpen: already, WindowIsForeground: true}, nil
		})
		if err != nil {
			return pluginservice.PreviewResult{}, err
		}
	}
	return onWindow(w.app, ctx, func(a *App) (pluginservice.PreviewResult, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return pluginservice.PreviewResult{}, err
		}
		d := p.docs.byPath(path)
		if d == nil {
			return pluginservice.PreviewResult{}, hostError(pluginservice.CodeNotFound, "The preview document was closed.")
		}
		d.pageMode = pageSplit
		if request.Presentation == "previewOnly" {
			d.pageMode = pageOnly
		}
		if request.Range != nil {
			d.view.GoToNavigation(request.Range.Start.Line-1, request.Range.Start.Column-1, false)
			line, column := d.view.CaretUTF16()
			opened.AppliedSelection = &pluginservice.AppliedCaret{Kind: "caret", Line: line + 1, Column: column + 1}
		}
		opened.DocumentSummary = summarize(p, d)
		return pluginservice.PreviewResult{OpenResult: opened, UsesLiveBuffer: true, Presentation: request.Presentation}, nil
	})
}

func (w pluginWorkbench) ShowTextDiff(ctx context.Context, root string, request pluginservice.DiffRequest) error {
	kernel, ok := w.app.kernel.(interface {
		CompareTexts(context.Context, string, string) (core.GitDiffFile, error)
	})
	if !ok {
		return hostError(pluginservice.CodeUnsupportedOption, "Text comparison is unavailable.")
	}
	file, err := kernel.CompareTexts(ctx, request.Original, request.Modified)
	if err != nil {
		return err
	}
	_, err = onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return struct{}{}, err
		}
		title := request.Title
		if title == "" {
			title = i18n.Shared(a.language(), "desktop.pluginHost.diff")
		}
		file.Path = "inline.txt"
		source := &savedSource{title: title, before: request.OriginalTitle, after: request.ModifiedTitle, files: []core.GitDiffFile{file}}
		if source.before == "" {
			source.before = i18n.Shared(a.language(), "desktop.pluginHost.original")
		}
		if source.after == "" {
			source.after = i18n.Shared(a.language(), "desktop.pluginHost.modified")
		}
		if a.showDiff(p, root, "plugin-inline:"+strconv.Itoa(p.diffs.next+1), core.GitChange{Path: file.Path, Status: "M"}, nil, diffOrigin{saved: source}) == nil {
			return struct{}{}, hostError(pluginservice.CodeUnsupportedOption, "The comparison tab could not be opened.")
		}
		return struct{}{}, nil
	})
	return err
}

// OpenPluginView shows one of the calling plugin's own declared tool window views in an editor
// tab (plugin_view_tab.go). Core has already refused a view the plugin does not declare.
func (w pluginWorkbench) OpenPluginView(ctx context.Context, root string, request pluginservice.PluginViewRequest) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, a.openPluginViewTab(p, request)
	})
	return err
}

// OpenSettings navigates only. Resolve installed IDs off the window thread, including
// disabled plugins; opening their page must never enable or install anything.
func (w pluginWorkbench) OpenSettings(ctx context.Context, root, target, pluginID string) error {
	if target == "plugin" {
		if w.app.plugins == nil {
			return hostError(pluginservice.CodeUnavailable, "Plugin settings are unavailable.")
		}
		entries, err := w.app.plugins.CurrentInstalled(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, entry := range entries {
			if entry.Installed.ID == pluginID {
				found = true
				break
			}
		}
		if !found {
			return hostError(pluginservice.CodeNotFound, "The plugin is not installed.")
		}
	}
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		if _, err := a.projectAt(root); err != nil {
			return struct{}{}, err
		}
		if a.application == nil || a.settingsWindow == nil {
			return struct{}{}, hostError(pluginservice.CodeUnavailable, "Settings are unavailable.")
		}
		switch target {
		case "settings":
			a.openSettings(surfaceButton)
		case "plugin":
			a.openInstalledPluginSettings(surfaceButton, pluginID)
		case "marketplace":
			a.openSettingsPage(surfaceButton, settingsMarketplace)
		default:
			return struct{}{}, hostError(pluginservice.CodeUnsupportedOption, "Unknown settings page.")
		}
		return struct{}{}, nil
	})
	return err
}

// ShowWorkspaceChanges opens the Changes tab, not a diff of a single repository or file.
func (w pluginWorkbench) ShowWorkspaceChanges(ctx context.Context, root string) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		if _, err := a.projectAt(root); err != nil {
			return struct{}{}, err
		}
		a.raiseWorkflowWindow()
		a.showChanges()
		return struct{}{}, nil
	})
	return err
}

func (a *App) raiseWorkflowWindow() {
	if a.sessions != nil {
		a.sessions.activate(a)
	}
	a.showMainWindow()
}

// GenerateAI answers one prompt with the AI provider the user configured: the provider,
// credential, endpoint and limits commit messages use
// (ai_generation.go, aicommit.go). The prompt and the system instruction are the plugin's own
// text and the answer is its own content, so the host keeps neither; a failure names the class
// of failure only, which is what keeps a credential, a prompt and an answer out of the plugin's
// log. Core has already refused a blank or oversized prompt.
func (w pluginWorkbench) GenerateAI(ctx context.Context, root string, request pluginservice.AIGenerateRequest) (string, error) {
	kernel := w.app.aiKernel
	if kernel == nil {
		return "", hostError(pluginservice.CodeUnavailable, "This window cannot generate with an AI provider.")
	}
	// The provider choice is the window's stored setting, so it is read on the window thread;
	// the generation itself runs off it, as every other generation does.
	selection, err := onWindow(w.app, ctx, func(a *App) (ai.Selection, error) {
		if _, err := a.projectAt(root); err != nil {
			return ai.Selection{}, err
		}
		return a.aiGenerationSelection(), nil
	})
	if err != nil {
		return "", err
	}
	provider, err := selection.Provider(ctx, kernel)
	if err != nil {
		return "", aiGenerateFailure(err)
	}
	options := ai.CompletionOptions{ReasoningEffort: "default"}
	text, err := ai.DraftCompletion(ctx, kernel, provider, options, request.System, request.Prompt)
	if err != nil {
		return "", aiGenerateFailure(err)
	}
	return text, nil
}

// aiGenerateFailure is the host failure of a generation that produced no text. Every error the
// AI package reports is one of its own codes, a status or a class, never the prompt, the answer
// or a credential, and Core names its refusals by an AI code of its own, so the message the
// plugin reads is that code alone.
func aiGenerateFailure(err error) error {
	var unavailable *ai.UnavailableError
	var status *ai.HTTPError
	var coreErr *core.Error
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, ai.ErrTimeout):
		return hostError(pluginservice.CodeTimeout, "The AI provider did not answer in time.")
	case errors.Is(err, ai.ErrNoProvider):
		return hostError(pluginservice.CodeFailed, "No AI provider is configured.")
	case errors.As(err, &unavailable):
		return hostError(pluginservice.CodeFailed, "The selected AI provider is unavailable: "+unavailable.Reason+".")
	case errors.Is(err, ai.ErrResponseTooLarge):
		return hostError(pluginservice.CodeFailed, "The AI provider's answer was too large.")
	case errors.As(err, &status):
		return hostError(pluginservice.CodeFailed, "The AI provider refused the request with HTTP status "+strconv.Itoa(status.Status)+".")
	case errors.As(err, &coreErr):
		code := aiCodeOf(coreErr)
		if code == "AI_COMMIT_INVALID_OPTIONS" {
			return hostError(pluginservice.CodeUnsupportedOption, "The AI provider does not support the request's options.")
		}
		return hostError(pluginservice.CodeFailed, "The AI request was refused: "+code+".")
	}
	return hostError(pluginservice.CodeFailed, "The AI provider returned no usable answer.")
}

// aiCodeOf is the AI code a Core refusal carries. Core reports an AI failure as an invalid
// request whose message names the AI code, which says what was wrong without any of the
// request's own text.
func aiCodeOf(err *core.Error) string {
	for _, field := range strings.Fields(err.Message) {
		if strings.HasPrefix(field, "AI_") {
			return strings.Trim(field, ".:()")
		}
	}
	return string(err.Code)
}

func (w pluginWorkbench) UpdateOutput(ctx context.Context, root string, update pluginservice.OutputUpdate) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			if update.Action == "dispose" {
				return struct{}{}, nil
			}
			return struct{}{}, err
		}
		state := &p.workflow
		var output *pluginOutput
		for _, candidate := range state.outputs {
			if candidate.id == update.ID {
				output = candidate
				break
			}
		}
		if update.Action == "create" && output == nil {
			output = &pluginOutput{id: update.ID, name: update.Name, scrollToEnd: true}
			state.outputs = append(state.outputs, output)
			state.hidden = false
		}
		if output == nil {
			return struct{}{}, nil
		}
		switch update.Action {
		case "append":
			output.buffer.maxLines, output.buffer.maxBytes = update.MaxLines, update.MaxBytes
			chunk := outputChunk{open: styledLine{text: update.Open}}
			for _, line := range update.Lines {
				chunk.lines = append(chunk.lines, styledLine{text: line})
			}
			output.buffer.apply(chunk)
		case "clear":
			output.clear()
		case "show":
			state.selected, state.shown, state.hidden = update.ID, true, false
			a.openToolWindow(itemRun)
		case "dispose":
			state.removeOutput(update.ID)
		}
		return struct{}{}, nil
	})
	return err
}

func (w pluginWorkbench) UpdateProgress(ctx context.Context, root string, update pluginservice.ProgressUpdate) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			if update.Remove {
				return struct{}{}, nil
			}
			return struct{}{}, err
		}
		for i, item := range p.workflow.progress {
			if item.ID != update.ID {
				continue
			}
			if update.Remove {
				p.workflow.progress = append(p.workflow.progress[:i], p.workflow.progress[i+1:]...)
			} else {
				if update.Title != "" {
					item.Title = update.Title
				}
				if update.MessageSet {
					item.Message = update.Message
				}
				if update.Percentage != nil {
					item.Percentage = update.Percentage
				}
				p.workflow.progress[i] = item
			}
			return struct{}{}, nil
		}
		if !update.Remove {
			p.workflow.progress = append(p.workflow.progress, update)
		}
		return struct{}{}, nil
	})
	return err
}

func (w pluginWorkbench) UpdateStatus(ctx context.Context, root string, update pluginservice.StatusUpdate) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			if update.Remove {
				return struct{}{}, nil
			}
			return struct{}{}, err
		}
		for i, item := range p.workflow.status {
			if item.ID != update.ID {
				continue
			}
			p.workflow.status = append(p.workflow.status[:i], p.workflow.status[i+1:]...)
			break
		}
		if !update.Remove {
			p.workflow.status = append(p.workflow.status, update)
		}
		if update.Order != nil {
			byID := map[string]pluginservice.StatusUpdate{}
			for _, item := range p.workflow.status {
				byID[item.ID] = item
			}
			ordered := make([]pluginservice.StatusUpdate, 0, len(byID))
			for _, id := range update.Order {
				if item, ok := byID[id]; ok {
					ordered = append(ordered, item)
					delete(byID, id)
				}
			}
			for _, item := range p.workflow.status {
				if _, ok := byID[item.ID]; ok {
					ordered = append(ordered, item)
				}
			}
			p.workflow.status = ordered
		}
		return struct{}{}, nil
	})
	return err
}

func (w pluginWorkbench) UpdateDirectoryTypes(ctx context.Context, root string, update pluginservice.DirectoryTypesUpdate) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			if update.Remove {
				return struct{}{}, nil
			}
			return struct{}{}, err
		}
		if update.Remove || len(update.Types) == 0 {
			delete(p.indexing.pluginTypesByKey, update.ID)
		} else {
			if p.indexing.pluginTypesByKey == nil {
				p.indexing.pluginTypesByKey = map[string][]core.PluginDirectoryType{}
			}
			p.indexing.pluginTypesByKey[update.ID] = append([]core.PluginDirectoryType(nil), update.Types...)
		}
		a.installIndexing(p, true)
		return struct{}{}, nil
	})
	return err
}

func (w pluginWorkbench) UpdateDirectoryMarks(ctx context.Context, root string, update pluginservice.DirectoryMarksUpdate) error {
	_, err := onWindow(w.app, ctx, func(a *App) (struct{}, error) {
		p, err := a.projectAt(root)
		if err != nil {
			if update.Remove {
				return struct{}{}, nil
			}
			return struct{}{}, err
		}
		if update.Remove || len(update.Marks) == 0 {
			delete(p.indexing.pluginMarksByKey, update.ID)
		} else {
			if p.indexing.pluginMarksByKey == nil {
				p.indexing.pluginMarksByKey = map[string][]core.PluginDirectoryMark{}
			}
			p.indexing.pluginMarksByKey[update.ID] = append([]core.PluginDirectoryMark(nil), update.Marks...)
		}
		a.installIndexing(p, true)
		return struct{}{}, nil
	})
	return err
}

func (w pluginWorkbench) ReleaseWorkflow(root, kind, id string) {
	w.app.post(func(a *App) {
		p, err := a.projectAt(root)
		if err != nil {
			return // log-exempt: 预期的缺失：项目已关闭，呈现资源已经释放。
		}
		switch kind {
		case "output":
			p.workflow.removeOutput(id)
		case "progress":
			p.workflow.progress = slices.DeleteFunc(p.workflow.progress, func(item pluginservice.ProgressUpdate) bool { return item.ID == id })
		case "statusBar":
			p.workflow.status = slices.DeleteFunc(p.workflow.status, func(item pluginservice.StatusUpdate) bool { return item.ID == id })
		case "directoryTypes":
			if _, ok := p.indexing.pluginTypesByKey[id]; ok {
				delete(p.indexing.pluginTypesByKey, id)
				a.installIndexing(p, true)
			}
		case "directoryMarks":
			if _, ok := p.indexing.pluginMarksByKey[id]; ok {
				delete(p.indexing.pluginMarksByKey, id)
				a.installIndexing(p, true)
			}
		}
	})
}

func (w pluginWorkbench) ReadClipboard(ctx context.Context) (string, error) {
	return onWindow(w.app, ctx, func(*App) (string, error) { return app.ClipboardText() })
}
func (w pluginWorkbench) WriteClipboard(ctx context.Context, text string) error {
	_, err := onWindow(w.app, ctx, func(*App) (struct{}, error) { return struct{}{}, app.SetClipboardText(text) })
	return err
}
func (w pluginWorkbench) RevealResource(ctx context.Context, path string) error {
	_, err := onWindow(w.app, ctx, func(*App) (struct{}, error) { return struct{}{}, treeRevealPath(path) })
	return err
}

// pluginOutputView declares the body of the Run window's Output tab as an execution's tab lays
// out its own: the plugins' output channels in a list where the execution tree goes, beside the
// selected channel's console with the console's actions on its right. The tab exists only while
// a channel does.
func (a *App) pluginOutputView(p *project) {
	state := &p.workflow
	if len(state.outputs) == 0 {
		return
	}
	output := state.outputs[0]
	for _, candidate := range state.outputs {
		if candidate.id == state.selected {
			output = candidate
		}
	}
	state.selected = output.id
	split := &p.panels.runSplit
	a.splitRatio("run.tree", split, runTreeRatio)
	var list, console ui.Box
	ui.Row().Fill().Clip().Children(func() {
		ui.Part("channels")
		list = ui.Column().Children(func() {
			ui.Part("scroll")
			ui.Scroll().Scrollbars().Grow(1).FillWidth().PadY(4).Children(func() {
				for _, channel := range state.outputs {
					ui.Key(channel.id)
					a.pluginOutputRow(state, channel, channel == output)
				}
			})
		})
		ui.Splitter(split).Mins(runTreeMinWidth, runConsoleMinWidth).Label(a.text.Panel.Resize)
		ui.Part("console")
		console = ui.Row().Children(func() {
			ui.Key(output.id)
			a.pluginOutputConsole(p, output)
		})
	})
	list.FillHeight().MinWidth(runTreeMinWidth).Shrink(1)
	console.Fill().MinWidth(runConsoleMinWidth)
	if a.elementShortcut(console, "editor.find") {
		focused := ui.Canvas().Focused()
		ui.After(func() {
			if a.project == p {
				a.openOutputFind(&output.find, &output.view, focused, surfaceShortcut)
			}
		})
	}
}

// pluginOutputRow declares a channel's row in the Output tab's list, drawn as a row of the
// execution tree: a click shows the channel's console. As the tree marks the selected execution
// only among several, a lone channel's row is not highlighted.
func (a *App) pluginOutputRow(state *pluginWorkflowUI, output *pluginOutput, selected bool) {
	multi := len(state.outputs) > 1
	row := ui.Row().FillWidth().Height(buildRowHeight).Shrink(0).Items(ui.Center).Gap(4).PadSides(0, 6, 0, 4).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), output.name, gfx.HitOptions{Role: gfx.RoleOption, Cursor: gfx.PointerCursorHand, Selected: selected})
	switch {
	case multi && selected:
		row = row.Background(a.colors.Selection)
	case multi:
		row = row.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	row.Children(func() {
		ui.Part("indent")
		ui.Row().Size(runTreeChevron, runTreeChevron).Shrink(0)
		ui.Icon(icons.FileText).Size(runTreeIcon, runTreeIcon).Shrink(0).Color(a.colors.Subtle)
		name := ui.Text(output.name).Color(a.colors.Text).Ellipsis().Shrink(1)
		if selected {
			name.Weight(gfx.WeightBold)
		}
	})
	if row.Clicked() {
		ui.After(func() { state.selected = output.id })
	}
}

// pluginOutputConsole declares a channel's console with the actions a run's console has on its
// right: find, soft-wrap, scroll to the end and clear.
func (a *App) pluginOutputConsole(p *project, output *pluginOutput) {
	if output.find.refocus {
		if !output.find.returnFocus.IsZero() {
			ui.Canvas().RequestFocus(output.find.returnFocus)
		}
		output.find.refocus = false
	}
	scope := "plugin:" + output.id
	menu := &outputMenu{
		key:        scope,
		all:        output.buffer.all,
		clear:      output.clear,
		wrap:       a.runWrap,
		toggleWrap: a.toggleRunWrapFromMenu,
	}
	ui.Column().Grow(1).Shrink(1).MinWidth(0).FillHeight().Clip().Children(func() {
		if output.find.open {
			ui.Part("find")
			a.outputFindBar(p, &output.find, &output.buffer, &output.view)
		}
		ui.Part("lines")
		a.outputListWithScroll(p, &output.view, scope, a.text.Build.Output, &output.buffer, 0, a.runWrap, &output.scrollToEnd, &output.find, menu).Grow(1)
	})
	ui.Divider()
	a.runConsoleActions(p, output.buffer.empty(), &output.find, &output.view, func() {
		if output.buffer.empty() {
			return
		}
		output.view.ScrollToEnd()
		output.scrollToEnd = true
	}, func() {
		if output.buffer.empty() {
			return
		}
		output.clear()
	})
}

func (a *App) pluginWorkflowStatus() {
	p := a.project
	if p == nil {
		return
	}
	state := &p.workflow
	if len(state.status) > 0 {
		status := state.status[0]
		ui.Key(status.ID)
		button := ui.Button(status.Text).MaxWidth(180).Ghost().Tooltip(status.Tooltip).Disabled(status.CommandID == "")
		if button.Clicked() {
			item := status
			ui.After(func() { a.runPluginCommand(p, item.PluginID, item.CommandID) })
		}
	}
	if len(state.progress) == 0 && len(state.status) <= 1 {
		return
	}
	ui.Part("workflowMenu")
	anchor := ui.Button(i18n.Shared(a.language(), "desktop.pluginHost.backgroundTasks")).Ghost()
	if anchor.Clicked() {
		state.menu = true
	}
	ui.Menu(anchor, &state.menu, func(menu *ui.MenuItems) {
		menu.Above()
		for _, progress := range state.progress {
			label := progress.Title
			if progress.Percentage != nil {
				label += " " + strconv.FormatFloat(*progress.Percentage, 'f', 0, 64) + "%"
			}
			if progress.Cancel == nil {
				menu.Item(label).Description(progress.Message).Disabled(true)
				continue
			}
			menu.Sub(label, func(sub *ui.MenuItems) {
				if sub.Item(i18n.Shared(a.language(), "desktop.files.cancel")).Clicked() {
					cancel := progress.Cancel
					ui.After(func() {
						a.performed("plugin.progress.cancel", surfaceMenu)
						a.background(p, 5*time.Second, func(context.Context) func(*App) { cancel(); return nil })
					})
				}
			}).Description(progress.Message)
		}
		for _, status := range state.status {
			if menu.Item(status.Text).Description(status.Tooltip).Disabled(status.CommandID == "").Clicked() {
				item := status
				ui.After(func() { a.runPluginCommand(p, item.PluginID, item.CommandID) })
			}
		}
	})
}

func (a *App) runPluginCommand(p *project, pluginID, commandID string) {
	if a.plugins == nil {
		return
	}
	a.performed("plugin.command.run", surfaceButton)
	a.background(p, contentOpenTimeout, func(ctx context.Context) func(*App) {
		err := a.plugins.NotifyCommandRun(ctx, pluginID, commandID, p.root)
		return func(a *App) {
			if err != nil {
				a.operationFailed("plugin_command", err)
				a.notifyError(i18n.Shared(a.language(), "desktop.pluginHost.commandFailed"))
			}
		}
	})
}

// OpenBrowserResource opens only saved HTML, leaving a dirty editor untouched.
func (w pluginWorkbench) OpenBrowserResource(ctx context.Context, root, path, unsaved string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, hostError(pluginservice.CodeUnsupportedOption, "The browser resource is not a regular file.")
	}
	dirty, err := onWindow(w.app, ctx, func(a *App) (bool, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return false, err
		}
		if d := p.docs.byPath(path); d != nil && (d.dirty() || d.saving) {
			if unsaved == "requireSaved" {
				return false, hostError(pluginservice.CodeBusy, "Save the document before opening it in a browser.")
			}
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return dirty, app.OpenPathInBrowser(path)
}
