package pluginservice

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
)

// ErrNativePaused reports a native library that was not loaded because this version of its
// plugin crashed Lithe repeatedly and cannot run anywhere else than in Lithe's own process.
// ResumeNative ends that.
var ErrNativePaused = errors.New("native code is paused after it crashed Lithe repeatedly")

// nativeExecution asks Core where the library behind the source runs. Everything that opens a
// native library gets the answer from its admission, so no surface can decide for itself. A
// library that has to be isolated where this build cannot is nativeplugin.ErrIsolated.
func (s *Service) nativeExecution(ctx context.Context, source NativeSource) (nativeplugin.Execution, error) {
	defaultMode, chosen, err := pluginstate.ExecutionChoices(s.preferences)
	if err != nil {
		return nativeplugin.Execution{}, err
	}
	// log-exempt: 崩溃记录读不出来时按没有记录处理，否则一份坏文件会挡住所有原生插件；NativeExecutions 会报告它。
	crashes, _ := pluginstate.Crashes(s.preferences)
	kind, id, _ := strings.Cut(source.Surface, ":")
	decided, err := s.kernel.ResolveNativeExecution(ctx, core.NativeExecutionRequest{
		Manifest: source.manifest, Surface: core.NativeSurface{Kind: kind, ID: id},
		Isolable:    s.nativeIsolable,
		Preferences: core.NativeExecutionPreferences{Plugin: chosen[source.PluginID], Default: defaultMode},
		Crashes:     crashes[source.PluginID],
	})
	if rejection := (*core.MarketplaceRejection)(nil); errors.As(err, &rejection) && rejection.Code == "plugin.host.unavailable" {
		return nativeplugin.Execution{}, errors.Join(nativeplugin.ErrIsolated, err)
	}
	if err != nil {
		return nativeplugin.Execution{}, err
	}
	switch decided.Mode {
	case core.NativeExecutionPaused:
		return nativeplugin.Execution{}, ErrNativePaused
	case core.NativeExecutionInProcess:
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

// Moved reports whether the plugin crashed Lithe repeatedly and therefore runs in a process of
// its own, although the user did not ask for that.
func (e NativeExecution) Moved() bool {
	return e.CrashesRepeatedly && e.Choice != core.NativeExecutionIsolated && slices.Contains(e.Modes, core.NativeExecutionIsolated)
}

// Paused reports whether the plugin crashed Lithe repeatedly and has native code that can run
// nowhere else, which therefore does not run at all.
func (e NativeExecution) Paused() bool {
	return e.CrashesRepeatedly && e.Choice != core.NativeExecutionIsolated && !slices.Contains(e.Modes, core.NativeExecutionIsolated)
}

// DefaultNativeExecution reads the global default mode for native plugins without a per-plugin
// choice; auto when none was set.
func (s *Service) DefaultNativeExecution() (core.NativeExecutionMode, error) {
	if s == nil {
		return "", ErrAssembly
	}
	mode, err := pluginstate.DefaultExecution(s.preferences)
	if err != nil {
		return "", err
	}
	return cmp.Or(mode, core.NativeExecutionAuto), nil
}

// SetDefaultNativeExecution records the global default mode for plugins without a per-plugin
// choice. It applies to terminals and pages opened from now on.
func (s *Service) SetDefaultNativeExecution(mode core.NativeExecutionMode) error {
	if s == nil {
		return ErrAssembly
	}
	return pluginstate.SetDefaultExecution(s.preferences, mode)
}

// NativeExecutions reports it for each installed plugin that has native code, by plugin ID. A
// manifest that cannot be read is left out: InstalledSummaries reports that one.
func (s *Service) NativeExecutions(ctx context.Context, entries []pluginmanager.Entry) (map[string]NativeExecution, error) {
	if s == nil || s.kernel == nil {
		return nil, ErrAssembly
	}
	defaultMode, chosen, failure := pluginstate.ExecutionChoices(s.preferences)
	crashes, err := pluginstate.Crashes(s.preferences)
	failure = errors.Join(failure, err)
	executions := make(map[string]NativeExecution)
	for _, entry := range entries {
		id := entry.Installed.ID
		manifest, err := entry.Manifest()
		if err != nil {
			continue
		}
		options, err := s.kernel.NativeExecutionOptions(ctx, core.NativeExecutionOptionsRequest{
			Manifest: manifest, Isolable: s.nativeIsolable, Default: defaultMode, Crashes: crashes[id],
		})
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
// what is opened from now on; a terminal that is open stays where it is. Whoever chooses Lithe's
// own process after the plugin crashed it wants that anyway, so the crashes no longer count.
func (s *Service) SetNativeExecution(id string, mode core.NativeExecutionMode) error {
	if s == nil {
		return ErrAssembly
	}
	if err := pluginstate.SetExecution(s.preferences, id, mode); err != nil || mode != core.NativeExecutionInProcess {
		return err
	}
	return s.ResumeNative(id)
}

// ResumeNative lets a plugin that crashed Lithe repeatedly run in Lithe's own process again.
// Its crashes are counted anew from then on.
func (s *Service) ResumeNative(id string) error {
	if s == nil {
		return ErrAssembly
	}
	return pluginstate.ForgetCrashes(s.preferences, id)
}
