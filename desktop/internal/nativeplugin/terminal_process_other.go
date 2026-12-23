//go:build !darwin || !cgo

package nativeplugin

import (
	"context"
	"errors"
)

const terminalProcessSupported = false

func openTerminalProcess(context.Context, TerminalOptions) (OpenedTerminal, error) {
	return nil, errors.New("nativeplugin: a terminal cannot run in its own process on this platform")
}
