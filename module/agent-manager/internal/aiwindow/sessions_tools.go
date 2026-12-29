package aiwindow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/ui"
)

// sessionCommand is the command that continues the open session in the agent's own terminal
// interface, which its panel shows to copy. Core makes it from the CLI the host resolves and the
// resume arguments the agent's plugin declares; line is empty while it loads and when there is
// none to show.
type sessionCommand struct {
	ref     sessionRef
	seq     int
	loading bool
	line    string
}

// sessionExport is the export of a session to a Markdown file the user saves, one at a time.
type sessionExport struct {
	seq     int
	running bool
	ref     sessionRef
}

// loadResumeCommand asks Core how to continue session in a terminal, for its panel. It asks only
// for an agent the user allowed to run whose plugin names its CLI, and only when the host finds
// that CLI. An agent whose plugin declares no resume arguments, or whose CLI the host does not
// find, has no command: the panel shows no line for it, and nothing is logged.
func (m *Model) loadResumeCommand(session agents.RecordedSession) {
	s := &m.sessions
	ref := sessionRef{session.Agent, session.SessionID}
	s.command.seq++
	s.command = sessionCommand{ref: ref, seq: s.command.seq}
	agent, known := m.agent(session.Agent)
	if !known || !agent.MayRun || agent.Tool == "" {
		return
	}
	path := ""
	if probe, ok := m.cli.probes[agent.Key]; ok && probe.Found() && agents.ValidToolPath(probe.Path) {
		path = probe.Path
	}
	host := m.opts.CLIs
	if path == "" && host == nil {
		return
	}
	source, parent, mine := m.opts.Source, m.ctx, s.command.seq
	s.command.loading = true
	m.spawn(func() {
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		defer cancel()
		tool := path
		if tool == "" {
			probe := host.Probe(ctx, []Agent{agent})[agent.Key]
			if probe.Found() && agents.ValidToolPath(probe.Path) {
				tool = probe.Path
			}
		}
		var command agents.ResumeCommand
		var err error
		if tool != "" {
			command, err = source.ResumeCommand(ctx, session.Agent, session.SessionID, tool)
		}
		m.post(func() {
			c := &s.command
			if c.seq != mine {
				return
			}
			c.loading = false
			if err != nil {
				if !expectedNoCommand(err) {
					m.failed("agentSessions.resume", err)
				}
				return
			}
			c.line = command.CommandLine
		})
	})
}

// expectedNoCommand says Core refused a resume command for a reason the panel answers by showing
// no command: the plugin declares no resume arguments, the session ID cannot be passed safely, the
// CLI went away, or the user no longer allows the agent to run.
func expectedNoCommand(err error) bool {
	switch errorCode(err) {
	case "agentSessions.noResume", "agentSessions.unsafeResume", "agentSessions.toolNotFound", "agentSessions.runNotGranted":
		return true
	}
	return false
}

// exportMaxBytes bounds an exported session: Core's largest export, 4 MiB of Markdown.
const exportMaxBytes = 4 << 20

// errExportChangedFile says the session's file changed while Core read it for the export.
var errExportChangedFile = errors.New("the session file changed during the export")

// exportSession saves session as a Markdown file where the user chooses, with its messages from
// the start and the words of the file in the interface language. A canceled panel ends it
// quietly; a toast says how it ended otherwise.
func (m *Model) exportSession(session agents.RecordedSession) {
	s := &m.sessions
	if s.export.running || m.opts.SaveFile == nil {
		return
	}
	lang := m.lang()
	query := agents.ExportQuery{
		Agent: session.Agent, SessionID: session.SessionID, Labels: exportLabels(lang),
		MaxBytes: exportMaxBytes, UTCOffsetSeconds: utcOffset(m.now()),
	}
	source, save, parent := m.opts.Source, m.opts.SaveFile, m.ctx
	title := i18n.Shared(lang, "desktop.aiWindow.sessions.export.save")
	s.export.seq++
	mine := s.export.seq
	s.export.running, s.export.ref = true, sessionRef{session.Agent, session.SessionID}
	m.record("aiWindow.sessions.export")
	m.spawn(func() {
		path, err := save(title, exportFileName(session))
		if err != nil || path == "" {
			m.post(func() { m.endSessionExport(mine, agents.Exported{}, err, path == "" && err == nil) })
			return
		}
		ctx, cancel := context.WithTimeout(parent, callTimeout)
		exported, err := source.Export(ctx, query)
		cancel()
		if err == nil && exported.Changed {
			err = errExportChangedFile
		}
		if err == nil {
			err = writeTextFile(path, exported.Markdown)
		}
		m.post(func() { m.endSessionExport(mine, exported, err, false) })
	})
}

