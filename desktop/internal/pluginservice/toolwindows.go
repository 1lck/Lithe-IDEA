package pluginservice

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// ToolWindow is one tool window a plugin declares under ui.toolWindows: with one body.
type ToolWindow struct {
	PluginID      string
	PluginVersion string
	// PluginName is the plugin's display name, which the host's own text
	// about the window, such as a dialog title, names it by.
	PluginName string
	// Package is the installed package directory, read only.
	Package string
	// Manifest is the installed manifest, which Core validated at install
	// and validates again when a page of the window opens.
	Manifest json.RawMessage
	ID       string
	Title    string
	// Placement is the initial dock or a root in Project.
	Placement string
	// LanguageID starts this plugin’s declared language server when a Project root opens.
	LanguageID string
	Order      int
	// Text is the literal content of a text window.
	Text string
	// Web is the package-relative entry document of a web window.
	Web string
	// View is the backend view function that draws the window's body for each view event
	// (pluginview); empty for the other kinds.
	View       string
	NativeView *core.PluginNativeView
	// ProcessView is a body the plugin's backend draws in its own process (processview.go).
	ProcessView *core.PluginProcessView
	// CustomEditor says this is the body of a ui.customEditors entry (customeditors.go).
	CustomEditor bool
	// Header is "plugin" when the process draws the docked title row.
	Header string
	// IconHost names a host icon; Icon instead names read-only package resources.
	IconHost string
	Icon     pluginicons.Declaration
}

// ToolWindows reads the tool windows of every enabled plugin, ordered by
// plugin ID, then by the declared order and ID. A broken manifest is
// reported without hiding the others.
func (s *Service) ToolWindows(ctx context.Context, entries []pluginmanager.Entry) ([]ToolWindow, error) {
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	contributions, err := snapshot.ToolWindows()
	return contributions, errors.Join(readErr, err)
}

// ToolWindows lists the tool windows in the order Core's catalog sorted them.
func (snapshot InstalledSnapshot) ToolWindows() ([]ToolWindow, error) {
	var windows []ToolWindow
	for _, window := range snapshot.catalog.ToolWindows {
		installed := snapshot.manifests[window.PluginIndex]
		declared := ToolWindow{
			PluginID: window.PluginID, PluginVersion: installed.entry.Installed.Version, PluginName: window.PluginName, Package: installed.entry.Installed.Path,
			Manifest: installed.manifest, ID: window.ID, Title: window.Title, Placement: window.Placement, LanguageID: window.LanguageID,
			Order: window.Order, Text: window.Text, Web: window.Web, View: window.View, NativeView: window.NativeView,
			ProcessView: window.ProcessView, Header: window.Header,
		}
		if icon := window.Icon; icon != nil {
			declared.IconHost = icon.Host
			declared.Icon = pluginicons.Declaration{Path: icon.Path, DarkPath: icon.DarkPath, Mode: icon.Mode}
		}
		windows = append(windows, declared)
	}
	return windows, snapshot.catalogErr
}

// ApplicationWindow is one window a plugin declares under ui.windows: a window of the application
// rather than of a workspace, which the plugin's backend draws (processview.go).
type ApplicationWindow struct {
	PluginID   string
	PluginName string
	// Package is the installed package directory: an updated plugin has another one.
	Package     string
	ID          string
	Title       string
	ProcessView core.PluginProcessView
	// Size and MinimumSize are those of the body in points; zero when the plugin leaves them open.
	Size, MinimumSize core.ContributedWindowSize
}

// ApplicationWindows lists the windows of the application in the order Core's catalog sorted them.
func (snapshot InstalledSnapshot) ApplicationWindows() []ApplicationWindow {
	var windows []ApplicationWindow
	for _, window := range snapshot.catalog.Windows {
		declared := ApplicationWindow{
			PluginID: window.PluginID, PluginName: window.PluginName, Package: snapshot.manifests[window.PluginIndex].entry.Installed.Path,
			ID: window.ID, Title: window.Title, ProcessView: window.ProcessView,
		}
		if window.Size != nil {
			declared.Size = *window.Size
		}
		if window.MinimumSize != nil {
			declared.MinimumSize = *window.MinimumSize
		}
		windows = append(windows, declared)
	}
	return windows
}
