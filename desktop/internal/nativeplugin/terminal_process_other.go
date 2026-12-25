//go:build !cgo

package nativeplugin

import "context"

func openTerminalProcess(context.Context, TerminalOptions) (OpenedTerminal, error) {
	return nil, errNoProcess
}

func openTerminalSettingsProcess(context.Context, TerminalSettingsOptions) (OpenedTerminalSettings, error) {
	return nil, errNoProcess
}
