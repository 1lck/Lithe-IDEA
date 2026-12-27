// Package adapter is the agent plugins connected to Lithe Agent Manager: which agents they declare
// and how to call them.
package adapter

import (
	"encoding/json"
	"slices"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Call calls a function an agent plugin serves and reads its answer into result. With nil params it
// only makes sure that the plugin runs and has the function. A refusal is a *Failure.
type Call func(plugin, function string, params, result any, timeout time.Duration) error

// Failure is why an agent plugin did not do what it was asked.
type Failure struct{ Code, Message string }

func (f *Failure) Error() string { return f.Message }

// Unavailable is the code of a call of a plugin that does not run or has no such function.
const Unavailable = "plugin.function.unavailable"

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

// Find is the agent of a key, or nil.
func (a *Agents) Find(key string) *Agent { return a.byKey[key] }

// Agent is an agent with what its plugin declares about it.
type Agent struct {
	agents.CatalogAgent
	// Key is <pluginID>/<agentID>.
	Key           string
	PluginVersion string
	Declared      Declaration
}

// Declaration is the entry of an agent in the manifest of its plugin.
type Declaration struct {
	ID       string
	Sources  []Source `json:"sessionSources"`
	Terminal *struct{ ResumeArguments []string }
	// Usage is the functions that answer them, "" for one the plugin does not have.
	Usage         struct{ RateLimits, ExchangeRates string }
	LatestVersion *struct{ Function string }
}

// Source is a directory of session files and the functions of the plugin that read them.
type Source struct {
	ID string
	// ParserVersion may be written as 2.0 in a manifest.
	ParserVersion  float64
	Roots, Include []string
	// Convert turns files that are not JSON lines into ones that are, a page at a time when Paged.
	Convert    string
	Paged      bool
	Scan, Read string
}

// Configure takes over the agents the plugins declare, as Core has checked them.
func (p *Plugins) Configure(plugins []agents.ConfiguredPlugin, configured []agents.CatalogAgent) error {
	next := Agents{byKey: map[string]*Agent{}}
	for _, plugin := range plugins {
		var manifest struct {
			ID, Version string
			Agents      json.RawMessage
		}
		if err := json.Unmarshal(plugin.Manifest, &manifest); err != nil {
			return err
		}
		var accepted []agents.CatalogAgent
		for _, found := range configured {
			if found.PluginID == manifest.ID {
				accepted = append(accepted, found)
			}
		}
		if len(accepted) == 0 {
			continue
		}
		var declared []Declaration
		if err := json.Unmarshal(manifest.Agents, &declared); err != nil {
			return err
		}
		for _, found := range accepted {
			at := slices.IndexFunc(declared, func(d Declaration) bool { return d.ID == found.AgentID })
			if at < 0 {
				continue
			}
			known := &Agent{CatalogAgent: found, Key: found.Key(), PluginVersion: manifest.Version, Declared: declared[at]}
			next.byKey[known.Key] = known
			next.All = append(next.All, known)
		}
	}
	p.agents.Store(&next)
	return nil
}
