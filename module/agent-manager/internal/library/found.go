package library

import (
	"cmp"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	reasonLibraryFull    = "agentLibrary.libraryFull"
	reasonServerExists   = "agentLibrary.serverExists"
	reasonNotInAgent     = "agentLibrary.notInAgent"
	reasonInvalidLibrary = "agentLibrary.invalidLibrary"
	reasonUnreadable     = "agentLibrary.unreadable"
)

// outside is an item an agent holds and the library does not.
type outside[T any] struct {
	agent string
	index int
	copy  T
}

// group puts together what has the same key, in the order of the first of each.
func group[T any, K comparable](items []T, key func(T) K) [][]T {
	var groups [][]T
	at := map[K]int{}
	for _, item := range items {
		i, ok := at[key(item)]
		if !ok {
			i = len(groups)
			at[key(item)] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], item)
	}
	return groups
}

// variants numbers the copies by which of the distinct ones each is, and says how many those are.
func variants[T any](copies []T, same func(T, T) bool) (numbers []int, count int) {
	var firsts []T
	for _, copy := range copies {
		number := slices.IndexFunc(firsts, func(first T) bool { return same(first, copy) })
		if number < 0 {
			number = len(firsts)
			firsts = append(firsts, copy)
		}
		numbers = append(numbers, number)
	}
	return numbers, len(firsts)
}

func found(library *agents.Library, views []*view) agents.LibraryFound {
	documents := func(category string) []agents.FoundDocument { return foundDocuments(library, category, views) }
	return agents.LibraryFound{
		MCPServers: foundServers(library, views), Hooks: foundHooks(library, views), Environment: foundVariables(library, views),
		Subagents: documents(agents.CategorySubagents), Commands: documents(agents.CategoryCommands), Rules: documents(agents.CategoryRules),
	}
}

// foundCopies is a group of servers or variables. held says that the library has one of the name;
// refused is why one of the group cannot be imported, "" when best can.
func foundCopies[T any](name string, copies []outside[T], same func(T, T) bool, held bool, best outside[T], refused string) agents.FoundServer {
	numbers, count := variants(copies, func(a, b outside[T]) bool { return same(a.copy, b.copy) })
	found := agents.FoundServer{Name: name, Variants: count, InLibrary: held, Importable: refused == "", Reason: refused}
	for i, copy := range copies {
		found.Copies = append(found.Copies, agents.FoundServerCopy{Agent: copy.agent, Index: copy.index, Variant: numbers[i], DiffersFromLibrary: held})
	}
	if found.Importable {
		found.ImportFrom = best.agent
	}
	return found
}

func foundServers(library *agents.Library, views []*view) []agents.FoundServer {
	var copies []outside[*agentServer]
	for _, seen := range views {
		for i := range seen.read().MCPServers {
			if copy := &seen.snapshot.MCPServers[i]; !serverInLibrary(copy, library.MCPServers, &seen.support) {
				copies = append(copies, outside[*agentServer]{seen.entry.Agent, i, copy})
			}
		}
	}
	groups := []agents.FoundServer{}
	for _, copies := range group(copies, func(found outside[*agentServer]) string { return found.copy.Name }) {
		name, refused := copies[0].copy.Name, ""
		best := slices.MinFunc(copies, func(a, b outside[*agentServer]) int { return cmp.Compare(a.copy.importRank(), b.copy.importRank()) })
		held := slices.ContainsFunc(library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == name })
		switch {
		case held:
			refused = reasonServerExists
		case len(library.MCPServers) >= maxItems:
			refused = reasonLibraryFull
		case brokenServer(best.copy.server()) != "":
			refused = reasonInvalidLibrary
		}
		found := foundCopies(name, copies, func(a, b *agentServer) bool { return sameServer(a.server(), b.server(), nil) }, held, best, refused)
		found.ValuesMissing = found.Importable && best.copy.server().ValuesMissing()
		groups = append(groups, found)
	}
	return groups
}

func foundVariables(library *agents.Library, views []*view) []agents.FoundVariable {
	var copies []outside[*agentVariable]
	for _, seen := range views {
		for i := range seen.read().Environment {
			if copy := &seen.snapshot.Environment[i]; !copy.inLibrary(library.Environment) {
				copies = append(copies, outside[*agentVariable]{seen.entry.Agent, i, copy})
			}
		}
	}
	groups := []agents.FoundVariable{}
	for _, copies := range group(copies, func(found outside[*agentVariable]) string { return found.copy.Name }) {
		name, refused := copies[0].copy.Name, ""
		best := slices.MinFunc(copies, func(a, b outside[*agentVariable]) int { return cmp.Compare(a.copy.importRank(), b.copy.importRank()) })
		held := slices.ContainsFunc(library.Environment, func(variable agents.LibraryVariable) bool { return variable.Name == name })
		switch {
		case held:
			refused = reasonItemExists
		case len(library.Environment) >= maxItems:
			refused = reasonLibraryFull
		}
		same := func(a, b *agentVariable) bool { return a.Value != nil && b.Value != nil && *a.Value == *b.Value }
		found := foundCopies(name, copies, same, held, best, refused)
		found.ValuesMissing = found.Importable && best.copy.Value == nil
		groups = append(groups, found)
	}
	return groups
}

func foundHooks(library *agents.Library, views []*view) []agents.FoundHook {
	var copies []outside[agents.HookSpec]
	for _, seen := range views {
		for i, hook := range seen.read().Hooks {
			if !hookInLibrary(&hook, library.Hooks, seen.hooks) {
				terms := hookTerms(&hook, seen.hooks)
				copies = append(copies, outside[agents.HookSpec]{seen.entry.Agent, i,
					agents.HookSpec{Event: terms.Event, Matcher: terms.Matcher, Command: hook.Command, TimeoutSeconds: hook.TimeoutSeconds}})
			}
		}
	}
	groups := []agents.FoundHook{}
	for _, copies := range group(copies, func(found outside[agents.HookSpec]) agents.HookSpec { return found.copy }) {
		hook := copies[0].copy
		found := agents.FoundHook{Event: hook.Event, Matcher: hook.Matcher, Command: hook.Command, TimeoutSeconds: hook.TimeoutSeconds, Importable: true}
		if len(library.Hooks) >= maxItems {
			found.Importable, found.Reason = false, reasonLibraryFull
		}
		for _, copy := range copies {
			found.Copies = append(found.Copies, agents.FoundCopy{Agent: copy.agent, Index: copy.index})
		}
		groups = append(groups, found)
	}
	return groups
}

// foundDocument is a document with the digest of its file, "" when the CLI installed it.
type foundDocument struct {
	*agentDocument
	digest string
}

// same says whether two copies are the same document. Of one a CLI installed only the description is
// known.
func (d foundDocument) same(other foundDocument) bool {
	if d.Origin != other.Origin {
		return false
	}
	if d.Origin == agents.OriginUser {
		return d.digest != "" && d.digest == other.digest
	}
	return d.Description == other.Description
}

func foundDocuments(library *agents.Library, category string, views []*view) []agents.FoundDocument {
	documents := library.Documents(category)
	var copies []outside[foundDocument]
	for _, seen := range views {
		in := seen.directories[category]
		if in == nil || in.digests == nil {
			continue
		}
		reported := seen.read().documents(category)
		for i := range reported {
			if copy := &reported[i]; !seen.documentInLibrary(copy, documents, in) {
				copies = append(copies, outside[foundDocument]{seen.entry.Agent, i, foundDocument{copy, in.digests[copy.File]}})
			}
		}
	}
	groups := []agents.FoundDocument{}
	for _, copies := range group(copies, func(found outside[foundDocument]) string { return found.copy.Name }) {
		name := copies[0].copy.Name
		numbers, count := variants(copies, func(a, b outside[foundDocument]) bool { return a.copy.same(b.copy) })
		found := agents.FoundDocument{Name: name, Variants: count,
			InLibrary: slices.ContainsFunc(documents, func(document agents.LibraryDocument) bool { return document.Name == name })}
		own := slices.IndexFunc(copies, func(copy outside[foundDocument]) bool { return copy.copy.Origin == agents.OriginUser })
		switch {
		case found.InLibrary:
			found.Reason = reasonItemExists
		case own < 0:
			found.Reason = reasonNotInAgent
		case !validDocumentName(name):
			found.Reason = reasonInvalidLibrary
		case len(documents) >= maxItems:
			found.Reason = reasonLibraryFull
		default:
			found.Importable, found.ImportFrom = true, copies[own].agent
		}
		for i, copy := range copies {
			found.Copies = append(found.Copies, agents.FoundDocumentCopy{Agent: copy.agent, Index: copy.index, Variant: numbers[i]})
		}
		groups = append(groups, found)
	}
	return groups
}

// read is what the plugin read, nothing when it could not.
func (v *view) read() *snapshot {
	return cmp.Or(v.snapshot, &snapshot{})
}
