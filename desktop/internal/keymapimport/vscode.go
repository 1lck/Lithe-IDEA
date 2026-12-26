package keymapimport

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/tailscale/hujson"
)

func isUnconditionalWhen(ctx context.Context, planner BindingPlanner, cache map[string]bool, when string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if cached, ok := cache[when]; ok {
		return cached, nil
	}
	resp, err := planner.ParseKeymapContext(ctx, when)
	if err != nil {
		return false, mapCoreImportError(ctx, err)
	}
	// Syntax/budget diagnostics (including VS Code-only operators such as =~) skip only
	// this rule as conditional rather than failing the whole keybindings document.
	if resp.Error != nil || resp.Parsed == nil {
		cache[when] = false
		return false, nil
	}
	// Core models context keys as strictly boolean, whereas VS Code keys may hold strings.
	// Only key-free constant expressions may be evaluated unconditionally; any expression
	// referencing a context key stays conditional so e.g. editorLangId != 'markdown' is
	// never flattened into a global binding.
	if len(resp.Parsed.Keys) == 0 {
		matches, err := planner.EvaluateKeymapContext(ctx, *resp.Parsed, nil)
		if err != nil {
			return false, mapCoreImportError(ctx, err)
		}
		cache[when] = matches
		return matches, nil
	}
	cache[when] = false
	return false, nil
}

// decodeJSONString requires a JSON string token and rejects missing values,
// non-strings, and literal null (which encoding/json decodes to "" for string).
func decodeJSONString(raw json.RawMessage) (string, bool) {
	var value *string
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return "", false
	}
	return *value, true
}

func parseVSCode(ctx context.Context, planner BindingPlanner, content string) (parsed, error) {
	p := parsed{bindings: make(shortcuts.Overrides)}
	if !boundedJSONDepth(content) {
		return p, ErrDocument
	}
	data, err := hujson.Standardize([]byte(strings.TrimPrefix(content, "\ufeff")))
	if err != nil {
		return p, ErrDocument
	}
	var rules []map[string]json.RawMessage
	if err = json.Unmarshal(data, &rules); err != nil || rules == nil || len(rules) > maxActions {
		return p, ErrDocument
	}
	blocked := make(map[string]bool)
	whenCache := make(map[string]bool)
	for _, rule := range rules {
		command, ok := decodeJSONString(rule["command"])
		if !ok || !validID(command) {
			return p, ErrDocument
		}
		key, ok := decodeJSONString(rule["key"])
		if !ok {
			return p, ErrDocument
		}
		removal := strings.HasPrefix(command, "-")
		id := vscodeCommand(strings.TrimPrefix(command, "-"))
		if id == "" {
			p.skip(command, "unmapped")
			continue
		}
		reason := ""
		if removal {
			reason = "removal"
		} else if raw, ok := rule["when"]; ok {
			when, ok := decodeJSONString(raw)
			if !ok {
				return p, ErrDocument
			}
			unconditional, err := isUnconditionalWhen(ctx, planner, whenCache, when)
			if err != nil {
				return p, err
			}
			if !unconditional {
				reason = "conditional"
			}
		}
		if _, ok := rule["args"]; ok && reason == "" {
			reason = "arguments"
		}
		if len(strings.Fields(key)) > 1 && reason == "" {
			reason = "sequence"
		}
		value, ok := canonical(key)
		if !ok && reason == "" {
			reason = "unsupported_key"
		}
		if reason != "" {
			p.skip(command, reason)
			if !removal {
				blocked[id] = true
			}
			continue
		}
		if !contains(p.bindings[id], value) {
			p.bindings[id] = append(p.bindings[id], value)
		}
		if len(p.bindings[id]) > 8 {
			return p, ErrDocument
		}
	}
	for id := range blocked {
		delete(p.bindings, id)
	}
	return p, nil
}
func contains(keys []string, key string) bool {
	for _, value := range keys {
		if value == key {
			return true
		}
	}
	return false
}

func vscodeCommand(command string) string {
	return map[string]string{
		"workbench.action.openSettings":        "settings.open",
		"workbench.action.files.openFolder":    "project.open",
		"workbench.action.closeFolder":         "project.close",
		"workbench.action.closeActiveEditor":   "tab.close",
		"workbench.action.files.saveAll":       "documents.saveAll",
		"workbench.action.files.saveAs":        "editor.saveAs",
		"workbench.action.showCommands":        "search.findAction",
		"workbench.action.quickOpen":           "search.everywhere",
		"workbench.action.findInFiles":         "search.files",
		"workbench.action.replaceInFiles":      "search.replace",
		"actions.find":                         "editor.find",
		"editor.action.startFindReplaceAction": "editor.replace",
		"workbench.action.gotoLine":            "navigate.gotoLine",
		"editor.fold":                          "editor.fold", "editor.unfold": "editor.unfold",
		"editor.foldAll": "editor.foldAll", "editor.unfoldAll": "editor.unfoldAll",
		"editor.action.addSelectionToNextFindMatch": "editor.addNextOccurrence",
		"editor.action.selectHighlights":            "editor.selectAllOccurrences",
		"editor.action.insertCursorAbove":           "editor.cloneCaretAbove",
		"editor.action.insertCursorBelow":           "editor.cloneCaretBelow",
		"workbench.action.toggleFullScreen":         "window.fullscreen",
		"workbench.action.terminal.new":             "terminal.new",
		"workbench.action.debug.start":              "debug.start",
		"workbench.action.debug.run":                "run.selected",
		"editor.debug.action.toggleBreakpoint":      "debug.toggleBreakpoint",
		"git.commit":                                "git.commit",
		"git.pull":                                  "git.pull",
		"git.push":                                  "git.push",
		"git.fetch":                                 "git.fetch",
	}[command]
}

// Bound nesting before invoking the recursive JSONC parser. This lexical pass
// ignores strings and comments; hujson still owns syntax validation.
func boundedJSONDepth(text string) bool {
	depth := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '"':
			i++
			for i < len(text) && text[i] != '"' {
				if text[i] == '\\' {
					i++
				}
				i++
			}
		case '/':
			if i+1 < len(text) && text[i+1] == '/' {
				i += 2
				for i < len(text) && text[i] != '\n' {
					i++
				}
			} else if i+1 < len(text) && text[i+1] == '*' {
				i += 2
				for i+1 < len(text) && (text[i] != '*' || text[i+1] != '/') {
					i++
				}
				i++
			}
		case '[', '{':
			depth++
			if depth > 32 {
				return false
			}
		case ']', '}':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}
