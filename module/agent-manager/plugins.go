package main

import (
	"errors"
	"fmt"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/gfx"
)

// agentIcon is an agent's icon on the light and the dark palette.
type agentIcon struct{ light, dark gfx.Icon }

// readAdapter reads what a plugin declares, and the icons its agents have by agent key. A picture it
// cannot draw is an error beside the plugin, and leaves that agent the generic icon.
func readAdapter(peer lithe.ChannelPeer) (*adapter.Plugin, map[string]*agentIcon, error) {
	if peer.Version != 1 {
		return nil, nil, fmt.Errorf("unsupported agent adapter version %d", peer.Version)
	}
	plugin, err := adapter.Read(peer.PluginID, peer.Data)
	if err != nil {
		return nil, nil, err
	}
	icons := map[string]*agentIcon{}
	var failure error
	for _, agent := range plugin.Agents {
		key := peer.PluginID + "/" + agent.ID
		icon, err := readIcon(key, agent.Icon)
		failure = errors.Join(failure, err)
		if icon != nil {
			icons[key] = icon
		}
	}
	return plugin, icons, failure
}

// readIcon compiles the pictures of an agent, nil for an agent without.
func readIcon(name string, declared *adapter.Icon) (*agentIcon, error) {
	if declared == nil || declared.SVG == "" {
		return nil, nil
	}
	icon, err := pluginicons.CompileSVG(name, []byte(declared.SVG))
	if err != nil {
		return nil, fmt.Errorf("the icon of %s: %w", name, err)
	}
	if declared.DarkSVG == "" {
		return &agentIcon{light: icon, dark: icon}, nil
	}
	darkIcon, err := pluginicons.CompileSVG(name+"/dark", []byte(declared.DarkSVG))
	if err != nil {
		return nil, fmt.Errorf("the dark icon of %s: %w", name, err)
	}
	return &agentIcon{light: icon, dark: darkIcon}, nil
}
