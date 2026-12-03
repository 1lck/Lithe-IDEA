package aiwindow

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// catalogOf is a catalog of agents with the given keys, in that order.
func catalogOf(keys ...string) []Agent {
	list := make([]Agent, 0, len(keys))
	for _, key := range keys {
		list = append(list, Agent{Key: key, Name: strings.ToUpper(key)})
	}
	return list
}

// agentKeys are the keys of list, in order.
func agentKeys(list []Agent) []string {
	keys := make([]string, 0, len(list))
	for _, agent := range list {
		keys = append(keys, agent.Key)
	}
	return keys
}

// An arrangement nobody touched leaves the catalog as its plugins gave it, and the layout file
// nothing to write.
func TestUntouchedArrangementIsTheCatalogAndWritesNothing(t *testing.T) {
	var a arrangement
	list := catalogOf("a", "b", "c")
	if got := agentKeys(a.arranged(list)); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("arranged = %v, want the catalog's order", got)
	}
	order, hidden := a.kept()
	if order != nil || hidden != nil {
		t.Fatalf("an untouched arrangement keeps %v and %v, want nothing", order, hidden)
	}
	encoded, err := json.Marshal(windowLayout{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "agent") {
		t.Fatalf("the default layout writes %s, want no agent keys", encoded)
	}
}

// The order names agents first; one it does not name, such as an agent a plugin added since,
// follows in the catalog's order. The list handed in is not changed.
func TestArrangedPutsNamedAgentsFirstAndKeepsTheCatalogsOrderForTheRest(t *testing.T) {
	a := arrangementOf([]string{"c", "gone", "a"}, nil)
	list := catalogOf("a", "b", "c", "d")
	got := agentKeys(a.arranged(list))
	if want := []string{"c", "a", "b", "d"}; !slices.Equal(got, want) {
		t.Fatalf("arranged = %v, want %v", got, want)
	}
	if !slices.Equal(agentKeys(list), []string{"a", "b", "c", "d"}) {
		t.Fatalf("arranging changed the catalog: %v", agentKeys(list))
	}
}

// Moving changes places with the next shown agent in that direction, passing over hidden ones; at
// either end there is nothing to change places with.
func TestMoveChangesPlacesWithTheNextShownAgent(t *testing.T) {
	list := catalogOf("a", "b", "c", "d")
	var a arrangement
	if a.canMove(list, "a", -1) || !a.canMove(list, "a", +1) || a.canMove(list, "d", +1) || !a.canMove(list, "d", -1) {
		t.Fatal("the ends of the list can move the wrong way")
	}
	if a.canMove(list, "unknown", +1) || a.move(list, "unknown", +1) {
		t.Fatal("an agent the catalog does not list moved")
	}
	if !a.move(list, "c", -1) {
		t.Fatal("c could not move up")
	}
	if got := agentKeys(a.arranged(list)); !slices.Equal(got, []string{"a", "c", "b", "d"}) {
		t.Fatalf("after moving c up: %v", got)
	}
	if a.move(list, "a", -1) {
		t.Fatal("the first agent moved up")
	}

	// b is hidden: c, below it, moves up past it, to change places with a.
	a = arrangementOf(nil, nil)
	a.setHidden([]string{"b"}, true)
	if !a.move(list, "c", -1) {
		t.Fatal("c could not move up past a hidden agent")
	}
	shown, hidden := a.partition(list)
	if !slices.Equal(agentKeys(shown), []string{"c", "a", "d"}) || !slices.Equal(agentKeys(hidden), []string{"b"}) {
		t.Fatalf("shown %v, hidden %v", agentKeys(shown), agentKeys(hidden))
	}
	// Showing b again puts it back where it was kept.
	a.setHidden([]string{"b"}, false)
	if got := agentKeys(a.arranged(list)); !slices.Equal(got, []string{"c", "b", "a", "d"}) {
		t.Fatalf("after showing b: %v", got)
	}
}

// The agents of a plugin that is off are not in the catalog, and their place and their hiding
// stay in the arrangement until the plugin is on again.
func TestMovingKeepsTheKeysOfAgentsTheCatalogDoesNotList(t *testing.T) {
	a := arrangementOf([]string{"gone", "a", "b"}, []string{"away"})
	list := catalogOf("a", "b")
	if !a.move(list, "b", -1) {
		t.Fatal("b could not move up")
	}
	order, hidden := a.kept()
	if !slices.Contains(order, "gone") || !slices.Equal(hidden, []string{"away"}) {
		t.Fatalf("kept order %v, hidden %v: the keys of agents that are not listed were dropped", order, hidden)
	}
	if got := agentKeys(a.arranged(list)); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("arranged = %v", got)
	}
}

// Hiding and showing count the agents they changed, and an agent already as asked is not counted.
func TestSetHiddenCountsWhatChanged(t *testing.T) {
	var a arrangement
	if n := a.setHidden([]string{"a", "b", ""}, true); n != 2 {
		t.Fatalf("hid %d, want 2", n)
	}
	if n := a.setHidden([]string{"a", "c"}, true); n != 1 {
		t.Fatalf("hid %d of one already hidden and one new, want 1", n)
	}
	if n := a.setHidden([]string{"a", "x"}, false); n != 1 {
		t.Fatalf("showed %d, want 1: x was never hidden", n)
	}
	_, hidden := a.kept()
	if !slices.Equal(hidden, []string{"b", "c"}) {
		t.Fatalf("hidden = %v, want [b c]", hidden)
	}
}

// What the layout file holds is taken in with the repeated and the empty keys dropped, and no
// more of it than the file keeps.
func TestArrangementOfSanitizesTheFile(t *testing.T) {
	a := arrangementOf([]string{"a", "", "b", "a"}, []string{"", "x", "x"})
	if !slices.Equal(a.order, []string{"a", "b"}) || len(a.hidden) != 1 || !a.hidden["x"] {
		t.Fatalf("order %v, hidden %v", a.order, a.hidden)
	}
	var many []string
	for i := range maxArrangedAgents + 40 {
		many = append(many, "key"+strconv.Itoa(i))
	}
	a = arrangementOf(many, many)
	if len(a.order) != maxArrangedAgents || len(a.hidden) != maxArrangedAgents {
		t.Fatalf("kept %d keys in the order and %d hidden, want %d of each", len(a.order), len(a.hidden), maxArrangedAgents)
	}
}
