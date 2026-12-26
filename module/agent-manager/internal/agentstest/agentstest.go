// Package agentstest stands in for Core and for coding agents in the tests of the windows that
// show them: a Core that answers the agents commands with what a test gives it, session files to
// page through, and transcripts to draw. No CLI runs. Only tests import it.
package agentstest

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// userOnlyCommands are the commands Core refuses outside of a user action.
var userOnlyCommands = map[string]bool{
	"agents.start": true, "agents.prompt": true, "agents.setConfigOption": true,
	"agents.cancel": true, "agents.respondPermission": true,
}

// Core answers the agents commands with canned JSON, or refuses those Failures names, and
// records the commands it got with their arguments. A command without an answer succeeds with an
// empty one, except that Core itself analyzes the prompt being written.
type Core struct {
	// Answers and Failures are given before the window runs; Answer and Fail change them later.
	Answers  map[string]string
	Failures map[string]error

	mu       sync.Mutex
	commands []string
	args     []json.RawMessage
}

func (f *Core) Execute(ctx context.Context, command string, args, result any) error {
	encoded, err := json.Marshal(args)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.commands = append(f.commands, command)
	f.args = append(f.args, encoded)
	answer, failure := f.Answers[command], f.Failures[command]
	f.mu.Unlock()
	if failure != nil {
		return failure
	}
	if userOnlyCommands[command] && core.OriginOf(ctx) == (core.Origin{}) {
		return errors.New("only the user can " + command)
	}
	if result == nil {
		return nil
	}
	if answer == "" && (command == "agents.composerAnalyze" || command == "agents.composerReconcile") {
		return core.NewClient().Execute(ctx, command, args, result)
	}
	if answer == "" {
		answer = "{}"
	}
	return json.Unmarshal([]byte(answer), result)
}

// AnswerAll replaces the answers, and Answer the one to command.
func (f *Core) AnswerAll(answers map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Answers = answers
}

func (f *Core) Answer(command, answer string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answers := maps.Clone(f.Answers)
	if answers == nil {
		answers = map[string]string{}
	}
	answers[command] = answer
	f.Answers = answers
}

// Fail refuses command with err, or answers it again when err is nil.
func (f *Core) Fail(command string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	failures := maps.Clone(f.Failures)
	if failures == nil {
		failures = map[string]error{}
	}
	failures[command] = err
	f.Failures = failures
}

// Sent is the arguments of each command got, oldest first.
func (f *Core) Sent(command string) []json.RawMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	var sent []json.RawMessage
	for at, got := range f.commands {
		if got == command {
			sent = append(sent, f.args[at])
		}
	}
	return sent
}

// Count is how many times command came.
func (f *Core) Count(command string) int { return len(f.Sent(command)) }

// Backends starts the backends of the plugins the agents come from, as the function does.
type Backends func(ctx context.Context, pluginID, agentID string) error

func (start Backends) EnsureAgentBackend(ctx context.Context, pluginID, agentID string) error {
	return start(ctx, pluginID, agentID)
}

// ResumeAnswers are the answers of a Core with one recorded session, recorded-1, of the agent
// sample of the plugin dev.lithe.test.agent: its page, and a session that resumes it.
func ResumeAnswers() map[string]string {
	return map[string]string{
		"agentSessions.list": `{"sessions":[{"agent":"dev.lithe.test.agent/sample","pluginID":"dev.lithe.test.agent","agentID":"sample","sessionID":"recorded-1","path":"/s1.jsonl","readBytes":100,"title":"Earlier work"}]}`,
		"agentSessions.page": `{"start":0,"end":100,"messages":[{"id":"u1","role":"user","text":"Earlier question"},{"id":"a1","role":"assistant","text":"Earlier answer"}]}`,
		"agents.projection":  `{"session":"history-view","reset":true,"revision":1,"room":true,"rows":[{"serial":1,"kind":0,"turn":4611686018427387904,"recorded":true,"atMs":1000,"text":"Earlier question"},{"serial":2,"kind":1,"turn":4611686018427387904,"recorded":true,"atMs":2000,"text":"Earlier answer"}],"header":{"canPrompt":true}}`,
		"agents.start":       `{"session":"agent-1"}`,
		"agents.prompt":      `{"turn":1}`,
	}
}
