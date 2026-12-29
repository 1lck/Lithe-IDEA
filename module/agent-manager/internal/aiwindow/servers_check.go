package aiwindow

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Core checks a library MCP server the way an agent connects to it, and lists and ends the
// processes of this machine that run the library's stdio servers. The window asks for both only
// when the user does, shows what Core found and saves the tools the user turns off from the check's
// list as any edit of the server is saved.

// The bounds of a check of a server, as Core keeps them: each of the two timeouts is 30 seconds
// when the server has none and at most 120; ending the server's processes takes up to six seconds
// more. checkMargin covers the call's own way to Core and back.
const (
	checkDefaultTimeout = 30
	checkMaxTimeout     = 120
	checkCleanup        = 6 * time.Second
	checkMargin         = 10 * time.Second
)

// The codes of a check Core refused for a reason the dialog says in place, not over the page.
var serverCheckCodes = []string{"agentLibrary.checkBusy", "agentLibrary.valueMissing", "agentLibrary.unknownItem"}

// The codes of ending a process the dialog says in place: the process is gone, or not one the list
// may end, or the system did not end it.
var processEndCodes = []string{
	"agentLibrary.processGone", "agentLibrary.notServerProcess",
	"agentLibrary.processEndRefused", "agentLibrary.processEndTimedOut",
}

// serverCheck is the dialog of the check of a library server: what the check found and the tools
// agents leave out as the dialog edits them.
type serverCheck struct {
	open bool
	name string
	seq  int
	// running says the check runs; err is the code Core refused it with.
	running bool
	err     string
	result  *agents.ServerCheck
	// disabled is the server's disabledTools as the dialog edits it, from the library's when the
	// check answered; saved is that list as the library holds it.
	disabled, saved []string
	saving          bool
}

// rowCheck is the last check of a library server, as the server's row says it.
type rowCheck struct {
	// server is the server as it was checked: what the check found says nothing of other settings.
	server agents.LibraryServer
	// running says the check runs; err is the code of a check that did not take place, and result
	// what one that did found, without its tools and the server's standard error.
	running bool
	err     string
	result  *agents.ServerCheck
}

// changed says the dialog turned tools on or off.
func (c *serverCheck) changed() bool {
	if len(c.disabled) != len(c.saved) {
		return true
	}
	for _, name := range c.disabled {
		if !slices.Contains(c.saved, name) {
			return true
		}
	}
	return false
}

// toolOff says agents leave the tool of name out, as the dialog edits it.
func (c *serverCheck) toolOff(name string) bool {
	return slices.Contains(c.disabled, name)
}

// serverProcessList is the dialog of the processes that run the library's stdio servers.
type serverProcessList struct {
	open bool
	seq  int
	// loading says the list is being read; err is the code of a read that failed.
	loading bool
	err     string
	list    agents.ServerProcesses
	// ending is the process being ended, by its key; problem the code of an end that failed.
	ending  string
	problem string
}

// processKey names a process for the dialog, as Core names it: its ID and its start.
func processKey(process agents.ServerProcess) string {
	return strconv.FormatUint(uint64(process.ProcessID), 10) + "\x00" + process.StartKey
}

// libraryServer is the library's server of name, and whether there is one.
func (l *libraryModel) libraryServer(name string) (agents.LibraryServer, bool) {
	for _, server := range l.view.Library.MCPServers {
		if server.Name == name {
			return server, true
		}
	}
	return agents.LibraryServer{}, false
}

// hasStdioServer says the library holds a server Core starts on this machine, the only kind whose
// processes Core lists.
func (l *libraryModel) hasStdioServer() bool {
	return slices.ContainsFunc(l.view.Library.MCPServers, func(server agents.LibraryServer) bool {
		return server.Transport == "stdio"
	})
}

