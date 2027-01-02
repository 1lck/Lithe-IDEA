package main

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

const (
	settingsFunction = "settings.view"
	// keySwitchWait is how long an answer waits for the keys to be moved. Lithe gives a view
	// function two seconds.
	keySwitchWait = 1200 * time.Millisecond
	// viewTextLimit is the longest text of a view, in characters.
	viewTextLimit = 1000
)

// The controls of the settings page, by node ID.
const (
	settingPlace      = "place"
	settingPermission = "permissions"
	settingAlerts     = "alerts"
	settingIdle       = "idle"
	settingVersions   = "versions"
	settingMCP        = "mcp"
	settingMCPCommand = "mcpCommand"
	settingKeys       = "keys"
)

type viewNode = map[string]any

// settingsView is the module's part of its page in Lithe's settings. A change is in force at once:
// Lithe's Apply and Cancel know only settings Lithe stores.
func (m *module) settingsView(event *lithe.ViewEvent, _ *lithe.Context) (lithe.ViewResult, error) {
	if event.Kind == lithe.ViewClose {
		return lithe.Unchanged(), nil
	}
	var err error
	if event.Kind == lithe.ViewChange {
		name, _, _ := strings.Cut(event.Node, ".")
		err = m.changeSetting(name, event.Value)
		m.failed("settings_change", err)
		if err != nil {
			m.settings.reverted.Add(1)
		}
	}
	language, _ := i18n.Parse(event.Language)
	return lithe.View(m.settingsNodes(language, err)...), nil
}

// settingID is the node ID of a control. Lithe keeps what the user chose in a control whose node
// still has its old value, so taking a change back needs a new ID.
func (m *module) settingID(name string) string {
	if n := m.settings.reverted.Load(); n > 0 {
		return name + "." + strconv.FormatUint(uint64(n), 10)
	}
	return name
}

// changeSetting puts the value of the control name in force.
func (m *module) changeSetting(name string, value any) error {
	choice, _ := value.(string)
	on, _ := value.(bool)
	switch name {
	case settingPlace:
		return m.changeSettings(func(s *agentSettings) { s.Place = choice })
	case settingPermission:
		return m.changeSettings(func(s *agentSettings) { s.Permissions = choice })
	case settingAlerts:
		return m.changeSettings(func(s *agentSettings) { s.Alerts = choice })
	case settingIdle:
		return m.changeSettings(func(s *agentSettings) { s.IdleMinutes = choice })
	case settingVersions:
		return m.changeSettings(func(s *agentSettings) { s.VersionCheckOff = !on })
	case settingMCP:
		return m.setMCPSearch(on)
	case settingKeys:
		moving, err := m.switchKeyStorage(credentials.NormalizeProviderKeyStorage(choice))
		if moving == nil {
			return err
		}
		select {
		case <-moving.done:
			return moving.err
		case <-time.After(keySwitchWait):
		}
	}
	return nil
}

