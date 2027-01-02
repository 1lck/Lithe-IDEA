package live

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	maxSessions   = 4
	launchTimeout = 15 * time.Second
	// closeGrace is how long a CLI may take to end once its input is closed.
	closeGrace = 3 * time.Second

	maxArguments = 1024
	maxArgument  = 32 << 10
	maxVariables = 256
	maxVariable  = 32 << 10
	maxResume    = 1024

	maxStderr = 8 << 10
	// The most lines, and about the most bytes, that are written or handed on at once.
	maxWriteLines = 256
	maxWriteBytes = 16 << 20
	maxWrites     = 64
	maxBatchLines = 64
	maxBatchBytes = 4 << 20
)

// Why a session ended.
const (
	endExited       = "exited"
	endClosed       = "closed"
	endIdle         = "idle"
	endBackendEnded = "backendEnded"
)

// session is a CLI that runs, and the conversation with it.
type session struct {
	id      string
	agent   *adapter.Agent
	link    *adapter.Link
	resumed bool
	process *buildprocess.Process
	// writes are the lines for the CLI. It is closed when the session ends.
	writes chan []string

	turns
	// ending is why the session ends, "" while it does not.
	ending string
	// Windows may report a positive exit code after a job is terminated.
	// Only publish the CLI's own exit status, never the host's kill code.
	forced    bool
	killTimer *time.Timer
	// used is when the CLI or the plugin last wrote something, tool when the agent used its first tool.
	used, tool time.Time
	stderr     []byte
}

// launch is what a plugin answers when it is asked how to start a CLI.
type launch struct {
	Executable struct {
		Kind string `json:"kind"`
		Tool string `json:"tool"`
	} `json:"executable"`
	Arguments []string `json:"arguments"`
}

func readLaunch(data jsontext.Value, agent *adapter.Agent) ([]string, error) {
	var fields map[string]jsontext.Value
	if json.Unmarshal(data, &fields) == nil && (fields["environment"] != nil || fields["env"] != nil) {
		return nil, invalid("plugin.agents.launchEnvironment", "An agent launch cannot set environment variables.")
	}
	lease := agent.Declared.Native.Function == adapter.LeaseFunction
	options := []json.Options{strict}
	if lease {
		options = nil
	}
	var answer launch
	if json.Unmarshal(data, &answer, options...) != nil || answer.Executable.Kind != "tool" {
		return nil, invalid("plugin.agents.invalidLaunch", "The agent launch answer is malformed.")
	}
	if answer.Executable.Tool != agent.Tool {
		return nil, invalid("plugin.agents.undeclaredTool", "An agent launch runs only the agent's own tool.")
	}
	if lease {
		return nil, nil
	}
	if len(answer.Arguments) > maxArguments || slices.ContainsFunc(answer.Arguments, func(argument string) bool {
		return len(argument) > maxArgument || strings.ContainsRune(argument, 0)
	}) {
		return nil, invalid("plugin.agents.invalidLaunch", "At most 1024 arguments of at most 32 KiB each, without NUL, are allowed.")
	}
	return answer.Arguments, nil
}

func validEnvironment(environment map[string]string) bool {
	for name, value := range environment {
		if name == "" || len(name) > 256 || strings.ContainsAny(name, "=\x00") || len(value) > maxVariable || strings.ContainsRune(value, 0) {
			return false
		}
	}
	return len(environment) <= maxVariables
}

// startable is the agent of a request that may start.
func (r *Runtime) startable(request *agents.StartRequest) (*adapter.Agent, error) {
	agent := r.plugins.Agents().Find(request.PluginID + "/" + request.AgentID)
	switch {
	case !request.WorkspaceTrusted:
		return nil, agents.Refuse(coreapi.CodePermissionDenied, "agents.untrustedWorkspace", "Agent sessions run only in trusted workspaces.")
	case agent == nil:
		return nil, agents.Refuse(coreapi.CodeEntryNotFound, "agents.unknownAgent", "No installed plugin declares this agent.")
	case !agent.MayRun:
		return nil, agents.Refuse(coreapi.CodePermissionDenied, "agents.runNotGranted", "The user has not allowed this plugin to run its agents.")
	case agent.Declared.Native == nil:
		return nil, agents.Refuse(coreapi.CodeNotSupported, "agents.noNativeMode", "The agent has no native session mode.")
	}
	directory, directoryErr := os.Stat(request.Cwd)
	tool, toolErr := os.Stat(request.ToolPath)
	switch {
	case directoryErr != nil || !directory.IsDir() || !filepath.IsAbs(request.Cwd):
		return nil, invalid("agents.invalidDirectory", "The agent's working directory is not an existing absolute directory.")
	case toolErr != nil || tool.IsDir() || !filepath.IsAbs(request.ToolPath):
		return nil, invalid("agents.toolNotFound", "The agent's tool is not an existing absolute file.")
	case !validEnvironment(request.Environment):
		return nil, invalid("agents.invalidEnvironment", "The environment for the agent CLI is invalid.")
	case len(request.Resume) > maxResume:
		return nil, invalid("agents.invalidResume", "The session to resume has an overlong ID.")
	}
	return agent, nil
}

