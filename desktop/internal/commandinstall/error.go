package commandinstall

import (
	"fmt"
	"strings"
	"time"
)

// The contract's codes of an installation that ran without providing its commands.
const (
	// FailedCode: the installation exited unsuccessfully.
	FailedCode = "plugin.commandInstaller.failed"
	// TimedOutCode: the installation ran past its timeout and was stopped.
	TimedOutCode = "plugin.commandInstaller.timedOut"
	// CommandsMissingCode: the installation finished but a command it provides
	// is not in its directory.
	CommandsMissingCode = "plugin.commandInstaller.commandsMissing"
	// DownloadFailedCode: no URL of a download installation delivered its
	// archive.
	DownloadFailedCode = "plugin.commandInstaller.downloadFailed"
	// ChecksumMismatchCode: a download installation's archive does not have its
	// pinned SHA-256.
	ChecksumMismatchCode = "plugin.commandInstaller.checksumMismatch"
	// ArchiveInvalidCode: a download installation's archive is not a zip or
	// tar.gz whose entries extract safely below its strip prefix.
	ArchiveInvalidCode = "plugin.commandInstaller.archiveInvalid"
)

// Error is an installation that ran and did not provide its commands. Plugin
// management shows it in the user's language from the fields its code uses.
type Error struct {
	// Code is one of the codes above.
	Code string
	// ExitCode is the tool's exit code, for FailedCode; -1 when the tool ended
	// without one, such as on a signal.
	ExitCode int
	// Timeout is how long the installation was allowed, for TimedOutCode.
	Timeout time.Duration
	// Commands and Directory are the commands not found and where they were looked for, for
	// CommandsMissingCode.
	Commands  []string
	Directory string
	// Err is what went wrong, for the download codes; it is the host's own diagnostic and
	// not shown translated.
	Err error
}

func (e *Error) Error() string {
	switch e.Code {
	case FailedCode:
		return fmt.Sprintf("%s: the installation exited with code %d", e.Code, e.ExitCode)
	case TimedOutCode:
		return fmt.Sprintf("%s: the installation ran past %s", e.Code, e.Timeout)
	case CommandsMissingCode:
		return fmt.Sprintf("%s: %s not in %s", e.Code, strings.Join(e.Commands, ", "), e.Directory)
	case DownloadFailedCode, ChecksumMismatchCode, ArchiveInvalidCode:
		if e.Err != nil {
			return fmt.Sprintf("%s: %v", e.Code, e.Err)
		}
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }
