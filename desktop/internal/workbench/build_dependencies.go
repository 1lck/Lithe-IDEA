package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/ui"
)

// The Build tool window lists each project's dependencies under its node, and the whole
// build's under the group, for the scopes the build system declares (Core places the nodes,
// build.modelTree). The build plugin says how to get them: Core plans the
// command or the provider request (build.dependencyPlan) and decodes the answer into a
// bounded tree (build.decodeDependencies); the window only runs, shows and navigates. A
// dependency row opens and closes its children; a double click opens the project's build file.

// buildDependencyKernel is the part of Core the dependency tree uses.
type buildDependencyKernel interface {
	PlanBuildDependencies(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildPlanRequest) (core.BuildPlan, error)
	DecodeBuildDependencies(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildDecodeDependenciesRequest) (core.BuildDependencyTree, error)
}

// buildDependencies is the tree of one project of one build instance.
type buildDependencies struct {
	loading bool
	failed  string
	tree    core.BuildDependencyTree
	// open are the rows shown opened, by their path of indexes ("0/3/1").
	open map[string]bool
	// cachedRows caches the flattened visible rows until open or tree changes.
	cachedRows []buildDependencyRow
	rowsDirty  bool
	// generation rejects a load a reload replaced.
	generation uint64
	// instanceID, cancel, and slots bind an in-flight dependency load to its producer inputs.
	instanceID string
	cancel     context.CancelFunc
	slots      []core.BuildModelInputSlot
}

// buildDependencyKey names the tree of project (empty for the whole build) of instance.
func buildDependencyKey(instance, project string) string { return instance + "\x00" + project }

// dependenciesOf is the tree of projectID (the whole build when empty) of instance, loading it
// the first time it is asked for.
func (a *App) dependenciesOf(p *project, instance *buildInstance, projectID string) *buildDependencies {
	if p.build.dependencies == nil {
		p.build.dependencies = map[string]*buildDependencies{}
	}
	key := buildDependencyKey(instance.ID, projectID)
	deps := p.build.dependencies[key]
	if deps == nil {
		deps = &buildDependencies{open: map[string]bool{}, rowsDirty: true, instanceID: instance.ID}
		p.build.dependencies[key] = deps
		a.loadBuildDependencies(p, instance, projectID, deps, false)
	}
	return deps
}

// reloadBuildDependencies forgets every loaded tree, for a reloaded model.
func (p *project) reloadBuildDependencies() {
	for _, deps := range p.build.dependencies {
		deps.generation++
		if deps.cancel != nil {
			cancel := deps.cancel
			deps.cancel = nil
			cancel()
		}
	}
	p.build.dependencies = nil
}

// loadBuildDependencies loads the tree of projectID into deps off the window thread.
func (a *App) loadBuildDependencies(p *project, instance *buildInstance, projectID string, deps *buildDependencies, refresh bool) {
	coreKernel := a.kernel
	kernel, ok := coreKernel.(buildDependencyKernel)
	if !ok {
		return
	}
	messages := a.text.Build
	var selection *core.BuildSelection
	if projectID != "" {
		project, found := buildProjectByID(instance.Model, projectID)
		if !found {
			deps.failed = a.text.Errors.Core("unknown project")
			return
		}
		selection = &core.BuildSelection{Name: project.Name, Path: project.Path}
	}
	deps.loading, deps.failed = true, ""
	deps.generation++
	generation := deps.generation
	if deps.cancel != nil {
		deps.cancel()
		deps.cancel = nil
	}
	captured := *instance
	inputCapture := p.captureBuildModelInputs(captured)
	deps.instanceID = captured.ID
	deps.slots = inputCapture.slots
	lifetime, cancel := context.WithCancel(p.ctx)
	deps.cancel = cancel
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		defer cancel()
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		unregister := context.AfterFunc(lifetime, stop)
		defer unregister()
		boundCtx, releaseInputs, _, bindErr := bindBuildModelInputs(ctx, inputCapture)
		if bindErr != nil {
			// log-exempt: 用户取消：共享构建模型输入已变更，放弃过期依赖加载。
			return func(a *App) {
				if deps.generation != generation {
					return
				}
				deps.loading = false
				deps.cancel = nil
			}
		}
		defer releaseInputs()
		tree, err := a.buildDependencyTreeWithInputs(boundCtx, p, captured, coreKernel, kernel, selection, messages, refresh, inputCapture)
		return func(a *App) {
			if deps.generation != generation {
				return
			}
			deps.loading = false
			deps.cancel = nil
			if errors.Is(err, errBuildModelInputsRevoked) || !inputCapture.isCurrent() {
				// log-exempt: 用户取消：共享构建模型输入已变更，放弃过期依赖加载结果。
				return
			}
			if err != nil {
				a.operationFailed("build_dependencies", err)
				deps.failed = a.launchFailureText(err)
				return
			}
			deps.tree = tree
			deps.rowsDirty = true
		}
	})
}