// sameConnection says an agent starts or reaches a and b alike, so that a check of one holds for the
// other.
func sameConnection(a, b agents.LibraryServer) bool {
	sameVariables := func(a, b []agents.ServerVariable) bool {
		return slices.EqualFunc(a, b, func(a, b agents.ServerVariable) bool {
			return a.Name == b.Name && a.ValueSet == b.ValueSet
		})
	}
	return a.Transport == b.Transport && a.Command == b.Command && a.URL == b.URL && slices.Equal(a.Args, b.Args) &&
		sameVariables(a.Environment, b.Environment) && sameVariables(a.Headers, b.Headers) &&
		a.StartupTimeoutSeconds == b.StartupTimeoutSeconds && a.CallTimeoutSeconds == b.CallTimeoutSeconds
}

// checkOf is the last check of server, or nil when there is none or the server's settings changed
// since.
func (l *libraryModel) checkOf(server agents.LibraryServer) *rowCheck {
	if check := l.checks[server.Name]; check != nil && sameConnection(check.server, server) {
		return check
	}
	return nil
}

// checking says a check of the library's server of name runs, for which Core refuses another.
func (l *libraryModel) checking(name string) bool {
	check := l.checks[name]
	return check != nil && check.running
}

// canCheckAll says the library holds a server that Check All checks: one that misses a value Core
// does not check, which its row says already.
func (l *libraryModel) canCheckAll() bool {
	return slices.ContainsFunc(l.view.Library.MCPServers, func(server agents.LibraryServer) bool { return !server.ValuesMissing() })
}

// checkTimeout bounds a check of server: both of its timeouts as Core applies them, then ending its
// processes.
func checkTimeout(server agents.LibraryServer) time.Duration {
	bound := func(seconds uint32) time.Duration {
		if seconds == 0 {
			seconds = checkDefaultTimeout
		}
		return time.Duration(min(seconds, checkMaxTimeout)) * time.Second
	}
	return bound(server.StartupTimeoutSeconds) + bound(server.CallTimeoutSeconds) + checkCleanup + checkMargin
}

// checkServer opens the check dialog on the library's server of name and checks it.
func (m *Model) checkServer(name string) {
	c := &m.library.check
	if c.saving {
		return
	}
	*c = serverCheck{open: true, name: name, seq: c.seq}
	m.runServerCheck()
}

// runServerCheck checks the dialog's server again. The answer carries the end of what the server
// wrote to its standard error, which only this dialog shows.
func (m *Model) runServerCheck() {
	l := &m.library
	c := &l.check
	if c.saving {
		return
	}
	server, ok := l.libraryServer(c.name)
	if !ok {
		c.err = "agentLibrary.unknownItem"
		return
	}
	c.seq++
	mine, name := c.seq, c.name
	c.running, c.err, c.result = true, "", nil
	m.record("aiWindow.library.mcpServers.check")
	m.askServerCheck(server, true, func(result agents.ServerCheck, code string) {
		if c.seq != mine {
			return
		}
		c.running = false
		if code != "" {
			c.err = code
			return
		}
		c.result = &result
		current, _ := l.libraryServer(name)
		c.saved, c.disabled = slices.Clone(current.DisabledTools), slices.Clone(current.DisabledTools)
	})
}

// checkAllServers checks every library server, one after another in the library's order, so that no
// two of them start at once for it. Each row says what its check found; a check that fails does not
// keep the next one from running.
func (m *Model) checkAllServers() {
	l := &m.library
	if l.checkingAll || !l.canCheckAll() {
		return
	}
	var names []string
	for _, server := range l.view.Library.MCPServers {
		names = append(names, server.Name)
	}
	l.checkingAll = true
	m.record("aiWindow.library.mcpServers.checkAll")
	m.checkNextServer(names)
}

