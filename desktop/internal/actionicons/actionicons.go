// Package actionicons holds the IntelliJ action icons the context menus of the Lithe desktop
// client draw beside their items, compiled into gfx.Icon values by
// scripts/desktop/generate-desktop-file-icons.sh.
//
// Each icon keeps the colors IntelliJ gives it, in a light and a dark variant: For picks the
// one that matches the theme. icons.go is generated: do not edit it. To add or change an icon,
// put the unmodified IntelliJ SVG pair in svg/ as <name>_light.svg and <name>_dark.svg, record
// its source in NOTICE, name it below and run the script again. An action IntelliJ draws no
// icon for, or whose icon the previous client did not ship, has none here: its menu row keeps
// the icon's room empty rather than borrow another action's icon.
package actionicons

import "github.com/vivaui/viva/gfx"

// Icon names an action icon.
type Icon uint8

const (
	// Add is IntelliJ's Add action, the New submenu's.
	Add Icon = iota
	// Close closes an editor tab or a terminal.
	Close
	// CollapseAll folds every region.
	CollapseAll
	// Commit commits files.
	Commit
	// Copy copies to the clipboard.
	Copy
	// Cut cuts to the clipboard.
	Cut
	// Debug debugs a file or a configuration.
	Debug
	// Delete deletes files, lines or commits.
	Delete
	// Diff shows a difference.
	Diff
	// Edit edits, such as rewriting a commit's message or history.
	Edit
	// EvaluateExpression evaluates an expression in the debugger.
	EvaluateExpression
	// ExpandAll unfolds every region.
	ExpandAll
	// History shows a file's local or Git history.
	History
	// IntentionBulb shows the context actions at the caret.
	IntentionBulb
	// Locate selects the open file in the project tree.
	Locate
	// NewFolder creates a directory.
	NewFolder
	// Open opens a file or a directory in another application.
	Open
	// Paste pastes from the clipboard.
	Paste
	// Pin pins an editor tab.
	Pin
	// ReformatCode reformats code.
	ReformatCode
	// Refresh reloads from the disk.
	Refresh
	// Replace replaces text.
	Replace
	// Reset resets a branch.
	Reset
	// Revert reverts changes or a commit.
	Revert
	// Run runs a file or a configuration.
	Run
	// Search finds text.
	Search
	// Settings edits a configuration.
	Settings
	// SoftWrap wraps long lines.
	SoftWrap
	// Stop stops a process.
	Stop
	// Undo undoes the last commit.
	Undo
	// Vcs is Git's submenu.
	Vcs
	// count is the number of icons and is not itself an icon.
	count
)

// variants stores the light and the dark variant of each icon.
var variants = [count][2]*gfx.Icon{
	Add:                {&AddLight, &AddDark},
	Close:              {&CloseLight, &CloseDark},
	CollapseAll:        {&CollapseAllLight, &CollapseAllDark},
	Commit:             {&CommitLight, &CommitDark},
	Copy:               {&CopyLight, &CopyDark},
	Cut:                {&CutLight, &CutDark},
	Debug:              {&DebugLight, &DebugDark},
	Delete:             {&DeleteLight, &DeleteDark},
	Diff:               {&DiffLight, &DiffDark},
	Edit:               {&EditLight, &EditDark},
	EvaluateExpression: {&EvaluateExpressionLight, &EvaluateExpressionDark},
	ExpandAll:          {&ExpandAllLight, &ExpandAllDark},
	History:            {&HistoryLight, &HistoryDark},
	IntentionBulb:      {&IntentionBulbLight, &IntentionBulbDark},
	Locate:             {&LocateLight, &LocateDark},
	NewFolder:          {&NewFolderLight, &NewFolderDark},
	Open:               {&OpenLight, &OpenDark},
	Paste:              {&PasteLight, &PasteDark},
	Pin:                {&PinLight, &PinDark},
	ReformatCode:       {&ReformatCodeLight, &ReformatCodeDark},
	Refresh:            {&RefreshLight, &RefreshDark},
	Replace:            {&ReplaceLight, &ReplaceDark},
	Reset:              {&ResetLight, &ResetDark},
	Revert:             {&RevertLight, &RevertDark},
	Run:                {&RunLight, &RunDark},
	Search:             {&SearchLight, &SearchDark},
	Settings:           {&SettingsLight, &SettingsDark},
	SoftWrap:           {&SoftWrapLight, &SoftWrapDark},
	Stop:               {&StopLight, &StopDark},
	Undo:               {&UndoLight, &UndoDark},
	Vcs:                {&VcsLight, &VcsDark},
}

// For returns icon's dark variant when dark is set and its light one otherwise. An Icon out of
// range has no icon.
func For(icon Icon, dark bool) gfx.Icon {
	if icon >= count {
		return gfx.Icon{}
	}
	if dark {
		return *variants[icon][1]
	}
	return *variants[icon][0]
}