// reserveStart counts both running and pending sessions under the same lock.
// Never keep the lock across a plugin call or while starting the process.
func (r *Runtime) reserveStart(s *session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	count := 0
	for _, running := range r.sessions {
		if running.agent.Key == s.agent.Key {
			count++
		}
	}
	for pending := range r.starting {
		if pending.agent.Key == s.agent.Key {
			count++
		}
	}
	if count >= maxSessions {
		return invalid("agents.tooManySessions", "This agent already runs as many sessions as Lithe allows.")
	}
	r.starting[s] = true
	return nil
}

// checkStart is called with mu held. Recheck the grant on both sides of
// process creation so a revoked launch never publishes a session.
func (r *Runtime) checkStart(ctx context.Context, s *session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	agent := r.plugins.Agents().Find(s.agent.Key)
	if !r.starting[s] || agent == nil || !agent.MayRun || agent.PluginVersion != s.agent.PluginVersion {
		return agents.Refuse(coreapi.CodePermissionDenied, "agents.runNotGranted", "The user has not allowed this plugin to run its agents.")
	}
	return nil
}

// launchParams are what a plugin is asked with, and told once its CLI runs.
type launchParams struct {
	AgentID string `json:"agentID"`
	Cwd     string `json:"cwd"`
	Resume  string `json:"resume,omitempty"`
	// Unattended asks for a CLI that does not ask for permission. Only the plugin knows how its CLI
	// is told that; one that does not know the field starts as usual.
	Unattended bool `json:"unattended,omitempty"`
	// Permissions is StartRequest's. Only the plugin knows how its CLI is told that; one that does
	// not know the field, or whose CLI has no such mode, starts as the CLI is set.
	Permissions string `json:"permissions,omitempty"`
	*startedParams
}

type startedParams struct {
	Session string `json:"session"`
	// ToolCommands and ComposerItems say that Lithe takes those.
	ToolCommands  bool `json:"toolCommands"`
	ComposerItems bool `json:"composerItems"`
	// SettingAccess says that the values of a setting may carry access (agents.ConfigValue).
	SettingAccess bool `json:"settingAccess"`
}

func (r *Runtime) start(ctx context.Context, request agents.StartRequest) (agents.Started, error) {
	started, err := r.startSession(ctx, &request)
	if err != nil {
		r.failed("agent_start", err)
	}
	return started, err
}

