package catalog

// What a running chat's model picker lists and which row is checked
// (desktop-native/internal/app/hdc_picker.go and hds_picker.go).

import (
	"slices"
	"strings"
	"unicode"

	"alma-herdr/core"
)

// Running is what a chat's pickers show: the list, the entry checked, the
// levels the model takes, and what the chat is on.
type Running struct {
	Launch AgentLaunch
	// Model and Effort are what the agent is on, "" when not known.
	Model, Effort string
	// Checked is the listed entry the model is: the alias a transcript names
	// in full, or the model itself when nothing lists it.
	Checked string
	Levels  []string
}

// RunningOn is what the pickers of a chat with agent show. model and effort
// are what it was switched to just now and its transcript doesn't say yet;
// "" for what st says.
func RunningOn(agent string, l AgentLaunch, st core.AgentSettings, model, effort string) (Running, bool) {
	spec, ok := AgentModelSwitch(agent)
	if !ok {
		return Running{}, false
	}
	r := Running{Launch: l, Model: model, Effort: effort}
	if r.Model == "" {
		r.Model = currentModel(st)
	}
	if r.Model == "" {
		r.Model = l.CurrentModel
	}
	if r.Effort == "" {
		r.Effort = strings.ToLower(strings.TrimSpace(st.Effort))
	}
	if r.Effort == "" {
		r.Effort = l.StartEffort(r.Model, "")
	}
	switch agent {
	case "agy":
		// agy lists a model once per level; the chip names it once, its level
		// on the effort chip.
		r.Launch, r.Checked, r.Levels = AgyRunningModels(l, r.Model, r.Effort)
		if r.Checked != "" {
			r.Model = r.Checked
		} else if r.Effort != "" {
			r.Levels = spec.DefaultEfforts // a model agy doesn't list (yet)
		}
	case "claude":
		r.Launch = claudeRunning(l, st)
		r.Checked = checkedModel(r.Launch, st, r.Model, true)
		r.Levels = spec.DefaultEfforts // what /effort takes
	case "codex":
		r.Checked = checkedModel(l, st, r.Model, false)
		if r.Model != "" {
			r.Levels = l.Levels(r.Model, spec.DefaultEfforts) // /model needs the model a level goes with
		}
	default:
		r.Checked = checkedModel(l, st, r.Model, false)
		r.Levels = l.Levels(r.Checked, spec.DefaultEfforts)
	}
	return r, true
}

func isClaudeAlias(id string) bool {
	return slices.ContainsFunc(ClaudeModelAliases, func(a struct{ Alias, Name string }) bool { return a.Alias == id })
}

// claudeRunning is Claude Code's list as its /model takes it: each alias
// named with the model the user pointed it at ("Sonnet → glm-4.6"), then
// the other models set up, unless the list has none of the aliases: a
// `modelPicker` that replaces them is the whole list.
func claudeRunning(l AgentLaunch, st core.AgentSettings) AgentLaunch {
	models := l.Models
	if len(models) == 0 {
		for _, m := range ClaudeModelAliases {
			models = append(models, AgentModel{ID: m.Alias, Label: m.Name})
		}
	}
	out := make([]AgentModel, 0, len(models)+len(st.Configured))
	seen := map[string]bool{}
	for _, t := range st.Aliases {
		seen[strings.ToLower(t)] = true
	}
	builtIn := false
	for _, m := range models {
		builtIn = builtIn || isClaudeAlias(m.ID)
		if t, ok := st.Aliases[m.ID]; ok && !strings.Contains(m.Label, " · ") {
			m.Label = m.Name() + " → " + core.ModelDisplayName(t)
		}
		seen[strings.ToLower(m.ID)] = true
		out = append(out, m)
	}
	for _, id := range st.Configured {
		if !builtIn || seen[strings.ToLower(id)] || strings.ContainsAny(id, " \t") {
			continue
		}
		seen[strings.ToLower(id)] = true
		o := AgentModel{ID: id}
		if n := core.ModelDisplayName(id); n != id {
			if l.ListedVersion(id) != nil {
				continue // the alias listed by this version
			}
			o.Label = n
		}
		out = append(out, o)
	}
	l.Models = out
	return l
}

// checkedModel is the entry of l a running model is: the one listed by its
// id, else (Claude Code) the alias it is or is of; else the model itself.
func checkedModel(l AgentLaunch, st core.AgentSettings, cur string, claude bool) string {
	if cur == "" {
		return ""
	}
	if m := l.Listed(cur); m != nil {
		return m.ID
	}
	// pi and omp list "provider/model", and a transcript may name the model
	// alone: the one entry it ends, or the one of the agent's own provider.
	suffix := "/" + strings.ToLower(cur)
	var matches []string
	for _, m := range l.Models {
		if strings.HasSuffix(strings.ToLower(m.ID), suffix) {
			matches = append(matches, m.ID)
		}
	}
	if len(matches) == 1 {
		return matches[0]
	}
	if len(matches) > 1 {
		if prov, _, ok := strings.Cut(strings.ToLower(l.CurrentModel), "/"); ok && prov != "" {
			for _, id := range matches {
				if strings.ToLower(id) == prov+suffix {
					return id
				}
			}
		}
	}
	if claude {
		aliased := slices.ContainsFunc(ClaudeModelAliases, func(a struct{ Alias, Name string }) bool { return strings.EqualFold(st.Aliases[a.Alias], cur) })
		if m := l.ListedVersion(cur); m != nil && !aliased {
			return m.ID
		}
		st.Model = cur
		for _, ch := range modelChoices(st) {
			if ch.Checked && ch.Argument != "" {
				if m := l.Listed(ch.Argument); m != nil && (aliased || !m.RunsOther(cur)) {
					return m.ID
				}
			}
		}
	}
	return cur
}

