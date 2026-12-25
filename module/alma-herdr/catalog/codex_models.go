package catalog

import (
	"slices"
	"strings"
	"unicode"

	"alma-herdr/core"
)

// CodexEfforts are the reasoning levels Codex's /model takes as
// --reasoning=<level>, in its picker's order.
var CodexEfforts = []string{"low", "medium", "high", "xhigh"}

// Name is the label, else the ID.
func (m AgentModel) Name() string {
	if m.Label != "" {
		return m.Label
	}
	return m.ID
}

// AgentLaunch is what GET /api/herdr/models says of starting an agent on a
// model and a thinking level: the models, the levels the agent takes, and
// the arguments that pick them ({model}, {effort} stand for the picks). A
// host that doesn't say (an older one, or an agent with no flag for it)
// leaves ModelArgs empty, and a new chat offers no pickers.
// CurrentModel and CurrentEffort are what the agent starts on with no
// flags, as its own config says ("" where it doesn't, or the host is older).
type AgentLaunch struct {
	Models                      []AgentModel
	Efforts                     []string
	ModelArgs, EffortArgs       []string
	CurrentModel, CurrentEffort string
	// DefaultPermissionMode is the host's default permission mode ("ask" | "bypass")
	// for Claude Code and Codex new chats; "" from older servers or other agents.
	DefaultPermissionMode string
	// Loading is true when a fast=1 request returned `current` immediately while
	// a cold CLI model listing (e.g. `agy models`) is still running in the background.
	Loading bool
}

// CanPick is whether the agent can be started on a model of the person's choosing.
func (l AgentLaunch) CanPick() bool { return len(l.ModelArgs) > 0 }

// Model is the listed model id, or nil.
func (l AgentLaunch) Model(id string) *AgentModel {
	for i := range l.Models {
		if l.Models[i].ID == id {
			return &l.Models[i]
		}
	}
	return nil
}

// Listed is the listed model id names, matched as the agent does (case
// aside), or nil.
func (l AgentLaunch) Listed(id string) *AgentModel {
	if m := l.Model(id); m != nil {
		return m
	}
	for i := range l.Models {
		if id != "" && strings.EqualFold(l.Models[i].ID, id) {
			return &l.Models[i]
		}
	}
	return nil
}

// ModelName is how a picker names model: the list's name for it where the
// host lists it, else its display name ("claude-opus-5-5" → "Opus 5.5").
func (l AgentLaunch) ModelName(id string) string {
	if m := l.Listed(id); m != nil {
		return m.Name()
	}
	return core.ModelDisplayName(id)
}

// StartModel is the model the agent starts on with model picked ("" =
// none): the pick, else what its config says; "" when nothing is known.
func (l AgentLaunch) StartModel(model string) string {
	if model != "" {
		return model
	}
	return l.CurrentModel
}

// StartEffort is the level the agent starts on with model and effort
// picked ("" = none): the pick, else its config's level where the model
// takes it, else the level the model starts on by itself; "" when nothing
// is known.
func (l AgentLaunch) StartEffort(model, effort string) string {
	if effort != "" {
		return effort
	}
	m := l.Listed(l.StartModel(model))
	if e := l.CurrentEffort; e != "" {
		if m == nil || !m.HasEfforts || slices.Contains(m.Efforts, e) {
			return e
		}
	}
	if m != nil {
		return m.DefaultEffort
	}
	return ""
}

// Levels is the levels model takes as a running agent switches between
// them: its own where the host lists them, else the agent's, else
// fallback (what the agent's own command takes).
func (l AgentLaunch) Levels(model string, fallback []string) []string {
	if m := l.Listed(model); m != nil && m.HasEfforts {
		return m.Efforts
	}
	if len(l.Efforts) > 0 {
		return l.Efforts
	}
	return fallback
}

// EffortsFor is the levels model takes ("" = the agent's default model):
// its own where the host lists them, else the agent's; none when the agent
// can't be started on one.
func (l AgentLaunch) EffortsFor(model string) []string {
	if len(l.EffortArgs) == 0 {
		return nil
	}
	if m := l.Listed(l.StartModel(model)); m != nil && m.HasEfforts {
		return m.Efforts
	}
	return l.Efforts
}

// ValidLaunchModel is whether id can go on the agent's command line as one
// word, and not be read as a flag.
func ValidLaunchModel(id string) bool {
	return id != "" && len(id) <= 200 && !strings.HasPrefix(id, "-") && strings.IndexFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

// Args is the arguments that start the agent on model at effort ("" = its
// default), to follow StartArgs; a level the model doesn't take is left out.
func (l AgentLaunch) Args(model, effort string) []string {
	var out []string
	fill := func(tpl []string, key, v string) {
		for _, a := range tpl {
			out = append(out, strings.ReplaceAll(a, key, v))
		}
	}
	if model != "" && len(l.ModelArgs) > 0 && ValidLaunchModel(model) {
		fill(l.ModelArgs, "{model}", model)
	}
	if effort != "" && slices.Contains(l.EffortsFor(model), effort) {
		fill(l.EffortArgs, "{effort}", effort)
	}
	return out
}

// CodexModelCommand is the /model line that switches a Codex session to
// model, at effort when one is given: codex takes "/model <slug>
// --reasoning=<level>" (0.172), and with no level sets the model's default.
func CodexModelCommand(model, effort string) string {
	cmd := "/model " + model
	if effort != "" {
		cmd += " --reasoning=" + effort
	}
	return cmd
}

// CodexModelNotices counts codex's "Model changed to …" notices on screen, its
// colours taken out.
func CodexModelNotices(screen string) int {
	return strings.Count(screen, "Model changed to")
}

// CodexModelSwitched reports, from the screen before a /model line was sent
// and after, whether codex took it: one more "Model changed to …" notice.
// An older codex that takes no argument says "Unexpected argument" instead,
// and so does anything else it refuses: false.
func CodexModelSwitched(before, after string) bool {
	return CodexModelNotices(after) > CodexModelNotices(before)
}