// checkNextServer checks the first of names that can be checked now, then the ones after it. It
// passes over a server removed meanwhile, one that misses a value and one the dialog is checking.
func (m *Model) checkNextServer(names []string) {
	l := &m.library
	for i, name := range names {
		server, ok := l.libraryServer(name)
		if !ok || server.ValuesMissing() || l.checking(name) {
			continue
		}
		m.askServerCheck(server, false, func(agents.ServerCheck, string) { m.checkNextServer(names[i+1:]) })
		return
	}
	l.checkingAll = false
}

// askServerCheck has Core check a library server, keeps what it found for the server's row and
// hands it to done, or the code of a check that did not take place. Core starts a stdio server with
// the variables the host adds and ends everything it started when the check ends. stderr asks for
// the end of what the server wrote to its standard error.
func (m *Model) askServerCheck(server agents.LibraryServer, stderr bool, done func(result agents.ServerCheck, code string)) {
	l := &m.library
	row := &rowCheck{server: server, running: true}
	if l.checks == nil {
		l.checks = map[string]*rowCheck{}
	}
	l.checks[server.Name] = row
	parent, source, environment := userAction(m.ctx, "agentLibrary.checkServer"), m.opts.Source, m.opts.ServerEnvironment
	timeout := checkTimeout(server)
	m.spawn(func() {
		var added map[string]string
		if environment != nil {
			added = environment()
		}
		ctx, cancel := context.WithTimeout(parent, timeout)
		result, err := source.CheckServer(ctx, server.Name, added, stderr)
		cancel()
		m.post(func() {
			row.running = false
			if err != nil {
				if !slices.Contains(serverCheckCodes, errorCode(err)) {
					m.failed("agentLibrary.checkServer", err)
				}
				row.err = errorCode(err)
			} else {
				found := result
				found.Tools, found.Stderr = nil, nil
				row.result = &found
			}
			done(result, row.err)
		})
	})
}

// closeServerCheck closes the check dialog; a check still running ends in Core and only the
// server's row says what it found.
func (m *Model) closeServerCheck() {
	c := &m.library.check
	if c.saving {
		return
	}
	*c = serverCheck{seq: c.seq + 1}
}

// switchCheckedTool lets agents use the checked server's tool of name, or leaves it out.
func (m *Model) switchCheckedTool(name string, on bool) {
	c := &m.library.check
	if c.saving {
		return
	}
	switch {
	case on:
		c.disabled = slices.DeleteFunc(c.disabled, func(tool string) bool { return tool == name })
	case !c.toolOff(name) && len(c.disabled) < maxDisabledTools:
		c.disabled = append(c.disabled, name)
	}
}

// dropUnlistedTools takes the names the server no longer lists out of the tools agents leave out.
func (m *Model) dropUnlistedTools() {
	c := &m.library.check
	if c.saving || c.result == nil {
		return
	}
	c.disabled = slices.DeleteFunc(c.disabled, func(tool string) bool {
		return slices.Contains(c.result.UnlistedDisabledTools, tool)
	})
}

// saveCheckedTools saves the tools the check dialog turned off as the server's disabledTools, then
// brings the agents that hold the server up to date, as saving the server's dialog does.
func (m *Model) saveCheckedTools() {
	l := &m.library
	c := &l.check
	if !c.open || c.running || c.saving || l.busy("server:"+c.name) {
		return
	}
	name := c.name
	library := l.savedLibrary()
	at := slices.IndexFunc(library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == name })
	if at < 0 || !c.changed() {
		return
	}
	server := library.MCPServers[at]
	server.DisabledTools = slices.Clone(c.disabled)
	library.MCPServers[at] = server
	on := agentsWith(l.view.States.MCPServers[name], agents.ItemOn)
	revision := l.view.Revision
	c.saving = true
	m.change("agentLibrary.save", []string{"server:" + name}, func(ctx context.Context, source Source) error {
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			return err
		}
		for _, key := range on {
			if _, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: name}); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		c.saving = false
		if err != nil || c.name != name {
			return
		}
		c.saved = slices.Clone(c.disabled)
		m.record("aiWindow.library.mcpServers.saveTools")
		m.savedToast()
	})
}