// buildDependencyTree plans, runs and decodes one dependency request, by the source the
// dependency declaration names. A command plan has no plugin process to log it, so the host
// records it as the plugin's lithe/build/dependencies operation, at the stages
// buildCommandStage describes; a provider request is the plugin's own to log.
func (a *App) buildDependencyTree(ctx context.Context, p *project, instance buildInstance, execKernel Kernel, kernel buildDependencyKernel, selection *core.BuildSelection, messages i18n.BuildMessages, refresh bool) (core.BuildDependencyTree, error) {
	return a.buildDependencyTreeWithInputs(ctx, p, instance, execKernel, kernel, selection, messages, refresh, buildModelInputCapture{})
}

func (a *App) buildDependencyTreeWithInputs(ctx context.Context, p *project, instance buildInstance, execKernel Kernel, kernel buildDependencyKernel, selection *core.BuildSelection, messages i18n.BuildMessages, refresh bool, inputCapture buildModelInputCapture) (core.BuildDependencyTree, error) {
	attempt := core.StartPluginAttempt(instance.PluginID, core.OperationBuildDependencies, core.OriginOf(ctx).Operation)
	defer attempt.Abandon()
	fail := func(stage core.PluginStage, err error) (core.BuildDependencyTree, error) {
		a.plugins.EndAttempt(ctx, attempt, stage, err)
		return core.BuildDependencyTree{}, err
	}
	// The declaration's source decides: a system with a provider process may still read its
	// tree with a command, which needs the host's output file and the host's operation record.
	provider := instance.System.Dependencies != nil && instance.System.Dependencies.Source == "provider"
	modelInputs, err := resolveBuildModelInputs(ctx, execKernel, inputCapture)
	if err != nil {
		if provider {
			return core.BuildDependencyTree{}, err
		}
		return fail(core.StagePlan, err)
	}
	execution, err := a.resolveBuildExecutableWithTools(ctx, execKernel, p, instance, messages, nil)
	if err != nil {
		if provider {
			return core.BuildDependencyTree{}, err
		}
		return fail(core.StageResolve, err)
	}
	// The package directory expands ${pluginDir} in a dependency command.
	request := core.BuildPlanRequest{Root: instance.Root, Options: instance.Options, PluginDirectory: instance.PackageDirectory, WorkspaceRoot: p.root, Project: selection, ModelInputs: modelInputs, ProjectCodeAllowed: p.trust.allowed()}
	decode := core.BuildDecodeDependenciesRequest{WorkspaceRoot: p.root, Root: instance.Root}
	if selection != nil {
		decode.Project = selection.Path
	}
	if provider {
		if execution.Executable != "" {
			request.Tool = &core.BuildTool{Executable: execution.Executable, Environment: execution.Environment}
		}
		request.Refresh = refresh
		plan, err := kernel.PlanBuildDependencies(ctx, instance.Manifest, instance.BuildSystemID, request)
		if err != nil {
			return core.BuildDependencyTree{}, err
		}
		if plan.Provider == nil {
			return core.BuildDependencyTree{}, errors.New("the build system answered with a command plan")
		}
		client, err := a.buildProvider(ctx, execKernel, p, instance)
		if err != nil {
			return core.BuildDependencyTree{}, err
		}
		operation, err := client.Execute(ctx, plan.Provider.Method, plan.Provider.Params, int(buildRequestTimeout/time.Millisecond))
		if err != nil {
			return core.BuildDependencyTree{}, err
		}
		stopCancel := attachBuildProviderCancel(ctx, a, p, client, operation)
		defer stopCancel()
		result, err := operation.Wait(ctx)
		if err != nil {
			return core.BuildDependencyTree{}, err
		}
		if !inputCapture.isCurrent() {
			return core.BuildDependencyTree{}, errBuildModelInputsRevoked
		}
		decode.Result = result
		tree, err := kernel.DecodeBuildDependencies(ctx, instance.Manifest, instance.BuildSystemID, decode)
		if err != nil {
			return core.BuildDependencyTree{}, err
		}
		if !inputCapture.isCurrent() {
			return core.BuildDependencyTree{}, errBuildModelInputsRevoked
		}
		return tree, nil
	}
	// A command may write its tree to a file the host allocates in the plugin's state.
	state := buildStateDirectory(a.plugins.Root, p.root, instance)
	if err := os.MkdirAll(state, 0o700); err != nil {
		return fail(core.StagePlan, err)
	}
	file, err := os.CreateTemp(state, "dependencies-*.json")
	if err != nil {
		return fail(core.StagePlan, err)
	}
	outputFile := file.Name()
	_ = file.Close()
	_ = os.Remove(outputFile)
	defer os.Remove(outputFile)
	request.OutputFile = outputFile
	plan, err := kernel.PlanBuildDependencies(ctx, instance.Manifest, instance.BuildSystemID, request)
	if err != nil {
		return fail(core.StagePlan, err)
	}
	if plan.Provider != nil {
		return fail(core.StagePlan, errors.New("the build system answered with a provider request"))
	}
	return a.commandDependencies(ctx, p, instance, kernel, attempt, plan, execution, decode, outputFile)
}

