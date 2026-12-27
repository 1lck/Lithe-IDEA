package workbench

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/ui"
)

var errRunRuntimeMissing = errors.New("the requested runtime version is unavailable")

// The saved value only identifies a version. The installation paths come
// exclusively from the local toolchain catalog and never from a project file.
type applicationRuntimes struct {
	cancel         context.CancelFunc
	projectVersion string
	versions       []string
	homes          map[string]string
}

func (r *applicationRuntimes) collect(items []toolInstall) {
	r.versions = []string{""}
	r.homes = map[string]string{}
	for _, item := range items {
		if item.Version == "" || !filepath.IsAbs(item.Home) || r.homes[item.Version] != "" {
			continue
		}
		r.versions = append(r.versions, item.Version)
		r.homes[item.Version] = item.Home
	}
}

func (a *App) loadApplicationRuntimes(p *project, f *runConfigForm, tool string) {
	if a.project != p || !f.open || f.runtimes != nil || p.remote != nil || !p.trust.allowed() {
		return
	}
	root := p.root
	r := &applicationRuntimes{}
	f.runtimes = r
	r.cancel = a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		choice, projectErr := a.resolveToolchainSelection(ctx, root, ".", tool, "")
		lists, err := a.loadProjectTools(ctx, []string{tool})
		return func(a *App) {
			if !f.open || f.runtimes != r {
				return
			}
			r.cancel = nil
			if projectErr == nil {
				r.projectVersion = choice.Version
			} else if !errors.Is(projectErr, context.Canceled) {
				a.backgroundFailed("run_configuration_project_runtime", projectErr)
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				a.backgroundFailed("run_configuration_runtime_discovery", err)
			}
			r.collect(lists[tool].Installations)
		}
	})
}

func (a *App) drawApplicationRuntimes(p *project, f *runConfigForm, id, label, projectLabel string, ready bool) {
	language := a.language()
	value := f.texts[id]
	if projectLabel == "" {
		projectLabel = i18n.Shared(language, "desktop.runConfig.projectRuntime")
	}
	choices := []string{""}
	r := f.runtimes
	loading := r != nil && r.cancel != nil
	if r != nil && !loading {
		choices = r.versions
		if r.projectVersion != "" {
			projectLabel += "  " + r.projectVersion
		}
	}
	if *value != "" && !slices.Contains(choices, *value) {
		choices = append(slices.Clone(choices), *value)
	}
	name := func(version string) string {
		if version == "" {
			return projectLabel
		}
		if r == nil || loading {
			return version
		}
		if home := r.homes[version]; home != "" {
			return version + "  " + home
		}
		return i18n.SharedFormat(language, "desktop.runConfig.runtimeMissing", map[string]string{"name": version})
	}
	box := ui.Select(value, choices, name).Label(label).Grow(1).Basis(0).MinWidth(0).Disabled(!ready || loading || r == nil)
	if box.Changed() {
		a.markRunConfigFormEdited(p, f)
	}
}

// Match the requested version against the project first, then current local
// installations. Verify again after resolving the fixed tool in case an
// installation was replaced. Never fall back silently to another version.
func (a *App) resolveRunRuntime(ctx context.Context, root, directory string, exe core.RunPlanExecutable) (core.ToolchainSelection, error) {
	choice, err := a.resolveToolchainSelection(ctx, root, directory, exe.Toolchain, "")
	if exe.RuntimeVersion == "" || err == nil && choice.Version == exe.RuntimeVersion {
		return choice, err
	}
	var empty core.ToolchainSelection
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	lists, listErr := a.loadProjectTools(ctx, []string{exe.Toolchain})
	if listErr != nil {
		return empty, errors.Join(err, listErr)
	}
	var r applicationRuntimes
	r.collect(lists[exe.Toolchain].Installations)
	home := r.homes[exe.RuntimeVersion]
	if home == "" {
		return empty, errRunRuntimeMissing
	}
	manifests, _, readErr := a.usableToolchainManifests(ctx, "run_configuration_runtime_discovery")
	if readErr != nil {
		return empty, readErr
	}
	fixed := &core.ToolchainFixed{Home: home}
	selection, err := toolchain.Resolve(ctx, a.kernel, root, directory, exe.Toolchain, "", fixed, manifests, a.toolchainOptions(root))
	if err != nil {
		return empty, err
	}
	if selection.Version != exe.RuntimeVersion {
		return empty, errRunRuntimeMissing
	}
	return selection, nil
}
