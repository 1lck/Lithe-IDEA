package library

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	plansFile = "plans.json"
	maxPlans  = 64

	reasonOwnItem    = "agentPlans.ownItem"
	reasonSecretLike = "agentPlans.secretLike"
	reasonOverridden = "agentProviders.overridden"
)

// planSettings are the settings of the CLI a plan keeps, in the order they are compared, and the change
// that sets each.
var planSettings = []struct{ item, op string }{
	{agents.PlanItemProfile, agents.ProviderOpSetProfile},
	{agents.PlanItemProvider, agents.ProviderOpSetCurrent},
	{agents.PlanItemModel, agents.ProviderOpSetModel},
	{agents.PlanItemEffort, agents.ProviderOpSetEffort},
	{agents.PlanItemSpeed, agents.ProviderOpSetSpeed},
}

// planSetting is where a plan keeps one of the planSettings.
func planSetting(plan *agents.AgentPlan, item string) *string {
	switch item {
	case agents.PlanItemProfile:
		return &plan.Profile
	case agents.PlanItemProvider:
		return &plan.Provider
	case agents.PlanItemModel:
		return &plan.Model
	case agents.PlanItemEffort:
		return &plan.Effort
	}
	return &plan.Speed
}

type plansContent struct {
	Version int           `json:"version"`
	Plans   []agents.Plan `json:"plans"`
}

func validPlan(plan *agents.Plan) bool {
	if !validID(plan.ID) || !validName(plan.Name) {
		return false
	}
	for key, agent := range plan.Agents {
		if !validAgentKey(key) || agent.HiddenModels != nil && !validModelIDs(*agent.HiddenModels, maxChosen) {
			return false
		}
		for _, setting := range planSettings {
			if !validOptionalName(*planSetting(&agent, setting.item)) {
				return false
			}
		}
	}
	for _, set := range plan.InstructionSets {
		if !validAgentKeys(set.Agents) {
			return false
		}
	}
	return true
}

func (at *place) loadPlans() (agents.Plans, error) {
	data, err := readFile(at.path(plansFile), maxLibraryFile)
	if err != nil {
		return agents.Plans{}, readRefused(err)
	}
	if data == nil {
		return agents.Plans{Revision: emptyRevision, Plans: []agents.Plan{}}, nil
	}
	held := plansContent{Version: -1}
	if json.Unmarshal(data, &held) != nil || held.Version != 0 ||
		!distinct(held.Plans, maxPlans, func(plan *agents.Plan) string { return plan.ID }, validPlan) ||
		!distinct(held.Plans, maxPlans, func(plan *agents.Plan) string { return plan.Name }, validPlan) {
		return agents.Plans{}, agents.Refuse(coreapi.CodeParseFailed, "agentPlans.invalidPlansFile", "The plans file is not one Lithe reads.")
	}
	return agents.Plans{Revision: digest(data), Plans: orEmpty(held.Plans)}, nil
}

