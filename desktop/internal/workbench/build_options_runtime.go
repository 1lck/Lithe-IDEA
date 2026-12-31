package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/vivaui/viva/ui"
)

// A build system's options dialog also shows what its options do not: the build tool and the runtimes it
// runs on, as they resolve now (IntelliJ IDEA shows the Maven home and the runner's JRE the same way). A
// build runs on the runtime its invocation names, and a launch prepared by the plugin names the same
// toolchain, so the project has one runtime for both: the section says so and leads to the Toolchains page
// where it is chosen, instead of an option that would change the build's runtime alone.
//
// A plugin update may stop declaring an option the user had saved. Detection then names it in the
// instance's droppedOptions and ignores its value. The dialog lists those options with the value saved, so
// the user can move the value where it now belongs, and removes this machine's values on request; a value
// in the project's shared file is only pointed at, since this client never rewrites that file.

// buildRuntimeView is one row of the Runtime section: the build tool or a runtime it runs on, with the
// executable it resolves to and where that came from, or why none was found.
type buildRuntimeView struct {
	name       string
	executable string
	source     buildExecutionSource
	failure    string
}

// buildDroppedOption is a saved option the build system no longer declares: the value this machine saved
// for it and the value saved in the project's shared file, either of which may be absent.
type buildDroppedOption struct {
	id          string
	local, team string
	hasLocal    bool
	hasTeam     bool
}

// droppedBuildOptionIDs are the instance's dropped options that its manifest no longer declares. A
// declared option whose value was refused is in droppedOptions too, but its field is in the dialog, where
// the user sets it again.
func droppedBuildOptionIDs(instance *buildInstance, fields []runOptionField) []string {
	var ids []string
	for _, id := range instance.optionEditorState().DroppedOptions {
		if !slices.ContainsFunc(fields, func(field runOptionField) bool { return field.id == id }) {
			ids = append(ids, id)
		}
	}
	return ids
}

// readBuildInstanceDetails fills the dialog's Runtime section and the values of its dropped options in the
// background. Both are read for this opening of the dialog only; nothing is stored.
func (a *App) readBuildInstanceDetails(p *project, instance buildInstance, dropped []string) {
	session, runtimeGeneration, kernel, prefs, root, messages := p.build.options.session, p.build.options.runtimesGeneration, a.kernel, a.buildPrefsStore(), p.root, a.text.Build
	tool := buildSystemName(&instance)
	connection, connected := captureWorkspaceConnection(p)
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		ctx = attachedWorkspaceContext(ctx, connection)
		var values []buildDroppedOption
		var readErr error
		if connected && len(dropped) > 0 {
			values, readErr = readDroppedBuildOptions(ctx, kernel, prefs, root, instance, dropped)
		}
		var runtimes []buildRuntimeView
		var planErr error
		if connected && (connection == nil || p.trust.allowed()) {
			runtimes, planErr = a.resolveBuildRuntimes(ctx, p, kernel, instance, tool, messages)
		}
		if readErr != nil {
			if safeErr := buildLogError(readErr); safeErr != nil {
				a.backgroundFailedIn(ctx, "build_options_dropped", safeErr)
			}
			// log-exempt: 用户取消：取消或关闭项目后放弃读取已弃用构建选项，不记为后台故障。
		}
		if planErr != nil {
			if safeErr := buildLogError(planErr); safeErr != nil {
				a.backgroundFailedIn(ctx, "build_options_runtime", safeErr)
			}
			// log-exempt: 用户取消：取消或关闭项目后放弃解析构建运行时，不记为后台故障。
		}
		return func(a *App) {
			e := &p.build.options
			if !e.open || e.session != session || (connection != nil && !connection.IsCurrent()) {
				return
			}
			if readErr == nil {
				e.dropped = values
			}
			if e.runtimesGeneration == runtimeGeneration {
				e.runtimes, e.runtimesLoaded = runtimes, true
				if planErr != nil {
					e.runtimes = []buildRuntimeView{{name: tool, failure: planErr.Error()}}
				}
			}
		}
	})
}

