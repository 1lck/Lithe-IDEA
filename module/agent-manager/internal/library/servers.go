package library

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	transportStdio = "stdio"
	transportHTTP  = "http"
	transportSSE   = "sse"
)

// The fields of a server an agent may not keep, in the order they are told.
const (
	keepsEnvironment    = "environment"
	keepsHeaders        = "headers"
	keepsEnabled        = "enabled"
	keepsDisabledTools  = "disabledTools"
	keepsStartupTimeout = "startupTimeout"
	keepsCallTimeout    = "callTimeout"
)

// ServerFields are those of a LibraryServer, without its methods.
type ServerFields agents.LibraryServer

// agentServer is a server in the files of an agent, as its plugin reports it.
type agentServer struct {
	ServerFields
	// A plugin that does not tell the values of the variables gives their names alone.
	EnvironmentNames []string `json:"environmentNames"`
	HeaderNames      []string `json:"headerNames"`
	Origin           string   `json:"origin"`
	Provider         string   `json:"provider"`
}

func validServerVariable(name string) bool {
	return name != "" && len(name) <= maxName && only(name, "_-")
}

// brokenServer is the field of a server that breaks a rule, "" for none.
func brokenServer(server *agents.LibraryServer) string {
	if field := brokenTransport(server); field != "" {
		return field
	}
	if field := brokenVariables(server.Environment, keepsEnvironment, server.Transport == transportStdio); field != "" {
		return field
	}
	if field := brokenVariables(server.Headers, keepsHeaders, server.Transport != transportStdio); field != "" {
		return field
	}
	switch {
	case !fits(server.Note, maxNote):
		return "note"
	case len(server.PausedAgents) > 0 && !server.Off() || !validAgentKeys(server.PausedAgents):
		return "pausedAgents"
	case len(server.DisabledTools) > maxTools || repeats(server.DisabledTools) ||
		slices.ContainsFunc(server.DisabledTools, func(tool string) bool { return !validName(tool) }):
		return "disabledTools"
	case server.StartupTimeoutSeconds > maxTimeout:
		return "startupTimeoutSeconds"
	case server.CallTimeoutSeconds > maxTimeout:
		return "callTimeoutSeconds"
	}
	return ""
}

func brokenTransport(server *agents.LibraryServer) string {
	switch {
	case !validName(server.Name):
		return "name"
	case !fitsBytes(server.Command, maxText):
		return "command"
	case !fitsBytes(server.URL, maxText):
		return "url"
	case len(server.Args) > maxSmallList || slices.ContainsFunc(server.Args, func(argument string) bool { return !fitsBytes(argument, maxText) }):
		return "args"
	}
	switch server.Transport {
	case transportStdio:
		if blank(server.Command) || server.URL != "" {
			return "command"
		}
	case transportHTTP, transportSSE:
		web := strings.HasPrefix(server.URL, "http://") || strings.HasPrefix(server.URL, "https://")
		if !web || server.Command != "" || len(server.Args) > 0 {
			return "url"
		}
	default:
		return "transport"
	}
	return ""
}

func brokenVariables(variables []agents.ServerVariable, field string, belong bool) string {
	if len(variables) == 0 {
		return ""
	}
	if !belong || len(variables) > maxSmallList || len(valuesByName(variables, field)) < len(variables) {
		return field
	}
	for _, variable := range variables {
		if !validServerVariable(variable.Name) || variable.Value != nil &&
			(!fitsBytes(*variable.Value, maxValue) || field == keepsHeaders && strings.ContainsAny(*variable.Value, "\r\n")) {
			return field
		}
	}
	return ""
}

// value is that of a variable; one that is not known is like no other's.
type value struct {
	text  string
	known bool
}

// valuesByName are the values of variables. The names of headers have no case.
func valuesByName(variables []agents.ServerVariable, field string) map[string]value {
	values := map[string]value{}
	for _, variable := range variables {
		values[variableName(variable.Name, field)] = value{deref(variable.Value), variable.Value != nil}
	}
	return values
}

func variableName(name, field string) string {
	if field == keepsHeaders {
		return strings.ToLower(name)
	}
	return name
}

