package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type applicationKernel interface {
	RunConfigurationTypes(context.Context, *core.RunTypePlugins) ([]core.RunConfigurationType, []core.RunTypeLocalization, error)
	PlanRunConfiguration(context.Context, json.RawMessage, string, string, core.RunConfigurationPlanRequest) (core.BuildPlan, error)
	DecodeApplication(context.Context, core.ApplicationReply) (core.ApplicationResult, error)
}

// An application is bound to one installed version and one trusted workspace.
// A project supplies field data. Only the installed manifest names functions.
type application struct {
	service   *Service
	kernel    applicationKernel
	workspace WorkspaceContext
	installed installedManifest
	key       core.RunTypeKey
}

func (s *Service) application(ctx context.Context, root string, key core.RunTypeKey) (application, error) {
	if s == nil || s.Host == nil || s.Contexts == nil || s.Manager == nil || key.PluginID == "" {
		return application{}, ErrBackendUnavailable
	}
	kernel, ok := s.kernel.(applicationKernel)
	if !ok {
		return application{}, ErrBackendUnavailable
	}
	workspace, ok := s.Contexts.ByPath(root)
	if !ok || !workspace.Trusted {
		return application{}, ErrContextExpired
	}
	installed, declared, err := s.selectedManifest(ctx, key.PluginID, "")
	if err != nil {
		return application{}, err
	}
	if !installed.entry.Enabled || !declared.HasBackend || declared.PluginID != key.PluginID || declared.Identity.ID != key.PluginID || declared.Identity.Version != installed.entry.Installed.Version {
		return application{}, ErrBackendSuperseded
	}
	return application{service: s, kernel: kernel, workspace: workspace, installed: installed, key: key}, nil
}

func (app application) check(ctx context.Context, session *BackendSession) error {
	live, err := app.service.checkedWorkspaceContext(ctx, app.workspace.ContextRef)
	if err != nil {
		return err
	}
	if !live.Trusted || live.Path != app.workspace.Path {
		return ErrContextExpired
	}
	if app.service.Host.Running(app.key.PluginID) != session || session.isDetached() {
		return ErrBackendSuperseded
	}
	return nil
}

func (app application) call(ctx context.Context, operation, function string, params json.RawMessage, debug bool, temporary string) (core.ApplicationResult, error) {
	session, err := app.service.Host.EnsureBackendVersion(ctx, app.key.PluginID, app.installed.entry.Installed.Version)
	if err != nil {
		return core.ApplicationResult{}, err
	}
	if !session.granted(grantWorkspace) || !session.granted(methodRunStart) || debug && !session.granted(methodDebugStart) {
		return core.ApplicationResult{}, ErrBackendUnavailable
	}
	if err := app.check(ctx, session); err != nil {
		return core.ApplicationResult{}, err
	}
	raw, err := session.Call(ctx, function, params, mustMarshal(app.workspace.ContextRef), 3*time.Minute)
	if err != nil {
		return core.ApplicationResult{}, err
	}
	if err := app.check(ctx, session); err != nil {
		return core.ApplicationResult{}, err
	}
	return app.kernel.DecodeApplication(ctx, core.ApplicationReply{
		Manifest: app.installed.manifest, WorkspaceRoot: app.workspace.Path, TemporaryDirectory: temporary, Type: app.key.Type, Operation: operation, Result: raw,
	})
}

// ApplicationTargets supplies editable candidates for the picker in the live dialog.
func (s *Service) ApplicationTargets(ctx context.Context, root string, key core.RunTypeKey, expected core.ApplicationLauncher) ([]core.ApplicationTarget, error) {
	app, err := s.application(ctx, root, key)
	if err != nil {
		return nil, err
	}
	kinds, _, err := app.kernel.RunConfigurationTypes(ctx, &core.RunTypePlugins{Plugins: []core.RunTypePlugin{{Manifest: app.installed.manifest}}})
	if err != nil {
		return nil, err
	}
	for _, kind := range kinds {
		if kind.RunType != nil && *kind.RunType == key && expected.Targets != nil && reflect.DeepEqual(kind.Launcher, &expected) {
			result, err := app.call(ctx, "targets", kind.Launcher.Targets.Function, json.RawMessage("{}"), false, "")
			return result.Targets, err
		}
	}
	return nil, ErrBackendSuperseded
}

// PrepareApplication obtains a typed argument prefix and keeps program arguments,
// environment and working directory local. Release after the child exits.
func (s *Service) PrepareApplication(ctx context.Context, root string, key core.RunTypeKey, expected core.ApplicationLauncher, id string, debug *core.RunLaunchDebug) (core.RunLaunchPlan, func(), error) {
	empty, nop := core.RunLaunchPlan{}, func() {}
	app, err := s.application(ctx, root, key)
	if err != nil {
		return empty, nop, err
	}
	planned, err := app.kernel.PlanRunConfiguration(ctx, app.installed.manifest, key.BuildSystemID, root, core.RunConfigurationPlanRequest{
		ConfigurationID: id, Instances: []core.RunTypeInstance{}, ProjectCodeAllowed: app.workspace.Trusted,
	})
	if err != nil {
		return empty, nop, err
	}
	if planned.RunType == nil || *planned.RunType != key || !reflect.DeepEqual(planned.Launcher, &expected) || s.Runs == nil {
		return empty, nop, ErrBackendSuperseded
	}
	params := map[string]any{"values": planned.Values}
	if debug != nil {
		if debug.ConfigurationType == "" || debug.ConfigurationType != planned.Launcher.DebugConfigurationType || debug.Target.Port <= 0 {
			return empty, nop, ErrBackendSuperseded
		}
		params["debugPort"] = debug.Target.Port
	}
	temporary, err := os.MkdirTemp("", "lithe-application-")
	if err != nil {
		return empty, nop, err
	}
	release := func() { s.Runs.cleanupTemporary(ctx, temporary) }
	result, err := app.call(ctx, "launch", planned.Launcher.Function, mustMarshal(params), debug != nil, temporary)
	if err != nil {
		release()
		return empty, nop, err
	}
	start := result.Start
	if start == nil || start.Executable.Kind != "toolchain" || start.Executable.Value != planned.Launcher.Tool {
		release()
		return empty, nop, errors.New("invalid application tool")
	}
	if err := writeRunTemporaryFiles(start.TemporaryFiles); err != nil {
		release()
		return empty, nop, err
	}
	return core.RunLaunchPlan{
		Executable: core.RunPlanExecutable{Toolchain: start.Executable.Value, RuntimeVersion: planned.RuntimeVersion},
		Arguments:  append(start.Arguments, planned.Arguments...), WorkingDirectory: planned.WorkingDirectory, Environment: planned.Environment,
	}, release, nil
}
