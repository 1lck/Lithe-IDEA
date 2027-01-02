package main

import (
	"encoding/json"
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
	Minimum   int      `json:"minimum,omitempty"`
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
	return []tool{
		{"lithe_project_inspect", "", read, "Show this project's name, permissions and available tools.", nil, fields{}},
		{"lithe_build_inspect", "build/inspect", read, "Inspect detected build instances, targets, tasks and effective options.", nil, fields{}},
		{"lithe_build_reload", "build/reload", execute, "Reload an existing build model. May execute project code.", []string{"instanceID"}, fields{"instanceID": text}},
		{"lithe_build_configure", "build/setOption", configure, "Set one declared build option. Null resets it. Inspect the effective value before retrying.", []string{"instanceID", "optionID", "value"}, fields{"instanceID": text, "optionID": text, "value": option}},
		{"lithe_build_execute", "build/execute", execute, "Execute an existing build task.", []string{"instanceID"}, fields{"instanceID": text, "taskID": text, "projectID": text, "targetID": text, "modelTaskID": text, "userArguments": tokens}},
		{"lithe_run_list", "run/listConfigurations", read, "List existing configurations and readiness without command arguments or environment.", nil, fields{}},
		{"lithe_run_start", "run/startConfiguration", execute, "Start an existing run configuration.", []string{"configurationID"}, fields{"configurationID": text}},
		{"lithe_run_restart", "run/restartOperation", execute, "Restart the exact retained run. Replaced operations expire.", []string{"operationID"}, fields{"operationID": text}},
		{"lithe_operations_list", "operations/list", read, "List retained executions and their state.", nil, fields{}},
		{"lithe_operation_output", "operations/readOutput", read, "Read execution output by cursor.", []string{"operationID"}, fields{"operationID": text, "cursor": text}},
		{"lithe_operation_stop", "operations/stop", execute, "Stop only the execution identified by this operationID.", []string{"operationID"}, fields{"operationID": text}},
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
		return ok && err == nil && i >= int64(f.Minimum) && i <= int64(f.Maximum)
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
		if key != "value" && spec.Type == "string" && strings.TrimSpace(value.(string)) == "" {
			return false
		}
	}
	if t.method == "build/execute" {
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
	return out
}
