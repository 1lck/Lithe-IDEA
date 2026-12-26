package pluginservice

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// ToolCommand is one command a plugin declares under ui.commands. Core validated the
// manifest at install; the command opens one of the same plugin's windows or runs an action.
type ToolCommand struct {
	PluginID string
	ID       string
	Title    string
	// ToolWindowID is the plugin's tool window the command opens.
	ToolWindowID string
	// WindowID is the plugin's window of the application the command opens (ui.windows).
	WindowID string
	Order    int
	// Placements are the places the command is offered: commandPalette, toolbar or menu.
	Placements []string
}

// ToolCommands reads the commands of every enabled plugin, ordered like the tool windows. A broken
// manifest is reported without hiding the others.
func (s *Service) ToolCommands(ctx context.Context, entries []pluginmanager.Entry) ([]ToolCommand, error) {
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	contributions, err := snapshot.ToolCommands()
	return contributions, errors.Join(readErr, err)
}

// ToolCommands lists the commands in the order Core's catalog sorted them.
func (snapshot InstalledSnapshot) ToolCommands() ([]ToolCommand, error) {
	var commands []ToolCommand
	for _, command := range snapshot.catalog.ToolCommands {
		commands = append(commands, ToolCommand{
			PluginID: command.PluginID, ID: command.ID, Title: command.Title, ToolWindowID: command.ToolWindowID, WindowID: command.WindowID,
			Order: command.Order, Placements: command.Placements,
		})
	}
	return commands, snapshot.catalogErr
}