// commandDependencies runs a command plan and decodes what it printed or wrote, and ends the
// command's attempt with the result.
func (a *App) commandDependencies(ctx context.Context, p *project, instance buildInstance, kernel buildDependencyKernel, attempt *core.PluginAttempt, plan core.BuildPlan, execution buildExecution, decode core.BuildDecodeDependenciesRequest, outputFile string) (core.BuildDependencyTree, error) {
	workingDirectory := filepath.Join(p.root, filepath.FromSlash(plan.WorkingDirectory))
	toFile := plan.Output == "outputFile" && outputFile != ""
	output, runErr := captureBuildProcess(ctx, execution.Executable, plan.Arguments, workingDirectory, applyToolchainSelection(plan.Environment, execution.selection()), !toFile, nil)
	runErr = withBuildOutput(runErr, output.combined)
	if toFile {
		decode.OutputFile = outputFile
	} else {
		decode.Output = output.stdout
	}
	tree, err := kernel.DecodeBuildDependencies(ctx, instance.Manifest, instance.BuildSystemID, decode)
	if err != nil {
		err = errors.Join(runErr, err)
		a.plugins.EndAttempt(ctx, attempt, buildCommandStage(runErr), err)
		return core.BuildDependencyTree{}, err
	}
	a.plugins.EndAttempt(ctx, attempt, buildCommandStage(runErr), runErr)
	return tree, runErr
}

// buildDependencyRow is one shown row of a tree: its node, depth, preformatted label and path of indexes.
type buildDependencyRow struct {
	node  *core.BuildDependency
	depth int
	path  string
	label string
}

// shownRows lists the rows of the opened part of the tree, in order, reusing a cached slice
// until the open set or loaded tree changes.
func (deps *buildDependencies) shownRows() []buildDependencyRow {
	if !deps.rowsDirty && deps.cachedRows != nil {
		return deps.cachedRows
	}
	rows := deps.cachedRows[:0]
	var walk func(nodes []core.BuildDependency, depth int, prefix string)
	walk = func(nodes []core.BuildDependency, depth int, prefix string) {
		for i := range nodes {
			path := prefix + strconv.Itoa(i)
			rows = append(rows, buildDependencyRow{
				node:  &nodes[i],
				depth: depth,
				path:  path,
				label: dependencyLabel(&nodes[i]),
			})
			if deps.open[path] {
				walk(nodes[i].Children, depth+1, path+"/")
			}
		}
	}
	walk(deps.tree.Dependencies, 0, "")
	if rows == nil {
		rows = []buildDependencyRow{}
	}
	deps.cachedRows = rows
	deps.rowsDirty = false
	return deps.cachedRows
}

