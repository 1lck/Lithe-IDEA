package catalog

import (
	"regexp"
	"slices"
	"strings"
)

// Antigravity's `agy models` lists a model once per thinking level
// ("gemini-4-neon-high", "Gemini 4 Neon (High)"), where a running chat's
// picker wants each model once and the level on the chip beside it: agy
// takes /model <id> and /effort <level> mid-chat (X: @liukaybee).

var (
	reAgyLabelLevel = regexp.MustCompile(`^(.*\S)\s*\(([A-Za-z]+)\)$`)
	reAgyIDLevel    = regexp.MustCompile(`^(.+)-([a-z]+)$`)
)

// AgyEfforts are the levels agy's /effort takes, lowest first.
var AgyEfforts = []string{"low", "medium", "high", "xhigh", "max"}

var agyAllEfforts = []string{"none", "low", "medium", "high", "xhigh", "max"}

// AgySplitModel splits an agy model id or display label into its base name/id
// and thinking level ("gemini-4-neon-xhigh" → "gemini-4-neon", "xhigh";
// "Gemini 4 Neon (XHigh)" → "Gemini 4 Neon", "xhigh").
func AgySplitModel(raw string) (base, level string) {
	if g := reAgyLabelLevel.FindStringSubmatch(raw); g != nil && slices.Contains(agyAllEfforts, strings.ToLower(g[2])) {
		return strings.TrimSpace(g[1]), strings.ToLower(g[2])
	}
	if !strings.ContainsAny(raw, " \t\r\n") {
		if g := reAgyIDLevel.FindStringSubmatch(raw); g != nil && slices.Contains(agyAllEfforts, g[2]) {
			return g[1], g[2]
		}
	}
	return raw, ""
}

// agyModelLevel splits a listed model into its name and level: the label's
// "(High)", else the id's "-high"; level "" for a model with none.
func agyModelLevel(m AgentModel) (name, level string) {
	if g := reAgyLabelLevel.FindStringSubmatch(m.Label); g != nil && slices.Contains(agyAllEfforts, strings.ToLower(g[2])) {
		name, level = g[1], strings.ToLower(g[2])
	} else if m.Label != "" {
		name = m.Label
	}
	if g := reAgyIDLevel.FindStringSubmatch(m.ID); g != nil && slices.Contains(agyAllEfforts, g[2]) {
		if name == "" {
			name = g[1]
		}
		if level == "" {
			level = g[2]
		}
	}
	if name == "" {
		name = m.ID
	}
	return name, level
}

// agyBaseID is the id with its level cut off.
func agyBaseID(id string) string {
	if g := reAgyIDLevel.FindStringSubmatch(id); g != nil && slices.Contains(agyAllEfforts, g[2]) {
		return g[1]
	}
	return id
}

// AgyRunningModels is agy's list as a running chat picks from it: each
// model once, named without its level, its id the one at the level the
// chat is on where the model takes it (so a switch keeps the level), and
// the levels it takes. checked is the entry the chat's model is (the
// transcript's "Gemini 4 Neon", or "gemini-4-neon"), "" when none is;
// levels are that model's, none for a model listed without any.
func AgyRunningModels(l AgentLaunch, model, effort string) (out AgentLaunch, checked string, levels []string) {
	type group struct {
		name, base string
		ids        map[string]string // level → id
		first      string
	}
	var groups []*group
	byName := map[string]*group{}
	for _, m := range l.Models {
		name, level := agyModelLevel(m)
		key := strings.ToLower(name)
		g := byName[key]
		if g == nil {
			g = &group{name: name, base: agyBaseID(m.ID), ids: map[string]string{}, first: m.ID}
			byName[key] = g
			groups = append(groups, g)
		}
		if level != "" {
			if _, ok := g.ids[level]; !ok {
				g.ids[level] = m.ID
			}
		}
	}
	out = l
	out.Models = make([]AgentModel, 0, len(groups))
	for _, g := range groups {
		o := AgentModel{ID: g.first, Label: g.name}
		if id, ok := g.ids[effort]; ok {
			o.ID = id
		} else if id, ok := g.ids["high"]; ok && len(g.ids) > 0 {
			o.ID = id
		}
		for _, lv := range AgyEfforts {
			if _, ok := g.ids[lv]; ok {
				o.Efforts = append(o.Efforts, lv)
			}
		}
		o.HasEfforts = true
		if model != "" && checked == "" && (strings.EqualFold(model, g.name) || strings.EqualFold(model, g.base) || strings.EqualFold(model, g.first) || strings.EqualFold(agyBaseID(model), g.base)) {
			checked, levels = o.ID, o.Efforts
		}
		out.Models = append(out.Models, o)
	}
	return out, checked, levels
}

// AgyLaunchModels normalizes `agy models`' per-level entries
// ("gemini-4-neon-high", "Gemini 4 Neon (High)") for a new chat's pickers:
// one entry per model family whose ID is the base ID (`--model` + `--effort`
// conflict when given a suffixed variant ID), with the exact levels that
// family supports (empty for non-thinking models like Orchestrator), and
// CurrentModel / CurrentEffort mapped onto that family.
func AgyLaunchModels(l AgentLaunch) AgentLaunch {
	if len(l.Models) == 0 {
		if l.CurrentModel != "" {
			base, lv := AgySplitModel(l.CurrentModel)
			l.CurrentModel = base
			if l.CurrentEffort == "" && lv != "" {
				l.CurrentEffort = lv
			}
		}
		return l
	}
	type group struct {
		name, base string
		ids        map[string]string
		first      string
	}
	var groups []*group
	byKey := map[string]*group{}
	for _, m := range l.Models {
		name, level := agyModelLevel(m)
		base := agyBaseID(m.ID)
		key := strings.ToLower(name)
		g := byKey[key]
		if g == nil {
			g = &group{name: name, base: base, ids: map[string]string{}, first: m.ID}
			byKey[key] = g
			groups = append(groups, g)
		}
		if level != "" {
			if _, ok := g.ids[level]; !ok {
				g.ids[level] = m.ID
			}
		}
	}
	out := l
	out.Models = make([]AgentModel, 0, len(groups))
	curBase, curLv := AgySplitModel(l.CurrentModel)
	if out.CurrentEffort == "" && curLv != "" {
		out.CurrentEffort = curLv
	}
	for _, g := range groups {
		id := g.first
		if len(g.ids) > 0 {
			id = g.base
		}
		o := AgentModel{ID: id, Label: g.name, HasEfforts: true}
		for _, lv := range agyAllEfforts {
			if _, ok := g.ids[lv]; ok {
				o.Efforts = append(o.Efforts, lv)
			}
		}
		if len(o.Efforts) > 0 {
			if slices.Contains(o.Efforts, "medium") {
				o.DefaultEffort = "medium"
			} else {
				o.DefaultEffort = o.Efforts[0]
			}
		}
		if l.CurrentModel != "" && (strings.EqualFold(l.CurrentModel, g.first) ||
			strings.EqualFold(l.CurrentModel, g.base) ||
			strings.EqualFold(l.CurrentModel, g.name) ||
			strings.EqualFold(curBase, g.base) ||
			strings.EqualFold(curBase, g.name)) {
			out.CurrentModel = id
		}
		out.Models = append(out.Models, o)
	}
	return out
}