func (m *module) settingsNodes(language i18n.Language, failure error) []any {
	text := func(key string) string { return i18n.Shared(language, "desktop.agents.settings."+key) }
	option := func(value, label string) viewNode { return viewNode{"value": value, "label": label} }
	s := m.settings.get()

	place, permissions := s.Place, s.Permissions
	if place != placeSidebar {
		place = placeEditor
	}
	if permissions != agents.StartFull && permissions != permissionsAgent {
		permissions = agents.StartAuto
	}
	alerts := s.Alerts
	if alerts != alertsPanel && alerts != alertsToast {
		alerts = alertsIndicators
	}
	idle, minutes := idleDefault, []any{}
	for _, choice := range []string{"5", idleDefault, "30", "60"} {
		label := "desktop.agents.settings.idleMinutes"
		if choice == idleDefault {
			label = "desktop.agents.settings.idleMinutesDefault"
		}
		minutes = append(minutes, option(choice, i18n.SharedFormat(language, label, map[string]string{"minutes": choice})))
		if s.IdleMinutes == choice {
			idle = choice
		}
	}
	minutes = append(minutes, option(idleNever, text("idleNever")))
	if s.IdleMinutes == idleNever {
		idle = idleNever
	}

	search := []any{viewNode{
		"type": "toggle", "id": m.settingID(settingMCP), "label": text("mcpSearchSwitch"), "info": text("mcpSearchHelp"), "value": s.MCPSearch,
	}}
	if command := m.mcpCommand(); s.MCPSearch && command != "" {
		search = append(search, viewNode{
			"type": "textField", "id": m.settingID(settingMCPCommand), "label": text("mcpCommand"), "info": text("mcpCommandHelp"),
			"value": command, "mono": true, "width": "fill", "enabled": false,
		})
	}

	storage, moving := credentials.NormalizeProviderKeyStorage(s.KeyStorage), m.settings.keys.Load()
	if moving.running() {
		storage = moving.target
	}
	keys := []any{viewNode{
		"type": "select", "id": m.settingID(settingKeys), "label": text("providerKeyStorageTitle"), "info": text("providerKeyStorageHelp"),
		"value": storage, "enabled": !moving.running(),
		"options": []any{
			option(credentials.ProviderKeyStorageFile, text("providerKeyStorageFile")),
			option(credentials.ProviderKeyStorageKeychain, text("providerKeyStorageKeychain")),
		},
	}}
	if moving.running() {
		keys = append(keys, viewNode{"type": "label", "text": text("providerKeyStorageMoving"), "tone": "secondary"})
	} else if moving != nil && m.settings.keys.CompareAndSwap(moving, nil) && failure == nil {
		// It ended after the answer that started it.
		failure = moving.err
	}

	var nodes []any
	if failure != nil {
		reason := strings.Join(strings.Fields(failure.Error()), " ")
		message := []rune(i18n.SharedFormat(language, "desktop.agents.settings.failed", map[string]string{"reason": reason}))
		nodes = append(nodes, viewNode{"type": "banner", "tone": "error", "text": string(message[:min(len(message), viewTextLimit)])})
	}
	nodes = append(nodes,
		viewNode{
			"type": "select", "id": m.settingID(settingPlace), "label": text("placeTitle"), "info": text("placeHelp"), "value": place,
			"options": []any{option(placeEditor, text("placeEditor")), option(placeSidebar, text("placeSidebar"))},
		},
		viewNode{
			"type": "select", "id": m.settingID(settingPermission), "label": text("permissionsTitle"), "info": text("permissionsHelp"), "value": permissions,
			"options": []any{option(agents.StartAuto, text("permissionsAuto")), option(agents.StartFull, text("permissionsFull")), option(permissionsAgent, text("permissionsAgent"))},
		},
		viewNode{
			"type": "select", "id": m.settingID(settingAlerts), "label": text("alertsTitle"), "info": text("alertsHelp"), "value": alerts,
			"options": []any{option(alertsPanel, text("alertsPanel")), option(alertsIndicators, text("alertsIndicators")), option(alertsToast, text("alertsToast"))},
		},
		viewNode{"type": "select", "id": m.settingID(settingIdle), "label": text("idleLabel"), "info": text("idleHelp"), "value": idle, "options": minutes},
		viewNode{"type": "toggle", "id": m.settingID(settingVersions), "label": text("versionsSwitch"), "info": text("versionsHelp"), "value": !s.VersionCheckOff},
	)
	return append(append(nodes, search...), keys...)
}

// mcpCommand is what an MCP client runs to search the sessions, empty when it is too long to show.
func (m *module) mcpCommand() string {
	program, err := os.Executable()
	if err != nil {
		return ""
	}
	command := quoted(program) + " -mcp -state " + quoted(m.state)
	if len([]rune(command)) > viewTextLimit {
		return ""
	}
	return command
}

func quoted(path string) string {
	if strings.ContainsAny(path, " \t") {
		return `"` + path + `"`
	}
	return path
}
