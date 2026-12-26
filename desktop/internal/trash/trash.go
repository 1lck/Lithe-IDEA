// Package trash sends files to the system's trash, from which the user can restore them, with the
// platform's own command: Finder on macOS, the shell's recycle bin on Windows, and gio elsewhere.
package trash

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Move sends the file or folder at full to the trash. It returns once the command ended.
func Move(ctx context.Context, full string) error {
	output, err := command(ctx, full).CombinedOutput()
	if err != nil {
		if message := strings.TrimSpace(string(output)); message != "" {
			return errors.New(message)
		}
		return err
	}
	return nil
}

// command is the command that sends full to the trash. The path is passed as an argument or
// an environment variable, never spliced into a script.
func command(ctx context.Context, full string) *exec.Cmd {
	switch runtime.GOOS {
	case "darwin":
		return exec.CommandContext(ctx, "osascript",
			"-e", "on run argv",
			"-e", "tell application \"Finder\" to delete POSIX file (item 1 of argv)",
			"-e", "end run", "--", full)
	case "windows":
		script := "Add-Type -AssemblyName Microsoft.VisualBasic; $p = $env:LITHE_TRASH_PATH; " +
			"if (Test-Path -LiteralPath $p -PathType Container) { [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteDirectory($p, 'OnlyErrorDialogs', 'SendToRecycleBin') } " +
			"else { [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteFile($p, 'OnlyErrorDialogs', 'SendToRecycleBin') }"
		cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
		cmd.Env = append(os.Environ(), "LITHE_TRASH_PATH="+full)
		hideConsole(cmd)
		return cmd
	default:
		return exec.CommandContext(ctx, "gio", "trash", "--", full)
	}
}
