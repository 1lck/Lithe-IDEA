package runtime

import (
	"os"

	"golang.org/x/sys/windows"
)

// rawTerminal has the console of this process hand over keys one by one, the way
// Node does for Claude and Codex.
func rawTerminal() error {
	if err := windows.SetConsoleMode(windows.Handle(os.Stdin.Fd()), windows.ENABLE_VIRTUAL_TERMINAL_INPUT); err != nil {
		return err
	}
	return windows.SetConsoleMode(windows.Handle(os.Stdout.Fd()), windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN)
}
