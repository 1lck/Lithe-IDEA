package main

import (
	"encoding/json"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The module owns the external tool surface. These are fixed, independent
// workspace services; a client never chooses an RPC method, context or root.
const (
	read      = "read"
	configure = "configure"
	execute   = "execute"
)

type object = map[string]any
type field struct {
	Type      string   `json:"type,omitempty"`
	Enum      []string `json:"enum,omitempty"`
	Minimum   *int     `json:"minimum,omitempty"`
	Maximum   int      `json:"maximum,omitempty"`
	MaxLength int      `json:"maxLength,omitempty"`
	MaxItems  int      `json:"maxItems,omitempty"`
	Items     *field   `json:"items,omitempty"`
	AnyOf     []field  `json:"anyOf,omitempty"`
}

type fields = map[string]field
type tool struct {
	name, method, grant, description string
	required                         []string
	fields                           fields
}

func inventory() []tool {
	text := field{Type: "string", MaxLength: 4096}
	tokens := field{Type: "array", MaxItems: 256, Items: &text}
	option := field{AnyOf: []field{text, tokens, {Type: "boolean"}, {Type: "null"}}}
	integer := func(minimum, maximum int) field {
		return field{Type: "integer", Minimum: &minimum, Maximum: maximum}
	}
	wait := integer(0, 5000)
	limit := integer(1, 100)
	line := integer(1, 1<<31-1)
	inspect := fields{
		"instanceID": text, "projectID": text,
		"section": {Type: "string", Enum: []string{"summary", "projects", "targets", "modelTasks", "declaredTasks", "options"}},
		"offset":  integer(0, 1<<31-1), "limit": limit,
	}
	output := fields{
		"operationID": text, "cursor": text, "contains": {Type: "string", MaxLength: 256},
		"level":     {Type: "string", Enum: []string{"error", "warning", "errorOrWarning"}},
		"tailLines": integer(1, 4000),
	}
	diagnostics := fields{
		"operationID": text, "path": text, "limit": limit,
		"severity": {Type: "string", Enum: []string{"all", "error", "warning", "information", "hint"}},
	}
	at := fields{"path": text, "line": line, "column": line, "limit": limit}
	position := []string{"path", "line", "column"}
	return []tool{
		{"lithe_project_inspect", "", read, "Show this project's name, permissions and available tools.", nil, fields{}},
		{"lithe_build_inspect", "build/inspect", read, "Inspect build instances. For detail pages pass a section and instanceID. Continue with nextOffset.", nil, inspect},
		{"lithe_build_reload", "build/reload", execute, "Reload an existing build model. May execute project code.", []string{"instanceID"}, fields{"instanceID": text}},
		{"lithe_build_configure", "build/setOption", configure, "Set one declared build option. Null resets it. Inspect the effective value before retrying.", []string{"instanceID", "optionID", "value"}, fields{"instanceID": text, "optionID": text, "value": option}},
		{"lithe_build_execute", "build/execute", execute, "Execute an existing build task. Optionally wait up to five seconds for its result.", []string{"instanceID"}, fields{"instanceID": text, "taskID": text, "projectID": text, "targetID": text, "modelTaskID": text, "userArguments": tokens, "waitMilliseconds": wait}},
		{"lithe_run_list", "run/listConfigurations", read, "List existing configurations and readiness without command arguments or environment.", nil, fields{}},
		{"lithe_run_start", "run/startConfiguration", execute, "Start an existing run configuration and optionally wait for its result.", []string{"configurationID"}, fields{"configurationID": text, "waitMilliseconds": wait}},
		{"lithe_run_restart", "run/restartOperation", execute, "Restart the exact retained run. Replaced operations expire.", []string{"operationID"}, fields{"operationID": text, "waitMilliseconds": wait}},
		{"lithe_operations_list", "operations/list", read, "List retained executions and their state.", nil, fields{}},
		{"lithe_operation_output", "operations/readOutput", read, "Page execution output by cursor or filter recent lines without a cursor.", []string{"operationID"}, output},
		{"lithe_operation_stop", "operations/stop", execute, "Stop only the execution identified by this operationID.", []string{"operationID"}, fields{"operationID": text}},
		{"lithe_diagnostics", "diagnostics/read", read, "Read published errors by default, or structured diagnostics captured for one retained operationID. An empty snapshot does not prove compilation passed.", nil, diagnostics},
		{"lithe_check_changes", "diagnostics/checkDocument", read, "Check a clean open file against on-disk text and versioned language diagnostics. Only clean verifies one document, never a project build.", []string{"path"}, fields{"path": text, "limit": limit, "waitMilliseconds": wait}},
		{"lithe_definition", "symbols/query", read, "Find project definitions at a one-based line and UTF-16 column.", position, at},
		{"lithe_references", "symbols/query", read, "Find references at a one-based line and UTF-16 column.", position, at},
		{"lithe_symbols", "symbols/query", read, "Find named symbols using ready project language indexes.", []string{"query"}, fields{"query": {Type: "string", MaxLength: 128}, "limit": limit}},
		{"lithe_outline", "symbols/query", read, "List names, positions and nesting in a synchronized document.", []string{"path"}, fields{"path": text, "limit": limit}},
	}
}

func (t tool) schema() object {
	required := t.required
	if required == nil {
		required = []string{}
	}
	return object{"name": t.name, "description": t.description, "inputSchema": object{"type": "object", "properties": t.fields, "required": required, "additionalProperties": false},
		"annotations": object{"readOnlyHint": t.grant == read, "destructiveHint": t.grant != read, "openWorldHint": t.grant != read},
		"_meta":       object{"lithe/permission": t.grant}}
}

func (f field) valid(v any) bool {
	if len(f.AnyOf) > 0 {
		return slices.ContainsFunc(f.AnyOf, func(variant field) bool { return variant.valid(v) })
	}
	switch f.Type {
	case "string":
		s, ok := v.(string)
		return ok && utf8.ValidString(s) && len(s) <= 4096 && (f.MaxLength == 0 || utf8.RuneCountInString(s) <= f.MaxLength) && strings.IndexFunc(s, unicode.IsControl) < 0 && (len(f.Enum) == 0 || slices.Contains(f.Enum, s))
	case "integer":
		n, ok := v.(json.Number)
		i, err := n.Int64()
		return ok && err == nil && f.Minimum != nil && i >= int64(*f.Minimum) && i <= int64(f.Maximum)
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "null":
		return v == nil
	case "array":
		items, ok := v.([]any)
		if !ok || len(items) > f.MaxItems {
			return false
		}
		for _, item := range items {
			if !f.Items.valid(item) || item == "" {
				return false
			}
		}
		return true
	}
	return false
}

func validPath(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.HasPrefix(s, "../") && !path.IsAbs(s) && path.Clean(s) == s && !strings.ContainsAny(s, "\\:") && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (t tool) valid(args object) bool {
	for _, key := range t.required {
		if _, ok := args[key]; !ok {
			return false
		}
	}
	for key, value := range args {
		spec, ok := t.fields[key]
		if !ok || !spec.valid(value) {
			return false
		}
		if key == "path" && !validPath(value.(string)) {
			return false
		}
		if key != "value" && spec.Type == "string" && strings.TrimSpace(value.(string)) == "" {
			return false
		}
	}
	switch t.method {
	case "operations/readOutput":
		return args["cursor"] == nil || len(args) == 2
	case "build/inspect":
		section, _ := args["section"].(string)
		if section != "" && section != "summary" && args["instanceID"] == nil {
			return false
		}
		return args["projectID"] == nil || section == "projects" || section == "targets" || section == "modelTasks"
	case "build/execute":
		_, hasTask := args["taskID"]
		_, hasModel := args["modelTaskID"]
		if hasTask == hasModel || (hasModel && args["targetID"] != nil) {
			return false
		}
	}
	return true
}

func (t tool) params(args object, ref reference) object {
	out := object{"context": ref}
	for k, v := range args {
		out[k] = v
	}
	if t.method == "symbols/query" {
		out["kind"] = map[string]string{
			"lithe_definition": "definition",
			"lithe_references": "references",
			"lithe_symbols":    "workspace",
			"lithe_outline":    "document",
		}[t.name]
	}
	return out
}
