package aiwindow

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// Pasted servers: the dialog of a new server also takes the text of an agent's configuration, or of
// one server, as the user copied it. Core reads the servers it describes (agentLibrary.parseServers);
// one server fills the form for the user to check, several are listed and added in one save. The
// values of their variables go only into that save: the window neither logs nor shows them.

// pastedServer is a server Core read from the pasted text as the dialog lists it: the server, the
// name it goes into the library under (the text's, or one the user types when the text gave none)
// and whether the user adds it.
type pastedServer struct {
	server agents.LibraryServer
	name   string
	pick   bool
}

// blockedPutCodes are Core's refusals of a put that say the agent cannot take the server: it does
// not connect with its transport, keeps no variables of its kind, or a value is missing. Such a
// refusal leaves the agent as it was, and the change goes on to the next agent.
var blockedPutCodes = map[string]bool{
	"agentLibrary.transportUnsupported": true,
	"agentLibrary.fieldUnsupported":     true,
	"agentLibrary.valueMissing":         true,
	"agentLibrary.serverOff":            true,
}

// showPaste switches the dialog of a new server between its form and the text the user pastes.
func (d *serverDialog) showPaste(on bool) {
	if d.reading {
		return
	}
	d.pasting, d.problem = on, ""
}

// closeServerDialog closes the server dialog and drops any in-flight paste read.
func (m *Model) closeServerDialog() {
	l := &m.library
	l.pasteRun++
	l.server.open = false
	l.server.reading = false
}

// readPasted has Core read the servers the pasted text describes. One server, with nothing Core
// could not read, fills the form; otherwise the dialog lists the servers and what Core could not
// read. A read the dialog no longer waits for, because it closed or read another text, is dropped.
func (m *Model) readPasted() {
	l := &m.library
	d := &l.server
	if !d.open || !d.pasting || d.reading {
		return
	}
	text := d.pasted
	if strings.TrimSpace(text) == "" {
		d.problem = "desktop.aiWindow.library.problem.pasteEmpty"
		return
	}
	l.pasteRun++
	run := l.pasteRun
	d.problem, d.failure, d.reading, d.found, d.problems = "", "", true, nil, nil
	parent, source := m.ctx, m.opts.Source
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		parsed, err := source.ParseServers(ctx, text)
		cancel()
		m.post(func() {
			if run != l.pasteRun {
				return
			}
			d.reading = false
			if !d.open || !d.pasting {
				return
			}
			if err != nil {
				if errorCode(err) == "agentLibrary.textTooLarge" {
					d.problem = "desktop.aiWindow.library.problem.pasteTooLarge"
					return
				}
				m.failed("agentLibrary.parseServers", err)
				d.failure = errorCode(err)
				return
			}
			if len(parsed.Servers) == 1 && len(parsed.Problems) == 0 {
				d.fill(parsed.Servers[0])
				return
			}
			d.problems = parsed.Problems
			for _, server := range parsed.Servers {
				row := pastedServer{server: server, name: server.Name}
				row.pick = validName(row.name) && !l.holdsLibraryServer(row.name)
				d.found = append(d.found, row)
			}
		})
	})
}

// fill puts the one server Core read from the pasted text into the form, the values of its
// variables typed in, and shows the form for the user to check before saving. A text without a
// name keeps the name the user typed. The server's switch is not taken: a new server starts on.
func (d *serverDialog) fill(server agents.LibraryServer) {
	if server.Name != "" {
		d.name = server.Name
	}
	for i, transport := range serverTransports {
		if transport == server.Transport {
			d.transport = i
		}
	}
	d.command, d.url, d.note = server.Command, server.URL, server.Note
	d.args = strings.Join(server.Args, "\n")
	d.disabledTools = strings.Join(server.DisabledTools, "\n")
	d.startupTimeout, d.callTimeout = secondsText(server.StartupTimeoutSeconds), secondsText(server.CallTimeoutSeconds)
	d.environment, d.headers = pastedDrafts(server.Environment), pastedDrafts(server.Headers)
	d.pasting, d.filled = false, true
	d.found, d.problems, d.failure = nil, nil, ""
}

// pastedDrafts are variables Core read from a pasted text as the form edits them: each value typed
// in, as the user would type it.
func pastedDrafts(variables []agents.ServerVariable) []variableDraft {
	if len(variables) == 0 {
		return nil
	}
	drafts := make([]variableDraft, 0, len(variables))
	for _, variable := range variables {
		draft := variableDraft{name: variable.Name}
		if variable.Value != nil {
			draft.value = *variable.Value
		}
		drafts = append(drafts, draft)
	}
	return drafts
}

