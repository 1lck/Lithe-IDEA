package workbench

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Preserve the spelling of the first occurrence across repositories.
type inboxChoices map[string]string

func (c *inboxChoices) add(values ...string) {
	if *c == nil {
		*c = make(inboxChoices)
	}
	for _, value := range values {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if key != "" && (*c)[key] == "" {
			(*c)[key] = value
		}
	}
}

func (c inboxChoices) sorted() []string {
	values := make([]string, 0, len(c))
	for _, value := range c {
		values = append(values, value)
	}
	slices.SortFunc(values, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	return values
}

// Keep quoted phrases together, including label:"good first issue".
func inboxSearchTerms(query string) []string {
	var quoted bool
	terms := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		if r == '"' {
			quoted = !quoted
		}
		return !quoted && unicode.IsSpace(r)
	})
	for i, term := range terms {
		terms[i] = strings.ReplaceAll(term, `"`, "")
	}
	return terms
}

func inboxContains(values []string, want string) bool {
	return slices.ContainsFunc(values, func(value string) bool { return strings.EqualFold(value, want) })
}

func (r githubInboxRow) related() bool {
	if r.Viewer == "" {
		return false
	}
	if strings.EqualFold(r.Author.Login, r.Viewer) || inboxContains(r.Assignees, r.Viewer) || inboxContains(r.RequestedReviewers, r.Viewer) {
		return true
	}
	// These review states are computed for the current viewer.
	switch r.reviewStatus() {
	case "reviewRequested", "reReviewRequested", "waitingForAuthor", "updatedSinceReview", "reviewed":
		return true
	}
	return false
}

func (r githubInboxRow) matches(f githubInboxFilter, terms []string) bool {
	if f.author != "" && !strings.EqualFold(r.Author.Login, f.author) ||
		f.review != "" && r.reviewStatus() != f.review ||
		f.repo != "" && !strings.EqualFold(githubRepositoryName(r.repo), f.repo) ||
		f.label != "" && !inboxContains(r.Labels, f.label) ||
		f.assignee != "" && !inboxContains(r.Assignees, f.assignee) ||
		f.reviewer != "" && !inboxContains(r.RequestedReviewers, f.reviewer) ||
		f.mine && !r.related() {
		return false
	}
	for _, term := range terms {
		if !r.matchesTerm(term) {
			return false
		}
	}
	return true
}

func (r githubInboxRow) matchesTerm(term string) bool {
	switch term {
	case "is:pr":
		return r.Kind == "pullRequest"
	case "is:issue":
		return r.Kind == "issue"
	case "@me":
		return r.related()
	}
	key, value, _ := strings.Cut(term, ":")
	if value != "" {
		switch key {
		case "repo":
			return strings.EqualFold(githubRepositoryName(r.repo), value) || strings.EqualFold(r.repo.Name, value)
		case "label":
			return inboxContains(r.Labels, value)
		case "author", "assignee", "review-requested":
			if value == "@me" {
				value = r.Viewer
			} else {
				value = strings.TrimPrefix(value, "@")
			}
			if value == "" {
				return false
			}
			switch key {
			case "author":
				return strings.EqualFold(r.Author.Login, value)
			case "assignee":
				return inboxContains(r.Assignees, value)
			default:
				return inboxContains(r.RequestedReviewers, value)
			}
		}
	}
	number := strconv.FormatUint(r.Number, 10)
	if strings.HasPrefix(term, "#") {
		return term == "#"+number
	}
	return strings.Contains(strings.ToLower(r.Title), term) || strings.Contains(strings.ToLower(githubRepositoryName(r.repo)), term) || strings.Contains(number, term)
}
