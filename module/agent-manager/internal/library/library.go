// Package library is what the user keeps once and turns on for each agent: MCP servers, hooks,
// instructions, documents, environment variables, skills, model providers and plans. It keeps them in
// its own directory. The plugins of the agents know the files of their CLIs: they say what a file
// holds and edit a staged copy of it, and this package decides, checks, backs up and writes.
package library

import (
	"context"
	"encoding/json/v2"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	libraryFile      = "library.json"
	stateFile        = "state.json"
	stagingDirectory = "staging"
	// emptyRevision is the revision of a library that was never saved.
	emptyRevision = "empty"
)

// Library implements agents.Executor: it answers the commands about the library and hands the others on.
type Library struct {
	next    agents.Executor
	plugins *adapter.Plugins
	// failed records what went wrong without a caller to tell it to.
	failed func(operation string, err error)
	at     atomic.Pointer[place]
	// writing is held while a file is written, never while a plugin is called.
	writing sync.Mutex
	// renaming is held to rename a global provider, and shared by who uses one.
	renaming sync.RWMutex
	// activations has one lock for each agent whose providers were changed.
	activations sync.Map
	// models are the []agents.ListedModel each agent's plugin last listed, by the agent's key.
	models sync.Map
	checks serverChecks
}

// place is where the library is.
type place struct {
	adapter.Place
	directory string
}

// New answers the commands about the library over next.
func New(next agents.Executor, plugins *adapter.Plugins, failed func(operation string, err error)) *Library {
	return &Library{next: next, plugins: plugins, failed: failed}
}

// Execute runs one command of agents.Client.
func (l *Library) Execute(ctx context.Context, command string, payload, result any) error {
	switch command {
	case "agentLibrary.configure":
		return agents.Handle(ctx, payload, result, l.configure)
	case "agentLibrary.read":
		return agents.Handle(ctx, payload, result, placed(l, l.read))
	case "agentLibrary.save":
		return agents.Handle(ctx, payload, result, placed(l, l.save))
	case "agentLibrary.apply":
		return agents.Handle(ctx, payload, result, placed(l, l.apply))
	case "agentLibrary.parseServers":
		return agents.Handle(ctx, payload, result, parseServers)
	case "agentLibrary.checkServer":
		return agents.Handle(ctx, payload, result, l.checkServer)
	case "agentLibrary.serverProcesses":
		return agents.Handle(ctx, payload, result, l.serverProcesses)
	case "agentLibrary.endServerProcess":
		return agents.Handle(ctx, payload, result, l.endServerProcess)
	case "agentLibrary.createSkill":
		return agents.Handle(ctx, payload, result, placed(l, l.createSkill))
	case "agentLibrary.readSkill":
		return agents.Handle(ctx, payload, result, placed(l, l.readSkill))
	case "agentLibrary.writeSkill":
		return agents.Handle(ctx, payload, result, placed(l, l.writeSkill))
	case "agentLibrary.importSkill":
		return agents.Handle(ctx, payload, result, placed(l, l.importSkill))
	case "agentLibrary.checkSkillSources":
		return agents.Handle(ctx, payload, result, placed(l, l.checkSkillSources))
	case "agentLibrary.reinstallSkill":
		return agents.Handle(ctx, payload, result, placed(l, l.reinstallSkill))
	case "agentLibrary.removeSkill":
		return agents.Handle(ctx, payload, result, placed(l, l.removeSkill))
	case "agentProviders.restore":
		return agents.Handle(ctx, payload, result, placed(l, l.restore))
	case "agentProviders.read":
		return agents.Handle(ctx, payload, result, placed(l, l.listProviders))
	case "agentProviders.apply":
		return agents.Handle(ctx, payload, result, placed(l, l.applyProviders))
	case "agentProviders.showModels":
		return agents.Handle(ctx, payload, result, placed(l, l.showModels))
	case "agentProviders.useGlobalModel":
		return agents.Handle(ctx, payload, result, placed(l, l.useGlobalModel))
	case "agentProviders.activateGlobalModels":
		return agents.Handle(ctx, payload, result, placed(l, l.activateGlobalModels))
	case "agentPlans.list":
		return agents.Handle(ctx, payload, result, placed(l, l.listPlans))
	case "agentPlans.capture":
		return agents.Handle(ctx, payload, result, placed(l, l.capturePlan))
	case "agentPlans.update":
		return agents.Handle(ctx, payload, result, placed(l, l.renamePlan))
	case "agentPlans.delete":
		return agents.Handle(ctx, payload, result, placed(l, l.deletePlan))
	case "agentPlans.preview":
		return agents.Handle(ctx, payload, result, placed(l, l.previewPlan))
	case "agentPlans.apply":
		return agents.Handle(ctx, payload, result, placed(l, l.applyPlan))
	case "agentPlans.current":
		return agents.Handle(ctx, payload, result, placed(l, l.plansInUse))
	case "aiProviders.list":
		return agents.Handle(ctx, payload, result, placed(l, l.listGlobal))
	case "aiProviders.save":
		return agents.Handle(ctx, payload, result, placed(l, l.saveGlobal))
	case "aiProviders.remove":
		return agents.Handle(ctx, payload, result, placed(l, l.removeGlobal))
	case "aiProviders.setIcon":
		return agents.Handle(ctx, payload, result, placed(l, l.setGlobalIcon))
	}
	return l.next.Execute(ctx, command, payload, result)
}