func (at *place) storePlans(plans []agents.Plan) (agents.Plans, error) {
	data, err := encodeJSON(plansContent{Plans: orEmpty(plans)})
	switch {
	case err != nil:
		return agents.Plans{}, writeFailed()
	case len(data) > maxLibraryFile:
		return agents.Plans{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentPlans.planTooLarge", "What the agents have now is more than a plan keeps.")
	case atomicfile.Write(at.path(plansFile), data, 0o600) != nil:
		return agents.Plans{}, writeFailed()
	}
	return agents.Plans{Revision: digest(data), Plans: orEmpty(plans)}, nil
}

func planByID(plans []agents.Plan, id string) (*agents.Plan, error) {
	if plan := first(plans, func(plan *agents.Plan) bool { return plan.ID == id }); plan != nil {
		return plan, nil
	}
	return nil, agents.Refuse(coreapi.CodeEntryNotFound, "agentPlans.unknownPlan", "No plan has this ID.")
}

func (l *Library) listPlans(at *place, _ struct{}) (agents.Plans, error) { return at.loadPlans() }

type planRequest struct {
	Revision string `json:"revision"`
	Plan     string `json:"plan"`
	Name     string `json:"name"`
	Token    string `json:"token"`
}

// changePlans changes the plans as they were at revision.
func (l *Library) changePlans(at *place, revision string, change func([]agents.Plan) ([]agents.Plan, error)) (agents.Plans, error) {
	l.writing.Lock()
	defer l.writing.Unlock()
	held, err := at.loadPlans()
	if err != nil {
		return agents.Plans{}, err
	}
	if held.Revision != revision {
		return agents.Plans{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentPlans.revisionChanged", "The plans changed since they were read.")
	}
	next, err := change(held.Plans)
	if err != nil {
		return agents.Plans{}, err
	}
	return at.storePlans(next)
}

// secretLike says whether the rules that keep secrets out of the logs would change text.
func (l *Library) secretLike(text string) bool {
	var result struct {
		Redacted string `json:"redacted"`
	}
	err := l.next.Execute(context.Background(), "diagnostics.redactText", map[string]string{"text": text}, &result)
	return err != nil || result.Redacted != text
}

func (l *Library) checkPlanName(name string) error {
	if !validName(name) {
		return agents.Refuse(coreapi.CodeInvalidRequest, "agentPlans.invalidName", "A plan name is 1–128 characters without leading or trailing spaces or control characters.")
	}
	if l.secretLike(name) {
		return agents.Refuse(coreapi.CodeInvalidRequest, "agentPlans.secretLikeName", "A plan name must not look like a key or a token.")
	}
	return nil
}

func freePlanName(plans []agents.Plan, name, except string) error {
	if slices.ContainsFunc(plans, func(plan agents.Plan) bool { return plan.Name == name && plan.ID != except }) {
		return agents.Refuse(coreapi.CodeEntryExists, "agentPlans.nameExists", "Another plan has this name.")
	}
	return nil
}

func (l *Library) renamePlan(at *place, asked planRequest) (agents.Plans, error) {
	if err := l.checkPlanName(asked.Name); err != nil {
		return agents.Plans{}, err
	}
	return l.changePlans(at, asked.Revision, func(plans []agents.Plan) ([]agents.Plan, error) {
		plan, err := planByID(plans, asked.Plan)
		if err == nil {
			err = freePlanName(plans, asked.Name, asked.Plan)
		}
		if err == nil {
			plan.Name = asked.Name
		}
		return plans, err
	})
}

func (l *Library) deletePlan(at *place, asked planRequest) (agents.Plans, error) {
	return l.changePlans(at, asked.Revision, func(plans []agents.Plan) ([]agents.Plan, error) {
		_, err := planByID(plans, asked.Plan)
		return slices.DeleteFunc(plans, func(plan agents.Plan) bool { return plan.ID == asked.Plan }), err
	})
}

// observed is what an agent has now of what plans keep.
type observed struct {
	*view
	agent *adapter.Agent
	// skipped is why a plan leaves the agent out, unread why it could not be read. Then the rest is not there.
	skipped, unread string
	// settings has those of the planSettings the plugin can change.
	settings map[string]observedSetting
	// provides says that the plugin reports providers, lists that it lists models.
	provides, lists bool
	hidden          []string
	// follows says whether the instructions follow the library, nil for an agent without a file for them.
	follows *bool
}

type observedSetting struct {
	value string
	// fixed is set by the environment, follows by a profile or a default.
	fixed, follows bool
}

// compared is the library and the agents a plan is compared with.
type compared struct {
	library *agents.Library
	skills  []string
	agents  map[string]*observed
}

// observe looks at the agents at once, as each waits for its plugin.
func (l *Library) observe(at *place, keys []string) (*compared, error) {
	library, _, err := at.load()
	if err != nil {
		return nil, err
	}
	now := &compared{library: library, skills: at.skillNames(), agents: map[string]*observed{}}
	held := at.loadState()
	var looking sync.WaitGroup
	for _, key := range keys {
		seen := &observed{}
		now.agents[key] = seen
		if seen.agent, err = l.agent(key); err != nil {
			seen.skipped = refusalCode(err)
			continue
		}
		looking.Go(func() {
			if err := l.look(at.target(seen.agent), library, held, seen); err != nil {
				seen.unread = refusalCode(err)
			}
		})
	}
	looking.Wait()
	return now, nil
}

func (l *Library) look(to *target, library *agents.Library, held *state, seen *observed) error {
	seen.view = l.view(to, library, held)
	entry := &seen.entry
	switch {
	case to.configuration.Edit == "":
		seen.snapshot = nil
	case entry.ReadError != "":
		seen.unread = entry.ReadError
		return nil
	}
	if entry.Skills != nil && entry.Skills.Error != "" {
		seen.unread = entry.Skills.Error
		return nil
	}
	if entry.Instructions != nil {
		seen.follows = new(library.Instructions.Agents[entry.Agent].Enabled)
	}
	declared := to.configuration.Providers
	if declared == nil {
		return nil
	}
	read, err := l.readProviders(to, to.files)
	if err != nil {
		return err
	}
	if declared.ListKeptBy == agents.ListKeptByLithe {
		saved, err := to.at.savedProviders(entry.Agent)
		if err != nil {
			return err
		}
		read.showSaved(saved)
	}
	chosen, err := to.at.agentModels(entry.Agent)
	if err != nil {
		return err
	}
	seen.provides, seen.lists, seen.hidden = true, len(read.Models) > 0, chosen.Hidden
	seen.settings = map[string]observedSetting{}
	set := func(item, op, value string, source *agents.ValueSource) {
		if declared.Edit == "" || !slices.Contains(declared.Operations, op) {
			return
		}
		setting := observedSetting{value: value}
		if source != nil {
			setting.fixed = source.Layer == agents.LayerEnvironment
			setting.follows = source.Layer == agents.LayerDefault || source.Layer == agents.LayerProfile
		}
		seen.settings[item] = setting
	}
	for _, setting := range planSettings {
		var value string
		var source *agents.ValueSource
		switch setting.item {
		case agents.PlanItemProfile:
			if read.Profile != nil {
				value, source = read.Profile.Name, read.Profile.Source
			}
		case agents.PlanItemProvider:
			if read.Provider != nil {
				value, source = read.Provider.ID, read.Provider.Source
			}
		case agents.PlanItemModel:
			if read.Model != nil {
				value, source = read.Model.ID, read.Model.Source
			}
		case agents.PlanItemEffort:
			value, source = optionID(read.Effort), sourceOf(read.Effort)
		case agents.PlanItemSpeed:
			value, source = optionID(read.Speed), sourceOf(read.Speed)
		}
		set(setting.item, setting.op, value, source)
	}
	return nil
}

// capturePlan keeps what the agents have now, as a new plan or in place of what a plan has.
func (l *Library) capturePlan(at *place, asked planRequest) (agents.PlanCaptured, error) {
	if (asked.Name == "") == (asked.Plan == "") {
		return agents.PlanCaptured{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentPlans.invalidName", "A capture names a new plan, or the plan to capture again.")
	}
	if asked.Plan == "" {
		if err := l.checkPlanName(asked.Name); err != nil {
			return agents.PlanCaptured{}, err
		}
	}
	var keys []string
	for _, agent := range l.configurable() {
		keys = append(keys, agent.Key)
	}
	now, err := l.observe(at, keys)
	if err != nil {
		return agents.PlanCaptured{}, err
	}
	next := agents.Plan{Agents: map[string]agents.AgentPlan{}, CapturedAtMs: time.Now().UnixMilli()}
	skipped := []agents.PlanItem{}
	followed := false
	for _, key := range keys {
		seen := now.agents[key]
		if seen.view == nil || seen.unread != "" {
			skipped = append(skipped, agents.PlanItem{Agent: key, Reason: seen.skipped + seen.unread})
			continue
		}
		plan, left := l.captured(seen, now)
		skipped = append(skipped, left...)
		followed = followed || plan.Instructions != nil
		if data, err := json.Marshal(plan); err == nil && string(data) != "{}" {
			next.Agents[key] = plan
		}
	}
	if len(next.Agents) == 0 {
		return agents.PlanCaptured{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentPlans.nothingToCapture", "No agent has anything a plan keeps.")
	}
	if followed {
		next.InstructionSets = map[string]agents.PlanSetSwitch{}
		for _, set := range now.library.Instructions.Sets {
			next.InstructionSets[set.ID] = agents.PlanSetSwitch{On: set.On, Agents: set.Agents}
		}
	}
	saved, err := l.changePlans(at, asked.Revision, func(plans []agents.Plan) ([]agents.Plan, error) {
		if asked.Plan != "" {
			plan, err := planByID(plans, asked.Plan)
			if err != nil {
				return nil, err
			}
			next.ID, next.Name, next.CreatedAtMs = plan.ID, plan.Name, plan.CreatedAtMs
			*plan = next
			return plans, nil
		}
		if err := freePlanName(plans, asked.Name, ""); err != nil {
			return nil, err
		}
		if len(plans) >= maxPlans {
			return nil, agents.Refuse(coreapi.CodeInvalidRequest, "agentPlans.tooManyPlans", "Lithe keeps at most 64 plans.")
		}
		var id [8]byte
		_, _ = rand.Read(id[:])
		next.ID, next.Name, next.CreatedAtMs = "plan-"+hex.EncodeToString(id[:]), asked.Name, next.CapturedAtMs
		return append(plans, next), nil
	})
	return agents.PlanCaptured{Revision: saved.Revision, Plan: next, Skipped: skipped}, err
}

// captured is what a plan keeps of an agent, and what it leaves out.
func (l *Library) captured(seen *observed, now *compared) (plan agents.AgentPlan, left []agents.PlanItem) {
	leave := func(item, key, reason string) {
		left = append(left, agents.PlanItem{Agent: seen.entry.Agent, Item: item, Key: key, Reason: reason})
	}
	keeps := func(item, value string) bool {
		if l.secretLike(value) {
			leave(item, "", reasonSecretLike)
			return false
		}
		return true
	}
	// switched keeps the state of an item of the library, unless the agent has its own of that name.
	switched := func(into *map[string]bool, item, name, state string) {
		switch {
		case state == agents.ItemConflict:
			leave(item, name, reasonOwnItem)
		case keeps(item, name):
			if *into == nil {
				*into = map[string]bool{}
			}
			(*into)[name] = state == agents.ItemOn
		}
	}
	for _, setting := range planSettings {
		switch has := seen.settings[setting.item]; {
		case has.value == "" || has.follows:
		case has.fixed:
			leave(setting.item, "", reasonOverridden)
		case keeps(setting.item, has.value):
			*planSetting(&plan, setting.item) = has.value
		}
	}
	if seen.lists {
		hidden := slices.DeleteFunc(slices.Clone(orEmpty(seen.hidden)), func(id string) bool { return !keeps(agents.PlanItemModelShown, id) })
		plan.HiddenModels = &hidden
	}
	if seen.snapshot != nil && seen.snapshot.Targets.MCPServers != "" {
		for i := range now.library.MCPServers {
			server := &now.library.MCPServers[i]
			state, _ := serverState(server, seen.view)
			switched(&plan.MCPServers, agents.PlanItemMCPServer, server.Name, state)
		}
	}
	if seen.snapshot != nil && seen.snapshot.Targets.Hooks != "" {
		for i := range now.library.Hooks {
			hook := &now.library.Hooks[i]
			if state, _ := hookState(hook, seen.view); state != agents.ItemUnsupported {
				switched(&plan.Hooks, agents.PlanItemHook, hook.ID, state)
			}
		}
	}
	if seen.skills != nil {
		for _, name := range now.skills {
			switched(&plan.Skills, agents.PlanItemSkill, name, skillState(name, seen.skills))
		}
	}
	plan.Instructions = seen.follows
	return plan, left
}

// differences are what a plan changes, what it cannot, and how many items it looked at.
type differences struct {
	changes []agents.PlanChange
	skipped []agents.PlanItem
	count   int
}

func (d *differences) skip(item, key, reason string) {
	d.skipped = append(d.skipped, agents.PlanItem{Item: item, Key: key, Reason: reason})
}

func (d *differences) compare(item, key string, from, to any) {
	d.count++
	now, _ := json.Marshal(from)
	then, _ := json.Marshal(to)
	if string(now) != string(then) {
		d.changes = append(d.changes, agents.PlanChange{Item: item, Key: key, From: now, To: then})
	}
}

func (d *differences) has(item string) bool {
	return slices.ContainsFunc(d.changes, func(change agents.PlanChange) bool { return change.Item == item })
}

// compare says what the plan changes of an agent that was read.
func (now *compared) compare(plan *agents.AgentPlan, seen *observed) *differences {
	d := &differences{}
	for _, setting := range planSettings {
		wanted := *planSetting(plan, setting.item)
		has, can := seen.settings[setting.item]
		switch {
		case wanted == "":
		case !seen.provides:
			d.skip(setting.item, "", "agentProviders.notDeclared")
		case !can:
			d.skip(setting.item, "", "agentProviders.unsupportedOperation")
		case has.fixed:
			d.skip(setting.item, "", reasonOverridden)
		case has.value == "":
			d.compare(setting.item, "", nil, wanted)
		default:
			d.compare(setting.item, "", has.value, wanted)
		}
	}
	if plan.HiddenModels != nil && !seen.provides {
		d.skip(agents.PlanItemModelShown, "", "agentProviders.notDeclared")
	} else if plan.HiddenModels != nil {
		d.count++
		for _, id := range slices.Compact(slices.Sorted(slices.Values(slices.Concat(seen.hidden, *plan.HiddenModels)))) {
			d.compare(agents.PlanItemModelShown, id, !slices.Contains(seen.hidden, id), !slices.Contains(*plan.HiddenModels, id))
		}
	}
	// switches compares items of the library. missing is why the agent has no place for them.
	switches := func(item string, wanted map[string]bool, missing string, state func(name string) (state, reason string)) {
		for _, name := range sortedKeys(wanted) {
			if state, reason := state(name); state == "" {
				d.skip(item, name, "agentLibrary.unknownItem")
			} else if missing != "" {
				d.skip(item, name, missing)
			} else if state == agents.ItemConflict {
				d.skip(item, name, reasonOwnItem)
			} else if state == agents.ItemUnsupported && item == agents.PlanItemHook {
				d.skip(item, name, reason)
			} else {
				d.compare(item, name, state == agents.ItemOn, wanted[name])
			}
		}
	}
	missing := func(target func(*snapshot) string) string {
		switch {
		case seen.snapshot == nil:
			return "agentLibrary.notEditable"
		case target(seen.snapshot) == "":
			return reasonNoTarget
		}
		return ""
	}
	noServers := missing(func(s *snapshot) string { return s.Targets.MCPServers })
	switches(agents.PlanItemMCPServer, plan.MCPServers, noServers, func(name string) (string, string) {
		server := first(now.library.MCPServers, func(server *agents.LibraryServer) bool { return server.Name == name })
		if server == nil || noServers != "" {
			return known(server != nil), ""
		}
		state, detail := serverState(server, seen.view)
		return state, detail.Reason
	})
	noHooks := missing(func(s *snapshot) string { return s.Targets.Hooks })
	switches(agents.PlanItemHook, plan.Hooks, noHooks, func(id string) (string, string) {
		hook := first(now.library.Hooks, func(hook *agents.LibraryHook) bool { return hook.ID == id })
		if hook == nil || noHooks != "" {
			return known(hook != nil), ""
		}
		state, detail := hookState(hook, seen.view)
		return state, detail.Reason
	})
	noSkills := ""
	if seen.skills == nil {
		noSkills = "agentLibrary.noSkills"
	}
	switches(agents.PlanItemSkill, plan.Skills, noSkills, func(name string) (string, string) {
		if !slices.Contains(now.skills, name) {
			return "", ""
		}
		return skillState(name, seen.skills), ""
	})
	if plan.Instructions != nil && seen.follows == nil {
		d.skip(agents.PlanItemInstructions, "", reasonNoInstructions)
	} else if plan.Instructions != nil {
		d.compare(agents.PlanItemInstructions, "", *seen.follows, *plan.Instructions)
	}
	return d
}

func known(is bool) string {
	if is {
		return agents.ItemOff
	}
	return ""
}

func (now *compared) compareSets(plan *agents.Plan) *differences {
	d := &differences{}
	for _, id := range sortedKeys(plan.InstructionSets) {
		set := first(now.library.Instructions.Sets, func(set *agents.InstructionSet) bool { return set.ID == id })
		if set == nil {
			d.skip(agents.PlanItemInstructionSet, id, "agentLibrary.unknownItem")
			continue
		}
		wanted := plan.InstructionSets[id]
		if sameSet(set.Agents, wanted.Agents) {
			wanted.Agents = set.Agents
		}
		d.compare(agents.PlanItemInstructionSet, id, agents.PlanSetSwitch{On: set.On, Agents: set.Agents}, wanted)
	}
	return d
}

// difference is what applying a plan changes.
type difference struct {
	plan   *agents.Plan
	now    *compared
	agents map[string]*differences
	sets   *differences
}

func (now *compared) difference(plan *agents.Plan) *difference {
	d := &difference{plan: plan, now: now, agents: map[string]*differences{}, sets: now.compareSets(plan)}
	for key, agent := range plan.Agents {
		if seen := now.agents[key]; seen.skipped == "" && seen.unread == "" {
			d.agents[key] = now.compare(&agent, seen)
		}
	}
	return d
}

func (d *difference) inUse() bool {
	count := 0
	for key := range d.plan.Agents {
		if d.now.agents[key].unread != "" {
			return false
		}
		if agent := d.agents[key]; agent != nil {
			if len(agent.changes) > 0 {
				return false
			}
			count += agent.count
		}
	}
	return count > 0 && len(d.sets.changes) == 0
}

// preview is the answer about the differences. Its token stands for exactly these.
func (d *difference) preview() agents.PlanPreview {
	answer := agents.PlanPreview{
		Plan: d.plan.ID, InUse: d.inUse(), Agents: []agents.PlanAgentPreview{},
		Library: agents.PlanLibraryPreview{Changes: orEmpty(d.sets.changes), Skipped: orEmpty(d.sets.skipped)},
	}
	for _, key := range sortedKeys(d.plan.Agents) {
		seen := d.now.agents[key]
		entry := agents.PlanAgentPreview{Agent: key, State: agents.PlanStateUnchanged, Reason: seen.skipped + seen.unread}
		if seen.agent != nil {
			entry.DisplayName = seen.agent.DisplayName
		}
		if differs := d.agents[key]; seen.skipped != "" {
			entry.State = agents.PlanStateSkipped
		} else if seen.unread != "" {
			entry.State = agents.PlanStateUnreadable
		} else {
			if entry.Changes, entry.Skipped = differs.changes, differs.skipped; len(differs.changes) > 0 {
				entry.State = agents.PlanStateChanges
			}
		}
		answer.Agents = append(answer.Agents, entry)
	}
	data, _ := json.Marshal([]any{d.plan.CapturedAtMs, answer})
	answer.Token = digest(data)
	return answer
}

// planNow is the plan and what applying it changes now.
func (l *Library) planNow(at *place, id string) (*difference, error) {
	held, err := at.loadPlans()
	if err != nil {
		return nil, err
	}
	plan, err := planByID(held.Plans, id)
	if err != nil {
		return nil, err
	}
	now, err := l.observe(at, sortedKeys(plan.Agents))
	if err != nil {
		return nil, err
	}
	return now.difference(plan), nil
}

func (l *Library) previewPlan(at *place, asked planRequest) (agents.PlanPreview, error) {
	d, err := l.planNow(at, asked.Plan)
	if err != nil {
		return agents.PlanPreview{}, err
	}
	return d.preview(), nil
}

// plansInUse are the plans the agents and the library are as now.
func (l *Library) plansInUse(at *place, _ struct{}) (agents.PlansInUse, error) {
	held, err := at.loadPlans()
	if err != nil {
		return agents.PlansInUse{}, err
	}
	keys := map[string]bool{}
	for _, plan := range held.Plans {
		for key := range plan.Agents {
			keys[key] = true
		}
	}
	now, err := l.observe(at, sortedKeys(keys))
	if err != nil {
		return agents.PlansInUse{}, err
	}
	answer := agents.PlansInUse{Revision: held.Revision, InUse: []string{}, Unread: []agents.PlanItem{}}
	for i := range held.Plans {
		if now.difference(&held.Plans[i]).inUse() {
			answer.InUse = append(answer.InUse, held.Plans[i].ID)
		}
	}
	for _, key := range sortedKeys(now.agents) {
		if unread := now.agents[key].unread; unread != "" {
			answer.Unread = append(answer.Unread, agents.PlanItem{Agent: key, Reason: unread})
		}
	}
	return answer, nil
}

// applyPlan makes the changes the preview of the token showed. One that fails does not stop the others.
func (l *Library) applyPlan(at *place, asked planRequest) (agents.PlanApplyResult, error) {
	d, err := l.planNow(at, asked.Plan)
	if err != nil {
		return agents.PlanApplyResult{}, err
	}
	if d.preview().Token != asked.Token {
		return agents.PlanApplyResult{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentPlans.stateChanged", "The agents or the library changed since the plan was previewed.")
	}
	answer := agents.PlanApplyResult{Plan: asked.Plan, Agents: []agents.PlanAgentResult{}, Library: []agents.PlanItemResult{}, Instructions: []agents.InstructionSync{}}
	items := map[string][]agents.PlanItemResult{}
	for _, key := range sortedKeys(d.agents) {
		plan := d.plan.Agents[key]
		items[key] = l.applyAgentPlan(at, key, &plan, d.agents[key])
	}

	// The switches of the library change together, after the agents.
	library, err := l.applySwitches(at, d)
	switched := func(item, key string) agents.PlanItemResult { return itemResult(item, key, library != nil, err) }
	for _, change := range d.sets.changes {
		answer.Library = append(answer.Library, switched(change.Item, change.Key))
	}
	answer.Library = append(answer.Library, skippedResults(d.sets)...)
	for _, key := range sortedKeys(d.plan.Agents) {
		seen, did := d.now.agents[key], agents.PlanAgentResult{Agent: key, Result: agents.PlanSkipped}
		if differs := d.agents[key]; differs != nil {
			if differs.has(agents.PlanItemInstructions) {
				items[key] = append(items[key], switched(agents.PlanItemInstructions, ""))
			}
			did.Items = append(items[key], skippedResults(differs)...)
			did.Result = agentResult(did.Items)
		} else if did.Reason = seen.skipped; seen.unread != "" {
			did.Result, did.Reason = agents.PlanFailed, seen.unread
		}
		answer.Agents = append(answer.Agents, did)
	}
	if library != nil && err == nil {
		answer.Instructions = l.syncInstructions(at, library, "")
	}
	return answer, nil
}

func itemResult(item, key string, changed bool, err error) agents.PlanItemResult {
	did := agents.PlanItemResult{Item: item, Key: key, Result: agents.PlanItemUnchanged}
	if err != nil {
		did.Result, did.Reason = agents.PlanItemFailed, refusalCode(err)
	} else if changed {
		did.Result = agents.PlanItemChanged
	}
	return did
}

func skippedResults(d *differences) []agents.PlanItemResult {
	var results []agents.PlanItemResult
	for _, skipped := range d.skipped {
		results = append(results, agents.PlanItemResult{Item: skipped.Item, Key: skipped.Key, Result: agents.PlanItemSkipped, Reason: skipped.Reason})
	}
	return results
}

func agentResult(items []agents.PlanItemResult) string {
	has := func(result string) bool {
		return slices.ContainsFunc(items, func(item agents.PlanItemResult) bool { return item.Result == result })
	}
	switch changed, failed := has(agents.PlanItemChanged), has(agents.PlanItemFailed); {
	case changed && failed:
		return agents.PlanPartial
	case changed:
		return agents.PlanApplied
	case failed:
		return agents.PlanFailed
	}
	return agents.PlanUnchanged
}

// applyAgentPlan makes the changes to the files of one agent.
func (l *Library) applyAgentPlan(at *place, key string, plan *agents.AgentPlan, d *differences) (results []agents.PlanItemResult) {
	// together makes the changes of items in one step.
	together := func(items []string, work func(*changing) error) {
		if !slices.ContainsFunc(items, d.has) {
			return
		}
		applied, err := l.changeProviders(at, key, work)
		for _, change := range d.changes {
			if !slices.Contains(items, change.Item) {
				continue
			}
			did := itemResult(change.Item, change.Key, applied.Changed, err)
			if applied.Replaced != nil && change.Item == agents.PlanItemModel {
				did.Replaced, _ = json.Marshal(applied.Replaced)
			}
			results = append(results, did)
		}
	}
	single := func(change *providerChange) func(*changing) error {
		return func(c *changing) error {
			if err := c.read(); err != nil {
				return err
			}
			if err := c.check(change); err != nil {
				return err
			}
			return c.make(nil, change)
		}
	}
	together([]string{agents.PlanItemProfile}, single(&providerChange{Op: agents.ProviderOpSetProfile, Name: plan.Profile}))
	together([]string{agents.PlanItemProvider}, single(&providerChange{Op: agents.ProviderOpSetCurrent, ID: plan.Provider}))
	together([]string{agents.PlanItemModel, agents.PlanItemEffort, agents.PlanItemSpeed}, func(c *changing) error {
		wanted := *plan
		for _, skipped := range d.skipped {
			if slices.ContainsFunc(planSettings, func(setting struct{ item, op string }) bool { return setting.item == skipped.Item }) {
				*planSetting(&wanted, skipped.Item) = ""
			}
		}
		return c.useModel(wanted.Model, wanted.Effort, wanted.Speed, wanted.Provider)
	})
	together([]string{agents.PlanItemModelShown}, func(c *changing) error { return c.hide(slices.Clone(*plan.HiddenModels)) })
	for _, change := range d.changes {
		on := string(change.To) == "true"
		does := agents.LibraryChange{Op: opRemove, Name: change.Key}
		if on {
			does.Op = opPut
		}
		switch change.Item {
		case agents.PlanItemMCPServer:
			does.Category = categoryServers
		case agents.PlanItemHook:
			does.Category, does.Name, does.ID = categoryHooks, "", change.Key
		case agents.PlanItemSkill:
			if does.Category, does.Op = categorySkills, opUnlink; on {
				does.Op = opLink
			}
		default:
			continue
		}
		did, err := l.apply(at, applyRequest{Agent: key, Change: does})
		results = append(results, itemResult(change.Item, change.Key, did.Changed, err))
	}
	return results
}

// applySwitches changes which agents follow the library and which sets are on. The library is nil when
// that changes nothing.
func (l *Library) applySwitches(at *place, d *difference) (*agents.Library, error) {
	follows := map[string]bool{}
	for key, differs := range d.agents {
		if differs.has(agents.PlanItemInstructions) {
			follows[key] = *d.plan.Agents[key].Instructions
		}
	}
	if len(follows) == 0 && len(d.sets.changes) == 0 {
		return nil, nil
	}
	l.writing.Lock()
	defer l.writing.Unlock()
	library, revision, err := at.load()
	if err != nil {
		return nil, err
	}
	for key, on := range follows {
		agent := library.Instructions.Agents[key]
		agent.Enabled = on
		library.Instructions.Agents[key] = agent
	}
	for i := range library.Instructions.Sets {
		set := &library.Instructions.Sets[i]
		if slices.ContainsFunc(d.sets.changes, func(change agents.PlanChange) bool { return change.Key == set.ID }) {
			wanted := d.plan.InstructionSets[set.ID]
			set.On, set.Agents = wanted.On, slices.Clone(wanted.Agents)
		}
	}
	if err := check(library); err != nil {
		return nil, err
	}
	next, err := at.store(library)
	if err != nil || next == revision {
		return nil, err
	}
	return library, nil
}