// shownModels is how many of a long list (pi's and omp's have hundreds) the
// picker shows before a search narrows it.
const shownModels = 120

// RecentModels is how many recent picks the picker keeps on top.
const RecentModels = 4

// Row is one line of the model list: a header, or a model to pick.
type Row struct {
	Header string
	ID     string
	Model  *AgentModel // nil for a model not listed
	Typed  bool        // the search itself, to use as is
}

// Rows is the model list for the search q: the recent picks (no search),
// the listed models by group, and q itself to use as typed when it names
// none of them; a model in use that isn't listed is there too, checked.
// more is how many a long list leaves out.
func (r Running) Rows(q string, recent []string) (rows []Row, more int) {
	typed := strings.TrimSpace(q)
	q = strings.ToLower(typed)
	l := &r.Launch
	if q == "" && len(l.Models) > 8 {
		var rec []Row
		for _, id := range recent {
			if m := l.Model(id); m != nil {
				rec = append(rec, Row{ID: id, Model: m})
			}
		}
		if len(rec) > 0 {
			rows = append(append(rows, Row{Header: "Recent"}), rec...)
		}
	}
	groups, last := 0, "\x00"
	for _, m := range l.Models {
		if m.Group != last {
			groups++
			last = m.Group
		}
	}
	last = "\x00"
	shown, exact := 0, false
	for i := range l.Models {
		m := &l.Models[i]
		if !modelMatch(q, m.Name(), m.ID, m.Group, m.Description) {
			continue
		}
		exact = exact || strings.EqualFold(m.ID, q)
		if shown >= shownModels && m.ID != r.Checked {
			more++
			continue
		}
		shown++
		if groups > 1 && m.Group != last {
			last = m.Group
			h := m.Group
			if h == "" {
				h = "Other"
			}
			rows = append(rows, Row{Header: h})
		}
		rows = append(rows, Row{ID: m.ID, Model: m})
	}
	switch {
	case r.Checked != "" && l.Model(r.Checked) == nil && (q == "" || modelMatch(q, r.Checked, l.ModelName(r.Checked))):
		rows = append(rows, Row{Header: "Custom"}, Row{ID: r.Checked})
	case q != "" && !exact && ValidLaunchModel(typed) && !strings.EqualFold(typed, r.Checked):
		rows = append(rows, Row{Header: "Custom"}, Row{ID: typed, Typed: true})
	}
	return rows, more
}

// Name is how the list names row.
func (r Running) Name(row Row) string {
	switch {
	case row.Model != nil:
		return row.Model.Name()
	case row.Typed:
		return "Use “" + row.ID + "”"
	}
	return r.Launch.ModelName(row.ID)
}

// PushRecent puts id first among the recent picks.
func PushRecent(recent []string, id string) []string {
	if id == "" {
		return recent
	}
	out := append([]string{id}, slices.DeleteFunc(slices.Clone(recent), func(m string) bool { return m == id })...)
	return out[:min(len(out), RecentModels)]
}

var effortNames = map[string]string{
	"off": "Off", "none": "None", "minimal": "Minimal", "low": "Low", "medium": "Medium",
	"high": "High", "xhigh": "Extra high", "max": "Max", "ultra": "Ultra", "persistent": "Persistent", "auto": "Auto",
}

// EffortName is a level as the pickers name it.
func EffortName(level string) string {
	if n, ok := effortNames[level]; ok {
		return n
	}
	return level
}

// EffortBars is how many of the meter's four bars level fills among levels.
func EffortBars(levels []string, level string) int {
	if level == "" || level == "off" || level == "none" {
		return 0
	}
	i, n := slices.Index(levels, level), len(levels)
	if i < 0 {
		return 2
	}
	if levels[0] == "off" || levels[0] == "none" {
		i, n = i-1, n-1
	}
	return min(4, max(1, (i+1)*4/n+min(1, ((i+1)*4)%n)))
}

// modelMatch finds q in a field, spaces and dashes aside: "gpt5" is in
// "gpt-5.5".
func modelMatch(q string, fields ...string) bool {
	if q == "" {
		return true
	}
	nq := modelSearchKey(q)
	for _, f := range fields {
		lf := strings.ToLower(f)
		if strings.Contains(lf, q) || nq != "" && strings.Contains(modelSearchKey(lf), nq) {
			return true
		}
	}
	return false
}

// modelSearchKey keeps only the letters and digits of s.
func modelSearchKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}
