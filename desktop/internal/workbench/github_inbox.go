package workbench

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/vivaui/viva/ui"
)

const githubInboxInterval = 5 * time.Minute

type githubInboxRow struct {
	githubapi.InboxItem
	repo core.GitHubRepo
	id   int
}

func (r githubInboxRow) key() string {
	return strings.ToLower(githubRepositoryName(r.repo)) + ":" + r.Kind + ":" + strconv.FormatUint(r.Number, 10)
}

// Issues have no review state, even if a future response includes one.
func (r githubInboxRow) reviewStatus() string {
	if r.Kind != "pullRequest" {
		return ""
	}
	switch r.ReviewStatus {
	case "reviewRequested", "reReviewRequested", "waitingForAuthor", "updatedSinceReview", "reviewed", "draft", "unknown":
		return r.ReviewStatus
	case "", "none":
		return ""
	default:
		return "unknown"
	}
}

var githubInboxReviews = []string{"", "reviewRequested", "reReviewRequested", "waitingForAuthor", "updatedSinceReview", "reviewed", "draft", "unknown"}

type githubInboxFilter struct {
	kind, review, author, keyword   string
	repo, label, assignee, reviewer string
	mine                            bool
}

type githubInboxState struct {
	pending                                             []core.GitHubRepo
	filter                                              githubInboxFilter
	keywordField                                        ui.Field
	authors, repositories, labels, assignees, reviewers []string
	filterOpen, searching, focusSearch                  bool
	issues, pulls                                       int
	visible                                             []int
	indices                                             map[string][]int
	unreadCount                                         int
	partial                                             []string
	open, loading                                       bool
	cancel                                              context.CancelFunc
	timer                                               *time.Timer
	generation                                          int
	rows                                                []githubInboxRow
	failed                                              []string
	seen                                                map[string]string
	nextID                                              int
	list                                                ui.ListState
}

func (s *githubInboxState) close() {
	s.open, s.filterOpen, s.searching, s.focusSearch = false, false, false, false
	s.stop()
}

func (s *githubInboxState) stop() {
	s.generation++
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.pending = nil
	s.loading = false
}

type githubInboxResult struct {
	repo  core.GitHubRepo
	items []githubapi.InboxItem
	err   error
}

// Replace successful snapshots (including empty ones), keep the last good
// snapshot on a failed request, and forget repositories no longer tracked.
func (s *githubInboxState) apply(results []githubInboxResult) {
	previous := make(map[string][]githubInboxRow)
	ids := make(map[string]int)
	for _, row := range s.rows {
		name := strings.ToLower(githubRepositoryName(row.repo))
		previous[name] = append(previous[name], row)
		ids[row.key()] = row.id
	}
	s.rows, s.failed = nil, nil
	seen := make(map[string]string)
	added := make(map[string]bool)
	for _, result := range results {
		name := githubRepositoryName(result.repo)
		if result.err != nil {
			s.failed = append(s.failed, name)
			s.rows = append(s.rows, previous[strings.ToLower(name)]...)
			continue
		}
		for _, item := range result.items {
			row := githubInboxRow{InboxItem: item, repo: result.repo}
			key := row.key()
			if added[key] {
				continue
			}
			added[key] = true
			row.id = ids[key]
			if row.id == 0 {
				s.nextID++
				row.id = s.nextID
			}
			s.rows = append(s.rows, row)
		}
	}
	for _, row := range s.rows {
		if stamp, ok := s.seen[row.key()]; ok {
			seen[row.key()] = stamp
		}
	}
	s.seen = seen
	slices.SortStableFunc(s.rows, func(a, b githubInboxRow) int {
		return strings.Compare(b.UpdatedAt, a.UpdatedAt)
	})
	// Build all filter views once per snapshot. Rendering only touches visible rows.
	var authors, repos, labels, assignees, reviewers inboxChoices
	s.indices = make(map[string][]int)
	s.unreadCount, s.partial = 0, nil
	partial := make(map[string]bool)
	for i, row := range s.rows {
		authors.add(row.Author.Login)
		repos.add(githubRepositoryName(row.repo))
		labels.add(row.Labels...)
		assignees.add(row.Assignees...)
		reviewers.add(row.RequestedReviewers...)
		s.indices["all"] = append(s.indices["all"], i)
		s.indices[row.Kind] = append(s.indices[row.Kind], i)
		if status := row.reviewStatus(); status != "" {
			s.indices[status] = append(s.indices[status], i)
		}
		if s.unread(row) {
			s.unreadCount++
		}
		if row.Partial {
			name := githubRepositoryName(row.repo)
			if !partial[name] {
				partial[name] = true
				s.partial = append(s.partial, name)
			}
		}
	}
	s.authors, s.repositories, s.labels = authors.sorted(), repos.sorted(), labels.sorted()
	s.assignees, s.reviewers = assignees.sorted(), reviewers.sorted()
	s.rebuildFilters()
}

func (s *githubInboxState) setFilter(f githubInboxFilter) {
	if f == s.filter {
		return
	}
	if s.keywordField.Text() != f.keyword {
		s.keywordField.SetText(f.keyword)
	}
	s.filter, s.list = f, ui.ListState{}
	s.rebuildFilters()
}

// Tab counts reflect the other filters, while notification dots use the full snapshot.
func (s *githubInboxState) rebuildFilters() {
	f := s.filter
	terms := inboxSearchTerms(f.keyword)
	s.visible, s.issues, s.pulls = s.visible[:0], 0, 0
	for i, row := range s.rows {
		if !row.matches(f, terms) {
			continue
		}
		if row.Kind == "issue" {
			s.issues++
		} else {
			s.pulls++
		}
		if f.kind == "" || row.Kind == f.kind {
			s.visible = append(s.visible, i)
		}
	}
}

func (s *githubInboxState) unread(row githubInboxRow) bool {
	stamp, ok := s.seen[row.key()]
	return !ok || stamp != row.UpdatedAt
}

func (s *githubInboxState) markRead(row githubInboxRow) {
	if s.unread(row) {
		s.seen[row.key()] = row.UpdatedAt
		s.unreadCount--
	}
}

func (s *githubInboxState) markAllRead() {
	s.unreadCount = 0
	for _, row := range s.rows {
		s.seen[row.key()] = row.UpdatedAt
	}
}
