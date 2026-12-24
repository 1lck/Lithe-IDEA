//go:build !darwin || !cgo

package nativeplugin

import (
	"context"
	"errors"
)

const terminalProcessSupported = false

var errTerminalProcess = errors.New("nativeplugin: a terminal cannot run in its own process on this platform")

func openTerminalProcess(context.Context, TerminalOptions) (OpenedTerminal, error) {
	return nil, errTerminalProcess
}

func openTerminalSettingsProcess(context.Context, TerminalSettingsOptions) (OpenedTerminalSettings, error) {
	return nil, errTerminalProcess
}