// refreshOpenBuildOptionsRuntimes re-resolves the Runtime section of an already-open build
// options dialog after toolchain or workspace-trust settings change, without disturbing
// unsaved option edits or dropped-option state. An empty root applies to the active project
// (global setting change); a non-empty root only refreshes that matching project.
func (a *App) refreshOpenBuildOptionsRuntimes(root string) {
	p := a.project
	if p == nil || (root != "" && !sameWorkspaceRoot(p.root, root)) {
		return
	}
	e := &p.build.options
	if !e.open || e.instance == "" {
		return
	}
	instance := p.buildInstanceByID(e.instance)
	if instance == nil {
		return
	}
	e.runtimesGeneration++
	a.readBuildInstanceRuntimes(p, *instance, e.session, e.runtimesGeneration)
}

func sameWorkspaceRoot(left, right string) bool {
	if left == right {
		return true
	}
	normalize := func(path string) string {
		cleaned := filepath.Clean(path)
		if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
			cleaned = filepath.Clean(resolved)
		}
		return cleaned
	}
	a, b := normalize(left), normalize(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (a *App) readBuildInstanceRuntimes(p *project, instance buildInstance, session, generation int) {
	kernel, tool, messages := a.kernel, buildSystemName(&instance), a.text.Build
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		runtimes, planErr := a.resolveBuildRuntimes(ctx, p, kernel, instance, tool, messages)
		if planErr != nil {
			if safeErr := buildLogError(planErr); safeErr != nil {
				a.backgroundFailedIn(ctx, "build_options_runtime", safeErr)
			}
			// log-exempt: 用户取消：取消或关闭项目后放弃刷新构建运行时，不记为后台故障。
		}
		return func(a *App) {
			e := &p.build.options
			if !e.open || e.session != session || e.runtimesGeneration != generation {
				return
			}
			e.runtimes, e.runtimesLoaded = runtimes, true
			if planErr != nil {
				e.runtimes = []buildRuntimeView{{name: tool, failure: planErr.Error()}}
			}
		}
	})
}

// resolveBuildRuntimes is the build tool, named tool, and each runtime it runs on, resolved through the
// candidates Core orders for the instance, the same lookup a build makes but without its version probes.
func (a *App) resolveBuildRuntimes(ctx context.Context, p *project, kernel Kernel, instance buildInstance, tool string, messages i18n.BuildMessages) ([]buildRuntimeView, error) {
	if kernel == nil {
		return nil, errors.New("build options kernel is unavailable")
	}
	settings, err := a.loadPluginPreferenceSources(ctx, kernel, instance.Manifest, p.root)
	if err != nil {
		return nil, err
	}
	invocation, err := kernel.PlanBuildInvocation(ctx, instance.Manifest, instance.BuildSystemID, core.BuildInvocationRequest{Root: instance.Root, Platform: p.buildPlatform(), Settings: settings.Settings})
	if err != nil {
		return nil, err
	}
	consumer := buildConsumerID(instance)
	runtimes := make(map[string]buildExecution, len(invocation.RuntimeDependencies))
	views := make([]buildRuntimeView, 0, len(invocation.RuntimeDependencies)+1)
	resolve := func(name string, candidates []core.BuildExecutableCandidate, minimum string) (buildExecution, bool) {
		view := buildRuntimeView{name: name}
		resolved, err := a.resolveBuildCandidates(ctx, kernel, p, consumer, instance.Root, candidates, minimum, messages, runtimes, nil)
		if err != nil {
			view.failure = err.Error()
		} else {
			view.executable, view.source = resolved.Executable, resolved.Source
		}
		views = append(views, view)
		return resolved, err == nil
	}
	for _, requirement := range invocation.RuntimeDependencies {
		name := requirement.DisplayName
		if name == "" {
			name = requirement.ID
		}
		if resolved, ok := resolve(name, requirement.Executables, requirement.MinimumVersion); ok {
			runtimes[requirement.ID] = resolved
		}
	}
	// The tool comes first in the section, as the thing the runtimes serve.
	resolve(tool, invocation.Executables, invocation.MinimumVersion)
	views = append(views[len(views)-1:], views[:len(views)-1]...)
	return views, nil
}

