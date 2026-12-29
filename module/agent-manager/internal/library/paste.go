package library

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const maxPaste = 256 << 10

// What a pasted text can have wrong with it, as agents.ParseProblem tells it.
const (
	pasteSyntax    = "syntax"
	pasteEnd       = "end"
	pasteNoServers = "noServers"
	pasteNoTarget  = "noCommandOrUrl"
	pasteField     = "invalidField"
	pasteName      = "invalidName"
	pasteDuplicate = "duplicateName"
	pasteTooMany   = "tooMany"
)

// The members the CLIs and the pages of the servers use.
var (
	serverMaps   = []string{"mcpServers", "servers", "context_servers", "mcp"}
	urlMembers   = []string{"url", "serverUrl", "httpUrl", "uri"}
	startMembers = []string{"startupTimeoutSeconds", "startup_timeout_sec"}
	callMembers  = []string{"callTimeoutSeconds", "tool_timeout_sec"}
	toolMembers  = []string{"disabledTools", "excludeTools", "disabled_tools"}
)

// jsonObject is a JSON object in the order of its text.
type jsonObject struct {
	names  []string
	values map[string]any
}

func (o *jsonObject) first(names ...string) (value any, name string) {
	for _, name := range names {
		if value, ok := o.values[name]; ok {
			return value, name
		}
	}
	return nil, ""
}

// number is a JSON number as it is written.
type number string

// readValue reads a JSON value: nil, bool, string, number, []any or *jsonObject.
func readValue(from *jsontext.Decoder) (any, error) {
	token, err := from.ReadToken()
	if err != nil {
		return nil, err
	}
	switch token.Kind() {
	case '"':
		return token.String(), nil
	case '0':
		return number(token.String()), nil
	case 't', 'f':
		return token.Bool(), nil
	case '[':
		items := []any{}
		for from.PeekKind() != ']' {
			item, err := readValue(from)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		_, err = from.ReadToken()
		return items, err
	case '{':
		out := &jsonObject{values: map[string]any{}}
		for from.PeekKind() != '}' {
			name, err := from.ReadToken()
			if err != nil {
				return nil, err
			}
			// The text of the token is gone once the next is read.
			key := name.String()
			value, err := readValue(from)
			if err != nil {
				return nil, err
			}
			if _, ok := out.values[key]; !ok {
				out.names = append(out.names, key)
			}
			out.values[key] = value
		}
		_, err = from.ReadToken()
		return out, err
	}
	return nil, nil
}

func readPaste(text string) (any, error) {
	from := jsontext.NewDecoder(strings.NewReader(text), jsontext.AllowDuplicateNames(true))
	value, err := readValue(from)
	if err != nil {
		return nil, err
	}
	if _, err = from.ReadToken(); err == nil {
		return nil, &jsontext.SyntacticError{ByteOffset: from.InputOffset() - 1, Err: errors.New("more than one value")}
	} else if err != io.EOF {
		return nil, err
	}
	return value, nil
}

// plainJSON is text with spaces for its comments and the commas before the end of a list, so what is
// left stays in its place.
func plainJSON(text string) string {
	out := []byte(text)
	erase := func(start, end int) {
		for i := start; i < end; i++ {
			if out[i] != '\n' && out[i] != '\r' {
				out[i] = ' '
			}
		}
	}
	// comma is where a comma is that nothing followed yet, or -1.
	comma := -1
	for i := 0; i < len(text); i++ {
		rest := text[i:]
		switch {
		case strings.HasPrefix(rest, "//"):
			end := i + len(rest)
			if line := strings.IndexByte(rest, '\n'); line >= 0 {
				end = i + line
			}
			erase(i, end)
			i = end - 1
			continue
		case strings.HasPrefix(rest, "/*"):
			end := len(text)
			if close := strings.Index(rest[2:], "*/"); close >= 0 {
				end = i + close + 4
			}
			erase(i, end)
			i = end - 1
			continue
		case strings.IndexByte(" \t\r\n", text[i]) >= 0:
			continue
		}
		if comma >= 0 && (text[i] == '}' || text[i] == ']') {
			out[comma] = ' '
		}
		comma = -1
		switch text[i] {
		case ',':
			comma = i
		case '"':
			for i++; i < len(text) && text[i] != '"'; i++ {
				if text[i] == '\\' {
					i++
				}
			}
		}
	}
	if comma >= 0 {
		out[comma] = ' '
	}
	return string(out)
}

// syntaxProblem is where text stops being JSON.
func syntaxProblem(text string, err error) agents.ParseProblem {
	reason, at := pasteEnd, len(text)
	var syntax *jsontext.SyntacticError
	if errors.As(err, &syntax) && !errors.Is(err, io.ErrUnexpectedEOF) {
		reason, at = pasteSyntax, min(int(syntax.ByteOffset), len(text))
	}
	before := text[:at]
	column := utf8.RuneCountInString(before[strings.LastIndexByte(before, '\n')+1:])
	if reason == pasteSyntax {
		column++
	}
	return agents.ParseProblem{Reason: reason, Line: strings.Count(before, "\n") + 1, Column: max(column, 1)}
}

// pasted is one server of a pasted text, before it is read.
type pasted struct {
	name  string
	named bool
	// path is its JSON pointer.
	path  string
	value any
}

func isServer(value any) bool {
	members, ok := value.(*jsonObject)
	if !ok {
		return false
	}
	_, name := members.first(append([]string{"command"}, urlMembers...)...)
	return name != ""
}

func single(value any, path string) pasted {
	out := pasted{path: path, value: value}
	if members, ok := value.(*jsonObject); ok {
		out.name, out.named = members.values["name"].(string)
	}
	return out
}

// pastedServers finds the servers in a text: a whole configuration, the map of its servers, a list,
// or one server alone.
func pastedServers(root any) []pasted {
	byName := func(members *jsonObject, path string) []pasted {
		var found []pasted
		for _, name := range members.names {
			escaped := strings.NewReplacer("~", "~0", "/", "~1").Replace(name)
			found = append(found, pasted{name, true, path + "/" + escaped, members.values[name]})
		}
		return found
	}
	switch root := root.(type) {
	case *jsonObject:
		for _, member := range serverMaps {
			servers, ok := root.values[member].(*jsonObject)
			if !ok {
				continue
			}
			if nested, ok := servers.values["servers"].(*jsonObject); ok && member == "mcp" {
				return byName(nested, "/mcp/servers")
			}
			return byName(servers, "/"+member)
		}
		if isServer(root) {
			return []pasted{single(root, "")}
		}
		for _, value := range root.values {
			if isServer(value) {
				return byName(root, "")
			}
		}
	case []any:
		if slices.ContainsFunc(root, isServer) {
			var found []pasted
			for i, value := range root {
				found = append(found, single(value, "/"+strconv.Itoa(i)))
			}
			return found
		}
	}
	return nil
}

// fieldError is the field of a pasted server that cannot be read.
type fieldError string

func (e fieldError) Error() string { return "invalid field " + string(e) }

var errNoTarget = errors.New("neither a command nor a URL")

func plainText(value any, field string) (string, error) {
	switch value := value.(type) {
	case string:
		return value, nil
	case number:
		return string(value), nil
	case bool:
		return strconv.FormatBool(value), nil
	}
	return "", fieldError(field)
}

func plainTexts(value any, field string) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, fieldError(field)
	}
	var texts []string
	for i, item := range items {
		text, err := plainText(item, fmt.Sprintf("%s[%d]", field, i))
		if err != nil {
			return nil, err
		}
		texts = append(texts, text)
	}
	return texts, nil
}

