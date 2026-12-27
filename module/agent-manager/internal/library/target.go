package library

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	functionTimeout = 10 * time.Second
	maxHookEvents   = 64
	// instructionsBackup is the backup ID of an instruction file that is not one of the declared files.
	instructionsBackup = "lithe:instructions"
)

// target is an agent with where its files are. A path is "" when the agent has none.
type target struct {
	at                   *place
	agent                *adapter.Agent
	configuration        *adapter.Configuration
	instructions, skills string
	files                []file
}

type file struct {
	ID     string `json:"id"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

func (at *place) target(agent *adapter.Agent) *target {
	declared := agent.Declared.Configuration
	to := &target{at: at, agent: agent, configuration: declared}
	if declared.Instructions != nil {
		to.instructions = at.Resolve(declared.Instructions.Roots)
	}
	if declared.Skills != nil {
		to.skills = at.Resolve(declared.Skills.Roots)
	}
	for _, declared := range declared.Files {
		if path := at.Resolve(declared.Roots); path != "" {
			to.files = append(to.files, file{ID: declared.ID, Path: path, Exists: exists(path)})
		}
	}
	return to
}

// documents are the declared directories by category.
func (to *target) documents() map[string]*adapter.Documents {
	declared := map[string]*adapter.Documents{
		agents.CategorySubagents: to.configuration.Subagents,
		agents.CategoryCommands:  to.configuration.Commands,
		agents.CategoryRules:     to.configuration.Rules,
	}
	for category, documents := range declared {
		if documents == nil {
			delete(declared, category)
		}
	}
	return declared
}

// directories are those that resolve, by category.
func (to *target) directories() map[string]*directory {
	found := map[string]*directory{}
	for category, declared := range to.documents() {
		if path := to.at.Resolve(declared.Roots); path != "" {
			// One that cannot be read says so itself.
			found[category], _ = openDirectory(category, path, declared)
		}
	}
	return found
}

// backupID is what the backup of the file at path goes by: the declared file it is, or else own.
func (to *target) backupID(path, own string) string {
	if at := slices.IndexFunc(to.files, func(file file) bool { return file.Path == path }); at >= 0 {
		return to.files[at].ID
	}
	return own
}

// backupPath is where the file of a backup is now, "" when nothing says so any more.
func (to *target) backupPath(id string) string {
	if at := slices.IndexFunc(to.files, func(file file) bool { return file.ID == id }); at >= 0 {
		return to.files[at].Path
	}
	if id == instructionsBackup {
		return to.instructions
	}
	category, name, _ := strings.Cut(id, ":")
	declared := to.documents()[category]
	if declared == nil || name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return ""
	}
	directory := to.at.Resolve(declared.Roots)
	if directory == "" {
		return ""
	}
	return filepath.Join(directory, name)
}

// snapshot is what the files of an agent hold, as its plugin read them.
type snapshot struct {
	Format      string                 `json:"format"`
	Version     *int                   `json:"version"`
	MCPServers  []agentServer          `json:"mcpServers"`
	Hooks       []agents.AgentHook     `json:"hooks"`
	HookEvents  []string               `json:"hookEvents"`
	Skills      []agents.ProvidedSkill `json:"skills"`
	Subagents   []agentDocument        `json:"subagents"`
	Commands    []agentDocument        `json:"commands"`
	Rules       []agentDocument        `json:"rules"`
	Environment []agentVariable        `json:"environment"`
	// Targets are the IDs of the files Lithe may change for each kind of item, "" for none.
	Targets struct {
		MCPServers  string `json:"mcpServers"`
		Hooks       string `json:"hooks"`
		Environment string `json:"environment"`
	} `json:"targets"`
}

func (s *snapshot) documents(category string) []agentDocument {
	switch category {
	case agents.CategorySubagents:
		return s.Subagents
	case agents.CategoryCommands:
		return s.Commands
	}
	return s.Rules
}

// check says whether the plugin may answer this for the declared files and the listed documents.
func (s *snapshot) check(declared *adapter.Configuration, listed []documentFile, content bool) bool {
	valid := s.Format == "litheAgentConfiguration" && s.Version != nil && *s.Version == 0 &&
		len(s.MCPServers) <= maxItems && len(s.Hooks) <= maxItems && len(s.Environment) <= maxItems && len(s.Skills) <= maxSkills &&
		len(s.HookEvents) <= maxHookEvents && !repeats(s.HookEvents)
	for i := range s.MCPServers {
		valid = valid && s.MCPServers[i].check()
	}
	for _, hook := range s.Hooks {
		valid = valid && validCLIEvent(hook.Event) && validHookBody(hook.Matcher, hook.Command, hook.TimeoutSeconds) &&
			validOrigin(hook.Origin) && validOptionalName(hook.Provider)
	}
	for _, event := range s.HookEvents {
		valid = valid && validCLIEvent(event)
	}
	for _, skill := range s.Skills {
		valid = valid && validName(skill.Name) && fits(skill.Description, maxDescription) && validOptionalName(skill.Provider)
	}
	for _, category := range agents.DocumentCategories {
		documents := s.documents(category)
		valid = valid && len(documents) <= maxReported
		for i := range documents {
			valid = valid && documents[i].check(category, listed, content)
		}
	}
	for i := range s.Environment {
		valid = valid && s.Environment[i].check()
	}
	for _, target := range []string{s.Targets.MCPServers, s.Targets.Hooks, s.Targets.Environment} {
		valid = valid && (target == "" || slices.ContainsFunc(declared.Files, func(file struct {
			ID    string
			Roots []string
		}) bool {
			return file.ID == target
		}))
	}
	return valid
}

// readAgent asks the plugin what files hold. With content it also gives the bodies of the documents.
func (l *Library) readAgent(to *target, files []file, documents []documentFile, content bool) (*snapshot, error) {
	if to.configuration.Read == "" {
		return &snapshot{}, nil
	}
	params := map[string]any{"agentID": to.agent.AgentID, "files": orEmpty(files)}
	if len(to.documents()) > 0 {
		params["documents"] = orEmpty(documents)
		if content {
			params["content"] = true
		}
	}
	read := &snapshot{}
	known, err := l.ask(to.agent, to.configuration.Read, params, read)
	if err != nil {
		return nil, unlessUnavailable(err, "agentLibrary.readFailed", "The agent plugin could not read the agent's configuration.")
	}
	if !known || !read.check(to.configuration, documents, content) {
		return nil, agents.Refuse(coreapi.CodeParseFailed, "agentLibrary.invalidSnapshot", "The agent plugin returned an invalid configuration.")
	}
	for i := range read.MCPServers {
		read.MCPServers[i].normalize()
	}
	return read, nil
}

// ask calls a function of an agent's plugin. known is false when the answer is not of answer's form.
func (l *Library) ask(agent *adapter.Agent, function string, params, answer any) (known bool, err error) {
	var data jsontext.Value
	if err := l.plugins.Call(agent.PluginID, function, params, &data, functionTimeout); err != nil {
		return false, err
	}
	return json.Unmarshal(data, answer, json.RejectUnknownMembers(true)) == nil, nil
}

// unlessUnavailable is the refusal details for a failed call, or that the plugin does not run.
func unlessUnavailable(err error, details, message string) error {
	var refused *adapter.Failure
	if errors.As(err, &refused) && refused.Code == adapter.Unavailable {
		return agents.Refuse(coreapi.CodeProcessFailed, "agentLibrary.backendUnavailable", "The agent plugin's backend does not run.")
	}
	return agents.Refuse(coreapi.CodeProcessFailed, details, message)
}

// callEdit has the plugin change a staged file and says whether it did.
func (l *Library) callEdit(to *target, params any) (bool, error) {
	var answer struct {
		Format  string `json:"format"`
		Version *int   `json:"version"`
		Changed *bool  `json:"changed"`
	}
	known, err := l.ask(to.agent, to.configuration.Edit, params, &answer)
	if err != nil {
		return false, unlessUnavailable(err, "agentLibrary.editFailed", "The agent plugin could not change the agent's configuration.")
	}
	if !known || answer.Format != "litheAgentConfigurationEdit" || answer.Version == nil || *answer.Version != 0 || answer.Changed == nil {
		return false, agents.Refuse(coreapi.CodeParseFailed, "agentLibrary.invalidEdit", "The agent plugin returned an invalid edit answer.")
	}
	return *answer.Changed, nil
}

func orEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

// edit is one change of one file of an agent.
type edit struct {
	at        *place
	owner, id string
	// path is the file as the agent names it, which may be a link.
	path string
	// change changes a copy of the file and says whether it did, shows refuses a copy without the change.
	change func(staging string, exists bool) (bool, error)
	shows  func(staging string) error
}

// edited is a file that was written, with what puts it back.
type edited struct {
	path, digest string
	original     []byte
	backup       *taken
}

// edit has the plugin change a copy of the file and replaces the file with it, once the plugin reads the
// change in it. It is nil when the file already had the change.
func (l *Library) edit(e *edit) (*edited, error) {
	real, err := realFile(e.path)
	if err != nil {
		return nil, err
	}
	original, err := readFile(real, maxConfigurationFile)
	if err != nil {
		return nil, readRefused(err)
	}
	staging, err := e.at.stage(real, original)
	if err != nil {
		return nil, err
	}
	defer l.remove(staging)
	did, err := e.change(staging, original != nil)
	if err != nil {
		return nil, err
	}
	next := original
	if did {
		if next, err = readFile(staging, maxConfigurationFile); err != nil {
			return nil, readRefused(err)
		}
		next = orEmpty(next)
	} else {
		// What the plugin left in the copy does not count then.
		fresh, err := e.at.stage(real, original)
		if err != nil {
			return nil, err
		}
		defer l.remove(fresh)
		staging = fresh
	}
	if err := e.shows(staging); err != nil || sameContent(next, original) {
		return nil, err
	}
	l.writing.Lock()
	defer l.writing.Unlock()
	now, err := readFile(real, maxConfigurationFile)
	if err != nil {
		return nil, readRefused(err)
	}
	if !sameContent(now, original) {
		return nil, fileChanged()
	}
	backup, err := l.write(e.at, e.owner, e.id, real, original, next)
	if err != nil {
		return nil, err
	}
	return &edited{real, digest(next), original, backup}, nil
}

// write backs a file up and replaces it.
func (l *Library) write(at *place, owner, id, path string, original, next []byte) (*taken, error) {
	backup, err := l.backUp(at, owner, id, original, next)
	if err != nil {
		return nil, backupFailed()
	}
	if backup.write(path, next) != nil {
		backup.undo()
		return nil, writeFailed()
	}
	return backup, nil
}

var stagedCount atomic.Uint64

// stage makes a private copy of a file for a plugin to change. The extension stays, as the plugin may
// tell the format by it.
func (at *place) stage(real string, original []byte) (string, error) {
	extension := filepath.Ext(real)
	if !only(strings.TrimPrefix(extension, "."), "") {
		extension = ""
	}
	path := at.path(stagingDirectory, fmt.Sprintf("edit-%d-%d%s", os.Getpid(), stagedCount.Add(1), extension))
	if writePrivate(path, original) != nil {
		return "", writeFailed()
	}
	return path, nil
}
