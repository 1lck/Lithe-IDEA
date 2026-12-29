package library

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/mcpcheck"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/processes"
)

const (
	// maxChecks is how many servers are checked at once.
	maxChecks           = 4
	defaultCheckTimeout = 30 * time.Second
	maxCheckTimeout     = 120 * time.Second

	maxServerProcesses = 256
	// endGrace is how long the processes of a server may take to end on their own.
	endGrace = 2 * time.Second
)

// serverChecks are the checks that run: the process of each server, 0 before it started.
type serverChecks struct {
	mu      sync.Mutex
	running map[string]int
}

func (c *serverChecks) begin(server string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, busy := c.running[server]; busy || len(c.running) == maxChecks {
		return false
	}
	c.started(server, 0)
	return true
}

func (c *serverChecks) started(server string, pid int) {
	if c.running == nil {
		c.running = map[string]int{}
	}
	c.running[server] = pid
}

func (c *serverChecks) end(server string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.running, server)
}

func (c *serverChecks) processes() []int32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var ids []int32
	for _, pid := range c.running {
		if pid != 0 {
			ids = append(ids, int32(pid))
		}
	}
	return ids
}

type checkRequest struct {
	Server      string            `json:"server"`
	Environment map[string]string `json:"environment"`
	Stderr      bool              `json:"stderr"`
}

func checkTimeout(seconds uint32) time.Duration {
	if seconds == 0 {
		return defaultCheckTimeout
	}
	return min(time.Duration(seconds)*time.Second, maxCheckTimeout)
}

// checkServer checks a server of the library the way an agent connects to it.
func (l *Library) checkServer(ctx context.Context, asked checkRequest) (agents.ServerCheck, error) {
	at, err := l.placeOf()
	if err != nil {
		return agents.ServerCheck{}, err
	}
	library, _, err := at.load()
	if err != nil {
		return agents.ServerCheck{}, err
	}
	index := slices.IndexFunc(library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == asked.Server })
	if index < 0 {
		return agents.ServerCheck{}, unknownItem()
	}
	server := &library.MCPServers[index]
	if server.ValuesMissing() {
		return agents.ServerCheck{}, serverRefused(reasonValueMissing)
	}
	if !l.checks.begin(server.Name) {
		return agents.ServerCheck{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.checkBusy",
			"Lithe is already checking this server, or as many servers as it checks at once.")
	}
	defer l.checks.end(server.Name)

	secrets := slices.Collect(maps.Values(asked.Environment))
	values := map[string]string{}
	for _, variable := range server.Variables() {
		values[variable.Name] = deref(variable.Value)
		secrets = append(secrets, deref(variable.Value))
	}
	checked := mcpcheck.Server{Command: server.Command, Args: server.Args, Directory: at.Home}
	if server.Transport == transportStdio {
		checked.Environment = map[string]string{}
		maps.Copy(checked.Environment, asked.Environment)
		maps.Copy(checked.Environment, values)
	} else {
		checked = mcpcheck.Server{URL: server.URL, EventStream: server.Transport == transportSSE, Headers: values}
	}
	report := mcpcheck.Check(ctx, checked, mcpcheck.Budgets{
		Startup: checkTimeout(server.StartupTimeoutSeconds), Call: checkTimeout(server.CallTimeoutSeconds),
	}, func(pid int) {
		l.checks.mu.Lock()
		defer l.checks.mu.Unlock()
		l.checks.started(server.Name, pid)
	})

	answer := report.ServerCheck
	answer.Server, answer.Transport = server.Name, server.Transport
	unlisted := slices.Clone(server.DisabledTools)
	for i := range answer.Tools {
		tool := &answer.Tools[i]
		tool.Disabled = slices.Contains(server.DisabledTools, tool.Name)
		unlisted = slices.DeleteFunc(unlisted, func(name string) bool { return name == tool.Name })
	}
	if answer.Result == agents.ServerCheckOK && !answer.ToolsTruncated {
		answer.UnlistedDisabledTools = append([]string{}, unlisted...)
	}
	if asked.Stderr {
		answer.Stderr = report.Summary(secrets)
	}
	return answer, nil
}