func (r *Runtime) startSession(ctx context.Context, request *agents.StartRequest) (agents.Started, error) {
	var none agents.Started
	if err := ctx.Err(); err != nil {
		return none, err
	}
	agent, err := r.startable(request)
	if err != nil {
		return none, err
	}
	s := &session{agent: agent, resumed: request.Resume != ""}
	if err := r.reserveStart(s); err != nil {
		return none, err
	}
	published := false
	defer func() {
		if !published {
			r.mu.Lock()
			delete(r.starting, s)
			r.mu.Unlock()
		}
	}()
	native := agent.Declared.Native
	link, err := r.channels.Link(agent.PluginID, native.Function)
	if err != nil {
		return none, invalid("agents.backendUnavailable", "The agent plugin's backend is not running.")
	}
	params := launchParams{AgentID: agent.AgentID, Cwd: request.Cwd, Resume: request.Resume, Unattended: request.Unattended, Permissions: request.Permissions}
	var answer jsontext.Value
	timeout := cmp.Or(time.Duration(native.TimeoutMilliseconds)*time.Millisecond, launchTimeout)
	if err := link.Call(native.Function, params, &answer, timeout); err != nil {
		details := "agents.launchFailed"
		var refused *adapter.Failure
		if errors.As(err, &refused) && (refused.Code == adapter.TimedOut || strings.HasSuffix(refused.Code, ".timeout")) {
			details = "agents.launchTimeout"
		}
		return none, agents.Refuse(coreapi.CodeProcessFailed, details, "The agent plugin could not prepare the session.")
	}
	arguments, err := readLaunch(answer, agent)
	if err != nil {
		return none, err
	}
	r.mu.Lock()
	err = r.checkStart(ctx, s)
	r.mu.Unlock()
	if err != nil {
		return none, err
	}
	s.link, s.writes, s.used = link, make(chan []string, maxWrites), time.Now()
	// What the CLI prints waits until the plugin knows the session.
	ready := make(chan struct{})
	defer close(ready)
	var lines lines
	stdin, input, err := os.Pipe()
	if err == nil {
		s.process, err = buildprocess.Start(context.Background(), buildprocess.Spec{
			Executable: request.ToolPath, Arguments: arguments, WorkingDirectory: request.Cwd, Environment: request.Environment, Stdin: stdin,
		}, func(stream buildprocess.Stream, text string) {
			<-ready
			if !published {
				return
			}
			if stream == buildprocess.Stdout {
				r.output(s, lines.take(text), lines.lost())
			} else {
				r.mu.Lock()
				s.stderr = append(s.stderr, text...)
				s.stderr = slices.Delete(s.stderr, 0, max(0, len(s.stderr)-maxStderr))
				r.mu.Unlock()
			}
		})
		_ = stdin.Close()
		if err != nil {
			_ = input.Close()
		}
	}
	if err != nil {
		return none, agents.Refuse(coreapi.CodeProcessStartFailed, "agents.processStartFailed", "Could not start the agent CLI.")
	}
	go write(input, s.writes)

	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.checkStart(ctx, s); err != nil {
		close(s.writes)
		s.process.Kill()
		return none, err
	}
	r.lastSession++
	s.id = "agent-" + strconv.Itoa(r.lastSession)
	params.startedParams = &startedParams{Session: s.id, ToolCommands: true, ComposerItems: true, SettingAccess: true}
	if link.Notify("lithe/host/agents/didStart", params) != nil {
		close(s.writes)
		s.process.Kill()
		return none, agents.Refuse(coreapi.CodeProcessFailed, "agents.backendUnavailable", "The agent plugin's backend stopped while the session started.")
	}
	v := newView(agent.Key, request.Cwd)
	if earlier := r.views[request.PreviousView]; earlier != nil && s.resumed && earlier.owner == v.owner {
		v.resume(earlier, r.readable(v.owner))
	}
	delete(r.starting, s)
	r.views[s.id], r.sessions[s.id] = v, s
	published = true
	r.push(s.id, agents.Event{Kind: "started", PluginID: agent.PluginID, AgentID: agent.AgentID, Mode: "native", Resume: request.Resume})
	r.publish(s)
	go func() {
		<-ready
		err := s.process.Wait()
		r.output(s, lines.end(), lines.lost())
		r.finish(s, err)
	}()
	return agents.Started{Session: s.id}, nil
}

// write gives the CLI its lines until the session ends, and then closes its input.
func write(input io.WriteCloser, writes <-chan []string) {
	defer input.Close()
	for lines := range writes {
		if _, err := io.WriteString(input, strings.Join(lines, "\n")+"\n"); err != nil {
			// The CLI ended, or does not read any more.
			for range writes {
			}
		}
	}
}

// lines cuts what a CLI prints into lines.
type lines struct {
	begun strings.Builder
	// tooLong says that the line that began goes on to its end unread, dropped counts such lines.
	tooLong bool
	dropped int
}

// take is the lines that end in text.
func (l *lines) take(text string) (whole []string) {
	for part := range strings.Lines(text) {
		content, ended := strings.CutSuffix(part, "\n")
		if l.tooLong = l.tooLong || l.begun.Len()+len(content) > maxWriteBytes; l.tooLong {
			l.begun.Reset()
		} else {
			l.begun.WriteString(content)
		}
		if ended && l.tooLong {
			l.tooLong = false
			l.dropped++
		} else if ended {
			whole = append(whole, strings.ToValidUTF8(strings.TrimSuffix(l.begun.String(), "\r"), "\uFFFD"))
			l.begun.Reset()
		}
	}
	return whole
}

