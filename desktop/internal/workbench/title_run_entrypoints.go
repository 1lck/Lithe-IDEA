package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Run and Debug on Current File start the entrypoint a build provider finds in the open file, such as a
// Java class with a main method that no build file names (#2104). A build system that declares
// a run with entrypoints (buildProviders 1) answers lithe/build/runEntrypoints for a file; Core
// plans the request and checks the answer. Before writing a new local configuration, the host asks
// Core runConfig.selectContextConfiguration to reuse an existing effective configuration (local,
// project or generated, preferring the selected and edited entries and skipping disabled or
// unavailable ones). Only when nothing matches is the first entrypoint saved as a local run
// configuration named after it, selected in the title bar and started like any provider run.

// entrypointCandidate is one detected instance that may find an entrypoint in the file.
type entrypointCandidate struct {
	index        int
	instance     buildInstance
	inputCapture buildModelInputCapture
}

// entrypointFound is the entrypoint a candidate found, with the model project it starts in.
type entrypointFound struct {
	instance     buildInstance
	inputCapture buildModelInputCapture
	entry        core.BuildRunEntrypoint
	project      core.BuildProject
}

// A queued Run or Debug must still refer to the same open file and contents.
// Keep identifiers only, so waiting for a provider cannot retain a closed editor.
type currentFileTarget struct {
	id, revision int
	path         string
}

func (t currentFileTarget) matches(p *project) bool {
	doc := p.selectedDocument(p.docs.group)
	return doc != nil && doc.id == t.id && doc.path == t.path && doc.view.Revision() == t.revision
}