// dependencyLabel is a dependency as group:name:version.
func dependencyLabel(d *core.BuildDependency) string {
	parts := make([]string, 0, 3)
	if d.Group != "" {
		parts = append(parts, d.Group)
	}
	parts = append(parts, d.Name)
	if d.Version != "" {
		parts = append(parts, d.Version)
	}
	return strings.Join(parts, ":")
}

// openBuildFile opens the build file of projectID (of the instance's root when it is empty).
func (a *App) openBuildFile(p *project, instance *buildInstance, projectID string) {
	if path := buildFileOf(p, instance, projectID); path != "" {
		a.performed("build.dependencies.openBuildFile", surfaceButton)
		a.openFile(p, path)
	}
}

// buildFileOf is the build file of projectID (of the instance's root when it is empty): the
// first of the build system's detection markers found in its directory, or "" when none is.
// A model's project path is relative to the build root or absolute inside the workspace, and
// the build root is relative to the workspace.
func buildFileOf(p *project, instance *buildInstance, projectID string) string {
	directory := filepath.FromSlash(instance.Root)
	if project, ok := buildProjectByID(instance.Model, projectID); ok && project.Path != "" {
		if path := filepath.FromSlash(project.Path); filepath.IsAbs(path) {
			directory = path
		} else {
			directory = filepath.Join(directory, path)
		}
	}
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(p.root, filepath.FromSlash(directory))
	}
	for _, marker := range instance.System.Markers {
		path := filepath.Join(directory, filepath.FromSlash(marker))
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// appendBuildDependencyRows appends the rows of a Dependencies section of the build tree at
// level for projectID of the instance at index, reusing cached dependency rows when unchanged.
func (a *App) appendBuildDependencyRows(rows []buildRow, p *project, index int, projectID string, level int) []buildRow {
	instance := &p.build.instances[index]
	language := a.language()
	deps := a.dependenciesOf(p, instance, projectID)
	status := buildRow{kind: buildRowEmpty, dependencies: true, project: projectID, instance: index, level: level}
	switch {
	case deps.loading:
		status.label, status.loading = i18n.Shared(language, "native.loadingDependencies.variant2"), true
		return append(rows, status)
	case deps.failed != "":
		status.label, status.warning = i18n.Shared(language, "native.couldNotLoadDependencies")+": "+deps.failed, true
		return append(rows, status)
	case len(deps.tree.Dependencies) == 0:
		status.label = i18n.Shared(language, "native.noDependencies")
		return append(rows, status)
	}
	for _, row := range deps.shownRows() {
		rows = append(rows, buildRow{
			kind: buildRowDependency, label: row.label, detail: row.node.Scope, instance: index,
			level: level + row.depth, path: row.path, leaf: len(row.node.Children) == 0, project: projectID,
		})
	}
	return rows
}

// buildDependencyRow declares one dependency: its arrow, icon, name and scope. A click opens or
// closes its children; a double click opens the project's build file.
func (a *App) buildDependencyRow(row ui.ListRow, p *project, instance *buildInstance, spec buildRow) {

	deps := a.dependenciesOf(p, instance, spec.project)
	element := a.buildTreeRowElement(row, spec)
	toggled := a.buildArrow(spec.label, !spec.leaf, deps.open[spec.path])
	ui.Icon(fileicons.ForBuildNode(fileicons.BuildDependency, a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0)
	ui.Text(spec.label).FontSize(treeFontSize).Color(treelist.Text(a.colors.Dark)).Ellipsis().Shrink(1).MinWidth(0)
	if spec.detail != "" {
		ui.Text(spec.detail).FontSize(treeFontSize - 1).Color(a.colors.Subtle).Shrink(0)
	}
	ui.Spacer()
	switch {
	case element.DoubleClicked():
		ui.After(func() {
			if a.project != p {
				return
			}
			a.openBuildFile(p, instance, spec.project)
		})
	case !spec.leaf && (toggled || element.Clicked()):
		path := spec.path
		ui.After(func() {
			if a.project != p {
				return
			}
			deps.open[path] = !deps.open[path]
			deps.rowsDirty = true
		})
	}
	a.buildDependencyMenu(element, p, instance, spec.project)
}
