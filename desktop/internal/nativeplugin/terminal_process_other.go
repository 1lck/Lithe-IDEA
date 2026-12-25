//go:build !cgo

package nativeplugin

import (
	"context"
	"fmt"
)

const terminalProcessSupported = false

var errTerminalProcess = fmt.Errorf("%w, which a build without cgo does not have", ErrIsolated)

func openTerminalProcess(context.Context, TerminalOptions) (OpenedTerminal, error) {
	return nil, errTerminalProcess
}

func openTerminalSettingsProcess(context.Context, TerminalSettingsOptions) (OpenedTerminalSettings, error) {
	return nil, errTerminalProcess
}

func openViewProcess(context.Context, Options) (OpenedView, error) { return nil, errTerminalProcess }
