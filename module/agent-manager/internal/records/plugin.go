package records

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

const (
	scanTimeout = 30 * time.Second
	readTimeout = 15 * time.Second

	maxTitle    = 512
	maxMessages = 2048
	maxText     = 1 << 20
	maxID       = 256
	maxToolText = 1024
	maxPlaces   = 64
	maxWindows  = 8
	maxLabel    = 256

	// unavailable is the code of a call of a plugin that does not run or has no such function.
	unavailable = "plugin.function.unavailable"
)

func backendUnavailable() error {
	return refusal(coreapi.CodeInvalidRequest, "agentSessions.backendUnavailable", "The agent plugin's backend is not running.")
}

func isUnavailable(err error) bool {
	var failure *PluginFailure
	return errors.As(err, &failure) && failure.Code == unavailable
}

// ask calls a function of the agent's plugin with what is left of ctx.
func (r *Records) ask(ctx context.Context, known *agent, function string, params any, timeout time.Duration) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
	}
	var answer json.RawMessage
	err := r.call(known.PluginID, function, params, &answer, timeout)
	return answer, err
}

// decode reads an answer that has no other fields than those of to. A plugin that sends more expects
// something of Lithe it would not do.
func decode(data []byte, to any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(to); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("more than one value")
	}
	return nil
}

// readItem is a range of a session file for the plugin to read.
type readItem struct {
	Path  string   `json:"path"`
	Lines []string `json:"lines"`
}

func invalidRead() error {
	return refusal(coreapi.CodeParseFailed, "agentSessions.invalidRead", "The agent plugin returned an invalid reading of the session.")
}

// readLines has the plugin read items as "titles" or "messages". details asks for the identity of
// each message and for what tools did, which a plugin does not send unasked.
func (r *Records) readLines(ctx context.Context, known *agent, from *rooted, mode string, items []readItem, details bool) ([]json.RawMessage, error) {
	params := map[string]any{"agentID": known.AgentID, "sourceID": from.ID, "mode": mode, "items": items}
	if details {
		params["messageIDs"], params["toolCalls"], params["toolCommands"] = true, true, true
	}
	if err := r.authorized(known); err != nil {
		return nil, err
	}
	data, err := r.ask(ctx, known, from.Read, params, readTimeout)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case isUnavailable(err):
		return nil, backendUnavailable()
	case err != nil:
		return nil, refusal(coreapi.CodeProcessFailed, "agentSessions.readFailed", "The agent plugin could not read the session.")
	}
	if err := r.authorized(known); err != nil {
		return nil, err
	}
	var answer struct{ Items []json.RawMessage }
	if decode(data, &answer) != nil || len(answer.Items) != len(items) {
		return nil, invalidRead()
	}
	return answer.Items, nil
}

// titlesOf has the plugin read the titles in items, "" for one it cannot tell.
func (r *Records) titlesOf(ctx context.Context, known *agent, from *rooted, items []readItem) ([]string, error) {
	answers, err := r.readLines(ctx, known, from, "titles", items, false)
	if err != nil {
		return nil, err
	}
	titles := make([]string, len(items))
	for at, answer := range answers {
		var item struct{ Title string }
		if json.Unmarshal(answer, &item) == nil {
			titles[at] = clip(strings.TrimSpace(item.Title), maxTitle)
		}
	}
	return titles, nil
}

// clip keeps at most size bytes of text, and no part of a character.
func clip(text string, size int) string {
	if len(text) <= size {
		return text
	}
	for size > 0 && !utf8.RuneStart(text[size]) {
		size--
	}
	return text[:size]
}

// messagesOf has the plugin read the messages in lines.
func (r *Records) messagesOf(ctx context.Context, known *agent, from *rooted, path string, lines []byte, details bool) ([]agents.RecordedMessage, error) {
	answers, err := r.readLines(ctx, known, from, "messages", []readItem{{path, textLines(lines)}}, details)
	if err != nil {
		return nil, err
	}
	return decodeMessages(answers[0], details)
}

var (
	messageRoles = []string{"user", "assistant", "thought", "tool"}
	toolStates   = []string{"", "pending", "inProgress", "completed", "failed"}
	toolKinds    = []string{"", "read", "edit", "delete", "move", "search", "execute", "think", "fetch", "other"}
)

func decodeMessages(data json.RawMessage, details bool) ([]agents.RecordedMessage, error) {
	var item struct{ Messages []agents.RecordedMessage }
	if decode(data, &item) != nil || len(item.Messages) > maxMessages {
		return nil, invalidRead()
	}
	for i := range item.Messages {
		if !validMessage(&item.Messages[i], details) {
			return nil, invalidRead()
		}
	}
	return item.Messages, nil
}