// performCurrentFileAction asks the build providers whose instance holds the open file for its
// entrypoints, innermost instance first, and starts the first that supports the action. An instance's model is
// loaded first, since the configuration names the model's project; a press waits for it as a
// press on a configuration does.
func (a *App) performCurrentFileAction(p *project, action titleAction) {
	connection, connected := captureWorkspaceConnection(p)
	if !connected {
		return
	}
	doc := p.selectedDocument(p.docs.group)
	var target currentFileTarget
	if doc != nil {
		target = currentFileTarget{id: doc.id, revision: doc.view.Revision(), path: doc.path}
	}
	if p.safeMode() {
		a.askToTrustProject(p, func() {
			if target.matches(p) {
				a.performCurrentFileAction(p, action)
			}
		})
		return
	}
	s := &p.runConfigs
	if s.findingEntrypoint {
		return
	}
	if doc == nil || doc.path == "" {
		a.runCurrentFileEditorAction(p, doc, action, nil, connection)
		return
	}
	relative, err := filepath.Rel(p.root, doc.path)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		a.runCurrentFileEditorAction(p, doc, action, nil, connection)
		return
	}
	file := filepath.ToSlash(relative)
	if !p.build.loaded {
		s.pendingCurrentFile, s.pendingTarget = action, target
		a.loadBuildSystems(p)
		return
	}
	candidates, err := a.entrypointCandidates(p, p.build.instances, file, action)
	if err != nil {
		a.operationFailed("title_run_current_file", err)
		a.notifyError(a.launchFailureText(err))
		return
	}
	for _, candidate := range candidates {
		instance := &p.build.instances[candidate.index]
		if instance.modelLoading || (!instance.modelLoaded && instance.modelError == "") {
			s.pendingCurrentFile, s.pendingTarget = action, target
			if !instance.modelLoading {
				a.loadBuildModel(p, candidate.index)
			}
			return
		}
	}
	candidates = slices.DeleteFunc(candidates, func(c entrypointCandidate) bool { return !c.instance.modelLoaded })
	if len(candidates) == 0 {
		a.runCurrentFileEditorAction(p, doc, action, nil, connection)
		return
	}
	for i := range candidates {
		candidates[i].inputCapture = p.captureBuildModelInputs(candidates[i].instance)
	}
	if s.loading {
		s.pendingCurrentFile, s.pendingTarget = action, target
		return
	}
	if doc.dirty() || doc.saving || doc.conflicted {
		s.findingEntrypoint = true
		a.saveBeforeClose(p, doc, func(ok bool) {
			s.findingEntrypoint = false
			if ok && a.project == p && target.matches(p) &&
				(connection == nil || connection.IsCurrent()) {
				a.performCurrentFileAction(p, action)
			}
		})
		return
	}
	if action == titleActionRun {
		a.performed("title.run.currentFile", surfaceToolbar)
	}
	s.findingEntrypoint = true
	kernel := a.kernel
	a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		ctx = attachedWorkspaceContext(ctx, connection)
		found, err := a.findEntrypoint(ctx, p, kernel, candidates, file, action)
		cancelled := errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, errBuildModelInputsRevoked)
		return func(a *App) {
			s.findingEntrypoint = false
			// log-exempt: 用户取消：项目关闭或请求取消后没有入口需要启动。
			if cancelled || (connection != nil && !connection.IsCurrent()) {
				return
			}
			if !target.matches(p) {
				if err != nil {
					a.backgroundFailed("title_run_current_file", err)
				}
				return
			}
			if found != nil {
				if !found.inputCapture.isCurrent() {
					// log-exempt: 用户取消：共享构建模型输入已变更，放弃过期入口选择。
					return
				}
				if s.loading {
					s.pendingCurrentFile, s.pendingTarget = action, target
					return
				}
				configs := slices.Clone(s.list)
				preferred, configGen := s.selected, s.generation
				selectionReq, decodeErr := entrypointContextSelectionRequest(*found, configs, preferred, runtime.GOOS == "windows")
				if decodeErr != nil {
					a.backgroundFailed("title_run_current_file", decodeErr)
				}
				s.findingEntrypoint = true
				a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
					id, reused, err := a.selectOrSaveEntrypointConfiguration(attachedWorkspaceContext(ctx, connection), p, kernel, *found, selectionReq)
					cancelled := errors.Is(ctx.Err(), context.Canceled) || !found.inputCapture.isCurrent()
					return func(a *App) {
						s.findingEntrypoint = false
						// log-exempt: 用户取消：项目关闭、请求取消或共享输入变化后没有入口需要启动。
						if cancelled || (connection != nil && !connection.IsCurrent()) {
							return
						}
						if !found.inputCapture.isCurrent() {
							// log-exempt: 用户取消：共享构建模型输入已变更，放弃过期入口启动。
							return
						}
						docChanged := !target.matches(p)
						if err != nil {
							if docChanged {
								a.backgroundFailed("title_run_current_file", err)
								return
							}
							a.operationFailed("title_run_current_file", err)
							a.notifyError(a.launchFailureText(err))
							return
						}
						if reused {
							if docChanged {
								return
							}
							if s.loading {
								s.pendingCurrentFile, s.pendingTarget = action, target
								return
							}
							if s.generation != configGen {
								return
							}
							cfg := s.configuration(id)
							if cfg == nil || cfg.Disabled || cfg.Unavailable() {
								return
							}
							a.chooseTitleConfiguration(p, id)
							if action == titleActionDebug {
								a.titleStart(p, action)
							} else {
								a.runConfiguration(p, id)
							}
							return
						}
						if docChanged {
							a.refreshRunConfigurations(p)
							return
						}
						a.startEntrypointConfiguration(p, id, action)
					}
				})
				return
			}
			if err != nil && action != titleActionDebug {
				a.operationFailed("title_run_current_file", err)
				a.notifyError(a.launchFailureText(err))
				return
			}
			if err != nil {
				a.backgroundFailed("title_run_current_file", err)
			}
			a.runCurrentFileEditorAction(p, doc, action, err, connection)
		}
	})
}

// entrypointCandidates binds Core's indices to the same detection snapshot.
// Only declaration facts cross this synchronous boundary. Model loads and
// provider calls still run separately, after candidate selection.
func (a *App) entrypointCandidates(p *project, instances []buildInstance, file string, action titleAction) ([]entrypointCandidate, error) {
	if len(instances) == 0 {
		return nil, nil
	}
	facts := make([]core.BuildEntrypointInstance, len(instances))
	for index := range instances {
		instance := &instances[index]
		facts[index] = core.BuildEntrypointInstance{Root: instance.Root, Provider: instance.System.Provider}
		for _, run := range instance.System.EntrypointRuns {
			facts[index].EntrypointRuns = append(facts[index].EntrypointRuns, core.BuildEntrypointRun{DebugConfigurationType: run.DebugConfigurationType})
		}
	}
	ctx, cancel := context.WithTimeout(p.ctx, kernelCallTimeout)
	defer cancel()
	indices, err := a.kernel.BuildRunEntrypointCandidates(ctx, file, action == titleActionDebug, facts)
	if err != nil {
		return nil, err
	}
	candidates := make([]entrypointCandidate, 0, len(indices))
	for _, index := range indices {
		candidates = append(candidates, entrypointCandidate{index: index, instance: instances[index]})
	}
	return candidates, nil
}

