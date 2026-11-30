package workbench

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// StartPluginTests admits the exact contribution in the window owning root.
// Selection IDs resolve against this instance's model, never against the default build system.
func (w pluginWorkbench) StartPluginTests(ctx context.Context, root string, source *pluginservice.NativeTestSource) (string, error) {
	return onWindow(w.app, ctx, func(a *App) (string, error) {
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
		if p.tests.running {
			return "", hostError(pluginservice.CodeBusy, "Tests are already running.")
		}
		selection := testSelection{source: source, suite: source.Suite, caseName: source.Case}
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
	s.runID = ""
	if !source.Live() {
		return
	}
	a.background(p, 30*time.Second, func(ctx context.Context) func(*App) {
		docs, err := source.Finish(ctx, id, outcome, cases)
		return func(a *App) {
			if err != nil {
				a.operationFailed("tests.feedback", err)
				return
			}
			if !source.Live() {
				return
			}
			for _, id := range docs {
				if d := p.publicDocument(id); d != nil {
					a.scheduleEditorActions(p, d)
				}
			}
		}
	})
}
