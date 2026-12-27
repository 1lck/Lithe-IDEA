package library

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	// maxItems is how many servers, hooks, documents of a category or variables there may be.
	maxItems       = 256
	maxSkills      = 512
	maxName        = 128
	maxText        = 4096
	maxDescription = 1024
	maxNote        = 1024
	maxValue       = 32 << 10
	maxSmallList   = 64
	maxTools       = 256
	maxTimeout     = 86_400
	maxSets        = 64
	maxSetText     = 256 << 10
	maxExtra       = 64 << 10
)

func hasControl(text string) bool { return strings.ContainsFunc(text, unicode.IsControl) }

func validName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= maxName && strings.TrimSpace(name) == name && !hasControl(name)
}

func validOptionalName(name string) bool { return name == "" || validName(name) }

// fits says whether text has at most limit characters.
func fits(text string, limit int) bool {
	return utf8.RuneCountInString(text) <= limit && !strings.Contains(text, "\x00")
}

// fitsBytes says whether text has at most limit bytes.
func fitsBytes(text string, limit int) bool {
	return len(text) <= limit && !strings.Contains(text, "\x00")
}

func blank(text string) bool { return strings.TrimSpace(text) == "" }

// only says whether text is ASCII letters, digits and characters of more.
func only(text, more string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool {
		return !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || strings.ContainsRune(more, r))
	})
}

// validID says whether id is one the window chose.
func validID(id string) bool {
	return id != "" && len(id) <= 64 && only(id, "-") && strings.ToLower(id) == id
}

func validAgentKey(key string) bool { return len(key) <= 512 && strings.Contains(key, "/") }

func validSkillName(name string) bool {
	return name != "" && len(name) <= 64 && name[0] != '.' && only(name, "._-")
}

func repeats[T comparable](items []T) bool {
	seen := map[T]bool{}
	for _, item := range items {
		if seen[item] {
			return true
		}
		seen[item] = true
	}
	return false
}

func validAgentKeys(keys []string) bool {
	return len(keys) <= maxItems && !repeats(keys) && !slices.ContainsFunc(keys, func(key string) bool { return !validAgentKey(key) })
}

func invalidLibrary(field string) error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidLibrary", fmt.Sprintf("The library is invalid at %s.", field))
}

// check refuses a library that breaks a rule, naming the field and never a value.
func check(library *agents.Library) error {
	if field := brokenField(library); field != "" {
		return invalidLibrary(field)
	}
	return nil
}

func brokenField(library *agents.Library) string {
	// each finds the first broken item of a list whose items have distinct keys.
	each := func(list string, count int, key func(int) string, broken func(int) string) string {
		seen := map[string]bool{}
		for i := range count {
			field := broken(i)
			if seen[key(i)] {
				field = "name"
			}
			if field != "" {
				return fmt.Sprintf("%s[%d].%s", list, i, field)
			}
			seen[key(i)] = true
		}
		if count > maxItems {
			return list
		}
		return ""
	}
	servers, hooks, instructions, variables := library.MCPServers, library.Hooks, library.Instructions, library.Environment
	if field := each("mcpServers", len(servers), func(i int) string { return servers[i].Name }, func(i int) string { return brokenServer(&servers[i]) }); field != "" {
		return field
	}
	if field := each("hooks", len(hooks), func(i int) string { return hooks[i].ID }, func(i int) string { return brokenHook(&hooks[i]) }); field != "" {
		return field
	}
	if len(instructions.Sets) > maxSets {
		return "instructions.sets"
	}
	if field := each("instructions.sets", len(instructions.Sets), func(i int) string { return instructions.Sets[i].ID }, func(i int) string {
		switch set := instructions.Sets[i]; {
		case !validID(set.ID):
			return "id"
		case !validName(set.Name):
			return "name"
		case !fitsBytes(set.Text, maxSetText):
			return "text"
		case !validAgentKeys(set.Agents):
			return "agents"
		}
		return ""
	}); field != "" {
		return field
	}
	if len(instructions.Agents) > maxItems {
		return "instructions.agents"
	}
	for key, agent := range instructions.Agents {
		if !validAgentKey(key) || !fitsBytes(agent.Extra, maxExtra) {
			return "instructions.agents"
		}
	}
	for _, category := range agents.DocumentCategories {
		documents := library.Documents(category)
		if field := each(category, len(documents), func(i int) string { return documents[i].Name }, func(i int) string {
			if !validDocumentName(documents[i].Name) {
				return "name"
			}
			return brokenDocument(&documents[i], category)
		}); field != "" {
			return field
		}
	}
	return each("environment", len(variables), func(i int) string { return variables[i].Name }, func(i int) string {
		switch variable := variables[i]; {
		case !validVariable(variable.Name):
			return "name"
		case variable.Value != nil && !fitsBytes(*variable.Value, maxValue):
			return "value"
		case !fits(variable.Note, maxNote):
			return "note"
		}
		return ""
	})
}
