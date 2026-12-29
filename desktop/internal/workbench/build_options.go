package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Build options are stored in two documents. The team document is .lithe/build/options.json in the project,
// read only here and never rewritten by this client. The local document is this machine's own preferences for
// the project; it is kept in the application's data store, never in the project or in the application bundle.
// Core checks the two against each other (build.resolveStoredOptions), applies a change to the local document
// (build.editStoredOption), and detection then reads the merged values back into each instance. The
// documents also hold the project's ignored paths, the directories detection does not enter: Core picks the
// local list, else the team's, else its default of every dot-named directory (build.resolveStoredOptions),
// and replaces or removes the local list (build.editIgnoredPaths).

const buildTeamOptionsFile = buildprefs.TeamFile

func (a *App) buildPrefsStore() buildprefs.LocalStore {
	if a.buildPrefs != nil {
		return a.buildPrefs
	}
	if a.store == nil {
		return nil
	}
	return a.store
}

// detectBuildSystemsWithStoredOptions resolves the stored documents and detects the instances with the merged
// values. Only Core merges documents; this function maps the merged document onto the detection inputs.
func detectBuildSystemsWithStoredOptions(ctx context.Context, kernel Kernel, root string, manifests []json.RawMessage, docs buildprefs.Documents) (core.BuildDetection, map[string][]string, map[string][]string, map[string][]string, error) {
	storage, err := kernel.ResolveStoredBuildOptions(core.WithoutRemoteWorkspace(ctx), docs.Team, docs.Local)
	if err != nil {
		return core.BuildDetection{}, nil, nil, nil, err
	}
	inputs, err := buildDetectOptions(storage)
	if err != nil {
		return core.BuildDetection{}, nil, nil, nil, err
	}
	detection, err := kernel.DetectBuildSystemsWithOptions(ctx, root, manifests, inputs)
	return detection, storage.LinkedRoots, storage.LocalLinkedRoots, storage.TeamLinkedRoots, err
}

// buildDetectOptions maps the merged document onto build.detect's inputs: each system's values, its instance
// defaults, the values of each root, the explicit empty selections and the ignored paths Core picked.
func buildDetectOptions(storage core.BuildStoredOptions) (core.BuildDetectOptions, error) {
	var document struct {
		Systems map[string]struct {
			Options          map[string]json.RawMessage            `json:"options"`
			InstanceDefaults map[string]json.RawMessage            `json:"instanceDefaults"`
			Instances        map[string]map[string]json.RawMessage `json:"instances"`
		} `json:"systems"`
	}
	if err := json.Unmarshal(storage.Document, &document); err != nil {
		return core.BuildDetectOptions{}, err
	}
	inputs := core.BuildDetectOptions{
		Options:          map[string]map[string]json.RawMessage{},
		InstanceOptions:  map[string]map[string]map[string]json.RawMessage{},
		InstanceDefaults: map[string]map[string]json.RawMessage{},
		EmptySelections:  storage.EmptySelections,
		IgnoredPaths:     storage.IgnoredPaths.Patterns,
		LinkedRoots:      storage.LinkedRoots,
	}
	for id, system := range document.Systems {
		if len(system.Options) > 0 {
			inputs.Options[id] = system.Options
		}
		if len(system.InstanceDefaults) > 0 {
			inputs.InstanceDefaults[id] = system.InstanceDefaults
		}
		if len(system.Instances) > 0 {
			inputs.InstanceOptions[id] = system.Instances
		}
	}
	return inputs, nil
}