// holdsLibraryServer says the library as last read has a server of name.
func (l *libraryModel) holdsLibraryServer(name string) bool {
	return slices.ContainsFunc(l.view.Library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == name })
}

// pastedProblem is the i18n key of why the listed server at i cannot be added as the user named
// it, or "" when it can: its name breaks the rule for names, the library has a server of it, or a
// server above it that the user adds has it.
func (l *libraryModel) pastedProblem(i int) string {
	found := l.server.found
	name := strings.TrimSpace(found[i].name)
	if !validName(name) {
		return "desktop.aiWindow.library.problem.name"
	}
	if l.holdsLibraryServer(name) {
		return "desktop.aiWindow.library.problem.nameTaken"
	}
	for _, earlier := range found[:i] {
		if earlier.pick && strings.TrimSpace(earlier.name) == name {
			return "desktop.aiWindow.library.problem.nameTaken"
		}
	}
	return ""
}

// pastedNames are the names of the listed servers the user adds.
func (d *serverDialog) pastedNames() []string {
	var names []string
	for _, row := range d.found {
		if row.pick {
			names = append(names, strings.TrimSpace(row.name))
		}
	}
	return names
}

// giveNames are the names of the servers the dialog puts into the agents ticked under it: the
// servers listed and picked from a pasted text, or the form's one.
func (d *serverDialog) giveNames() []string {
	if d.pasting {
		return d.pastedNames()
	}
	return []string{d.name}
}

// addPasted adds the listed servers the user picked to the library in one save, then puts each
// into the agents ticked under the list. A server goes in as Core read it, under the name the
// user gave it and switched on.
func (m *Model) addPasted() {
	l := &m.library
	d := &l.server
	if d.reading {
		return
	}
	library := l.savedLibrary()
	var added []agents.LibraryServer
	for i, row := range d.found {
		if !row.pick {
			continue
		}
		if problem := l.pastedProblem(i); problem != "" {
			d.problem = "desktop.aiWindow.library.problem.pastedRows"
			return
		}
		server := row.server
		server.Name, server.Enabled, server.PausedAgents = strings.TrimSpace(row.name), nil, nil
		added = append(added, server)
	}
	if len(added) == 0 {
		d.problem = "desktop.aiWindow.library.problem.pastedNone"
		return
	}
	if len(library.MCPServers)+len(added) > maxLibraryItems {
		d.problem = "desktop.aiWindow.library.problem.full"
		return
	}
	library.MCPServers = append(library.MCPServers, added...)
	items := make([]string, 0, len(added))
	give := make(map[string][]string, len(added))
	// An agent that holds a server of one of the names is not ticked, as the field under the list
	// shows it: a put would replace its own server.
	names := d.pastedNames()
	for _, server := range added {
		items = append(items, "server:"+server.Name)
		for _, key := range l.giveTargets(server.Name) {
			agent, _ := l.libraryAgent(key)
			if !slices.ContainsFunc(names, func(name string) bool { return holdsServer(agent, name) }) {
				give[server.Name] = append(give[server.Name], key)
			}
		}
	}
	revision := l.view.Revision
	count := len(added)
	d.open = false
	var blocked []string
	m.change("agentLibrary.save", items, func(ctx context.Context, source Source) error {
		if _, err := source.SaveLibrary(ctx, revision, library); err != nil {
			return err
		}
		for _, server := range added {
			for _, key := range give[server.Name] {
				refused, err := giveServer(ctx, source, key, server.Name)
				if err != nil {
					return err
				}
				if refused && !slices.Contains(blocked, key) {
					blocked = append(blocked, key)
				}
			}
		}
		return nil
	}, func(err error) {
		if err == nil {
			m.record("aiWindow.library.mcpServers.paste")
			title := i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.servers.pastedAdded", map[string]string{"count": strconv.Itoa(count)})
			m.libraryWrittenNote(title, m.blockedNote(blocked))
		}
	})
}

// giveServer puts the library's server name into the agent of key, which the user ticked for it.
// It says so when Core refused because the agent cannot take the server; the agent is then as it
// was, and its switch on the server's row says why. Any other failure ends the change.
func giveServer(ctx context.Context, source Source, key, name string) (bool, error) {
	_, err := source.ApplyLibrary(ctx, key, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: name})
	if err != nil && blockedPutCodes[errorCode(err)] {
		return true, nil
	}
	return false, err
}

// blockedNote names the agents a new server did not go into because they cannot take it, or is ""
// when it went into every agent ticked.
func (m *Model) blockedNote(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		names = append(names, m.agentName(key))
	}
	return i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.servers.giveBlocked", map[string]string{"agents": strings.Join(names, i18n.Shared(m.lang(), "desktop.aiWindow.library.separator"))})
}
