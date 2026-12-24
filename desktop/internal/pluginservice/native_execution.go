package pluginservice

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
)

// nativeTrial reads the switch that changes what the automatic choice is: it isolates every
// library that provides a terminal, with all its other surfaces. Off by default. A mode the
// user chose for a plugin wins over it.
func nativeTrial() []string {
	if os.Getenv("LITHE_TERMINAL_PROCESS") == "1" {
		return []string{"terminalProvider"}
	}
	return nil
}

// nativeExecution asks Core where the library behind the source runs. Everything that opens a
// native library gets the answer from its admission, so no surface can decide for itself. A
// library that has to be isolated where this build cannot is nativeplugin.ErrIsolated.
func (s *Service) nativeExecution(ctx context.Context, source NativeSource) (nativeplugin.Execution, error) {
	chosen, err := pluginstate.Executions(s.preferences)
	if err != nil {
		return nativeplugin.Execution{}, err
	}
	kind, id, _ := strings.Cut(source.Surface, ":")
	decided, err := s.kernel.ResolveNativeExecution(ctx, core.NativeExecutionRequest{
		Manifest: source.manifest, Surface: core.NativeSurface{Kind: kind, ID: id},
		Isolable: nativeplugin.IsolableSurfaces(), Trial: s.nativeTrial,
		Preferences: core.NativeExecutionPreferences{Plugin: chosen[source.PluginID]},
	})
	if rejection := (*core.MarketplaceRejection)(nil); errors.As(err, &rejection) && rejection.Code == "plugin.host.unavailable" {
		return nativeplugin.Execution{}, errors.Join(nativeplugin.ErrIsolated, err)
	}
	if err != nil {
		return nativeplugin.Execution{}, err
	}
	if decided.Mode == core.NativeExecutionInProcess {
		return nativeplugin.Execution{Mode: nativeplugin.InProcess}, nil
	}
	executable, err := installedpackage.Executable()
	return nativeplugin.Execution{Mode: nativeplugin.Isolated, Executable: executable}, err
}

// NativeExecution is where an installed plugin's native code can run and where the user wants it.
type NativeExecution struct {
	core.NativeExecutionOptions
	Choice core.NativeExecutionMode // auto when the user made none
}

// Only reports whether the plugin's native code can run in no other mode than this one.
func (e NativeExecution) Only(mode core.NativeExecutionMode) bool {
	return len(e.Modes) == 1 && e.Modes[0] == mode
}

// NativeExecutions reports it for each installed plugin that has native code, by plugin ID. A
// manifest that cannot be read is left out: InstalledSummaries reports that one.
func (s *Service) NativeExecutions(ctx context.Context, entries []pluginmanager.Entry) (map[string]NativeExecution, error) {
	if s == nil || s.kernel == nil {
		return nil, ErrAssembly
	}
	chosen, failure := pluginstate.Executions(s.preferences)
	executions := make(map[string]NativeExecution)
	for _, entry := range entries {
		id := entry.Installed.ID
		manifest, err := entry.Manifest()
		if err != nil {
			continue
		}
		options, err := s.kernel.NativeExecutionOptions(ctx, manifest, nativeplugin.IsolableSurfaces(), s.nativeTrial)
		if err != nil {
			failure = errors.Join(failure, fmt.Errorf("native code of %s: %w", id, err))
			continue
		}
		if len(options.Modes) > 0 {
			executions[id] = NativeExecution{options, cmp.Or(chosen[id], core.NativeExecutionAuto)}
		}
	}
	return executions, failure
}

// SetNativeExecution records where the user wants a plugin's native code to run. It applies to
// what is opened from now on; a terminal that is open stays where it is.
func (s *Service) SetNativeExecution(id string, mode core.NativeExecutionMode) error {
	if s == nil {
		return ErrAssembly
	}
	return pluginstate.SetExecution(s.preferences, id, mode)
}