// placed is a command that needs to know where the library is.
func placed[Q, A any](l *Library, work func(*place, Q) (A, error)) func(context.Context, Q) (A, error) {
	return func(_ context.Context, asked Q) (answer A, err error) {
		at, err := l.placeOf()
		if err != nil {
			return answer, err
		}
		return work(at, asked)
	}
}

func (l *Library) placeOf() (*place, error) {
	if at := l.at.Load(); at != nil {
		return at, nil
	}
	return nil, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.notConfigured", "The agent library is not configured.")
}

func (l *Library) configure(_ context.Context, config agents.LibraryConfig) (struct{}, error) {
	if !filepath.IsAbs(config.Directory) || !filepath.IsAbs(config.UserHome) {
		return struct{}{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidDirectory", "The library directory and user home must be absolute paths.")
	}
	l.at.Store(&place{adapter.Place{Home: config.UserHome, Environment: config.Environment}, config.Directory})
	return struct{}{}, nil
}

// activation holds the lock of the agent's providers until the answer is called.
func (l *Library) activation(key string) (release func()) {
	lock, _ := l.activations.LoadOrStore(key, new(sync.Mutex))
	lock.(*sync.Mutex).Lock()
	return lock.(*sync.Mutex).Unlock
}

func (at *place) path(names ...string) string {
	return filepath.Join(at.directory, filepath.Join(names...))
}

type libraryContent struct {
	Version int             `json:"version"`
	Library *agents.Library `json:"library"`
}

// load reads the library and its revision.
func (at *place) load() (*agents.Library, string, error) {
	data, err := readFile(at.path(libraryFile), maxLibraryFile)
	if err != nil {
		return nil, "", readRefused(err)
	}
	library := &agents.Library{}
	fill(library)
	if data == nil {
		return library, emptyRevision, nil
	}
	if !decodeLibrary(data, library) || check(library) != nil {
		return nil, "", agents.Refuse(coreapi.CodeParseFailed, "agentLibrary.invalidLibraryFile", "The agent library file is not a library Lithe reads.")
	}
	return library, digest(data), nil
}

func decodeLibrary(data []byte, library *agents.Library) bool {
	content := libraryContent{Version: -1}
	// One set was active for all agents before each set could be on for itself.
	var former struct {
		Library struct {
			Instructions struct {
				Active string `json:"active"`
			} `json:"instructions"`
		} `json:"library"`
	}
	if json.Unmarshal(data, &content) != nil || content.Version != 0 || content.Library == nil || json.Unmarshal(data, &former) != nil {
		return false
	}
	*library = *content.Library
	fill(library)
	if active := former.Library.Instructions.Active; active != "" {
		for i := range library.Instructions.Sets {
			set := &library.Instructions.Sets[i]
			set.On = set.ID == active
		}
	}
	return true
}

// fill makes the lists and the map that are always there.
func fill(library *agents.Library) {
	if library.MCPServers == nil {
		library.MCPServers = []agents.LibraryServer{}
	}
	if library.Hooks == nil {
		library.Hooks = []agents.LibraryHook{}
	}
	if library.Instructions.Sets == nil {
		library.Instructions.Sets = []agents.InstructionSet{}
	}
	if library.Instructions.Agents == nil {
		library.Instructions.Agents = map[string]agents.AgentInstructions{}
	}
}

// store writes the library and answers its new revision.
func (at *place) store(library *agents.Library) (string, error) {
	data, err := encodeJSON(libraryContent{Library: library})
	if err != nil {
		return "", writeFailed()
	}
	if len(data) > maxLibraryFile {
		return "", agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.libraryTooLarge", "The library would be larger than Lithe reads back.")
	}
	if atomicfile.Write(at.path(libraryFile), data, 0o600) != nil {
		return "", writeFailed()
	}
	return digest(data), nil
}

// state is what the library last wrote into the agents, by their keys.
type state struct {
	Version int `json:"version"`
	// Instructions are the digests of the blocks, Documents the records by recordKey.
	Instructions map[string]string                    `json:"instructions"`
	Documents    map[string]map[string]documentRecord `json:"documents"`
}

// loadState is empty when it cannot be read: then what the agents hold counts as edited.
func (at *place) loadState() *state {
	var held state
	if ok, err := readJSON(at.path(stateFile), &held); !ok || err != nil || held.Version != 0 {
		held = state{}
	}
	if held.Instructions == nil {
		held.Instructions = map[string]string{}
	}
	if held.Documents == nil {
		held.Documents = map[string]map[string]documentRecord{}
	}
	return &held
}

func (at *place) storeState(held *state) error {
	if writeJSON(at.path(stateFile), held) != nil {
		return writeFailed()
	}
	return nil
}

// record notes what was written of a document into an agent; nil forgets it.
func (at *place) record(agent, key string, record *documentRecord) error {
	held := at.loadState()
	records := held.Documents[agent]
	if old, ok := records[key]; record == nil && !ok || record != nil && ok && old == *record {
		return nil
	}
	if records == nil {
		records = map[string]documentRecord{}
	}
	if delete(records, key); record != nil {
		records[key] = *record
	}
	if held.Documents[agent] = records; len(records) == 0 {
		delete(held.Documents, agent)
	}
	return at.storeState(held)
}

// recordInstructions notes the block that was written into the instructions of an agent.
func (at *place) recordInstructions(agent, block string) error {
	held := at.loadState()
	if block == "" {
		delete(held.Instructions, agent)
	} else {
		held.Instructions[agent] = digest([]byte(block))
	}
	return at.storeState(held)
}

type saveRequest struct {
	Revision string         `json:"revision"`
	Library  agents.Library `json:"library"`
}

func (l *Library) save(at *place, asked saveRequest) (agents.LibrarySaved, error) {
	library := &asked.Library
	revision, err := l.replace(at, asked.Revision, library)
	if err != nil {
		return agents.LibrarySaved{}, err
	}
	return agents.LibrarySaved{Revision: revision, Instructions: l.syncInstructions(at, library, "")}, nil
}

func (l *Library) replace(at *place, revision string, library *agents.Library) (string, error) {
	l.writing.Lock()
	defer l.writing.Unlock()
	data, err := readFile(at.path(libraryFile), maxLibraryFile)
	if err != nil {
		return "", unreadable()
	}
	// A save also repairs a file that is no library. Then there are no values to keep.
	current, kept := emptyRevision, &agents.Library{}
	if data != nil {
		current = digest(data)
		if !decodeLibrary(data, kept) {
			kept = &agents.Library{}
		}
	}
	if current != revision {
		return "", revisionChanged()
	}
	fill(library)
	for i := range library.MCPServers {
		keepServerValues(&library.MCPServers[i], kept.MCPServers)
	}
	keepValues(library.Environment, kept.Environment)
	if err := check(library); err != nil {
		return "", err
	}
	return at.store(library)
}

// changed is the answer to a change of an agent. Revision is only there when the library may have
// changed too, Instructions when those of agents did.
type changed struct {
	Changed      bool                     `json:"changed"`
	Revision     string                   `json:"revision,omitempty"`
	Instructions []agents.InstructionSync `json:"instructions,omitempty"`
}

// importItem adds what add does to the library at revision. noted runs with the files still locked.
func (l *Library) importItem(at *place, revision string, add func(*agents.Library) error, noted func() error) (changed, error) {
	l.writing.Lock()
	defer l.writing.Unlock()
	library, current, err := at.load()
	if err != nil {
		return changed{}, err
	}
	if current != revision {
		return changed{}, revisionChanged()
	}
	if err := add(library); err != nil {
		return changed{}, err
	}
	if err := check(library); err != nil {
		return changed{}, err
	}
	if revision, err = at.store(library); err == nil && noted != nil {
		err = noted()
	}
	return changed{Changed: true, Revision: revision}, err
}

// hidden is library as it is answered, without the values of the variables.
func hidden(library *agents.Library) agents.Library {
	shown := *library
	shown.MCPServers = slices.Clone(library.MCPServers)
	for i := range shown.MCPServers {
		server := &shown.MCPServers[i]
		server.Environment, server.Headers = hideValues(server.Environment), hideValues(server.Headers)
	}
	shown.Environment = slices.Clone(library.Environment)
	for i := range shown.Environment {
		variable := &shown.Environment[i]
		variable.Value, variable.ValueSet = nil, variable.Value != nil
	}
	return shown
}

func revisionChanged() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.revisionChanged", "The library changed since it was read.")
}