func validMessage(m *agents.RecordedMessage, details bool) bool {
	if !slices.Contains(messageRoles, m.Role) || len(m.Text) > maxText || len(m.ToolName) > maxID || len(m.ID) > maxID ||
		strings.ContainsFunc(m.ID, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return false
	}
	if m.ToolCallID == "" && m.Status == "" && m.ToolKind == "" && m.Title == "" && m.Command == "" && m.Locations == nil {
		return true
	}
	return details && m.Role == "tool" && m.ToolCallID != "" && len(m.ToolCallID) <= maxToolText && len(m.Title) <= maxToolText &&
		slices.Contains(toolStates, m.Status) && slices.Contains(toolKinds, m.ToolKind) && len(m.Command) <= maxText && len(m.Locations) <= maxPlaces &&
		!slices.ContainsFunc(m.Locations, func(l agents.ToolLocation) bool { return l.Path == "" || len(l.Path) > maxToolText })
}

// textLines are the lines of data without their ends.
func textLines(data []byte) []string {
	lines := []string{}
	for line := range bytes.Lines(data) {
		lines = append(lines, lineText(line))
	}
	return lines
}

// lineText replaces what is not UTF-8, so its length says nothing about the line.
func lineText(line []byte) string {
	line = bytes.TrimSuffix(line, []byte("\n"))
	return strings.ToValidUTF8(string(bytes.TrimSuffix(line, []byte("\r"))), "\uFFFD")
}

// wholeLines is how much of data is complete lines.
func wholeLines(data []byte) int { return bytes.LastIndexByte(data, '\n') + 1 }

// parser scans the files of an agent through its plugin.
type parser struct {
	records *Records
	at      *place
	known   *agent
	sources []rooted
	// scanned are the rate limits of the last chunk. They count once its records are stored, and those
	// of converted files once the whole conversion is.
	scanned, converted, committed *rateSnapshot
}

func (p *parser) Version(path string) uint32 {
	if from := p.at.sourceOf(p.sources, path); from != nil {
		return uint32(from.ParserVersion)
	}
	return 0
}

func (p *parser) sourceOf(path string) (*rooted, error) {
	if from := p.at.sourceOf(p.sources, path); from != nil {
		return from, nil
	}
	return nil, outsideSources()
}

func outsideSources() error {
	return refusal(coreapi.CodeInvalidRequest, "agentSessions.outsideSources", "The file is not in a session directory of the agent.")
}

func (p *parser) Prepare(ctx context.Context, path string) error {
	from, err := p.sourceOf(path)
	if err != nil {
		return err
	}
	if _, err := p.records.ask(ctx, p.known, from.Scan, nil, readTimeout); err != nil {
		return backendUnavailable()
	}
	return nil
}

func (p *parser) VerifySnapshot(path string) error {
	_, err := sessions.ReadSnapshot(path)
	return err
}

type scanLine struct {
	Offset uint64 `json:"offset"`
	Length int    `json:"length"`
	Text   string `json:"text"`
}

func (p *parser) Scan(ctx context.Context, chunk sessions.ScanChunk) (sessions.ScanOutput, error) {
	p.scanned = nil
	from, err := p.sourceOf(chunk.Path)
	if err != nil {
		return sessions.ScanOutput{}, err
	}
	lines, offset := []scanLine{}, chunk.Offset
	for line := range bytes.Lines(chunk.Bytes) {
		lines = append(lines, scanLine{offset, len(line), lineText(line)})
		offset += uint64(len(line))
	}
	params := map[string]any{
		"agentID": p.known.AgentID, "sourceID": from.ID, "path": chunk.Path, "lines": lines,
		// A plugin sends the threads and the prompts only to a Lithe that asks for them.
		"threads": true, "promptRanges": true,
	}
	if chunk.State != nil {
		params["state"] = chunk.State
	}
	data, err := p.records.ask(ctx, p.known, from.Scan, params, scanTimeout)
	if err != nil {
		if ctx.Err() != nil {
			return sessions.ScanOutput{}, ctx.Err()
		}
		return sessions.ScanOutput{}, refusal(coreapi.CodeProcessFailed, "agentSessions.scanFailed", "The agent plugin could not read a session file.")
	}
	var answer struct {
		sessions.ScanOutput
		RateLimits *rateSnapshot
	}
	if err := decode(data, &answer); err != nil || answer.RateLimits != nil && !answer.RateLimits.valid() {
		return sessions.ScanOutput{}, refusal(coreapi.CodeParseFailed, "agentSessions.invalidScan", "The agent plugin returned invalid session records.")
	}
	if from.converted() {
		p.converted = newer(p.converted, answer.RateLimits)
	} else {
		p.scanned = answer.RateLimits
	}
	return answer.ScanOutput, nil
}

func (p *parser) Committed() {
	p.committed = newer(p.committed, p.scanned)
	p.scanned = nil
}

func newer(kept, found *rateSnapshot) *rateSnapshot {
	if kept == nil || found != nil && found.AtMs >= kept.AtMs {
		return found
	}
	return kept
}
