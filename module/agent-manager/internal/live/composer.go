package live

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const maxSuggestions = 50

// suggest lists what the word at the caret can become: what the CLI of the session offers or, until it
// said so, what the files of the agent have.
func (r *Runtime) suggest(_ context.Context, request agents.ComposerSuggestRequest) (agents.ComposerSuggestResult, error) {
	answer := agents.ComposerSuggestResult{Analysis: agents.AnalyzeComposer(request.Text, request.Cursor), Source: "none", Items: []agents.ComposerSuggestion{}}
	if !answer.Analysis.Active || *answer.Analysis.TriggerKind == "file" {
		return answer, nil
	}
	agent := request.Agent
	var items []agents.ComposerItem
	if request.Session != "" {
		r.mu.Lock()
		s, err := r.session(request.Session)
		if err == nil {
			items = s.items
			if agent != "" && agent != s.agent.Key {
				err = invalid("agents.unknownAgent", "The session belongs to another agent.")
			}
			agent = s.agent.Key
		}
		r.mu.Unlock()
		if err != nil {
			return answer, err
		}
	}
	switch {
	case items != nil:
		answer.Source = "session"
	case agent != "":
		answer.Source = "library"
		var err error
		if items, err = r.Items(agent); err != nil {
			return answer, err
		}
	}
	commands, prefix := *answer.Analysis.TriggerKind == "command", "$"
	if commands {
		prefix = "/"
	}
	type found struct {
		agents.ComposerSuggestion
		rank int
	}
	var matches []found
	for _, item := range items {
		if (item.Kind == "command") != commands {
			continue
		}
		if rank, spans, ok := match(item.Name, answer.Analysis.Query); ok {
			matches = append(matches, found{agents.ComposerSuggestion{ComposerItem: item, MatchSpans: spans, InsertText: prefix + item.Name + " "}, rank})
		}
	}
	slices.SortFunc(matches, func(a, b found) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			strings.Compare(a.Name, b.Name), -strings.Compare(a.Kind, b.Kind), strings.Compare(a.ID, b.ID))
	})
	limit := cmp.Or(request.Limit, maxSuggestions)
	for _, each := range matches[:min(len(matches), max(limit, 1), maxSuggestions)] {
		answer.Items = append(answer.Items, each.ComposerSuggestion)
	}
	return answer, nil
}

// match says how well a name fits what was typed, best first: it starts with that, has it, or has its
// letters in that order. The spans are the bytes of the name that fit.
func match(name, query string) (rank int, spans [][2]int, ok bool) {
	spans = [][2]int{}
	var letters []rune
	var at []int
	for i, letter := range name {
		letters, at = append(letters, unicode.ToLower(letter)), append(at, i)
	}
	at = append(at, len(name))
	wanted := []rune(strings.Map(unicode.ToLower, query))
	if len(wanted) == 0 {
		return 0, spans, true
	}
	for start := range len(letters) - len(wanted) + 1 {
		if slices.Equal(letters[start:start+len(wanted)], wanted) {
			return min(start, 1), append(spans, [2]int{at[start], at[start+len(wanted)]}), true
		}
	}
	from := 0
	for _, letter := range wanted {
		next := slices.Index(letters[from:], letter)
		if next < 0 {
			return 0, nil, false
		}
		next += from
		if last := len(spans) - 1; last >= 0 && spans[last][1] == at[next] {
			spans[last][1] = at[next+1]
		} else {
			spans = append(spans, [2]int{at[next], at[next+1]})
		}
		from = next + 1
	}
	return 2, spans, true
}
