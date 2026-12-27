package coreapi

import "fmt"

// Command installer targets, written as the contract's tokens.
const (
	// CommandInstallManaged installs into a directory the host owns for the plugin.
	CommandInstallManaged = "managed"
	// CommandInstallToolDefault installs wherever the tool puts commands when told nothing.
	CommandInstallToolDefault = "toolDefault"
)

// ToolUnavailableError reports that Core refused to select an installation of a tool. Code is a
// stable Core reason; callers localize it rather than parsing the text.
type ToolUnavailableError struct {
	// Terminal preserves Core's refusal of a fixed or pinned installation.
	Terminal bool
	Tool     string
	Code     string
}

func (e *ToolUnavailableError) Error() string {
	return fmt.Sprintf("toolchain %s is unavailable: %s", e.Tool, e.Code)
}
