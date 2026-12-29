package aiwindow

import (
	"fmt"
	"maps"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The subagents, commands and rules of the synthetic data. Alpha keeps subagents (with a model and
// tools) and commands (with an argument hint) but no rules; Beta keeps subagents with a model alone,
// commands without fields, and rules with paths.

// addTestDocuments puts the documents of the synthetic data into view: the library's, each agent's
// directories with what they hold, and the states and details Core reads for them.
func addTestDocuments(view *agents.LibraryView) {
	view.Library.Subagents = []agents.LibraryDocument{
		{Name: "code-reviewer", Description: "Reviews a change for bugs, missing tests and unclear names",
			Body:   "You review one change at a time. Read the diff, then the files it touches.\nReport each finding with its file and line.",
			Fields: agents.DocumentFields{Model: "sonnet", Tools: []string{"Read", "Grep", "Glob"}}},
		{Name: "release-writer", Description: "Writes the release notes from the merged pull requests",
			Body: "List the user-visible changes since the last tag, grouped by area.", Fields: agents.DocumentFields{Effort: "high"}},
	}
	view.Library.Commands = []agents.LibraryDocument{
		{Name: "review-pr", Description: "Reviews the open pull request", Body: "Review pull request $ARGUMENTS and list what to fix before it merges.",
			Fields: agents.DocumentFields{ArgumentHint: "<number>"}},
	}
	view.Library.Rules = []agents.LibraryDocument{
		{Name: "go-style", Body: "Format Go with gofmt and keep each function to one job.", Fields: agents.DocumentFields{Paths: []string{"**/*.go"}}},
		{Name: "commit-messages", Body: "Write each commit message in the imperative mood, under 72 characters."},
	}
	view.States.Subagents = map[string]map[string]string{
		"code-reviewer":  {alphaKey: agents.ItemOn, betaKey: agents.ItemUnsupported},
		"release-writer": {alphaKey: agents.ItemOff, betaKey: agents.ItemConflict},
	}
	view.States.Commands = map[string]map[string]string{
		"review-pr": {alphaKey: agents.ItemOn, betaKey: agents.ItemOff},
	}
	view.States.Rules = map[string]map[string]string{
		"go-style":        {betaKey: agents.ItemOn},
		"commit-messages": {betaKey: agents.ItemOff},
	}
	view.StateDetails.Subagents = map[string]map[string]agents.ItemDetail{
		"code-reviewer":  {betaKey: {Reason: "agentLibrary.fieldUnsupported", UnsupportedFields: []string{agents.FieldTools}}},
		"release-writer": {alphaKey: {UnsupportedFields: []string{agents.FieldEffort}}, betaKey: {UnsupportedFields: []string{agents.FieldEffort}}},
	}
	view.StateDetails.Commands = map[string]map[string]agents.ItemDetail{
		"review-pr": {betaKey: {UnsupportedFields: []string{agents.FieldArgumentHint}}},
	}
	for i := range view.Agents {
		agent := &view.Agents[i]
		switch agent.Agent {
		case alphaKey:
			agent.Subagents = &agents.AgentDocuments{Path: testHome + "/.alpha/agents", Fields: []string{agents.FieldModel, agents.FieldTools}, Items: []agents.AgentDocument{
				{Name: "code-reviewer", Origin: agents.OriginUser, File: "code-reviewer.md", Description: "Reviews a change for bugs, missing tests and unclear names", InLibrary: true},
				{Name: "db-migrator", Origin: agents.OriginUser, File: "db-migrator.md", Description: "Writes and checks database migrations"},
				{Name: "explorer", Origin: agents.OriginAgent, Provider: "Alpha Agent", Description: "Searches the codebase and answers questions about it"},
			}}
			agent.Commands = &agents.AgentDocuments{Path: testHome + "/.alpha/commands", Fields: []string{agents.FieldArgumentHint}, Items: []agents.AgentDocument{
				{Name: "review-pr", Origin: agents.OriginUser, File: "review-pr.md", Description: "Reviews the open pull request", InLibrary: true},
				{Name: "deploy", Origin: agents.OriginUser, File: "deploy.md", Description: "Deploys the current branch to staging"},
			}}
		case betaKey:
			agent.Subagents = &agents.AgentDocuments{Path: testHome + "/.beta/agents", Fields: []string{agents.FieldModel}, Items: []agents.AgentDocument{
				{Name: "release-writer", Origin: agents.OriginUser, File: "release-writer.toml", Description: "Drafts the release notes"},
				{Name: "db-migrator", Origin: agents.OriginUser, File: "db-migrator.toml", Description: "Writes database migrations"},
			}}
			agent.Commands = &agents.AgentDocuments{Path: testHome + "/.beta/prompts"}
			agent.Rules = &agents.AgentDocuments{Path: testHome + "/.beta/rules", Fields: []string{agents.FieldPaths}, Items: []agents.AgentDocument{
				{Name: "go-style", Origin: agents.OriginUser, File: "go-style.md", InLibrary: true},
				{Name: "security", Origin: agents.OriginUser, File: "security.md"},
			}}
		}
	}
}

// cloneDocumentStates are copies of the documents' states, which a later change of the fake writes
// in place.
func cloneDocumentStates(states map[string]map[string]string) map[string]map[string]string {
	if states == nil {
		return nil
	}
	out := make(map[string]map[string]string, len(states))
	for name, byAgent := range states {
		out[name] = maps.Clone(byAgent)
	}
	return out
}

// foundDocumentsOf groups the documents of category agents hold outside the library as Core's found
// does: by name, the copies whose descriptions differ as distinct versions. A group whose name the
// library holds is not importable; one only the CLIs installed neither; any other imports from the
// first agent whose own file holds it.
func foundDocumentsOf(view agents.LibraryView, category string) []agents.FoundDocument {
	var groups []agents.FoundDocument
	at := map[string]int{}
	versions := map[string][]string{}
	for _, agent := range view.Agents {
		documents := agent.Documents(category)
		if documents == nil {
			continue
		}
		for index, document := range documents.Items {
			if document.InLibrary {
				continue
			}
			i, ok := at[document.Name]
			if !ok {
				i = len(groups)
				at[document.Name] = i
				_, inLibrary := (&libraryModel{view: view}).libraryDocument(category, document.Name)
				groups = append(groups, agents.FoundDocument{Name: document.Name, InLibrary: inLibrary})
			}
			variant := slices.Index(versions[document.Name], document.Description)
			if variant < 0 {
				variant = len(versions[document.Name])
				versions[document.Name] = append(versions[document.Name], document.Description)
			}
			group := &groups[i]
			group.Copies = append(group.Copies, agents.FoundDocumentCopy{Agent: agent.Agent, Index: index, Variant: variant})
			group.Variants = len(versions[document.Name])
			if document.Origin == agents.OriginUser && group.ImportFrom == "" {
				group.ImportFrom = agent.Agent
			}
		}
	}
	for i := range groups {
		group := &groups[i]
		switch {
		case group.InLibrary:
			group.Reason, group.ImportFrom = "agentLibrary.itemExists", ""
		case group.ImportFrom == "":
			group.Reason = "agentLibrary.notInAgent"
		default:
			group.Importable = true
		}
	}
	return groups
}

// applyDocument makes a change of a document in the agent's directory as Core does: a put is
// refused into an agent without the directory, and a document that lists tools or paths into one
// that does not keep them; a put writes the library's document, and a remove deletes the agent's
// own files of the name. The caller holds the lock.
func (f *fakeSource) applyDocument(agent string, change agents.LibraryChange) error {
	held := libraryAgentOf(&f.library, agent)
	if held == nil {
		return refusal("agentLibrary.unknownAgent")
	}
	documents := held.Documents(change.Category)
	if documents == nil {
		return refusal("agentLibrary.noTarget")
	}
	states := f.library.States.Documents(change.Category)[change.Name]
	switch change.Op {
	case "put":
		document, ok := (&libraryModel{view: f.library}).libraryDocument(change.Category, change.Name)
		if !ok {
			return refusal("agentLibrary.unknownItem")
		}
		if len(document.Fields.Tools) > 0 && !slices.Contains(documents.Fields, agents.FieldTools) ||
			len(document.Fields.Paths) > 0 && !slices.Contains(documents.Fields, agents.FieldPaths) {
			return refusal("agentLibrary.fieldUnsupported")
		}
		items := slices.DeleteFunc(slices.Clone(documents.Items), func(item agents.AgentDocument) bool {
			return item.Name == change.Name && item.Origin == agents.OriginUser
		})
		documents.Items = append(items, agents.AgentDocument{Name: change.Name, Origin: agents.OriginUser, File: change.Name + ".md", Description: document.Description, InLibrary: true})
		if states != nil {
			states[agent] = agents.ItemOn
		}
	case "remove":
		before := len(documents.Items)
		documents.Items = slices.DeleteFunc(slices.Clone(documents.Items), func(item agents.AgentDocument) bool {
			return item.Name == change.Name && item.Origin == agents.OriginUser
		})
		if len(documents.Items) == before {
			return refusal("agentLibrary.notInAgent")
		}
		if states != nil {
			states[agent] = agents.ItemOff
		}
	}
	return nil
}

// importDocument copies the agent's own document of category into the library as Core does: it
// refuses a stale revision, a name the library holds and a document no file of the agent's own
// holds, and answers the library's next revision. The caller holds the lock.
func (f *fakeSource) importDocument(agent, category, name, revision string) (agents.ItemImported, error) {
	if revision != f.library.Revision {
		return agents.ItemImported{}, refusal("agentLibrary.revisionChanged")
	}
	if _, ok := (&libraryModel{view: f.library}).libraryDocument(category, name); ok {
		return agents.ItemImported{}, refusal("agentLibrary.itemExists")
	}
	held := libraryAgentOf(&f.library, agent)
	if held == nil || held.Documents(category) == nil {
		return agents.ItemImported{}, refusal("agentLibrary.notInAgent")
	}
	documents := held.Documents(category)
	at := slices.IndexFunc(documents.Items, func(item agents.AgentDocument) bool { return item.Name == name && item.Origin == agents.OriginUser })
	if at < 0 {
		return agents.ItemImported{}, refusal("agentLibrary.notInAgent")
	}
	copied := documents.Items[at]
	f.library.Library.SetDocuments(category, append(slices.Clone(f.library.Library.Documents(category)),
		agents.LibraryDocument{Name: name, Description: copied.Description, Body: "As " + held.DisplayName + " keeps it."}))
	documents.Items = slices.Clone(documents.Items)
	documents.Items[at].InLibrary = true
	states := map[string]string{}
	for _, other := range f.library.Agents {
		if other.Documents(category) != nil {
			states[other.Agent] = agents.ItemOff
		}
	}
	states[agent] = agents.ItemOn
	all := f.library.States.Documents(category)
	if all == nil {
		all = map[string]map[string]string{}
	}
	all[name] = states
	switch category {
	case agents.CategorySubagents:
		f.library.States.Subagents = all
	case agents.CategoryCommands:
		f.library.States.Commands = all
	case agents.CategoryRules:
		f.library.States.Rules = all
	}
	f.itemImports++
	f.library.Revision = fmt.Sprintf("rev-import-%d", f.itemImports)
	return agents.ItemImported{Changed: true, Revision: f.library.Revision}, nil
}
