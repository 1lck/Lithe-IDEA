package workbench

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

const (
	nativeTestsEvent        = "run.tests.state_changed"
	nativeTestsRunField     = "run"
	nativeTestsStageField   = "stage"
	nativeTestsOutcomeField = "outcome"
)

// recordNativeTest correlates the host lifecycle with the run ID returned over RPC.
// Fields contain fixed states and the host-generated ID, never selectors or runner output.
func (a *App) recordNativeTest(runID, stage, outcome string) {
	if runID == "" {
		return
	}
	fields := map[string]any{nativeTestsRunField: runID, nativeTestsStageField: stage}
	if outcome != "" {
		fields[nativeTestsOutcomeField] = outcome
	}
	a.emit(core.LevelInfo, nativeTestsEvent, fields)
}

// StartPluginTests admits the exact contribution in the window owning root.
// Selection IDs resolve against this instance's model, never against the default build system.
func (w pluginWorkbench) StartPluginTests(ctx context.Context, root string, source *pluginservice.NativeTestSource) (string, error) {
	id, err := onWindow(w.app, ctx, func(a *App) (string, error) {
		p, err := a.projectAt(root)
		if err != nil {
			return "", err
		}
		if p.remote != nil {
			return "", hostError("plugin.host.authorityUnsupported", "Tests require a local workspace.")
		}
		if p.safeMode() {
			return "", hostError(pluginservice.CodePermissionDenied, "Running tests requires a trusted workspace.")
		}
		if !source.Live() {
			return "", hostError(pluginservice.CodeContextExpired, "The test session ended.")
		}
		if p.tests.running || p.tests.feedback {
			return "", hostError(pluginservice.CodeBusy, "Tests are already running.")
		}
		selection := testSelection{source: source, suite: source.Suite, caseName: source.Case}
		if source.Runner != "" {
			selection.runnerProject = source.Project
			a.startBuildTests(p, selection)
			if !p.tests.running {
				return "", hostError(pluginservice.CodePreconditionFailed, "The test runner is unavailable.")
			}
			return p.tests.runID, nil
		}
		for i := range p.build.instances {
			instance := &p.build.instances[i]
			if instance.PluginID != source.PluginID() || instance.BuildSystemID != source.BuildSystemID || instance.Root != source.Root || instance.System.Test == nil {
				continue
			}
			selection.instanceID = instance.ID
			selection.projects = buildModelProjectPaths(instance.Model)
			if source.Project != "" {
				project, ok := buildProjectByID(instance.Model, source.Project)
				if !ok {
					return "", hostError(pluginservice.CodeNotFound, "The requested test project is unavailable.")
				}
				selection.project = buildProjectSelection(project)
			}
			if source.Target != "" {
				target, ok := buildTargetByID(instance.Model, source.Target)
				if !ok || target.ProjectID != source.Project {
					return "", hostError(pluginservice.CodePreconditionFailed, "The target must belong to the selected project.")
				}
				selection.target = &core.BuildSelection{Name: target.Name, Path: target.Path, Tags: target.Tags, Properties: target.Properties}
			}
			a.startBuildTests(p, selection)
			if !p.tests.running {
				return "", hostError(pluginservice.CodePreconditionFailed, "The test instance is unavailable.")
			}
			return p.tests.runID, nil
		}
		return "", hostError(pluginservice.CodeNotFound, "The calling plugin has no matching test instance.")
	})
	var rejection *pluginservice.HostError
	if errors.As(err, &rejection) {
		w.app.operationRejectedIn(ctx, "tests.start", rejection.Code)
	}
	return id, err
}

// executePluginRunner reports progress through the same bounded console. Only the final
// canonical result enters the tree, using the same decoder and verdict rules as build tests.
func (a *App) executePluginRunner(ctx context.Context, p *project, selection testSelection, generation uint64, runID string) func(*App) {
	// The plugin protocol has already decoded each JSON message into a UTF-8 string.
	decoder := newOutputDecoder(a.kernel, core.OutputEncodingPolicy{Setting: "utf-8"})
	code, report, err := selection.source.Run(ctx, runID, selection.runnerProject, selection.suite, selection.caseName, func(line string) {
		a.streamTestOutput(p, generation, decoder, line+"\n")
	})
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	results, err := a.kernel.DecodeInlineTestResults(ctx, report)
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	return func(a *App) {
		a.finishTestRun(p, generation, selection, results, core.BuildTestTermination{Kind: "exited", ExitCode: &code})
	}
}

// completePluginTest releases the owned task before running the completion callback. Its
// result pages stay scoped to that callback even if the user starts a subsequent run.
func (a *App) completePluginTest(p *project, outcome string) {
	s := &p.tests
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.release != nil {
		s.release()
		s.release = nil
	}
	if s.last == nil || s.last.source == nil || s.runID == "" {
		return
	}
	source, id, cases := s.last.source, s.runID, s.results.Tests
	a.recordNativeTest(id, "finished", outcome)
	s.runID = ""
	if !source.Live() {
		return
	}
	s.feedback = true
	a.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
		docs, err := source.Finish(ctx, id, outcome, cases)
		return func(a *App) {
			p.tests.feedback = false
			if err != nil {
				a.operationFailed("tests.feedback", err)
				return
			}
			if !source.Live() {
				return
			}
			for _, id := range docs {
				d := p.publicDocument(id)
				if d == nil {
					// Compatibility fallback for older numeric handles until all editor/registerProviders
					// callers switch to documentPublicID (#2696); remove once #2696 lands.
					if n, err := strconv.Atoi(id); err == nil {
						d = p.docs.find(n)
					}
				}
				if d != nil {
					a.scheduleEditorActions(p, d)
				}
			}
		}
	})
}
