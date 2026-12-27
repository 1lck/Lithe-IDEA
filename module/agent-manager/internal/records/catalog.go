package records

import (
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

type (
	agent  = adapter.Agent
	source = adapter.Source
)

func unknownAgent() error {
	return agents.Refuse(coreapi.CodeEntryNotFound, "agentSessions.unknownAgent", "No installed plugin declares this agent.")
}

// readable is the agent key names, when the user lets Lithe read its sessions.
func (r *Records) readable(key string) (*agent, error) {
	found := r.plugins.Agents().Find(key)
	switch {
	case found == nil:
		return nil, unknownAgent()
	case !found.MayReadSessions:
		return nil, agents.Refuse(coreapi.CodePermissionDenied, "agentSessions.readNotGranted", "The user has not allowed Lithe to read this agent's sessions.")
	case len(found.Declared.Sources) == 0:
		return nil, agents.Refuse(coreapi.CodeNotSupported, "agentSessions.noSources", "The agent declares no session records.")
	}
	return found, nil
}

// authorized checks again what readable did: a call of a plugin can outlive the grant and even the
// installed version of the plugin.
func (r *Records) authorized(known *agent) error {
	current, err := r.readable(known.Key)
	if err == nil && current != known && (current.PluginVersion != known.PluginVersion || !reflect.DeepEqual(current.Declared.Sources, known.Declared.Sources)) {
		err = unknownAgent()
	}
	return err
}

// covered are the keys of the requested agents, or without any of all, that Lithe may read. Nothing
// may be asked of the cache when there are none, as it would answer for every agent it has.
func (r *Records) covered(requested []string) []string {
	var keys []string
	for _, known := range r.plugins.Agents().All {
		if _, err := r.readable(known.Key); err == nil && (len(requested) == 0 || slices.Contains(requested, known.Key)) {
			keys = append(keys, known.Key)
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
	for _, declared := range known.Declared.Sources {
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
			source.directory = filepath.Join(at.convertedFiles(known.Key), digestOf(declared.ID))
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
