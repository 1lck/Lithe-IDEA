package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/live"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/gfx"
)

// declaration is what an agent plugin declares as the data of its extension; protocol/README.md
// describes it.
type declaration struct {
	CLI         *cliContract     `json:"cli,omitempty"`
	Version     string           `json:"version"`
	Permissions []string         `json:"permissions"`
	Agents      []map[string]any `json:"agents"`
}

// agentIcon is an agent's icon on the light and the dark palette.
type agentIcon struct{ light, dark gfx.Icon }

// agentPlugin is a plugin that agents.configure can take, with the icons its agents have by agent key.
type agentPlugin struct {
	cli        *cliContract
	configured agents.ConfiguredPlugin
	icons      map[string]*agentIcon
}

// readAdapter turns the declaration of a plugin into the manifest the agent code reads. A picture
// it cannot draw is part of the error, and leaves that agent the generic icon.
func readAdapter(peer lithe.ChannelPeer) (agentPlugin, error) {
	if peer.Version != 1 {
		return agentPlugin{}, fmt.Errorf("unsupported agent adapter version %d", peer.Version)
	}
	var declared declaration
	if err := json.Unmarshal(peer.Data, &declared); err != nil {
		return agentPlugin{}, fmt.Errorf("the declaration of %s: %w", peer.PluginID, err)
	}
	if declared.CLI != nil && declared.CLI.Version != 1 {
		return agentPlugin{}, errors.New("unsupported managed CLI version")
	}
	plugin := agentPlugin{cli: declared.CLI, icons: map[string]*agentIcon{}}
	var failure error
	var tools, events []string
	for _, agent := range declared.Agents {
		id, _ := agent["id"].(string)
		tool, _ := agent["tool"].(string)
		if declared.CLI != nil {
			if tool == "" || slices.Contains(tools, tool) || agent["native"] == nil || agent["terminal"] != nil || agent["update"] != nil || agent["install"] != nil || agent["latestVersion"] != nil {
				return agentPlugin{}, errors.New("managed CLI requires a unique tool and native sessions without host actions")
			}
			agent["native"] = map[string]string{"function": live.LeaseFunction}
		}
		if !slices.Contains(tools, tool) {
			tools = append(tools, tool)
		}
		events = append(events, "onAgent:"+id)
		icon, err := readIcon(peer.PluginID+"/"+id, agent["icon"])
		failure = errors.Join(failure, err)
		if icon != nil {
			plugin.icons[peer.PluginID+"/"+id] = icon
		}
		delete(agent, "icon")
	}
	slices.Sort(events)
	vendor := peer.PluginID[:max(0, strings.LastIndexByte(peer.PluginID, '.'))]
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion": 0, "id": peer.PluginID, "displayName": peer.PluginID, "version": declared.Version,
		"pluginAPIVersion": 0, "requires": map[string]int{"agents": 0, "backend": 0}, "requiresTools": tools,
		"vendor":      map[string]string{"id": vendor, "displayName": vendor, "signatureRequirement": "none"},
		"permissions": declared.Permissions, "activationEvents": events, "agents": declared.Agents,
		// Lithe starts the plugin's program; the library only has to know there is one.
		"backend": map[string]any{"launch": map[string]string{"kind": "packaged", "path": "bin/backend"}},
	})
	plugin.configured = agents.ConfiguredPlugin{
		Manifest: manifest,
		// Installing the module and the agent's plugin is what allows reading its sessions.
		GrantedPermissions: agents.GrantedPermissions(declared.Permissions),
	}
	return plugin, errors.Join(failure, err)
}

// readIcon compiles the pictures of an agent, {"svg", "darkSvg"?}, nil for an agent without.
func readIcon(name string, value any) (*agentIcon, error) {
	declared, _ := value.(map[string]any)
	light, _ := declared["svg"].(string)
	if light == "" {
		return nil, nil
	}
	icon, err := pluginicons.CompileSVG(name, []byte(light))
	if err != nil {
		return nil, fmt.Errorf("the icon of %s: %w", name, err)
	}
	dark, _ := declared["darkSvg"].(string)
	if dark == "" {
		return &agentIcon{light: icon, dark: icon}, nil
	}
	darkIcon, err := pluginicons.CompileSVG(name+"/dark", []byte(dark))
	if err != nil {
		return nil, fmt.Errorf("the dark icon of %s: %w", name, err)
	}
	return &agentIcon{light: icon, dark: darkIcon}, nil
}
