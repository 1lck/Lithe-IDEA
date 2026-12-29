package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	mcpDescriptorFile     = "mcp-sessions.json"
	mcpMaxRequestBytes    = 64 << 10
	mcpMaxStringBytes     = 4096
	mcpCallTimeout        = 30 * time.Second
	mcpSessionHits        = 20
	mcpExcerptBytes       = 1 << 10
	mcpExcerptLead        = 160
	mcpSessionChunk       = 32 << 10
	mcpMessageBytes       = 4 << 10
	mcpPageText           = 64 << 10
	mcpToolNameBytes      = 128
	mcpPageMessages       = 2000
	mcpRecordReadsPerLoad = 8
	mcpRecordMaxPage      = 16 << 20
)

// mcpDescriptor is written to ${stateDir}/mcp-sessions.json with 0600 permissions so the
// lightweight `-mcp` stdio bridge can forward tool calls to the running module process.
type mcpDescriptor struct {
	Version int    `json:"version"`
	URL     string `json:"url"`
	Token   string `json:"token"`
	PID     int    `json:"pid"`
}

// mcpSessionServer serves lithe_sessions_search and lithe_sessions_read over an authenticated
// loopback HTTP endpoint backed by the running module's agent kernel and plugin channels.
type mcpSessionServer struct {
	m              *module
	listener       net.Listener
	server         *http.Server
	descriptorPath string
	token          string
	cursorKey      [32]byte
	closeOnce      sync.Once
}

func mcpDescriptorPath(state string) string {
	return filepath.Join(state, mcpDescriptorFile)
}

// mcpSessionTools returns the MCP tool definitions served by Lithe Agent Manager.
func mcpSessionTools() []map[string]any {
	strSchema := map[string]any{"type": "string", "maxLength": mcpMaxStringBytes}
	return []map[string]any{
		{
			"name":        "lithe_sessions_search",
			"description": "Search the local session records of the installed coding agents. Every word of the query must appear. Returns at most 20 hits, each with the agent, session ID, time and a bounded excerpt, never a file path. Pass agent to search one agent's sessions.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": strSchema,
					"agent": strSchema,
				},
				"required":             []string{"query"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{
				"readOnlyHint":    true,
				"destructiveHint": false,
				"openWorldHint":   false,
			},
		},
		{
			"name":        "lithe_sessions_read",
			"description": "Read the recorded messages of one local agent session, a bounded page at a time, from its start. Pass nextCursor to continue; it is valid only while this Agent Manager process runs, so after a restart read from the start. hasMore=false ends the session. changed=true means the session file no longer holds what was indexed. Pass agent when two agents have the session ID.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sessionID": strSchema,
					"agent":     strSchema,
					"cursor":    strSchema,
				},
				"required":             []string{"sessionID"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{
				"readOnlyHint":    true,
				"destructiveHint": false,
				"openWorldHint":   false,
			},
		},
	}
}

func (m *module) startMCP() error {
	m.serving.Lock()
	defer m.serving.Unlock()
	if m.mcp != nil {
		return nil
	}
	if err := os.MkdirAll(m.state, 0o700); err != nil {
		return err
	}
	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return err
	}
	var cursorKey [32]byte
	if _, err := rand.Read(cursorKey[:]); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	srv := &mcpSessionServer{
		m:              m,
		listener:       listener,
		descriptorPath: mcpDescriptorPath(m.state),
		token:          hex.EncodeToString(tokenBytes[:]),
		cursorKey:      cursorKey,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp/call", srv.handleCall)
	srv.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	desc := mcpDescriptor{
		Version: 1,
		URL:     fmt.Sprintf("http://%s/mcp/call", listener.Addr().String()),
		Token:   srv.token,
		PID:     os.Getpid(),
	}
	if err := writeMCPDescriptor(srv.descriptorPath, desc); err != nil {
		_ = listener.Close()
		return err
	}
	m.mcp = srv
	go func() {
		if err := srv.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.failed("mcp_sessions", err)
		}
	}()
	return nil
}

func (m *module) closeMCP() {
	m.serving.Lock()
	defer m.serving.Unlock()
	if m.mcp != nil {
		m.mcp.Close()
		m.mcp = nil
	}
}

func (s *mcpSessionServer) Close() {
	s.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if s.server.Shutdown(ctx) != nil {
			_ = s.server.Close()
		}
		_ = s.listener.Close()
		removeOwnMCPDescriptor(s.descriptorPath, s.token)
	})
}