// endSessionExport says in a toast how the export mine ended; canceled says the user closed the
// save panel.
func (m *Model) endSessionExport(mine int, exported agents.Exported, err error, canceled bool) {
	e := &m.sessions.export
	if e.seq != mine {
		return
	}
	e.running = false
	lang := m.lang()
	switch {
	case canceled:
	case errors.Is(err, errExportChangedFile):
		m.toaster.Show(i18n.Shared(lang, "desktop.aiWindow.sessions.export.changed"), "", ui.ToastError)
	case err != nil:
		m.failed("aiWindow.sessions.export", err)
		m.toaster.Show(i18n.Shared(lang, "desktop.aiWindow.sessions.export.failed"), "", ui.ToastError)
	case exported.Truncated:
		m.toaster.Show(i18n.Shared(lang, "desktop.aiWindow.sessions.export.saved"),
			i18n.Shared(lang, "desktop.aiWindow.sessions.export.truncated"), ui.ToastSuccess)
	default:
		m.toaster.Show(i18n.Shared(lang, "desktop.aiWindow.sessions.export.saved"), "", ui.ToastSuccess)
	}
}

// exportLabels are the words of an exported file in lang: the file is for the user to read.
func exportLabels(lang i18n.Language) agents.ExportLabels {
	return agents.ExportLabels{
		Untitled:       i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.untitled"),
		Agent:          i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.agent"),
		Session:        i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.session"),
		Directory:      i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.directory"),
		Started:        i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.started"),
		LastActive:     i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.lastActive"),
		TimeZone:       i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.timeZone"),
		User:           i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.user"),
		Assistant:      i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.assistant"),
		Tool:           i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.tool"),
		Failed:         i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.failed"),
		EarlierOmitted: i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.earlierOmitted"),
		LaterOmitted:   i18n.Shared(lang, "desktop.aiWindow.sessions.export.label.laterOmitted"),
	}
}

// exportFileName is the name the save panel suggests for a session: its agent's ID and the start
// of its session ID, with any character a file name should not hold left out.
func exportFileName(session agents.RecordedSession) string {
	id := session.SessionID
	if len(id) > 12 {
		id = id[:12]
	}
	clean := func(text string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
				return r
			}
			return -1
		}, text)
	}
	name := strings.Trim(clean(session.AgentID)+"-"+clean(id), "-.")
	if name == "" {
		name = "session"
	}
	return "lithe-" + name + ".md"
}

// writeTextFile writes text to path whole or not at all: through a private file beside it that
// takes its place, keeping the mode of a file already there.
func writeTextFile(path, text string) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".lithe-export-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
		if err = tmp.Chmod(info.Mode().Perm()); err != nil {
			return err
		}
	}
	if _, err = tmp.WriteString(text); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// snippetPart is a run of a snippet: searched words, or the text between them.
type snippetPart struct {
	text  string
	match bool
}

// snippetParts cuts snippet at the [start, end) byte ranges of matches, in order. A range that is
// out of order, overlaps the one before, leaves the snippet or does not fall on character
// boundaries is left unmarked rather than cutting a character.
func snippetParts(snippet string, matches [][2]int) []snippetPart {
	var parts []snippetPart
	at := 0
	for _, match := range matches {
		start, end := match[0], match[1]
		if start < at || end <= start || end > len(snippet) || !utf8.RuneStart(snippet[start]) ||
			(end < len(snippet) && !utf8.RuneStart(snippet[end])) {
			continue
		}
		if start > at {
			parts = append(parts, snippetPart{text: snippet[at:start]})
		}
		parts = append(parts, snippetPart{text: snippet[start:end], match: true})
		at = end
	}
	if at < len(snippet) {
		parts = append(parts, snippetPart{text: snippet[at:]})
	}
	return parts
}

// sessionSubagents are the subagents shown under the row of a session.
type sessionSubagents struct {
	loadState
	rows      []agents.NestedSubagent
	truncated bool
}

// toggleSubagents unfolds the subagents of session under its row and reads them, or folds them.
func (m *Model) toggleSubagents(session agents.RecordedSession) {
	s := &m.sessions
	ref := sessionRef{session.Agent, session.SessionID}
	if sub := s.subagents[ref]; sub != nil {
		// A read still running answers to nobody.
		sub.stale()
		delete(s.subagents, ref)
		return
	}
	if s.subagents == nil {
		s.subagents = map[sessionRef]*sessionSubagents{}
	}
	s.subagents[ref] = &sessionSubagents{}
	m.loadSubagents(ref)
}

// loadSubagents reads the subagents of an unfolded session; the ones read before stay until the
// answer.
func (m *Model) loadSubagents(ref sessionRef) {
	sub := m.sessions.subagents[ref]
	source := m.opts.Source
	sub.begin()
	load(m, &sub.seq, "agentSessions.subagents", func(ctx context.Context) (agents.Subagents, error) {
		return source.Subagents(ctx, ref.agent, ref.id)
	}, func(list agents.Subagents, err error) {
		sub.finish(err)
		if err == nil {
			sub.rows, sub.truncated = agents.NestSubagents(list.Subagents), list.Truncated
		}
	})
}

// reloadSubagents reads the subagents of every unfolded session again.
func (m *Model) reloadSubagents() {
	for ref := range m.sessions.subagents {
		m.loadSubagents(ref)
	}
}

// viewSubagent shows the conversation of a subagent at its first call.
func (m *Model) viewSubagent(subagent agents.Subagent) {
	if len(subagent.Calls) > 0 && m.showCall(subagent.Calls[0]) {
		m.record("aiWindow.sessions.viewSubagent")
	}
}
