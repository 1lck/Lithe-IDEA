package records

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

// catalog is the agents there are, by their keys, and in the order they were configured.
type catalog struct {
	byKey map[string]*agent
	order []*agent
}

// agent is an agent with what its plugin declares about its records.
type agent struct {
	agents.CatalogAgent
	key      string
	version  string
	declared declaration
}

type declaration struct {
	ID       string
	Sources  []source `json:"sessionSources"`
	Terminal *struct{ ResumeArguments []string }
	// Usage is the functions that answer them, "" for one the plugin does not have.
	Usage struct{ RateLimits, ExchangeRates string }
}

// source is a directory of session files and the functions of the plugin that read them.
type source struct {
	ID string
	// ParserVersion may be written as 2.0 in a manifest.
	ParserVersion  float64
	Roots, Include []string
	// Convert turns files that are not JSON lines into ones that are, a page at a time when Paged.
	Convert    string
	Paged      bool
	Scan, Read string
}

// SetAgents takes over the agents the plugins declare, as Core has checked them.
func (r *Records) SetAgents(plugins []agents.ConfiguredPlugin, configured []agents.CatalogAgent) error {
	next := catalog{byKey: map[string]*agent{}}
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
		var declared []declaration
		if err := json.Unmarshal(manifest.Agents, &declared); err != nil {
			return err
		}
		for _, found := range accepted {
			at := slices.IndexFunc(declared, func(d declaration) bool { return d.ID == found.AgentID })
			if at < 0 {
				continue
			}
			known := &agent{CatalogAgent: found, key: found.Key(), version: manifest.Version, declared: declared[at]}
			next.byKey[known.key] = known
			next.order = append(next.order, known)
		}
	}
	r.catalog.Store(&next)
	return nil
}

func unknownAgent() error {
	return refusal(coreapi.CodeEntryNotFound, "agentSessions.unknownAgent", "No installed plugin declares this agent.")
}

// readable is the agent key names, when the user lets Lithe read its sessions.
func (r *Records) readable(key string) (*agent, error) {
	found := r.catalog.Load().byKey[key]
	switch {
	case found == nil:
		return nil, unknownAgent()
	case !found.MayReadSessions:
		return nil, refusal(coreapi.CodePermissionDenied, "agentSessions.readNotGranted", "The user has not allowed Lithe to read this agent's sessions.")
	case len(found.declared.Sources) == 0:
		return nil, refusal(coreapi.CodeNotSupported, "agentSessions.noSources", "The agent declares no session records.")
	}
	return found, nil
}

// authorized checks again what readable did: a call of a plugin can outlive the grant and even the
// installed version of the plugin.
func (r *Records) authorized(known *agent) error {
	current, err := r.readable(known.key)
	if err == nil && current != known && (current.version != known.version || !reflect.DeepEqual(current.declared.Sources, known.declared.Sources)) {
		err = unknownAgent()
	}
	return err
}

// covered are the keys of the requested agents, or without any of all, that Lithe may read. Nothing
// may be asked of the cache when there are none, as it would answer for every agent it has.
func (r *Records) covered(requested []string) []string {
	var keys []string
	for _, known := range r.catalog.Load().order {
		if _, err := r.readable(known.key); err == nil && (len(requested) == 0 || slices.Contains(requested, known.key)) {
			keys = append(keys, known.key)
		}
	}
	return keys
}

// splitKey is the plugin and the agent of a key, or false when it is none.
func splitKey(key string) (plugin, agent string, ok bool) {
	plugin, agent, ok = strings.Cut(key, "/")
	return plugin, agent, ok && plugin != "" && agent != ""
}

// rooted is a source with the directory it has here.
type rooted struct {
	source
	// directory has the files scan and read work on: the ones the agent wrote, or the converted ones.
	directory string
	// written are the files the agent wrote.
	written sessions.Source
}

func (s *rooted) converted() bool { return s.Convert != "" }

// sources are the sources of known whose directory can be told.
func (at *place) sources(known *agent) []rooted {
	var found []rooted
	for _, declared := range known.declared.Sources {
		root := at.resolveRoot(declared.Roots)
		if root == "" {
			continue
		}
		written, err := sessions.NewSource(root, declared.Include)
		if err != nil {
			continue
		}
		source := rooted{declared, written.Root(), written}
		if source.converted() {
			source.directory = filepath.Join(at.convertedFiles(known.key), digestOf(declared.ID))
		}
		found = append(found, source)
	}
	return found
}

// resolveRoot is the first of roots whose variable has an absolute path, "" for none. A root is
// ${userHome} or ${env:NAME}, and names of directories below it.
func (at *place) resolveRoot(roots []string) string {
	for _, root := range roots {
		variable, below, ok := strings.Cut(root, "}")
		base := at.home
		if name, isEnvironment := strings.CutPrefix(variable, "${env:"); isEnvironment {
			base = strings.TrimSpace(at.environment[name])
		} else if variable != "${userHome" {
			continue
		}
		if !ok || !filepath.IsAbs(base) || strings.ContainsAny(below, "$\\\x00") || below != "" && below[0] != '/' ||
			slices.ContainsFunc(strings.Split(below, "/"), func(name string) bool { return name == "." || name == ".." }) {
			continue
		}
		return filepath.Join(base, filepath.FromSlash(below))
	}
	return ""
}

// sourceOf is the source of a session file, the one with the deepest directory, or nil. A file its
// agent wrote for a converter belongs to none, as nobody can read it before.
func (at *place) sourceOf(sources []rooted, path string) *rooted {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil
	}
	cached := sessions.Within(at.cache, path)
	if !cached && forConverter(sources, path) {
		return nil
	}
	var found *rooted
	for i := range sources {
		source := &sources[i]
		if sessions.Within(source.directory, path) && source.converted() == cached && (found == nil || len(source.directory) > len(found.directory)) {
			found = source
		}
	}
	return found
}

func forConverter(sources []rooted, path string) bool {
	return slices.ContainsFunc(sources, func(s rooted) bool { return s.converted() && s.written.Matches(path) })
}

// contextWindows are the context windows of the models the plugins listed last, by agent and model.
type contextWindows struct {
	mu      sync.Mutex
	byAgent map[string]map[string]uint64
}

func (w *contextWindows) keep(view *agents.ProvidersView) {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := maps.Clone(w.byAgent)
	if next == nil {
		next = map[string]map[string]uint64{}
	}
	for _, listed := range view.Agents {
		models := map[string]uint64{}
		for _, model := range listed.Models {
			if model.ContextWindow > 0 {
				models[model.ID] = uint64(model.ContextWindow)
			}
		}
		if len(models) != 0 {
			next[listed.Agent] = models
		}
	}
	w.byAgent = next
}

func (w *contextWindows) of(agent, model string) uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.byAgent[agent][model]
}
