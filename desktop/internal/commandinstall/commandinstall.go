// Package commandinstall holds what the windows that install a missing command share: what the
// confirmation dialog shows before the user confirms an installer's run, the lines and phases
// the installation reports while it runs, and the words that say, in the user's language, how it
// ended. It draws nothing and runs nothing; the host resolves the tool and runs the installer
// (commandInstallers[], API-23), and each window lays the dialog out.
package commandinstall

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// Offer is what the install dialog shows before the user confirms.
type Offer struct {
	Installer string
	// Commands are the commands the installation provides.
	Commands []string
	// Tool is the tool definition that runs it, and Executable the program resolved for it;
	// both empty for a download.
	Tool, Executable string
	// Download is the archive a download installer fetches; nil for a tool installer.
	Download *Download
	// MayUseNetwork says the installation may download.
	MayUseNetwork bool
	// Timeout is how long the installation may run.
	Timeout time.Duration
	// Targets are the places the user may install into, managed first. A download has only
	// managed, without a command line.
	Targets []Target
}

// Download is the archive a download installer fetches for this host.
type Download struct {
	// Version is the pinned upstream version.
	Version string
	// URL is where the archive is fetched from, and Mirrors the fallbacks for the same bytes.
	URL     string
	Mirrors []string
	// SHA256 is the digest the archive must have; anything else is discarded unextracted.
	SHA256 string
}

// Target is one place an installation can put its commands.
type Target struct {
	// Target is core.CommandInstallManaged or core.CommandInstallToolDefault.
	Target string
	// CommandLine is the program and its arguments as they will run, and Environment the
	// variables set for it, each NAME=value.
	CommandLine string
	Environment []string
	// Directory is where the commands will land; empty when the tool's probes named no
	// directory, which leaves the target unusable since the host could not find the commands.
	Directory string
}

// FirstUsableTarget is the first target of offer that names a directory, which is the one a
// dialog picks until the user picks another; "" when none does.
func (o Offer) FirstUsableTarget() string {
	for _, target := range o.Targets {
		if target.Directory != "" {
			return target.Target
		}
	}
	return ""
}

// Usable says the target named name is one of the offer's and names a directory the host can
// find the commands in.
func (o Offer) Usable(name string) bool {
	for _, target := range o.Targets {
		if target.Target == name {
			return target.Directory != ""
		}
	}
	return false
}

// OutputLines is how many of the last lines an installation printed an Output keeps.
const OutputLines = 200

// Output keeps the last lines an installation printed, or the last phase a download reported.
// The installation's goroutine adds them; the window thread reads them.
type Output struct {
	wake func()

	mu       sync.Mutex
	lines    []string
	progress *pluginruntime.Progress
}

// NewOutput is an Output that calls wake, from any goroutine, whenever it changes.
func NewOutput(wake func()) *Output { return &Output{wake: wake} }

// SetProgress records the last phase a download reported.
func (o *Output) SetProgress(progress pluginruntime.Progress) {
	o.mu.Lock()
	o.progress = &progress
	o.mu.Unlock()
	o.changed()
}