// buildOptionsEditor is the Build options dialog. Its Detection section edits the project's ignored paths;
// opened from a build system it also edits the options that instance declares. instance is the ID of that
// instance, empty when the dialog was opened from the window's header. session tells this opening of the
// dialog from earlier ones, so an answer that arrives after it was closed or opened again is dropped.
type buildOptionsEditor struct {
	scrollID gfx.ID
	open     bool
	session  int
	instance string
	// name and root name the instance above its options.
	name, root string
	fields     []runOptionField
	ignored    buildIgnoredPathsEditor
	// loading keeps the initial read from replacing fields that the user has started to edit.
	loading bool
	saving  bool
	failure string
	// runtimes are the Runtime section's rows, read in the background when the dialog opens on an
	// instance or refreshes after a toolchain change; runtimesLoaded says they arrived and
	// runtimesGeneration drops stale responses from earlier reads.
	runtimes           []buildRuntimeView
	runtimesLoaded     bool
	runtimesGeneration int
	// dropped are the saved options the build system no longer declares, with their saved values.
	dropped []buildDroppedOption
	// linkedRoots, localLinkedRoots, and teamLinkedRoots hold the stored manually linked build roots
	// read when the dialog opened, so the Linked Projects section can show origin and unlink locally.
	linkedRoots      map[string][]string
	localLinkedRoots map[string][]string
	teamLinkedRoots  map[string][]string
}

// buildIgnoredPathsEditor is the ignored-paths field of the dialog, one pattern a line, filled with the list
// Core picked from the stored documents.
type buildIgnoredPathsEditor struct {
	// loaded says Core answered; until then the field cannot be edited.
	loaded bool
	text   string
	// shown is the list the field was filled with and source the layer it came from.
	shown  []string
	source string
	// inherit says the field shows the list that applies without the local one, after Restore Default;
	// saving it unchanged removes the local list.
	inherit bool
	// restoring says Core is working out what Restore Default shows.
	restoring bool
	// lines are the line numbers of the patterns last saved, so a refused pattern is named by its line.
	lines []int
}

// buildIgnoredPathsChange replaces the local ignored paths with patterns, which came from the given lines of
// the field, or removes the local list when inherit is set.
type buildIgnoredPathsChange struct {
	patterns []string
	lines    []int
	inherit  bool
}

// change is what saving the field writes: nothing while it shows the list it was filled with, except after
// Restore Default, when that list is the one without the local list, which saving removes.
func (g *buildIgnoredPathsEditor) change() *buildIgnoredPathsChange {
	if !g.loaded {
		return nil
	}
	patterns, lines := ignoredPathLines(g.text)
	if slices.Equal(patterns, g.shown) {
		if g.inherit {
			return &buildIgnoredPathsChange{inherit: true}
		}
		return nil
	}
	return &buildIgnoredPathsChange{patterns: patterns, lines: lines}
}

// ignoredPathLines splits the field into its patterns, one a line, skipping blank lines; lines holds the
// line number of each pattern. Core checks the patterns themselves, so a padded one is sent as typed.
func ignoredPathLines(text string) (patterns []string, lines []int) {
	for index, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		patterns, lines = append(patterns, line), append(lines, index+1)
	}
	return patterns, lines
}

// openBuildOptions opens the options dialog on the project's ignored paths and, when instance is not nil,
// on that instance's effective option values. The ignored paths are read from the stored documents now.
func (a *App) openBuildOptions(p *project, instance *buildInstance) {
	p.build.optionsSessions++
	editor := buildOptionsEditor{open: true, session: p.build.optionsSessions, loading: true}
	if instance != nil {
		editor.instance, editor.name, editor.root = instance.ID, buildSystemName(instance), buildRootDetail(instance)
		editor.fields = declaredOptionFields(instance.System.Options, instance.optionEditorState().Options)
	}
	p.build.options = editor
	a.readBuildIgnoredPaths(p, false)
	if instance != nil {
		a.readBuildInstanceDetails(p, *instance, droppedBuildOptionIDs(instance, editor.fields))
	}
}