// readDroppedBuildOptions is the value each dropped option has in the local and the team document, as the
// instance's root reads it: the root's own value, else the build system's, else its instance default. Both
// layers are validated through Core (build.projectOptions for the standalone team document and
// build.resolveStoredOptions for the local envelope) before extracting values. An option that has neither
// is left out.
func readDroppedBuildOptions(ctx context.Context, kernel Kernel, prefs buildprefs.LocalStore, root string, instance buildInstance, ids []string) ([]buildDroppedOption, error) {
	if kernel == nil {
		return nil, errors.New("build options kernel is unavailable")
	}
	docs, err := buildprefs.Read(ctx, prefs, root)
	if err != nil {
		return nil, err
	}
	teamDoc, err := kernel.ValidateBuildProjectOptions(ctx, docs.Team)
	if err != nil {
		return nil, err
	}
	storage, err := kernel.ResolveStoredBuildOptions(ctx, teamDoc, docs.Local)
	if err != nil {
		return nil, err
	}
	var local struct {
		Document json.RawMessage `json:"document"`
	}
	if err := json.Unmarshal(storage.Local, &local); err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(local.Document)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, errors.New("build.resolveStoredOptions returned no local document")
	}
	var options []buildDroppedOption
	for _, id := range ids {
		option := buildDroppedOption{id: id}
		option.local, option.hasLocal = storedBuildOptionValue(local.Document, instance.BuildSystemID, instance.Root, id)
		option.team, option.hasTeam = storedBuildOptionValue(teamDoc, instance.BuildSystemID, instance.Root, id)
		if option.hasLocal || option.hasTeam {
			options = append(options, option)
		}
	}
	return options, nil
}

// storedBuildOptionValue is the value document holds for option id of system at root, as text: a string as
// it is, anything else as compact JSON.
func storedBuildOptionValue(document json.RawMessage, system, root, id string) (string, bool) {
	var parsed struct {
		Systems map[string]struct {
			Options          map[string]json.RawMessage            `json:"options"`
			InstanceDefaults map[string]json.RawMessage            `json:"instanceDefaults"`
			Instances        map[string]map[string]json.RawMessage `json:"instances"`
		} `json:"systems"`
	}
	if len(document) == 0 || json.Unmarshal(document, &parsed) != nil {
		return "", false
	}
	entry, ok := parsed.Systems[system]
	if !ok {
		return "", false
	}
	for _, values := range []map[string]json.RawMessage{entry.Instances[root], entry.Options, entry.InstanceDefaults} {
		raw, ok := values[id]
		if !ok {
			continue
		}
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return text, true
		}
		var compact bytes.Buffer
		if json.Compact(&compact, raw) != nil {
			return string(raw), true
		}
		return compact.String(), true
	}
	return "", false
}

// clearDroppedBuildOptions removes this machine's values of the dropped options, one Core edit each, then
// reads the documents again: an option whose value is also in the project's shared file stays listed.
func (a *App) clearDroppedBuildOptions(p *project) {
	e := &p.build.options
	instance := p.buildInstanceByID(e.instance)
	if !e.open || e.saving || p.build.optionSaving || instance == nil {
		return
	}
	var changes []buildOptionChange
	ids := make([]string, 0, len(e.dropped))
	for _, option := range e.dropped {
		ids = append(ids, option.id)
		if option.hasLocal {
			changes = append(changes, buildOptionChange{optionID: option.id})
		}
	}
	if len(changes) == 0 {
		return
	}
	e.saving, e.failure = true, ""
	p.build.optionSaving = true
	session, kernel, prefs, root, target := e.session, a.kernel, a.buildPrefsStore(), p.root, *instance
	a.saveBuildOptionChanges(p, instance, changes, nil, func(_ json.RawMessage, err error) {
		a.finishBuildLocalWrite(p)
		if err != nil {
			if safeErr := buildLogError(err); safeErr != nil {
				a.operationFailed("build_options_clear_dropped", safeErr)
			}
			// log-exempt: 用户取消：取消清除已弃用构建选项不记为操作失败。
		}
		e := &p.build.options
		if !e.open || e.session != session {
			return
		}
		e.saving = false
		if err != nil {
			e.failure = err.Error()
			return
		}
		a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
			values, err := readDroppedBuildOptions(ctx, kernel, prefs, root, target, ids)
			if err != nil {
				if safeErr := buildLogError(err); safeErr != nil {
					a.backgroundFailedIn(ctx, "build_options_dropped", safeErr)
				}
				// log-exempt: 用户取消：取消或关闭项目后放弃重新读取已弃用构建选项，不记为后台故障。
			}
			return func(a *App) {
				if e := &p.build.options; e.open && e.session == session && err == nil {
					e.dropped = values
				}
			}
		})
	})
}

// buildRuntimeSection declares the Runtime section of a build system's options dialog.
func (a *App) buildRuntimeSection(language i18n.Language, e *buildOptionsEditor) {
	if !e.runtimesLoaded || len(e.runtimes) == 0 {
		return
	}
	ui.Part("runtime")
	ui.Column().FillWidth().Gap(6).MarginTop(6).Children(func() {
		a.buildRuntimeRows(language, e)
	})
}

