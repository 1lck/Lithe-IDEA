package library

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const maxItemDescription = 1024

// ComposerItems are the skills, commands and servers that the files of an agent have, for a prompt
// written before its CLI says what there is.
func (l *Library) ComposerItems(key string) ([]agents.ComposerItem, error) {
	agent, at := l.plugins.Agents().Find(key), l.at.Load()
	if agent == nil {
		return nil, agents.Refuse(coreapi.CodeInvalidRequest, "agents.unknownAgent", "The agent is not configured.")
	}
	if at == nil || !agent.MayConfigure || agent.Declared.Configuration == nil {
		return nil, nil
	}
	library, _, err := at.load()
	if err != nil {
		return nil, err
	}
	seen := l.view(at.target(agent), library, at.loadState())
	var items []agents.ComposerItem
	known := map[[2]string]bool{}
	add := func(kind, name, description string) {
		item := agents.ComposerItem{
			Kind: kind, ID: name, Name: name, Description: agents.Clip(description, maxItemDescription), Source: "library",
		}
		if identity := [2]string{kind, name}; item.Valid() && !known[identity] {
			known[identity] = true
			items = append(items, item)
		}
	}
	for _, skill := range seen.skills {
		add("skill", skill.Name, skill.Description)
	}
	if read := seen.snapshot; read != nil {
		for _, skill := range read.Skills {
			add("skill", skill.Name, skill.Description)
		}
		for _, command := range read.Commands {
			add("command", command.Name, command.Description)
		}
		for _, server := range read.MCPServers {
			if server.Enabled == nil || *server.Enabled {
				add("mcp", server.Name, "")
			}
		}
	}
	return items, nil
}