// readBuildIgnoredPaths fills the ignored-paths field with the list Core picks from the stored documents or,
// for Restore Default, with the list that applies once the local one is removed. The documents are read in
// the background with Core's answer; neither stores anything.
func (a *App) readBuildIgnoredPaths(p *project, inherit bool) {
	e := &p.build.options
	if !e.open || e.saving || (inherit && e.ignored.restoring) {
		return
	}
	e.ignored.restoring = inherit
	kernel, prefs, root, session := a.kernel, a.buildPrefsStore(), p.root, e.session
	var captured *buildInstance
	if !inherit && e.instance != "" {
		if instance := p.buildInstanceByID(e.instance); instance != nil {
			copyInstance := *instance
			captured = &copyInstance
		}
	}
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		var resolvedFields []runOptionField
		if captured != nil {
			resolved, err := resolveInstanceOptionFields(ctx, kernel, *captured, nil)
			if err != nil {
				if safeErr := buildLogError(err); safeErr != nil {
					a.backgroundFailedIn(ctx, "build_options_resolve", safeErr)
				}
				// log-exempt: 用户取消：取消或关闭项目后放弃解析构建选项，不记为后台故障。
			} else {
				resolvedFields = resolved
			}
		}
		var linkedRoots, localLinkedRoots, teamLinkedRoots map[string][]string
		ignored, err := func() (core.BuildIgnoredPaths, error) {
			docs, err := buildprefs.Read(ctx, prefs, root)
			if err != nil {
				return core.BuildIgnoredPaths{}, err
			}
			if inherit {
				edit, err := kernel.EditBuildIgnoredPaths(ctx, core.BuildIgnoredPathsEditRequest{Document: docs.Team, Local: docs.Local, Inherit: true})
				return edit.IgnoredPaths, err
			}
			storage, err := kernel.ResolveStoredBuildOptions(ctx, docs.Team, docs.Local)
			if err == nil {
				linkedRoots = storage.LinkedRoots
				localLinkedRoots = storage.LocalLinkedRoots
				teamLinkedRoots = storage.TeamLinkedRoots
			}
			return storage.IgnoredPaths, err
		}()
		return func(a *App) {
			e := &p.build.options
			if !e.open || e.session != session {
				return
			}
			e.loading = false
			e.ignored.restoring = false
			if len(resolvedFields) != 0 {
				e.fields = resolvedFields
			}
			if err != nil {
				if safeErr := buildLogError(err); safeErr != nil {
					a.operationFailed("build_options_read", safeErr)
				}
				// log-exempt: 用户取消：取消读取构建选项不记为操作失败。
				e.failure = err.Error()
				return
			}
			e.failure = ""
			e.ignored = buildIgnoredPathsEditor{
				loaded: true, text: strings.Join(ignored.Patterns, "\n"),
				shown: ignored.Patterns, source: ignored.Source, inherit: inherit,
			}
			if !inherit {
				e.linkedRoots = linkedRoots
				e.localLinkedRoots = localLinkedRoots
				e.teamLinkedRoots = teamLinkedRoots
			}
		}
	})
}

// saveBuildOptions writes the changed fields of the dialog to the local document, one Core edit each, then
// detects the instances again so they show what was read back.
func (a *App) saveBuildOptions(p *project) {
	e := &p.build.options
	if !e.open || e.loading || e.saving || e.ignored.restoring || p.build.optionSaving {
		return
	}
	instance := p.buildInstanceByID(e.instance)
	var changes []buildOptionChange
	if instance != nil {
		for _, field := range e.fields {
			if selected, changed := changedSelectedChoices(field); changed {
				changes = append(changes, buildOptionChange{
					optionID: field.id, selectedChoices: selected, hasSelectedChoices: true,
				})
				continue
			}
			if value, changed := changedOptionValue(field); changed {
				changes = append(changes, buildOptionChange{optionID: field.id, value: value})
			}
		}
	}
	ignored := e.ignored.change()
	if len(changes) == 0 && ignored == nil {
		e.open = false
		return
	}
	if ignored != nil {
		e.ignored.lines = ignored.lines
	}
	e.saving, e.failure = true, ""
	p.build.optionSaving = true
	session := e.session
	a.saveBuildOptionChanges(p, instance, changes, ignored, func(_ json.RawMessage, err error) {
		a.finishBuildLocalWrite(p)
		if err != nil {
			if safeErr := buildLogError(err); safeErr != nil {
				a.operationFailed("build_options_save", safeErr)
			}
			// log-exempt: 用户取消：取消保存构建选项不记为操作失败。
		}
		if e := &p.build.options; e.open && e.session == session {
			e.saving = false
			if err != nil {
				e.failure = buildOptionsFailure(a.language(), err, e.ignored.lines)
				return
			}
			e.open = false
		}
	})
}