// members reads the members of a pasted server one after another and keeps the first error.
type members struct {
	*jsonObject
	err error
}

func (m *members) fail(err error) {
	if m.err == nil {
		m.err = err
	}
}

func (m *members) text(field string, names ...string) (text, name string) {
	value, name := m.first(names...)
	if name != "" {
		var err error
		if text, err = plainText(value, field); err != nil {
			m.fail(err)
		}
	}
	return text, name
}

func (m *members) texts(field string, names ...string) []string {
	value, name := m.first(names...)
	if name == "" {
		return nil
	}
	texts, err := plainTexts(value, field)
	if err != nil {
		m.fail(err)
	}
	return texts
}

func (m *members) seconds(field string, names ...string) uint32 {
	value, name := m.first(names...)
	if name == "" {
		return 0
	}
	written, _ := value.(number)
	seconds, err := strconv.ParseUint(string(written), 10, 32)
	if err != nil || seconds == 0 || seconds > math.MaxUint32 {
		m.fail(fieldError(field))
	}
	return uint32(seconds)
}

func (m *members) variables(field string, names ...string) []agents.ServerVariable {
	var variables []agents.ServerVariable
	for _, member := range names {
		value, name := m.first(member)
		if name == "" {
			continue
		}
		written, ok := value.(*jsonObject)
		if !ok {
			m.fail(fieldError(field))
			return nil
		}
		for _, name := range written.names {
			text, err := plainText(written.values[name], field)
			if err != nil {
				m.fail(err)
			}
			variables = slices.DeleteFunc(variables, func(variable agents.ServerVariable) bool { return variable.Name == name })
			variables = append(variables, agents.ServerVariable{Name: name, Value: &text})
		}
	}
	return variables
}