// agentTools are where the host found the agents' CLIs, which Core needs to tell the agent that
// started a server's process.
func (m *Model) agentTools() []agents.AgentTool {
	var tools []agents.AgentTool
	for _, agent := range m.agents() {
		probe, ok := m.cli.probe(agent.Key)
		if !ok || !probe.Found() || !agents.ValidToolPath(probe.Path) || len(tools) == agents.MaxAgentTools {
			continue
		}
		tools = append(tools, agents.AgentTool{PluginID: agent.PluginID, AgentID: agent.AgentID, Path: probe.Path})
	}
	return tools
}

// openServerProcesses opens the dialog of the processes that run the library's stdio servers and
// reads them.
func (m *Model) openServerProcesses() {
	p := &m.library.processes
	*p = serverProcessList{open: true, seq: p.seq}
	m.readServerProcesses()
}

// readServerProcesses reads the processes again.
func (m *Model) readServerProcesses() {
	p := &m.library.processes
	p.seq++
	mine := p.seq
	p.loading, p.err = true, ""
	parent, source, tools := userAction(m.ctx, "agentLibrary.serverProcesses"), m.opts.Source, m.agentTools()
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		list, err := source.ServerProcesses(ctx, tools)
		cancel()
		m.post(func() {
			if p.seq != mine {
				return
			}
			p.loading = false
			if err != nil {
				m.failed("agentLibrary.serverProcesses", err)
				p.err = errorCode(err)
				return
			}
			p.list = list
		})
	})
}

// closeServerProcesses closes the processes dialog; a read still running is dropped.
func (m *Model) closeServerProcesses() {
	p := &m.library.processes
	*p = serverProcessList{seq: p.seq + 1}
}

// askEndServerProcess ends a listed process and everything it started once the user confirms:
// the agent that started it loses the servers it runs.
func (m *Model) askEndServerProcess(process agents.ServerProcess) {
	lang := m.lang()
	id := strconv.FormatUint(uint64(process.ProcessID), 10)
	text := i18n.Shared(lang, "desktop.aiWindow.library.processes.endText")
	switch {
	case process.Descendants == 1:
		text = i18n.Shared(lang, "desktop.aiWindow.library.processes.endTextTreeOne")
	case process.Descendants > 1:
		text = i18n.SharedFormat(lang, "desktop.aiWindow.library.processes.endTextTree", map[string]string{"count": strconv.Itoa(process.Descendants)})
	}
	m.ask(i18n.SharedFormat(lang, "desktop.aiWindow.library.processes.endTitle", map[string]string{"id": id}), text,
		i18n.Shared(lang, "desktop.aiWindow.library.processes.end"), func() { m.endServerProcess(process) })
}

// endServerProcess ends a listed process with everything it started, then reads the list again. A
// process that ended meanwhile, or one Core may not or could not end, is said in the dialog.
func (m *Model) endServerProcess(process agents.ServerProcess) {
	p := &m.library.processes
	key := processKey(process)
	p.ending, p.problem = key, ""
	parent, source := userAction(m.ctx, "agentLibrary.endServerProcess"), m.opts.Source
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		ended, err := source.EndServerProcess(ctx, process.ProcessID, process.StartKey)
		cancel()
		m.post(func() {
			if p.ending == key {
				p.ending = ""
			}
			if !p.open {
				return
			}
			if err != nil {
				if !slices.Contains(processEndCodes, errorCode(err)) {
					m.failed("agentLibrary.endServerProcess", err)
				}
				p.problem = errorCode(err)
				m.readServerProcesses()
				return
			}
			m.record("aiWindow.library.mcpServers.endProcess")
			m.written(plural(ended, i18n.Shared(m.lang(), "desktop.aiWindow.library.processes.endedOne"),
				i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.processes.ended", map[string]string{"count": strconv.Itoa(ended)})))
			m.readServerProcesses()
		})
	})
}