// findEntrypoint asks each candidate in turn and returns the first entrypoint whose project the
// candidate's model lists. A candidate that fails does not stop the others; its error is
// returned only when no candidate found anything.
func (a *App) findEntrypoint(ctx context.Context, p *project, kernel Kernel, candidates []entrypointCandidate, file string, action titleAction) (*entrypointFound, error) {
	var failures []error
	for _, candidate := range candidates {
		entries, err := a.runEntrypoints(ctx, p, kernel, candidate.instance, file, action, candidate.inputCapture)
		if errors.Is(err, errBuildModelInputsRevoked) {
			return nil, err
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if !candidate.inputCapture.isCurrent() {
			return nil, errBuildModelInputsRevoked
		}
		if len(entries) == 1 {
			entry := entries[0]
			if entry.ProjectIndex == nil || *entry.ProjectIndex < 0 || *entry.ProjectIndex >= len(candidate.instance.Model.Projects) {
				failures = append(failures, errors.New("invalid entrypoint project index"))
				continue
			}
			project := candidate.instance.Model.Projects[*entry.ProjectIndex]
			return &entrypointFound{instance: candidate.instance, inputCapture: candidate.inputCapture, entry: entry, project: project}, nil
		}
	}
	return nil, errors.Join(failures...)
}

// runEntrypoints plans, sends and decodes one instance's lithe/build/runEntrypoints request.
func (a *App) runEntrypoints(ctx context.Context, p *project, kernel Kernel, instance buildInstance, file string, action titleAction, inputCapture buildModelInputCapture) ([]core.BuildRunEntrypoint, error) {
	boundCtx, releaseInputs, _, err := bindBuildModelInputs(ctx, inputCapture)
	if err != nil {
		return nil, err
	}
	defer releaseInputs()
	modelInputs, err := resolveBuildModelInputs(boundCtx, kernel, inputCapture)
	if err != nil {
		return nil, err
	}
	request := core.BuildPlanRequest{Root: instance.Root, Options: instance.Options, PluginDirectory: instance.PackageDirectory, WorkspaceRoot: p.root, File: file, ModelInputs: modelInputs, ProjectCodeAllowed: p.trust.allowed()}
	plan, err := kernel.PlanBuildRunEntrypoints(boundCtx, instance.Manifest, instance.BuildSystemID, request)
	if err != nil {
		return nil, err
	}
	if plan.Provider == nil {
		return nil, errors.New("the build system answered with a command plan")
	}
	client, err := a.buildProvider(boundCtx, kernel, p, instance)
	if err != nil {
		return nil, err
	}
	operation, err := client.Execute(boundCtx, plan.Provider.Method, plan.Provider.Params, int(buildRequestTimeout/time.Millisecond))
	if err != nil {
		return nil, err
	}
	stopCancel := attachBuildProviderCancel(boundCtx, a, p, client, operation)
	defer stopCancel()
	result, err := operation.Wait(boundCtx)
	if err != nil {
		return nil, err
	}
	if !inputCapture.isCurrent() {
		return nil, errBuildModelInputsRevoked
	}
	paths := make([]string, len(instance.Model.Projects))
	for i := range instance.Model.Projects {
		paths[i] = instance.Model.Projects[i].Path
	}
	entries, err := kernel.DecodeBuildRunEntrypoints(boundCtx, instance.Manifest, instance.BuildSystemID, core.BuildDecodeRunEntrypointsRequest{
		Selection: &core.BuildRunEntrypointSelection{Debug: action == titleActionDebug, ProjectPaths: paths},
		Root:      instance.Root, Options: instance.Options, PluginDirectory: instance.PackageDirectory, Result: result, ModelInputs: modelInputs,
	})
	if err != nil {
		return nil, err
	}
	if !inputCapture.isCurrent() {
		return nil, errBuildModelInputsRevoked
	}
	return entries, nil
}

// entrypointContextSelectionRequest builds the Core context selection payload from the
// current effective run configuration list, keeping display order. Only target-less build
// provider configurations matching the discovered plugin, build system, run declaration and
// project ID are offered as candidates.
func entrypointContextSelectionRequest(found entrypointFound, configs []core.RunConfiguration, preferredID string, caseInsensitivePaths bool) (core.RunContextSelectionRequest, error) {
	sourcePath := found.instance.Root
	if sourcePath == "" {
		sourcePath = "."
	}
	var preferred *string
	if preferredID != "" {
		id := preferredID
		preferred = &id
	}
	candidates := make([]core.RunContextCandidate, 0, len(configs))
	var decodeErrs []error
	for _, cfg := range configs {
		ref, ok := cfg.BuildReference()
		if !ok || ref.TargetID != "" {
			continue
		}
		if ref.PluginID != found.instance.PluginID ||
			ref.BuildSystemID != found.instance.BuildSystemID ||
			ref.Run != found.entry.Run ||
			ref.ProjectID != found.project.ID {
			continue
		}
		var symbol *string
		if raw, has := cfg.Extensions[runConfigProviderNamespace]; has && len(raw) > 0 {
			var choices struct {
				Entrypoint string `json:"entrypoint"`
			}
			if err := json.Unmarshal(raw, &choices); err != nil {
				decodeErrs = append(decodeErrs, err)
			} else if choices.Entrypoint != "" {
				ep := choices.Entrypoint
				symbol = &ep
			}
		}
		candPath := ref.Root
		if candPath == "" {
			candPath = "."
		}
		// Core merge.rs rewrites source to "project" or "local" when an entry is edited,
		// so only trust the ID prefix when Source is absent.
		generated := cfg.Source == "generated" || (cfg.Source == "" && strings.HasPrefix(cfg.ID, "generated:"))
		candidates = append(candidates, core.RunContextCandidate{
			ID:         cfg.ID,
			SourcePath: &candPath,
			Symbol:     symbol,
			Generated:  generated,
			Disabled:   cfg.Disabled || cfg.Unavailable(),
		})
	}
	return core.RunContextSelectionRequest{
		SourcePath:           sourcePath,
		Symbol:               found.entry.Entrypoint,
		PreferredID:          preferred,
		CaseInsensitivePaths: caseInsensitivePaths,
		Candidates:           candidates,
	}, errors.Join(decodeErrs...)
}

// selectOrSaveEntrypointConfiguration asks Core whether an existing effective configuration
// matches found before saving a new local configuration. Core selection errors fail instead of
// silently creating a duplicate entry.
func (a *App) selectOrSaveEntrypointConfiguration(ctx context.Context, p *project, kernel Kernel, found entrypointFound, selectionReq core.RunContextSelectionRequest) (id string, reused bool, err error) {
	selectedID, matched, err := kernel.SelectRunContextConfiguration(ctx, selectionReq)
	if err != nil {
		return "", false, err
	}
	if matched {
		return selectedID, true, nil
	}
	id, err = a.saveEntrypointConfiguration(ctx, p, kernel, found)
	if err != nil {
		return "", false, err
	}
	return id, false, nil
}

// saveEntrypointConfiguration has Core save the local configuration that starts found and
// writes it, returning its ID.
func (a *App) saveEntrypointConfiguration(ctx context.Context, p *project, kernel Kernel, found entrypointFound) (string, error) {
	reference := core.RunProviderReference{
		PluginID: found.instance.PluginID, BuildSystemID: found.instance.BuildSystemID, Root: found.instance.Root,
		Run: found.entry.Run, ProjectID: found.project.ID, Execution: "application", UserArguments: []string{},
	}
	id, changes, err := kernel.CreateRunEntrypointConfiguration(ctx, core.RunEntrypointConfigurationRequest{
		Root: p.root, Name: found.entry.Name, Build: reference, Entrypoint: found.entry.Entrypoint,
		Plugins: a.runConfigPlugins(ctx),
	})
	if err != nil {
		return "", err
	}
	if err := a.applyRunConfigChanges(ctx, p.root, changes); err != nil {
		return "", err
	}
	return id, nil
}

// startEntrypointConfiguration makes the saved configuration what the title bar runs and starts
// it once the configurations are read again.
func (a *App) startEntrypointConfiguration(p *project, id string, action titleAction) {
	s := &p.runConfigs
	s.findingEntrypoint = false
	s.temporary = nil
	s.currentFile = false
	s.reveal, s.start, s.startAction = id, id, action
	a.refreshRunConfigurations(p)
}
