package sessions

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

const (
	maxTokenBytes     = 256
	maxToolUses       = 1_000_000
	maxCWDBytes       = 4096
	maxStateBytes     = 64 << 10
	maxRecordsOfChunk = 100_000
)

// isToken tells identifiers and labels: printable ASCII without spaces.
func isToken(value string) bool {
	return value != "" && len(value) <= maxTokenBytes && !strings.ContainsFunc(value, func(c rune) bool { return c <= ' ' || c >= 0x7f })
}

// checkCallerID checks an identifier Lithe passed, not a plugin.
func checkCallerID(field, value string) error {
	if !isToken(value) {
		return failure(coreapi.CodeInvalidRequest, fmt.Sprintf("The %s is not an identifier", field), "")
	}
	return nil
}

// invalidOutput names the field and never its value, which may be text of the conversation.
func invalidOutput(field string) error {
	return failure(coreapi.CodeParseFailed, "An agent plugin returned an invalid session record", field)
}

// validate checks what a parser derived from the bytes [start, end) of a file.
func validate(output ScanOutput, start, end uint64) error {
	if len(output.Sessions)+len(output.Calls)+len(output.Spans)+len(output.Threads) > maxRecordsOfChunk {
		return invalidOutput("a chunk produced too many records")
	}
	inChunk := func(at ByteRange) bool { return start <= at.Start && at.Start < at.End && at.End <= end }
	var problem string
	check := func(ok bool, field string) {
		if !ok && problem == "" {
			problem = field
		}
	}
	id := func(value, field string) { check(isToken(value), field+" is not an identifier") }
	optionalID := func(value, field string) { check(value == "" || isToken(value), field+" is not an identifier") }
	label := func(value, field string) { check(value == "" || isToken(value), field+" is not a label") }

	for _, session := range output.Sessions {
		id(session.SessionID, "sessions[].sessionID")
		optionalID(session.ParentSessionID, "sessions[].parentSessionID")
		label(session.AgentVersion, "sessions[].agentVersion")
		check(len(session.CWD) <= maxCWDBytes && !strings.ContainsFunc(session.CWD, unicode.IsControl), "sessions[].cwd is not a directory path")
		check(session.TitleRange == nil || inChunk(*session.TitleRange), "sessions[].titleRange is outside the chunk")
	}
	for _, call := range output.Calls {
		id(call.Key, "calls[].key")
		id(call.SessionID, "calls[].sessionID")
		optionalID(call.ThreadID, "calls[].threadID")
		optionalID(call.RequestID, "calls[].requestID")
		label(call.RequestedModel, "calls[].requestedModel")
		label(call.Model, "calls[].model")
		label(call.ContextWindow, "calls[].contextWindow")
		label(call.Effort, "calls[].effort")
		label(call.Provider, "calls[].provider")
		label(call.ErrorCategory, "calls[].errorCategory")
		label(call.Account, "calls[].account")
		label(call.Purpose, "calls[].purpose")
		check(call.StartedAtMs != 0, "calls[].startedAtMs is missing")
		check(!call.Cancelled || call.ErrorCategory == "", "calls[] is cancelled and has an errorCategory")
		check(call.ToolUses == nil || *call.ToolUses <= maxToolUses, "calls[].toolUses is out of range")
		tokens := call.Tokens
		for _, count := range []*uint64{tokens.Input, tokens.Output, tokens.CacheRead, tokens.CacheWrite5m, tokens.CacheWrite1h, tokens.Reasoning} {
			check(count == nil || *count <= math.MaxInt64, "calls[].tokens has a count out of range")
		}
		check(tokens.Reasoning == nil || tokens.Output == nil || *tokens.Reasoning <= *tokens.Output, "calls[].tokens.reasoning is more than calls[].tokens.output")
		for _, time := range []*uint64{call.FirstTokenMs, call.DurationMs} {
			check(time == nil || *time <= math.MaxInt64, "calls[] has a time out of range")
		}
		check(inChunk(call.Range), "calls[].range is outside the chunk")
		// A prompt may be in an earlier chunk, never after the call it started.
		prompt := call.PromptRange
		check(prompt == nil || prompt.Start < prompt.End && prompt.End <= call.Range.End, "calls[].promptRange is not before the call")
	}
	for _, span := range output.Spans {
		id(span.SessionID, "spans[].sessionID")
		check(inChunk(span.Range), "spans[].range is outside the chunk")
	}
	for _, thread := range output.Threads {
		id(thread.SessionID, "threads[].sessionID")
		id(thread.ThreadID, "threads[].threadID")
		optionalID(thread.ParentThreadID, "threads[].parentThreadID")
		check(thread.ParentThreadID != thread.ThreadID, "threads[].parentThreadID names the thread itself")
		label(thread.Kind, "threads[].kind")
		check(thread.TitleRange == nil || inChunk(*thread.TitleRange), "threads[].titleRange is outside the chunk")
	}
	if problem != "" {
		return invalidOutput(problem)
	}
	return nil
}

// compactState is the state as it is stored, nil when there is none.
func compactState(state json.RawMessage) (json.RawMessage, error) {
	if len(state) == 0 || string(state) == "null" {
		return nil, nil
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, state); err != nil {
		return nil, invalidOutput("state is not JSON")
	}
	if compact.Len() > maxStateBytes {
		return nil, invalidOutput("state is too large")
	}
	return compact.Bytes(), nil
}