func writeMCPDescriptor(path string, desc mcpDescriptor) error {
	data, err := json.Marshal(desc)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mcp-sessions-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func removeOwnMCPDescriptor(path, token string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var current mcpDescriptor
	if json.Unmarshal(data, &current) == nil && current.Token == token {
		_ = os.Remove(path)
	}
}

type mcpCallRequest struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (s *mcpSessionServer) handleCall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMCPJSON(w, http.StatusMethodNotAllowed, mcpFailure("INVALID_REQUEST", "Only POST is supported"))
		return
	}
	const prefix = "Bearer "
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, prefix) || subtle.ConstantTimeCompare([]byte(auth[len(prefix):]), []byte(s.token)) != 1 {
		writeMCPJSON(w, http.StatusUnauthorized, mcpFailure("UNAUTHORIZED", "Invalid MCP bearer token"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, mcpMaxRequestBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeMCPJSON(w, http.StatusBadRequest, mcpFailure("INVALID_ARGUMENTS", "Request body is unreadable or too large"))
		return
	}
	var req mcpCallRequest
	if err := decodeStrictJSON(body, &req); err != nil {
		writeMCPJSON(w, http.StatusBadRequest, mcpFailure("INVALID_ARGUMENTS", "Invalid tool call payload"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), mcpCallTimeout)
	defer cancel()
	result := s.dispatch(ctx, req.Name, req.Arguments)
	writeMCPJSON(w, http.StatusOK, result)
}

func (s *mcpSessionServer) dispatch(ctx context.Context, name string, rawArgs json.RawMessage) map[string]any {
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		rawArgs = []byte("{}")
	}
	switch name {
	case "lithe_sessions_search":
		var args struct {
			Query string `json:"query"`
			Agent string `json:"agent"`
		}
		if err := decodeStrictJSON(rawArgs, &args); err != nil {
			return mcpFailure("INVALID_ARGUMENTS", "Invalid arguments for lithe_sessions_search")
		}
		if strings.TrimSpace(args.Query) == "" || len(args.Query) > mcpMaxStringBytes || len(args.Agent) > mcpMaxStringBytes {
			return mcpFailure("INVALID_ARGUMENTS", "query must be a non-empty string within 4096 bytes")
		}
		return s.searchSessions(ctx, args.Query, args.Agent)
	case "lithe_sessions_read":
		var args struct {
			SessionID string `json:"sessionID"`
			Agent     string `json:"agent"`
			Cursor    string `json:"cursor"`
		}
		if err := decodeStrictJSON(rawArgs, &args); err != nil {
			return mcpFailure("INVALID_ARGUMENTS", "Invalid arguments for lithe_sessions_read")
		}
		if strings.TrimSpace(args.SessionID) == "" || len(args.SessionID) > mcpMaxStringBytes || len(args.Agent) > mcpMaxStringBytes || len(args.Cursor) > mcpMaxStringBytes {
			return mcpFailure("INVALID_ARGUMENTS", "sessionID must be a non-empty string within 4096 bytes")
		}
		return s.readSession(ctx, args.SessionID, args.Agent, args.Cursor)
	default:
		return mcpFailure("UNKNOWN_TOOL", "Unknown tool name")
	}
}

func (s *mcpSessionServer) readableScope(ctx context.Context, agentFilter string) ([]agents.CatalogAgent, map[string]any) {
	if err := s.m.configure(false); err != nil {
		return nil, mcpSessionFailure(ctx, "Agent Manager could not load installed agent plugins")
	}
	var scope []agents.CatalogAgent
	for _, candidate := range s.m.plugins.Load().catalog {
		if !candidate.ReadsSessions || !candidate.MayReadSessions {
			continue
		}
		if agentFilter == "" || candidate.Key() == agentFilter {
			scope = append(scope, candidate)
		}
	}
	if len(scope) > 0 {
		return scope, nil
	}
	if agentFilter != "" {
		return nil, mcpFailure("NOT_FOUND", "No installed agent plugin matches this agent key")
	}
	return nil, mcpFailure("NOT_AVAILABLE", "No installed agent plugin provides session records")
}

func (s *mcpSessionServer) syncReadable(ctx context.Context, scope []agents.CatalogAgent) {
	for _, agent := range scope {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.m.kernel.Sync(ctx, agent.PluginID, agent.AgentID); err != nil {
			s.m.failed("mcp_records_sync", err)
		}
	}
}

func (s *mcpSessionServer) searchSessions(ctx context.Context, query, agentFilter string) map[string]any {
	scope, failure := s.readableScope(ctx, agentFilter)
	if failure != nil {
		return failure
	}
	s.syncReadable(ctx, scope)
	keys, owners := mcpScopeIndex(scope)
	hits, err := s.m.kernel.Search(ctx, agents.SearchQuery{Text: query, Agents: keys, Limit: mcpSessionHits + 1})
	if err != nil {
		return mcpSessionFailure(ctx, "Agent Manager could not search the session records")
	}
	truncated := len(hits) > mcpSessionHits
	hits = hits[:min(len(hits), mcpSessionHits)]
	answered := make([]map[string]any, 0, len(hits))
	for _, hit := range hits {
		if ctx.Err() != nil {
			truncated = true
			break
		}
		owner, ok := owners[hit.Agent]
		if !ok {
			continue
		}
		entry := map[string]any{"agent": hit.Agent, "agentName": owner.DisplayName, "sessionID": hit.SessionID}
		if hit.AtMs > 0 {
			entry["atMs"] = hit.AtMs
		}
		result, err := s.m.kernel.Read(ctx, hit.Agent, hit.Path, hit.Range)
		switch {
		case err != nil:
		case result.Changed:
			entry["changed"] = true
		default:
			excerpt, cut := mcpExcerpt(result.Messages, query)
			entry["excerpt"] = excerpt
			if cut {
				entry["excerptTruncated"] = true
			}
		}
		answered = append(answered, entry)
	}
	return map[string]any{"hits": answered, "truncated": truncated}
}

func (s *mcpSessionServer) readSession(ctx context.Context, sessionID, agentFilter, cursor string) map[string]any {
	scope, failure := s.readableScope(ctx, agentFilter)
	if failure != nil {
		return failure
	}
	s.syncReadable(ctx, scope)
	keys, owners := mcpScopeIndex(scope)
	sessions, err := s.m.kernel.List(ctx, agents.ListQuery{Agents: keys, SessionID: sessionID, Limit: 2, Titles: true})
	if err != nil {
		return mcpSessionFailure(ctx, "Agent Manager could not list the session records")
	}
	switch {
	case len(sessions) == 0 || sessions[0].SessionID != sessionID:
		return mcpFailure("NOT_FOUND", "No installed agent has a recorded session with this ID")
	case len(sessions) > 1:
		return mcpFailure("INVALID_ARGUMENTS", "Two agents have a session with this ID; pass agent")
	}
	session := sessions[0]
	owner, ok := owners[session.Agent]
	if !ok {
		return mcpFailure("NOT_FOUND", "No installed agent has a recorded session with this ID")
	}
	start := uint64(0)
	if cursor != "" {
		offset, valid := s.sessionOffset(session.Agent, sessionID, cursor)
		if !valid || offset > session.ReadBytes {
			return mcpFailure("INVALID_ARGUMENTS", "cursor is not a nextCursor this Agent Manager process answered for this session")
		}
		start = offset
	}
	page := readMCPSessionPage(ctx, s.m.kernel, session.Agent, session.Path, start, session.ReadBytes)
	if page.err != nil {
		return mcpSessionFailure(ctx, "Agent Manager could not read the session")
	}
	hasMore := !page.changed && !page.tooLong && page.next < session.ReadBytes
	result := map[string]any{
		"agent": session.Agent, "agentName": owner.DisplayName, "sessionID": session.SessionID,
		"title": session.Title, "messages": page.messages, "hasMore": hasMore, "changed": page.changed,
	}
	if page.tooLong {
		result["tooLong"] = true
	}
	if page.omitted > 0 {
		result["omitted"] = page.omitted
	}
	if hasMore {
		result["nextCursor"] = s.sessionCursor(session.Agent, sessionID, page.next)
	}
	return result
}

func mcpScopeIndex(scope []agents.CatalogAgent) ([]string, map[string]agents.CatalogAgent) {
	keys := make([]string, len(scope))
	owners := make(map[string]agents.CatalogAgent, len(scope))
	for i, agent := range scope {
		key := agent.Key()
		keys[i] = key
		owners[key] = agent
	}
	return keys, owners
}

func mcpExcerpt(messages []agents.RecordedMessage, query string) (string, bool) {
	var parts []string
	for _, message := range messages {
		if text := strings.TrimSpace(message.Text); text != "" {
			parts = append(parts, text)
		}
	}
	text := strings.Join(parts, "\n")
	start := 0
	if lower := strings.ToLower(text); len(lower) == len(text) {
		for _, word := range strings.Fields(strings.ToLower(query)) {
			if index := strings.Index(lower, word); index >= 0 {
				start = max(0, index-mcpExcerptLead)
				break
			}
		}
	}
	for start > 0 && start < len(text) && !utf8.RuneStart(text[start]) {
		start--
	}
	excerpt := agents.Clip(text[start:], mcpExcerptBytes)
	return excerpt, start > 0 || len(excerpt) < len(text)-start
}

type mcpSessionPage struct {
	messages []map[string]any
	next     uint64
	changed  bool
	tooLong  bool
	omitted  int
	err      error
}

func readMCPSessionPage(ctx context.Context, kernel *agents.Client, agent, path string, next, size uint64) mcpSessionPage {
	page := mcpSessionPage{next: next, messages: []map[string]any{}}
	text := 0
	for range mcpRecordReadsPerLoad {
		if page.next >= size || text >= mcpPageText/2 || len(page.messages) >= mcpPageMessages/2 {
			break
		}
		read := readMCPRecordSpans(ctx, kernel, agent, path, page.next, size, mcpSessionChunk)
		page.changed, page.tooLong, page.err = read.changed, read.tooLong, read.err
		if read.err != nil || read.changed || read.tooLong {
			return page
		}
		page.next = read.next
		for _, message := range read.messages {
			if text >= mcpPageText || len(page.messages) >= mcpPageMessages {
				page.omitted++
				continue
			}
			clipped := agents.Clip(message.Text, min(mcpMessageBytes, mcpPageText-text))
			entry := map[string]any{"role": message.Role, "text": clipped}
			if message.AtMs > 0 {
				entry["atMs"] = message.AtMs
			}
			if message.ToolName != "" {
				entry["toolName"] = agents.Clip(message.ToolName, mcpToolNameBytes)
			}
			if len(clipped) < len(message.Text) {
				entry["truncated"] = true
			}
			text += len(clipped)
			page.messages = append(page.messages, entry)
		}
		if page.omitted > 0 {
			return page
		}
	}
	return page
}

type mcpRecordPages struct {
	messages         []agents.RecordedMessage
	next             uint64
	changed, tooLong bool
	err              error
}

func readMCPRecordSpans(ctx context.Context, kernel *agents.Client, agent, path string, next, size, span uint64) mcpRecordPages {
	pages := mcpRecordPages{next: next}
	page := span
	for range mcpRecordReadsPerLoad {
		if pages.next >= size || len(pages.messages) > 0 {
			break
		}
		end := min(pages.next+page, size)
		result, err := kernel.Read(ctx, agent, path, agents.ByteRange{Start: pages.next, End: end})
		if err != nil {
			pages.err = err
			return pages
		}
		if result.Changed {
			pages.changed = true
			return pages
		}
		if result.End <= pages.next {
			if end >= size || page >= mcpRecordMaxPage {
				pages.tooLong = true
				return pages
			}
			page = min(page*4, mcpRecordMaxPage)
			continue
		}
		page = span
		pages.next = min(result.End, end)
		pages.messages = append(pages.messages, result.Messages...)
	}
	return pages
}

func (s *mcpSessionServer) sessionCursor(agent, sessionID string, offset uint64) string {
	return strconv.FormatUint(offset, 10) + "." + s.cursorMAC(agent, sessionID, offset)
}

func (s *mcpSessionServer) sessionOffset(agent, sessionID, cursor string) (uint64, bool) {
	number, mac, found := strings.Cut(cursor, ".")
	if !found {
		return 0, false
	}
	offset, err := strconv.ParseUint(number, 10, 64)
	if err != nil || strconv.FormatUint(offset, 10) != number {
		return 0, false
	}
	return offset, hmac.Equal([]byte(mac), []byte(s.cursorMAC(agent, sessionID, offset)))
}

func (s *mcpSessionServer) cursorMAC(agent, sessionID string, offset uint64) string {
	mac := hmac.New(sha256.New, s.cursorKey[:])
	mac.Write([]byte(agent))
	mac.Write([]byte{0})
	mac.Write([]byte(sessionID))
	mac.Write([]byte{0})
	mac.Write([]byte(strconv.FormatUint(offset, 10)))
	return hex.EncodeToString(mac.Sum(nil)[:12])
}

func mcpFailure(code, message string) map[string]any {
	return map[string]any{"ok": false, "error": map[string]any{"code": code, "message": message}}
}

func mcpSessionFailure(ctx context.Context, message string) map[string]any {
	if ctx.Err() != nil {
		return mcpFailure("TIMEOUT", "The session search request timed out")
	}
	return mcpFailure("OPERATION_FAILED", message)
}

func decodeStrictJSON(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

func writeMCPJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