func deref(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// check says whether a plugin may report the server. What only the library would refuse is shown.
func (s *agentServer) check() bool {
	server := agents.LibraryServer(s.ServerFields)
	for _, names := range [][]string{s.EnvironmentNames, s.HeaderNames} {
		if slices.ContainsFunc(names, func(name string) bool { return !validServerVariable(name) }) {
			return false
		}
	}
	for _, variable := range slices.Concat(s.Environment, s.Headers) {
		if !validServerVariable(variable.Name) {
			return false
		}
	}
	return brokenTransport(&server) == "" && validOrigin(s.Origin) && validOptionalName(s.Provider) &&
		(len(s.Environment) == 0 || len(s.EnvironmentNames) == 0) && len(s.Environment)+len(s.EnvironmentNames) <= maxSmallList &&
		(len(s.Headers) == 0 || len(s.HeaderNames) == 0) && len(s.Headers)+len(s.HeaderNames) <= maxSmallList &&
		len(s.DisabledTools) <= maxTools &&
		!slices.ContainsFunc(s.DisabledTools, func(tool string) bool { return tool == "" || !fits(tool, maxName) || hasControl(tool) })
}

func validOrigin(origin string) bool {
	return origin == agents.OriginUser || origin == agents.OriginAgent
}

// normalize turns names without values into variables without them.
func (s *agentServer) normalize() {
	for _, name := range s.EnvironmentNames {
		s.Environment = append(s.Environment, agents.ServerVariable{Name: name})
	}
	for _, name := range s.HeaderNames {
		s.Headers = append(s.Headers, agents.ServerVariable{Name: name})
	}
	s.EnvironmentNames, s.HeaderNames = nil, nil
}

func (s *agentServer) server() *agents.LibraryServer {
	server := agents.LibraryServer(s.ServerFields)
	return &server
}

func (s *agentServer) answer(inLibrary bool) agents.AgentServer {
	return agents.AgentServer{
		Name: s.Name, Transport: s.Transport, Command: s.Command, Args: s.Args, URL: s.URL,
		Environment: hideValues(s.Environment), Headers: hideValues(s.Headers),
		Origin: s.Origin, Provider: s.Provider, InLibrary: inLibrary,
	}
}

// hideValues are the variables with whether they have a value, never the value.
func hideValues(variables []agents.ServerVariable) []agents.ServerVariable {
	var hidden []agents.ServerVariable
	for _, variable := range variables {
		hidden = append(hidden, agents.ServerVariable{Name: variable.Name, ValueSet: variable.Value != nil})
	}
	return hidden
}

// importRank orders the copies of a server by how fit they are to import, the fittest first.
func (s *agentServer) importRank() int {
	rank := 0
	if s.server().ValuesMissing() {
		rank += 2
	}
	if s.Origin != agents.OriginUser {
		rank++
	}
	return rank
}

// keepServerValues gives the variables of server that have no value the ones they had in kept.
func keepServerValues(server *agents.LibraryServer, kept []agents.LibraryServer) {
	from := cmp.Or(server.RenamedFrom, server.Name)
	server.RenamedFrom = ""
	at := slices.IndexFunc(kept, func(old agents.LibraryServer) bool { return old.Name == from })
	keep := func(variables, old []agents.ServerVariable, field string) []agents.ServerVariable {
		values := valuesByName(old, field)
		variables = slices.Clone(variables)
		for i := range variables {
			variable := &variables[i]
			variable.ValueSet = false
			if held := values[variableName(variable.Name, field)]; variable.Value == nil && held.known {
				variable.Value = &held.text
			}
		}
		return variables
	}
	var old agents.LibraryServer
	if at >= 0 {
		old = kept[at]
	}
	server.Environment = keep(server.Environment, old.Environment, keepsEnvironment)
	server.Headers = keep(server.Headers, old.Headers, keepsHeaders)
}

// serverSupport is what the servers of an agent can hold.
func serverSupport(configuration *adapter.Configuration) agents.ServerSupport {
	support := agents.ServerSupport{Fields: []string{}}
	if declared := configuration.MCPServers; declared != nil {
		support.Transports = declared.Transports
		support.Fields = append(support.Fields, declared.Fields...)
	}
	if support.Transports == nil {
		support.Transports = []string{transportStdio, transportHTTP, transportSSE}
	}
	return support
}

// unkept are the fields server uses that an agent does not keep.
func unkept(server *agents.LibraryServer, support *agents.ServerSupport) []string {
	var fields []string
	for _, field := range []struct {
		name string
		used bool
	}{
		{keepsEnvironment, len(server.Environment) > 0},
		{keepsHeaders, len(server.Headers) > 0},
		{keepsEnabled, server.Off()},
		{keepsDisabledTools, len(server.DisabledTools) > 0},
		{keepsStartupTimeout, server.StartupTimeoutSeconds > 0},
		{keepsCallTimeout, server.CallTimeoutSeconds > 0},
	} {
		if field.used && !support.Keeps(field.name) {
			fields = append(fields, field.name)
		}
	}
	return fields
}

// The reasons an item of the library cannot go into an agent.
const (
	reasonTransport    = "agentLibrary.transportUnsupported"
	reasonField        = "agentLibrary.fieldUnsupported"
	reasonValueMissing = "agentLibrary.valueMissing"
	reasonServerOff    = "agentLibrary.serverOff"
	reasonNoTarget     = "agentLibrary.noTarget"
)

// serverBlocked is why an agent cannot take server, "" when it can. An agent that dropped the
// variables or the switch would not start the server the user meant.
func serverBlocked(server *agents.LibraryServer, support *agents.ServerSupport) string {
	lost := unkept(server, support)
	switch {
	case !slices.Contains(support.Transports, server.Transport):
		return reasonTransport
	case slices.Contains(lost, keepsEnvironment) || slices.Contains(lost, keepsHeaders):
		return reasonField
	case server.ValuesMissing():
		return reasonValueMissing
	case slices.Contains(lost, keepsEnabled):
		return reasonServerOff
	}
	return ""
}

func serverRefused(reason string) error {
	switch reason {
	case reasonTransport:
		return agents.Refuse(coreapi.CodeNotSupported, reason, "The agent does not connect to MCP servers this way.")
	case reasonField:
		return agents.Refuse(coreapi.CodeNotSupported, reason, "The agent keeps no environment variables or headers, which the server needs.")
	case reasonValueMissing:
		return agents.Refuse(coreapi.CodeInvalidRequest, reason, "An environment variable or header of the server has no value.")
	}
	return agents.Refuse(coreapi.CodeNotSupported, reason, "The server is switched off and the agent cannot keep a server switched off.")
}

// restrict is server with only what an agent keeps of it; nil support keeps everything. An agent
// that has the switch is always told where it is, so that a put also switches a server on again.
func restrict(server *agents.LibraryServer, support *agents.ServerSupport) agents.LibraryServer {
	keeps := func(field string) bool { return support == nil || support.Keeps(field) }
	kept := agents.LibraryServer{
		Name: server.Name, Transport: server.Transport, Command: server.Command, Args: server.Args, URL: server.URL,
	}
	for _, variable := range server.Environment {
		kept.Environment = append(kept.Environment, agents.ServerVariable{Name: variable.Name, Value: variable.Value})
	}
	for _, variable := range server.Headers {
		kept.Headers = append(kept.Headers, agents.ServerVariable{Name: variable.Name, Value: variable.Value})
	}
	if keeps(keepsEnabled) {
		on := !server.Off()
		kept.Enabled = &on
	}
	if keeps(keepsDisabledTools) {
		kept.DisabledTools = server.DisabledTools
	}
	if keeps(keepsStartupTimeout) {
		kept.StartupTimeoutSeconds = server.StartupTimeoutSeconds
	}
	if keeps(keepsCallTimeout) {
		kept.CallTimeoutSeconds = server.CallTimeoutSeconds
	}
	return kept
}

// sameServer says whether two servers are the same in everything an agent with support keeps.
func sameServer(one, other *agents.LibraryServer, support *agents.ServerSupport) bool {
	a, b := restrict(one, support), restrict(other, support)
	return a.Name == b.Name && a.Transport == b.Transport && a.Command == b.Command && slices.Equal(a.Args, b.Args) && a.URL == b.URL &&
		maps.Equal(valuesByName(a.Environment, keepsEnvironment), valuesByName(b.Environment, keepsEnvironment)) &&
		maps.Equal(valuesByName(a.Headers, keepsHeaders), valuesByName(b.Headers, keepsHeaders)) &&
		a.Off() == b.Off() && slices.Equal(slices.Sorted(slices.Values(a.DisabledTools)), slices.Sorted(slices.Values(b.DisabledTools))) &&
		a.StartupTimeoutSeconds == b.StartupTimeoutSeconds && a.CallTimeoutSeconds == b.CallTimeoutSeconds
}

// holdsServer says whether copy is server as it is written into its agent.
func holdsServer(copy *agentServer, server *agents.LibraryServer, support *agents.ServerSupport) bool {
	return copy.Name == server.Name && serverBlocked(server, support) == "" && sameServer(copy.server(), server, support)
}

func serverInLibrary(copy *agentServer, servers []agents.LibraryServer, support *agents.ServerSupport) bool {
	return slices.ContainsFunc(servers, func(server agents.LibraryServer) bool { return holdsServer(copy, &server, support) })
}

// serverState is how a server of the library is in an agent, and what there is to say about it.
func serverState(server *agents.LibraryServer, seen *view) (string, agents.ItemDetail) {
	held, on := false, false
	for i := range seen.snapshot.MCPServers {
		if copy := &seen.snapshot.MCPServers[i]; copy.Name == server.Name {
			held = true
			on = on || holdsServer(copy, server, &seen.support)
		}
	}
	state, reason := itemState(on, held, seen.snapshot.Targets.MCPServers != "", serverBlocked(server, &seen.support))
	return state, agents.ItemDetail{Reason: reason, UnsupportedFields: unkept(server, &seen.support)}
}

// itemState is the state of an item an agent holds as it is (on) or holds another of its name
// (held). Without either it is off when there is a file for it (target) and nothing blocks it.
func itemState(on, held, target bool, blocked string) (state, reason string) {
	switch {
	case on:
		return agents.ItemOn, ""
	case held:
		return agents.ItemConflict, blocked
	case !target:
		return agents.ItemUnsupported, reasonNoTarget
	case blocked != "":
		return agents.ItemUnsupported, blocked
	}
	return agents.ItemOff, ""
}