// buildOptionsFailure is the message of a save that Core refused or the host could not store. A refused
// ignored path is named by its line in the field.
func buildOptionsFailure(language i18n.Language, err error, lines []int) string {
	var rejection *core.MarketplaceRejection
	if !errors.As(err, &rejection) || rejection.Code != "plugin.build.invalidIgnoredPath" {
		return err.Error()
	}
	index, found := strings.CutPrefix(rejection.Field, "ignoredPaths[")
	index, closed := strings.CutSuffix(index, "]")
	if at, err := strconv.Atoi(index); found && closed && err == nil && at >= 0 && at < len(lines) {
		return i18n.SharedFormat(language, "desktop.build.invalidIgnoredPath", map[string]string{"line": strconv.Itoa(lines[at])})
	}
	return i18n.Shared(language, "desktop.build.invalidIgnoredPaths")
}

// buildOptionChange is one option the user set; a nil value (without hasSelectedChoices) removes the local
// override, while hasSelectedChoices sends the checked choice list for Core to encode against defaults.
type buildOptionChange struct {
	optionID           string
	value              any
	selectedChoices    []string
	hasSelectedChoices bool
}

// saveBuildOptionChanges applies changes to one instance's options, and the ignored-path change when it is
// not nil, to the project's local document; instance may be nil when there are no option changes. Core checks
// each edit; the host writes the local document only when every edit succeeded, atomically, and then detects
// the instances again. done receives the outcome on the window thread: the option states Core read back from
// the edited documents, or why an edit was refused or could not be stored.
func (a *App) saveBuildOptionChanges(p *project, instance *buildInstance, changes []buildOptionChange, ignored *buildIgnoredPathsChange, done func(options json.RawMessage, err error)) {
	kernel, prefs, root := a.kernel, a.buildPrefsStore(), p.root
	var target buildInstance
	if instance != nil {
		target = *instance
	}
	copiedChanges := make([]buildOptionChange, len(changes))
	for i, change := range changes {
		change.selectedChoices = slices.Clone(change.selectedChoices)
		copiedChanges[i] = change
	}
	var copiedIgnored *buildIgnoredPathsChange
	if ignored != nil {
		copiedIgnored = &buildIgnoredPathsChange{
			patterns: slices.Clone(ignored.patterns),
			lines:    slices.Clone(ignored.lines),
			inherit:  ignored.inherit,
		}
	}
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		var options json.RawMessage
		err := buildprefs.UpdateLocal(ctx, prefs, root, func(ctx context.Context, docs buildprefs.Documents) (json.RawMessage, bool, error) {
			local := docs.Local
			for _, change := range copiedChanges {
				req := core.BuildOptionEditRequest{
					Document:           docs.Team,
					Local:              local,
					Root:               target.Root,
					OptionID:           change.optionID,
					Value:              change.value,
					SelectedChoices:    change.selectedChoices,
					HasSelectedChoices: change.hasSelectedChoices,
				}
				if target.modelLoaded {
					req.ModelValues = target.Model.OptionValues
					req.ModelDefaults = target.Model.OptionDefaults
					req.ModelExcludePrefixes = target.Model.OptionExcludePrefixes
					req.ModelSelection = target.Model.OptionSelection
				}
				edit, err := kernel.EditStoredBuildOption(ctx, target.Manifest, target.BuildSystemID, req)
				if err != nil {
					return nil, false, err
				}
				local, options = edit.Local, edit.Options
			}
			if copiedIgnored != nil {
				edit, err := kernel.EditBuildIgnoredPaths(ctx, core.BuildIgnoredPathsEditRequest{
					Document: docs.Team, Local: local, Patterns: copiedIgnored.patterns, Inherit: copiedIgnored.inherit,
				})
				if err != nil {
					return nil, false, err
				}
				local = edit.Local
			}
			return local, true, nil
		})
		return func(a *App) {
			if err != nil {
				done(nil, err)
				return
			}
			done(options, nil)
			p.build.optionsRevision++
			if instance != nil && target.System.ModelSharing {
				a.notifyModelInputProducerChanged(p, core.BuildModelInputSlot{
					PluginID:      target.PluginID,
					BuildSystemID: target.BuildSystemID,
				})
			}
			p.reloadBuildDependencies()
			a.publishBuildNativeConfigs(p)
			a.requestBuildReload(p)
		}
	})
}