func invalidChange(message string) error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidChange", message)
}

func notEditable() error {
	return agents.Refuse(coreapi.CodeNotSupported, "agentLibrary.notEditable", "The agent plugin does not change the agent's configuration.")
}

func editNotApplied() error {
	return agents.Refuse(coreapi.CodeProcessFailed, "agentLibrary.editNotApplied", "The edited configuration does not show the change, so it was not written.")
}

func fileChanged() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.fileChanged", "The configuration file changed meanwhile.")
}

func unknownItem() error {
	return agents.Refuse(coreapi.CodeEntryNotFound, "agentLibrary.unknownItem", "The library has no such item.")
}

func notInAgent() error {
	return agents.Refuse(coreapi.CodeEntryNotFound, "agentLibrary.notInAgent", "The user's configuration of the agent has no such item.")
}

func itemExists() error {
	return agents.Refuse(coreapi.CodeEntryExists, reasonItemExists, "The library already has an item of this kind and name.")
}

func libraryFull() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, reasonLibraryFull, "The library holds as many items of this kind as it can.")
}

func notGranted() error {
	return agents.Refuse(coreapi.CodePermissionDenied, "agentLibrary.notGranted", "The user has not allowed the plugin to change this agent's configuration.")
}

// agent is the agent of key, refused when its configuration may not be changed.
func (l *Library) agent(key string) (*adapter.Agent, error) {
	agent := l.plugins.Agents().Find(key)
	if agent == nil || agent.Declared.Configuration == nil {
		return nil, agents.Refuse(coreapi.CodeEntryNotFound, "agentLibrary.unknownAgent", "No installed plugin declares configuration for this agent.")
	}
	if !agent.MayConfigure {
		return nil, notGranted()
	}
	return agent, nil
}

// configurable are the agents whose plugins declare configuration.
func (l *Library) configurable() []*adapter.Agent {
	return slices.DeleteFunc(slices.Clone(l.plugins.Agents().All), func(agent *adapter.Agent) bool { return agent.Declared.Configuration == nil })
}

// sortedKeys are the keys of a map in order.
func sortedKeys[V any](of map[string]V) []string { return slices.Sorted(maps.Keys(of)) }

func containsFold(text, part string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(part))
}