// end is the last line when it did not end.
func (l *lines) end() []string {
	if l.begun.Len() == 0 && !l.tooLong {
		return nil
	}
	return l.take("\n")
}

// lost is how many lines were too long since the last call.
func (l *lines) lost() int {
	dropped := l.dropped
	l.dropped = 0
	return dropped
}

// output hands lines of the CLI to the plugin.
func (r *Runtime) output(s *session, lines []string, dropped int) {
	var batches [][]string
	size := 0
	for _, line := range lines {
		last := len(batches) - 1
		if last < 0 || len(batches[last]) == maxBatchLines || size+len(line) > maxBatchBytes {
			batches = append(batches, nil)
			last, size = last+1, 0
		}
		batches[last] = append(batches[last], line)
		size += len(line)
	}
	for _, batch := range batches {
		var refused *adapter.Failure
		err := s.link.Notify("lithe/host/agents/didOutput", map[string]any{"session": s.id, "lines": batch})
		if errors.As(err, &refused) && refused.Code == adapter.HostLimit {
			dropped += len(batch)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(lines) > 0 {
		s.used = time.Now()
	}
	for range dropped {
		r.push(s.id, agents.Event{Kind: "outputLineDropped"})
	}
}

// end ends a session: its CLI gets no more input, and is killed when that does not end it in time, or
// at once when forced. r.mu is held.
func (r *Runtime) end(s *session, reason string, force bool) {
	if s.ending == "" {
		s.ending = reason
		if s.steering != nil {
			r.refuseSteering(s, reason == endClosed || s.stopping)
		}
		s.closed, s.paused = true, true
		close(s.writes)
	}
	if force {
		if s.killTimer != nil {
			s.killTimer.Stop()
			s.killTimer = nil
		}
		if reason != endExited && !s.forced {
			s.forced = true
			s.process.Kill()
		}
	} else if s.killTimer == nil && !s.forced {
		s.killTimer = time.AfterFunc(closeGrace, func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.sessions[s.id] == s {
				r.end(s, s.ending, true)
			}
		})
	}
}

// refuseSteering gives the input for the turn in progress back to the user, who may have cancelled it.
// r.mu is held.
func (r *Runtime) refuseSteering(s *session, cancelled bool) {
	event := agents.Event{Kind: "inputResolved", Input: s.steering.ID, Content: &s.steering.QueuedInput}
	event.Turn = s.steeringTurn
	if cancelled {
		event.Code = "cancelled"
	}
	s.steering = nil
	r.push(s.id, event)
}

// finish forgets a session whose CLI ended.
func (r *Runtime) finish(s *session, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.end(s, endExited, true)
	delete(r.sessions, s.id)
	event := agents.Event{Kind: "exited", Reason: s.ending, ExitCode: exitCode(err, s.forced)}
	if s.ending != endBackendEnded {
		params := map[string]any{"session": s.id}
		if event.ExitCode != nil {
			params["exitCode"] = *event.ExitCode
		}
		_ = s.link.Notify("lithe/host/agents/didExit", params)
	}
	if tail := strings.ToValidUTF8(string(s.stderr), "\uFFFD"); strings.TrimSpace(tail) != "" {
		event.StderrTail = tail
	}
	r.push(s.id, event)
}

// exitCode is what a process ended with, nil when it was killed.
func exitCode(err error, forced bool) *int {
	if forced {
		return nil
	}
	code := 0
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		return nil
	}
	if code < 0 {
		return nil
	}
	return &code
}

func (r *Runtime) close(ctx context.Context, request agents.SessionRequest) (agents.IdleClose, error) {
	if request.IdleMilliseconds != nil {
		return r.closeIdle(ctx, request.Session, time.Duration(*request.IdleMilliseconds)*time.Millisecond)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.session(request.Session)
	if err != nil {
		return agents.IdleClose{}, err
	}
	r.end(s, endClosed, false)
	return agents.IdleClose{Closed: true}, nil
}

// Ended ends the sessions of a plugin whose channel ended.
func (r *Runtime) Ended(link *adapter.Link) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.sessions {
		if s.link == link {
			r.end(s, endBackendEnded, true)
		}
	}
}

// Answer answers what a plugin asks about its sessions.
func (r *Runtime) Answer(from *adapter.Link, method string, params jsontext.Value) (any, error) {
	switch method {
	case "write":
		return nothing{}, r.write(from, params)
	case "report":
		err := r.report(from, params)
		if err != nil {
			r.failed("agent_report", err)
		}
		return nothing{}, err
	}
	return nil, &adapter.Failure{Code: adapter.HostUnavailable, Message: "An agent channel does not offer this method."}
}

