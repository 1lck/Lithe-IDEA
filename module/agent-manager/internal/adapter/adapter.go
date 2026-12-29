// Package adapter is the agent plugins connected to Lithe Agent Manager: which agents they declare
// and how to call them.
package adapter

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Call calls a function an agent plugin serves and reads its answer into result. With nil params it
// only makes sure that the plugin runs and has the function. A refusal is a *Failure.
type Call func(plugin, function string, params, result any, timeout time.Duration) error

// Plugins are the connected plugins. Its agents may change while others read them.
type Plugins struct {
	Call
	agents atomic.Pointer[Agents]
}

// New is no plugins yet, and call to reach later ones.
func New(call Call) *Plugins {
	p := &Plugins{Call: call}
	p.agents.Store(&Agents{})
	return p
}

// Agents are the agents of the last Configure.
func (p *Plugins) Agents() *Agents { return p.agents.Load() }

// Agents never change.
type Agents struct {
	// All are in the order they were configured.
	All   []*Agent
	byKey map[string]*Agent
}

// Catalog is the agents as the windows show them.
func (a *Agents) Catalog() []agents.CatalogAgent {
	catalog := make([]agents.CatalogAgent, len(a.All))
	for i, agent := range a.All {
		catalog[i] = agent.CatalogAgent
	}
	return catalog
}

// Find is the agent of a key, or nil.
func (a *Agents) Find(key string) *Agent { return a.byKey[key] }

// Agent is an agent with what its plugin declares about it.
type Agent struct {
	agents.CatalogAgent
	// Key is <pluginID>/<agentID>.
	Key           string
	PluginVersion string
	// MayConfigure says that the plugin was granted to change the agent's files.
	MayConfigure bool
	Declared     Declaration
}

// Place is what the directories of the agents are resolved with.
type Place struct {
	Home        string
	Environment map[string]string
}

// Resolve is the first of roots whose variable has an absolute path, "" for none. A root is
// ${userHome} or ${env:NAME}, and names of directories below it.
func (at Place) Resolve(roots []string) string {
	for _, root := range roots {
		variable, below, ok := splitRoot(root)
		base := at.Home
		if variable != "" {
			base = strings.TrimSpace(at.Environment[variable])
		}
		if ok && filepath.IsAbs(base) {
			return filepath.Join(append([]string{base}, below...)...)
		}
	}
	return ""
}

// Configure takes over the agents of the plugins, in the order of their keys.
func (p *Plugins) Configure(plugins []*Plugin) {
	next := Agents{byKey: map[string]*Agent{}}
	for _, plugin := range plugins {
		for at := range plugin.Agents {
			declared := &plugin.Agents[at]
			known := &Agent{CatalogAgent: plugin.catalogAgent(declared), PluginVersion: plugin.Version,
				MayConfigure: declared.Configuration != nil && plugin.may(agents.PermissionConfiguration), Declared: *declared}
			known.Key = known.CatalogAgent.Key()
			next.byKey[known.Key] = known
			next.All = append(next.All, known)
		}
	}
	slices.SortFunc(next.All, func(a, b *Agent) int {
		return cmp.Or(strings.Compare(a.PluginID, b.PluginID), strings.Compare(a.AgentID, b.AgentID))
	})
	p.agents.Store(&next)
}
