package pluginservice

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

// nativeTrial reads the switch that tries isolation out before it has a setting: it isolates
// every library that provides a terminal, with all its other surfaces. Off by default.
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
	kind, id, _ := strings.Cut(source.Surface, ":")
	decided, err := s.kernel.ResolveNativeExecution(ctx, core.NativeExecutionRequest{
		Manifest: source.manifest, Surface: core.NativeSurface{Kind: kind, ID: id},
		Isolable: nativeplugin.IsolableSurfaces(), Trial: s.nativeTrial,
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