// LastProgress is the last phase a download reported; ok is false before the first and for a
// tool installation.
func (o *Output) LastProgress() (pluginruntime.Progress, bool) {
	if o == nil {
		return pluginruntime.Progress{}, false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.progress == nil {
		return pluginruntime.Progress{}, false
	}
	return *o.progress, true
}

// Add keeps one line the installation printed, dropping the oldest past OutputLines.
func (o *Output) Add(line string) {
	o.mu.Lock()
	if len(o.lines) == OutputLines {
		o.lines = append(o.lines[:0], o.lines[1:]...)
	}
	o.lines = append(o.lines, line)
	o.mu.Unlock()
	o.changed()
}

// Text is the lines kept, one per line.
func (o *Output) Text() string {
	if o == nil {
		return ""
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.Join(o.lines, "\n")
}

func (o *Output) changed() {
	if o.wake != nil {
		o.wake()
	}
}

// List is commands as the dialog names them: "a | b".
func List(commands []string) string {
	return strings.Join(commands, " | ")
}

// TargetWords is a target's radio label and the line under it.
func TargetWords(language i18n.Language, tool, target string) (string, string) {
	if target == core.CommandInstallToolDefault {
		return i18n.SharedFormat(language, "desktop.plugins.commandInstallToolDefault", map[string]string{"tool": tool}),
			i18n.Shared(language, "desktop.plugins.commandInstallToolDefaultHelp")
	}
	return i18n.Shared(language, "desktop.plugins.commandInstallManaged"), i18n.Shared(language, "desktop.plugins.commandInstallManagedHelp")
}

// FailureText is why an installation, or preparing it, failed, in the user's language. tool is
// the display name of the installer's tool.
func FailureText(language i18n.Language, tool string, err error) string {
	var installErr *pluginhost.CommandInstallError
	var unavailable *toolchain.UnavailableError
	switch {
	case errors.As(err, &installErr):
		switch installErr.Code {
		case pluginhost.CommandInstallTimedOutCode:
			return i18n.SharedFormat(language, "desktop.plugins.commandInstallTimedOut", map[string]string{
				"seconds": strconv.Itoa(int(installErr.Timeout / time.Second)),
			})
		case pluginhost.CommandInstallCommandsMissingCode:
			return i18n.SharedFormat(language, "desktop.plugins.commandInstallCommandsMissing", map[string]string{
				"commands": List(installErr.Commands), "directory": installErr.Directory,
			})
		case pluginhost.CommandInstallFailedCode:
			if installErr.ExitCode < 0 {
				return i18n.Shared(language, "desktop.plugins.commandInstallStopped")
			}
			return i18n.SharedFormat(language, "desktop.plugins.commandInstallFailed", map[string]string{"code": strconv.Itoa(installErr.ExitCode)})
		case pluginhost.CommandInstallDownloadFailedCode:
			return i18n.SharedFormat(language, "desktop.plugins.commandInstallDownloadFailed", map[string]string{"reason": causeText(installErr)})
		case pluginhost.CommandInstallChecksumMismatchCode:
			return i18n.Shared(language, "desktop.plugins.commandInstallChecksumMismatch")
		case pluginhost.CommandInstallArchiveInvalidCode:
			return i18n.SharedFormat(language, "desktop.plugins.commandInstallArchiveInvalid", map[string]string{"reason": causeText(installErr)})
		}
	case errors.As(err, &unavailable):
		if tool == "" {
			tool = unavailable.Tool
		}
		return i18n.SharedFormat(language, "desktop.plugins.commandInstallToolMissing", map[string]string{"tool": tool})
	}
	return i18n.SharedFormat(language, "desktop.plugins.commandInstallError", map[string]string{"reason": err.Error()})
}

// causeText is the untranslated error a download failure wraps, or its code without one.
func causeText(err *pluginhost.CommandInstallError) string {
	if err.Err == nil {
		return err.Code
	}
	return err.Err.Error()
}

// ProgressText formats the progress of preparing a runtime or a download for installation and
// startup UI.
func ProgressText(language i18n.Language, progress pluginruntime.Progress) string {
	switch progress.Phase {
	case "downloading":
		if progress.Total <= 0 {
			return i18n.SharedFormat(language, "desktop.marketplace.runtimeReceived", map[string]string{"dependency": progress.ID, "received": megabytes(progress.Received)})
		}
		return i18n.SharedFormat(language, "desktop.marketplace.runtimeDownloading", map[string]string{"dependency": progress.ID, "received": megabytes(progress.Received), "total": megabytes(progress.Total)})
	case "extracting":
		return i18n.SharedFormat(language, "desktop.marketplace.runtimeExtracting", map[string]string{"dependency": progress.ID})
	case "verifying":
		return i18n.SharedFormat(language, "desktop.marketplace.runtimeVerifying", map[string]string{"dependency": progress.ID})
	case "repairing":
		return i18n.SharedFormat(language, "desktop.marketplace.runtimeRepairing", map[string]string{"dependency": progress.ID})
	case "ready":
		return i18n.SharedFormat(language, "desktop.marketplace.runtimeReady", map[string]string{"dependency": progress.ID})
	default:
		return i18n.SharedFormat(language, "desktop.marketplace.runtimeChecking", map[string]string{"dependency": progress.ID})
	}
}

func megabytes(bytes int64) string {
	return fmt.Sprintf("%.1f", float64(bytes)/(1<<20))
}