// owned is the session of an ID that the plugin runs. r.mu is held.
func (r *Runtime) owned(from *adapter.Link, id string) (*session, error) {
	if s := r.sessions[id]; s != nil && s.link == from {
		return s, nil
	}
	return nil, &adapter.Failure{Code: adapter.HostNotFound, Message: "The backend runs no agent session with this ID."}
}

func (r *Runtime) write(from *adapter.Link, params jsontext.Value) error {
	var asked struct {
		Session string   `json:"session"`
		Lines   []string `json:"lines"`
	}
	if json.Unmarshal(params, &asked, strict) != nil {
		return &adapter.Failure{Code: adapter.HostInvalid, Message: "Invalid write."}
	}
	size := 0
	for _, line := range asked.Lines {
		if size += len(line); strings.ContainsAny(line, "\r\n") {
			size = maxWriteBytes + 1
		}
	}
	if len(asked.Lines) == 0 || len(asked.Lines) > maxWriteLines || size > maxWriteBytes {
		return &adapter.Failure{Code: adapter.HostInvalid, Message: "A write carries 1 to 256 lines of at most 16 MiB in total, without line breaks."}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.owned(from, asked.Session)
	if err != nil {
		return err
	}
	if s.ending != "" {
		return &adapter.Failure{Code: adapter.HostNotFound, Message: "The agent session has ended."}
	}
	select {
	case s.writes <- asked.Lines:
		s.used = time.Now()
		return nil
	default:
		return &adapter.Failure{Code: adapter.HostLimit, Message: "The agent CLI is not reading its input; try again later."}
	}
}

// report takes over the events of a report, all of them or none.
func (r *Runtime) report(from *adapter.Link, params jsontext.Value) error {
	var asked struct {
		Session string           `json:"session"`
		Events  []jsontext.Value `json:"events"`
	}
	if json.Unmarshal(params, &asked, strict) != nil || len(asked.Events) == 0 || len(asked.Events) > maxReport {
		return &adapter.Failure{Code: adapter.HostInvalid, Message: "A report carries session and 1 to 256 events."}
	}
	refuse := func(at int, why *adapter.Failure) error {
		return &adapter.Failure{Code: why.Code, Message: "Event " + strconv.Itoa(at) + " of the report " + why.Message + "."}
	}
	events := make([]reported, len(asked.Events))
	for at, data := range asked.Events {
		var why *adapter.Failure
		if events[at], why = decodeEvent(data); why != nil {
			return refuse(at, why)
		}
	}
	agent, err := r.takeReport(from, asked.Session, events, refuse)
	if err != nil {
		return err
	}
	for i := range events {
		if e := &events[i]; e.Kind == "rateLimits" {
			r.KeepRateLimits(agent.PluginID, agent.AgentID, e.Windows, e.Plan)
		}
	}
	return nil
}

func (r *Runtime) takeReport(from *adapter.Link, id string, events []reported, refuse func(int, *adapter.Failure) error) (*adapter.Agent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, err := r.owned(from, id)
	if err != nil {
		return nil, err
	}
	next := s.turns
	for at := range events {
		if why := next.report(&events[at]); why != nil {
			return nil, refuse(at, why)
		}
	}
	steering, cancelled, changed := s.steering, s.stopping, false
	s.turns = next
	for i := range events {
		e := &events[i]
		switch e.Kind {
		case "interactionCapabilities", "questionRequested", "questionClosed":
			// The state that is published below says it.
			changed = true
			continue
		case "questionAnswered":
			changed = true
		case "inputResolved":
			changed = true
			e.Content = &steering.QueuedInput
			if !e.Accepted && e.Code != "cancelled" {
				r.failed("agent_input", &adapter.Failure{Code: cmp.Or(e.Code, "agents.inputRejected")})
			}
		case "turnEnded":
			changed = true
			cancelled = cancelled || e.Reason == "cancelled"
		case "toolCall":
			if s.tool.IsZero() {
				s.tool = time.Now()
			}
		}
		r.push(s.id, e.Event)
	}
	if changed {
		if s.active == 0 && s.steering != nil {
			r.refuseSteering(s, cancelled)
		}
		r.advance(s)
		r.publish(s)
	}
	return s.agent, nil
}