// requestBuildReload detects the instances again now, or when the detection in progress ends, since a
// detection that started before the change read the old values.
func (a *App) requestBuildReload(p *project) {
	if p.build.loading {
		p.build.reloadPending = true
		return
	}
	a.loadBuildSystems(p)
}

// buildInstanceByID finds a detected instance of the project by ID.
func (p *project) buildInstanceByID(id string) *buildInstance {
	for index := range p.build.instances {
		if p.build.instances[index].ID == id {
			return &p.build.instances[index]
		}
	}
	return nil
}

// closeBuildOptions dismisses the Build options dialog when no save is in flight.
func (a *App) closeBuildOptions(p *project) {
	if p == nil || p.build.options.saving {
		return
	}
	p.build.options = buildOptionsEditor{}
}

// buildOptionsDialog declares the Build options dialog while it is open: the Detection section, then the
// options of the instance it was opened on.
func (a *App) buildOptionsDialog(p *project) {
	e := &p.build.options
	if !e.open {
		return
	}
	language := a.language()
	ready := !e.loading && !e.saving
	session, instance := e.session, e.instance
	sameDialog := func() bool {
		return a.project == p && p.build.options.open && p.build.options.session == session && p.build.options.instance == instance
	}
	canEdit := func() bool {
		return sameDialog() && !p.build.options.loading && !p.build.options.saving
	}
	open := true
	// Opened on an instance the dialog is that build system's options, as the instance's button
	// says; from the toolbar it is only the scope of detection.
	title := i18n.Shared(language, "desktop.build.ignoredPaths")
	if e.instance != "" {
		title = i18n.SharedFormat(language, "desktop.build.instanceOptions", map[string]string{"name": e.name})
	}
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: 460, Height: 480, NoClose: e.saving}, func() {
		var source string
		var sourceLines int
		ui.Part("build-options")
		body := ui.Scroll().Scrollbars().FillWidth().Grow(1).MinHeight(0).Gap(10).PadSides(0, 12, 0, 0)
		e.scrollID = body.ScrollState().ID
		body.HitWith(e.scrollID, title, gfx.HitOptions{Role: gfx.RoleGroup}).
			Focus(ui.Look{}.Ring(2, a.theme.Ring)).Children(func() {
			ui.Part("detection")
			source, sourceLines = a.buildIgnoredPathsSection(p, ready, body.ScrollState().ViewportWidth, canEdit)
			a.buildLinkedRootsSection(p, ready)
			if e.instance != "" {
				ui.Part("instance")
				ui.Row().FillWidth().Items(ui.Center).Gap(6).MarginTop(6).Children(func() {
					a.buildOptionsHeading(e.name)
					if e.root != "" {
						ui.Text(e.root).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
					}
				})
				if len(e.fields) == 0 && !e.loading {
					ui.Wrap(i18n.Shared(language, "desktop.build.noOptions")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
				}
				for index := range e.fields {
					ui.KeyInt(index)
					a.drawRunOptionField(p, language, &e.fields[index], ready, canEdit)
				}
				a.buildRuntimeSection(language, e)
				a.buildDroppedOptionsSection(language, p, ready)
			}
			if e.loading {
				ui.Text(i18n.Shared(language, "native.loading")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
		})
		if sourceLines > 0 {
			fontSize := a.theme.Metrics.FontSizeS
			lineHeight := fontSize + 7
			ui.Wrap(source).FillWidth().Height(float32(sourceLines) * lineHeight).LineHeight(lineHeight).
				Shrink(0).MarginTop(6).FontSize(fontSize).Color(a.colors.Text)
		}
		if e.failure != "" {
			ui.Paragraph(e.failure, 4).Shrink(0).MarginTop(10).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
		}
	}, func() {
		if ui.Button(i18n.Shared(language, "desktop.git.cancel")).Outline().Disabled(e.saving).Clicked() {
			ui.After(func() {
				if !sameDialog() || p.build.options.saving {
					return
				}
				a.closeBuildOptions(p)
			})
		}
		if ui.Button(i18n.Shared(language, "ui.save")).Primary().Disabled(!ready || e.ignored.restoring || p.build.optionSaving).Clicked() {
			ui.After(func() {
				if !canEdit() || p.build.options.ignored.restoring || p.build.optionSaving {
					return
				}
				a.performed("build.options.save", surfaceButton)
				a.saveBuildOptions(p)
			})
		}
	})
	if closed && !e.saving {
		ui.After(func() {
			if !sameDialog() || p.build.options.saving {
				return
			}
			a.closeBuildOptions(p)
		})
	}
}

// buildOptionsHeading declares the heading of one section of the Build options dialog.
func (a *App) buildOptionsHeading(title string) {
	ui.Text(title).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis().Shrink(0)
}

// buildIgnoredPathsSection declares the Detection section of the dialog: the ignored paths, one pattern a
// line, with an ⓘ on how they are written, the layer the shown list comes from, and Restore Default while it
// comes from this machine. The source area reserves enough lines for any plugin so focusing a rule
// at the edge of the viewport cannot push it out of the tab order.
func (a *App) buildIgnoredPathsSection(p *project, ready bool, sourceWidth float32, canEdit func() bool) (focusedSource string, sourceLines int) {
	g, language := &p.build.options.ignored, a.language()
	label := i18n.Shared(language, "desktop.build.ignoredPaths")
	ui.Column().FillWidth().Gap(10).Children(func() {
		a.buildOptionsHeading(i18n.Shared(language, "desktop.build.detection"))
		ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
			ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Shrink(0)
			ui.Part("help")
			ui.Button(i18n.Shared(language, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
				Tooltip(i18n.Shared(language, "desktop.build.ignoredPathsHelp")).TooltipOn(ui.TooltipRight)
			ui.Spacer()
			if g.source == core.BuildIgnoredPathsLocal && !g.inherit {
				ui.Part("restore")
				if ui.Button(i18n.Shared(language, "native.restoreDefault")).Ghost().Small().Disabled(!ready || g.restoring).Clicked() {
					ui.After(func() {
						if !canEdit() || p.build.options.ignored.restoring || p.build.options.ignored.source != core.BuildIgnoredPathsLocal || p.build.options.ignored.inherit {
							return
						}
						a.performed("build.ignoredPaths.restoreDefault", surfaceButton)
						a.readBuildIgnoredPaths(p, true)
					})
				}
			}
		})
		ui.Part("patterns")
		ui.TextArea(&g.text, label, "").FillWidth().Height(72).Disabled(!ready || !g.loaded || g.restoring)
		if !g.loaded {
			return
		}
		var source string
		switch g.source {
		case core.BuildIgnoredPathsLocal:
			source = i18n.Shared(language, "desktop.build.ignoredPathsLocal")
		case core.BuildIgnoredPathsTeam:
			source = i18n.SharedFormat(language, "desktop.build.ignoredPathsTeam", map[string]string{"file": buildTeamOptionsFile})
		default:
			source = i18n.Shared(language, "desktop.build.ignoredPathsDefault")
		}
		ui.Wrap(source).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		separator := i18n.Shared(language, "desktop.buildSettings.listSeparator")
		var lines []string
		for _, group := range p.build.pluginIgnoredPaths {
			// Two plugins can give rules for build systems of the same ID: a rule is the pair. A
			// second Key would replace the first rather than add to it.
			ui.Key(group.PluginID + "\x00" + group.BuildSystemID)
			caption := i18n.SharedFormat(language, "desktop.build.ignoredPathsPlugin", map[string]string{
				"system": group.DisplayName, "patterns": strings.Join(group.Patterns, separator),
			})
			rule := ui.Wrap(caption).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).
				HitWith(ui.ID(), caption, gfx.HitOptions{Role: gfx.RoleGroup}).Tooltip(group.PluginID).
				Focus(ui.Look{}.Ring(2, a.theme.Ring))
			provider := i18n.SharedFormat(language, "desktop.buildSettings.providedBy", map[string]string{"plugin": group.PluginID})
			lines = ui.Canvas().WrapLines(lines[:0], provider, a.theme.Metrics.FontSizeS, gfx.WeightRegular, sourceWidth, math.MaxInt32)
			sourceLines = max(sourceLines, 1, len(lines))
			if rule.State().Focused {
				focusedSource = provider
			}
		}
	})
	return focusedSource, sourceLines
}