// buildRuntimeRows declares the Runtime section's heading, its rows and its help.
func (a *App) buildRuntimeRows(language i18n.Language, e *buildOptionsEditor) {
	ui.Row().FillWidth().Items(ui.Center).Gap(4).Children(func() {
		a.buildOptionsHeading(i18n.Shared(language, "desktop.build.runtimeHeading"))
		ui.Spacer()
		ui.Part("toolchains")
		if ui.Button(i18n.Shared(language, "desktop.build.openToolchains")).Ghost().Small().Clicked() {
			ui.After(func() { a.openSettingsPage(surfaceButton, settingsToolchainsPage) })
		}
	})
	for index, runtime := range e.runtimes {
		ui.KeyInt(index)
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Text(runtime.name).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis().Shrink(0).MaxWidth(120)
			if runtime.failure != "" {
				ui.Text(runtime.failure).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger).Ellipsis().Shrink(1).MinWidth(0)
				return
			}
			ui.Text(runtime.executable).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer()
			ui.Text(buildExecutionSourceLabel(language, runtime.source)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(0).MaxWidth(160)
		})
	}
	ui.Wrap(i18n.Shared(language, "desktop.build.runtimeHelp")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
}

// buildExecutionSourceLabel names where an executable was found: the toolchain's version and resolver
// layer, the environment variable, the system PATH, the plugin's setting or the project's wrapper.
func buildExecutionSourceLabel(language i18n.Language, source buildExecutionSource) string {
	switch source.Kind {
	case "toolchain":
		parts := []string{}
		if source.Version != "" {
			parts = append(parts, source.Version)
		}
		if source.Layer != "" {
			parts = append(parts, settingswindow.ToolchainLayerLabel(language, source.Layer))
		}
		return strings.Join(parts, " · ")
	case "environment":
		return i18n.SharedFormat(language, "desktop.build.sourceEnvironment", map[string]string{"variable": source.Variable})
	case "command":
		return i18n.Shared(language, "desktop.build.sourcePath")
	case "setting":
		return i18n.Shared(language, "desktop.build.sourceSetting")
	case "projectFile":
		return i18n.Shared(language, "desktop.build.sourceProjectFile")
	default:
		return ""
	}
}

// buildDroppedOptionsSection declares the notice of saved options the build system no longer declares.
func (a *App) buildDroppedOptionsSection(language i18n.Language, p *project, ready bool) {
	e := &p.build.options
	if len(e.dropped) == 0 {
		return
	}
	ui.Part("dropped")
	ui.Column().FillWidth().Gap(6).MarginTop(6).Children(func() {
		a.buildDroppedOptionRows(language, p, ready)
	})
}

// buildDroppedOptionRows declares the notice, one row a dropped option, and Clear when this machine
// holds a value.
func (a *App) buildDroppedOptionRows(language i18n.Language, p *project, ready bool) {
	e := &p.build.options
	ui.Row().FillWidth().Items(ui.Start).Gap(6).Children(func() {
		ui.Icon(icons.Info).Size(14, 14).Color(a.colors.Warning).Shrink(0)
		ui.Wrap(i18n.Shared(language, "desktop.build.droppedOptions")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Shrink(1).MinWidth(0)
	})
	local := false
	for index, option := range e.dropped {
		ui.KeyInt(index)
		value := option.local
		if !option.hasLocal {
			value = option.team
		}
		ui.Column().FillWidth().Gap(2).Children(func() {
			ui.Text(option.id + " = " + value).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis()
			if option.hasTeam {
				ui.Text(i18n.SharedFormat(language, "desktop.build.droppedInTeam", map[string]string{"file": buildTeamOptionsFile})).
					FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
			}
		})
		local = local || option.hasLocal
	}
	if !local {
		return
	}
	ui.Row().FillWidth().Children(func() {
		ui.Spacer()
		ui.Part("clear-dropped")
		if ui.Button(i18n.Shared(language, "desktop.build.clearDropped")).Outline().Small().Disabled(!ready || p.build.optionSaving).Clicked() {
			ui.After(func() {
				a.performed("build.options.clearDropped", surfaceButton)
				a.clearDroppedBuildOptions(p)
			})
		}
	})
}
