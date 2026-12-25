package catalog

import (
	"regexp"
	"slices"
	"strings"

	"alma-herdr/core"
)

// The aliases Claude Code's /model takes, and the levels /effort takes, as
// the phone's model menu offers them (AgentModels.swift).
var (
	ClaudeModelAliases = []struct{ Alias, Name string }{{"fable", "Fable"}, {"opus", "Opus"}, {"sonnet", "Sonnet"}, {"haiku", "Haiku"}}
	ClaudeEfforts      = []string{"low", "medium", "high", "xhigh", "max", "auto"}
)

// ModelChoice is one entry of a Claude Code session's model menu.
type ModelChoice struct {
	// Argument is what follows /model: an alias or a model ID; "" for one
	// that can't be sent (a name with a space in it).
	Argument string
	Name     string
	Checked  bool
}

var (
	reClaudeVersionID   = regexp.MustCompile(`claude-([a-z]+)-(\d+)(?:-(\d{1,2})(?:\D|$))?`)
	reClaudeVersionName = regexp.MustCompile(`^([a-z]+) (\d+)(?:\.(\d+))?(?: \(1m.*\))?$`)
)

// claudeVersion is the Claude version a model's id or a list's name says
// ("claude-sonnet-5-6", "Sonnet 5.6" → "sonnet 5.6"), its 1M context aside;
// "" when it says none ("Sonnet", "Sonnet · glm-4.6").
func claudeVersion(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	m := reClaudeVersionID.FindStringSubmatch(s)
	if m == nil {
		m = reClaudeVersionName.FindStringSubmatch(s)
	}
	if m == nil {
		return ""
	}
	v := m[1] + " " + m[2]
	if m[3] != "" {
		v += "." + m[3]
	}
	return v
}

func claudeOneM(s string) bool {
	s = strings.ToLower(s)
	return strings.HasSuffix(s, "[1m]") || strings.Contains(s, "(1m")
}

// ListedVersion is the listed model that is model's version by the name the
// host gives it, or nil: the alias "sonnet" for claude-sonnet-5-6 where it
// is listed as "Sonnet 5.6".
func (l AgentLaunch) ListedVersion(model string) *AgentModel {
	v := claudeVersion(model)
	if v == "" {
		return nil
	}
	i := slices.IndexFunc(l.Models, func(m AgentModel) bool {
		return claudeVersion(m.Name()) == v && claudeOneM(m.ID) == claudeOneM(model)
	})
	if i < 0 {
		return nil
	}
	return &l.Models[i]
}

// RunsOther is whether the host names the model listed as m by another
// version than model's: "Sonnet 5.6" isn't what a session on Sonnet 5.5 is on.
func (m AgentModel) RunsOther(model string) bool {
	a, b := claudeVersion(m.Name()), claudeVersion(model)
	return a != "" && b != "" && a != b
}

// currentModel is the model in use: the transcript's, or before any reply
// what the session starts on.
func currentModel(s core.AgentSettings) string {
	if s.Model != "" {
		return s.Model
	}
	return s.DefaultModel
}

// modelChoices are the four aliases, each named with the model the user
// pointed it at ("Sonnet → glm-4.6"); then the other models configured;
// and the model in use when it is none of those, so one entry is checked.
func modelChoices(s core.AgentSettings) []ModelChoice {
	cur := strings.TrimSpace(currentModel(s))
	now := strings.ToLower(cur)
	same := func(m string) bool { return now != "" && strings.ToLower(m) == now }
	exactAlias := ""
	for _, m := range ClaudeModelAliases {
		if t, ok := s.Aliases[m.Alias]; ok && same(t) {
			exactAlias = m.Alias
			break
		}
	}
	exactConfigured := ""
	if exactAlias == "" {
		for _, m := range s.Configured {
			if same(m) {
				exactConfigured = m
				break
			}
		}
	}
	// A family only where the alias goes to Claude's own model.
	familyAlias := ""
	if exactAlias == "" && exactConfigured == "" && now != "" {
		for _, m := range ClaudeModelAliases {
			if strings.Contains(now, m.Alias) {
				if _, ok := s.Aliases[m.Alias]; !ok {
					familyAlias = m.Alias
				}
				break
			}
		}
	}
	var out []ModelChoice
	for _, m := range ClaudeModelAliases {
		checked := m.Alias == exactAlias || m.Alias == familyAlias
		if t, ok := s.Aliases[m.Alias]; ok {
			out = append(out, ModelChoice{Argument: m.Alias, Name: m.Name + " → " + core.ModelDisplayName(t), Checked: checked})
			continue
		}
		name := m.Name
		if checked {
			name = core.ModelDisplayName(cur)
		}
		out = append(out, ModelChoice{Argument: m.Alias, Name: name, Checked: checked})
	}
	mapped := map[string]bool{}
	for _, t := range s.Aliases {
		mapped[strings.ToLower(t)] = true
	}
	if exactAlias == "" && exactConfigured == "" && familyAlias == "" && cur != "" {
		arg := cur
		if strings.ContainsAny(cur, " \t") {
			arg = ""
		}
		out = append(out, ModelChoice{Argument: arg, Name: core.ModelDisplayName(cur), Checked: true})
	}
	seen := map[string]bool{}
	for _, m := range s.Configured {
		k := strings.ToLower(m)
		if mapped[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, ModelChoice{Argument: m, Name: core.ModelDisplayName(m), Checked: m == exactConfigured})
	}
	return out
}