// pastedServer reads one server of a pasted text.
func pastedServer(from pasted) (agents.LibraryServer, error) {
	server := agents.LibraryServer{Name: from.name}
	if !from.named {
		server.Name = "server"
	}
	written, ok := from.value.(*jsonObject)
	if !ok {
		return server, errNoTarget
	}
	m := &members{jsonObject: written}
	switch command := written.values["command"].(type) {
	case nil:
	case []any:
		if line := m.texts("command", "command"); len(line) > 0 {
			server.Command, server.Args = line[0], line[1:]
		}
	case *jsonObject:
		// Zed's settings.
		inner := &members{jsonObject: command}
		server.Command, _ = inner.text("command", "path")
		server.Args = inner.texts("args", "args")
		server.Environment = inner.variables(keepsEnvironment, "env")
		m.fail(inner.err)
	default:
		server.Command, _ = m.text("command", "command")
	}
	server.Args = append(server.Args, m.texts("args", "args")...)
	server.Environment = append(server.Environment, m.variables(keepsEnvironment, "env", "environment")...)
	address, member := m.text("url", urlMembers...)
	server.URL = address
	server.Headers = m.variables(keepsHeaders, "headers", "http_headers")

	kind, _ := written.first("type", "transport")
	switch kind {
	case "stdio", "local":
		server.Transport = transportStdio
	case "sse":
		server.Transport = transportSSE
	case "http", "streamable-http", "streamableHttp", "streamable_http":
		server.Transport = transportHTTP
	default:
		path, _, _ := strings.Cut(address, "?")
		path, _, _ = strings.Cut(path, "#")
		switch {
		case server.Command != "" && member == "":
			server.Transport = transportStdio
		case member == "" && m.err == nil:
			return server, errNoTarget
		case member != "httpUrl" && strings.HasSuffix(strings.TrimRight(path, "/"), "/sse"):
			server.Transport = transportSSE
		default:
			server.Transport = transportHTTP
		}
	}

	if value, name := written.first("enabled", "disabled"); name != "" {
		on, ok := value.(bool)
		if !ok {
			m.fail(fieldError("enabled"))
		}
		if on = on == (name == "enabled"); !on {
			server.Enabled = &on
		}
	}
	server.DisabledTools = m.texts("disabledTools", toolMembers...)
	server.StartupTimeoutSeconds = m.seconds("startupTimeoutSeconds", startMembers...)
	server.CallTimeoutSeconds = m.seconds("callTimeoutSeconds", callMembers...)
	server.Note, _ = m.text("note", "note", "description")
	if m.err != nil {
		return server, m.err
	}
	if field := brokenServer(&server); field != "" {
		return server, fieldError(field)
	}
	server.Name = from.name
	return server, nil
}

// parseServers reads the MCP servers a text the user pasted describes.
func parseServers(_ context.Context, asked struct {
	Text string `json:"text"`
}) (agents.ParsedServers, error) {
	parsed := agents.ParsedServers{Servers: []agents.LibraryServer{}, Problems: []agents.ParseProblem{}}
	if len(asked.Text) > maxPaste {
		return parsed, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.textTooLarge", "The pasted text is larger than 256 KiB.")
	}
	text := plainJSON(asked.Text)
	root, err := readPaste(text)
	if err != nil {
		// The members of an object without its braces are often what is copied.
		var again error
		if root, again = readPaste(plainJSON("{" + asked.Text + "\n}")); again != nil {
			parsed.Problems = append(parsed.Problems, syntaxProblem(text, err))
			return parsed, nil
		}
	}
	found := pastedServers(root)
	if len(found) == 0 {
		parsed.Problems = append(parsed.Problems, agents.ParseProblem{Reason: pasteNoServers})
	}
	names := map[string]bool{}
	for i, each := range found {
		if i == maxItems {
			parsed.Problems = append(parsed.Problems, agents.ParseProblem{Reason: pasteTooMany})
			break
		}
		problem := agents.ParseProblem{Path: each.path}
		server, err := pastedServer(each)
		var field fieldError
		switch {
		case each.named && !validName(each.name):
			problem.Reason = pasteName
		case each.named && names[each.name]:
			problem.Reason = pasteDuplicate
		case err == errNoTarget:
			problem.Reason = pasteNoTarget
		case errors.As(err, &field):
			problem.Reason, problem.Field = pasteField, string(field)
		default:
			parsed.Servers = append(parsed.Servers, server)
		}
		names[each.name] = true
		if problem.Reason != "" {
			parsed.Problems = append(parsed.Problems, problem)
		}
	}
	return parsed, nil
}
