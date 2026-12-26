package aiwindow

import "slices"

// maxArrangedAgents bounds the order and the hidden set the layout file keeps. Agents come from
// plugins, and a plugin that is turned off leaves its agents in the file until it is turned on
// again, so the file must not grow with every plugin that was ever installed.
const maxArrangedAgents = 256

// arrangement is how the user arranged the agents of the Agents page: the order they put them in
// and the ones they put away. It is the window's own presentation state (layoutFile), not the
// agents' configuration: hiding an agent changes nothing in its files, and moving it changes no
// request.
//
// Keys of agents the catalog does not list are kept: an agent whose plugin is off is where it was,
// hidden if it was hidden, when the plugin comes back.
type arrangement struct {
	// order is the agents' keys in the order the user left them; an agent it does not name comes after
	// those it does, in the catalog's order.
	order []string
	// hidden holds the keys of the agents the user put away.
	hidden map[string]bool
}

// arrangementOf is the arrangement a layout file holds: its lists with the empty and repeated
// keys dropped and kept within maxArrangedAgents.
func arrangementOf(order, hidden []string) arrangement {
	a := arrangement{}
	seen := map[string]bool{}
	for _, key := range order {
		if key != "" && !seen[key] && len(a.order) < maxArrangedAgents {
			seen[key] = true
			a.order = append(a.order, key)
		}
	}
	for _, key := range hidden {
		if key != "" && len(a.hidden) < maxArrangedAgents {
			if a.hidden == nil {
				a.hidden = map[string]bool{}
			}
			a.hidden[key] = true
		}
	}
	return a
}

// kept is what the layout file writes: the order as it is, and the hidden keys sorted, so the
// file is the same for the same arrangement. Both are nil for an arrangement nobody touched.
func (a arrangement) kept() (order, hidden []string) {
	if len(a.order) > 0 {
		order = slices.Clone(a.order)
	}
	for key := range a.hidden {
		hidden = append(hidden, key)
	}
	slices.Sort(hidden)
	return order, hidden
}

// arranged is list in the user's order: the agents the order names first, as it names them, then
// the others in the catalog's order. list itself is left as it is.
func (a arrangement) arranged(list []Agent) []Agent {
	rank := func(key string) int {
		if i := slices.Index(a.order, key); i >= 0 {
			return i
		}
		return len(a.order)
	}
	sorted := slices.Clone(list)
	slices.SortStableFunc(sorted, func(x, y Agent) int { return rank(x.Key) - rank(y.Key) })
	return sorted
}

// partition splits the arranged list into the agents the page shows and the ones the user put away,
// each in the arranged order.
func (a arrangement) partition(list []Agent) (shown, hidden []Agent) {
	for _, agent := range a.arranged(list) {
		if a.hidden[agent.Key] {
			hidden = append(hidden, agent)
		} else {
			shown = append(shown, agent)
		}
	}
	return shown, hidden
}

// canMove says the agent of key has a shown agent to change places with, by places up (-1) or
// down (+1) among the shown ones.
func (a arrangement) canMove(list []Agent, key string, by int) bool {
	shown, _ := a.partition(list)
	at := slices.IndexFunc(shown, func(agent Agent) bool { return agent.Key == key })
	return at >= 0 && at+by >= 0 && at+by < len(shown)
}

// move changes places between the agent of key and the shown agent by places away, and says
// whether it did. Agents put away keep their places, so showing one again puts it back where it
// was.
func (a *arrangement) move(list []Agent, key string, by int) bool {
	if !a.canMove(list, key, by) {
		return false
	}
	all := a.arranged(list)
	var shownAt []int
	for i, agent := range all {
		if !a.hidden[agent.Key] {
			shownAt = append(shownAt, i)
		}
	}
	from := slices.IndexFunc(shownAt, func(i int) bool { return all[i].Key == key })
	all[shownAt[from]], all[shownAt[from+by]] = all[shownAt[from+by]], all[shownAt[from]]
	order := make([]string, 0, len(all))
	for _, agent := range all {
		order = append(order, agent.Key)
	}
	// What the catalog does not list stays after the agents it does.
	for _, key := range a.order {
		if !slices.Contains(order, key) {
			order = append(order, key)
		}
	}
	a.order = order[:min(len(order), maxArrangedAgents)]
	return true
}

// setHidden puts away, or shows again, the agents of keys, and says how many changed. An agent
// that is already as asked is not counted.
func (a *arrangement) setHidden(keys []string, hide bool) int {
	changed := 0
	for _, key := range keys {
		if a.hidden[key] == hide || key == "" {
			continue
		}
		if hide {
			if len(a.hidden) >= maxArrangedAgents {
				break
			}
			if a.hidden == nil {
				a.hidden = map[string]bool{}
			}
			a.hidden[key] = true
		} else {
			delete(a.hidden, key)
		}
		changed++
	}
	return changed
}