// serverCommands are the names of the servers of the library that are started, and their command lines.
func (at *place) serverCommands() (names []string, commands []processes.Command, err error) {
	library, _, err := at.load()
	if err != nil {
		return nil, nil, err
	}
	for _, server := range library.MCPServers {
		if server.Transport == transportStdio {
			names = append(names, server.Name)
			commands = append(commands, processes.NewCommand(server.Command, server.Args))
		}
	}
	return names, commands, nil
}

// runningServers are the processes of this machine that run the library's servers, without those of
// the checks that run now.
func (l *Library) runningServers(ctx context.Context) (names []string, table processes.Table, running []processes.Running, err error) {
	at, err := l.placeOf()
	if err != nil {
		return nil, nil, nil, err
	}
	names, commands, err := at.serverCommands()
	if err != nil {
		return nil, nil, nil, err
	}
	if table, err = processes.Read(ctx); err != nil {
		return nil, nil, nil, agents.Refuse(coreapi.CodeProcessFailed, "agentLibrary.processTableUnreadable", "The processes of this machine could not be read.")
	}
	return names, table, table.Running(commands, l.checks.processes()), nil
}

func (l *Library) serverProcesses(ctx context.Context, asked struct {
	AgentTools []agents.AgentTool `json:"agentTools"`
}) (agents.ServerProcesses, error) {
	names, table, running, err := l.runningServers(ctx)
	if err != nil {
		return agents.ServerProcesses{}, err
	}
	// A CLI is often a link to the file that runs.
	paths := make([][]string, len(asked.AgentTools))
	for i, tool := range asked.AgentTools {
		paths[i] = []string{tool.Path}
		if resolved, err := filepath.EvalSymlinks(tool.Path); err == nil {
			paths[i] = append(paths[i], resolved)
		}
	}
	answer := agents.ServerProcesses{Processes: []agents.ServerProcess{}}
	for _, found := range running {
		if len(answer.Processes) == maxServerProcesses {
			answer.Truncated = true
			break
		}
		row := agents.ServerProcess{
			ProcessID: uint32(found.ID), StartKey: startKey(found.Process), StartedAtMs: found.Started, Descendants: len(found.Descendants),
		}
		for _, index := range found.Commands {
			row.Servers = append(row.Servers, names[index])
		}
		parents := table.Ancestors(found.Process)
		if len(parents) > 0 {
			row.Parent = &agents.ProcessParent{ProcessID: uint32(parents[0].ID), Name: parents[0].Name()}
		}
		for _, parent := range parents {
			if i := slices.IndexFunc(paths, parent.IsProgram); i >= 0 {
				row.Agent = &agents.ProcessAgent{PluginID: asked.AgentTools[i].PluginID, AgentID: asked.AgentTools[i].AgentID}
				break
			}
		}
		answer.Processes = append(answer.Processes, row)
	}
	return answer, nil
}

// startKey is what names a process together with its ID.
func startKey(p *processes.Process) string { return strconv.FormatInt(p.Started, 10) }

type endedProcesses struct {
	Ended int `json:"ended"`
}

// endServerProcess ends a process the list showed, or one of those it started, with all it started.
func (l *Library) endServerProcess(ctx context.Context, asked struct {
	ProcessID uint32 `json:"processID"`
	StartKey  string `json:"startKey"`
}) (endedProcesses, error) {
	_, table, running, err := l.runningServers(ctx)
	if err != nil {
		return endedProcesses{}, err
	}
	started, _ := strconv.ParseInt(asked.StartKey, 10, 64)
	process := table.Find(int32(asked.ProcessID), started)
	if process == nil {
		return endedProcesses{}, agents.Refuse(coreapi.CodeEntryNotFound, "agentLibrary.processGone", "The process is no longer running.")
	}
	if !slices.ContainsFunc(running, func(found processes.Running) bool {
		return found.Process == process || slices.Contains(found.Descendants, process)
	}) {
		return endedProcesses{}, agents.Refuse(coreapi.CodePermissionDenied, "agentLibrary.notServerProcess", "The process is not one the list of server processes shows.")
	}
	ended, err := processes.End(ctx, table.Tree(process), endGrace)
	switch {
	case err == nil:
		return endedProcesses{ended}, nil
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		return endedProcesses{}, agents.Refuse(coreapi.CodeTimedOut, "agentLibrary.processEndTimedOut", "The process was still running when Lithe stopped waiting for it to end.")
	}
	return endedProcesses{}, agents.Refuse(coreapi.CodePermissionDenied, "agentLibrary.processEndRefused", "The system refused to end the process.")
}
