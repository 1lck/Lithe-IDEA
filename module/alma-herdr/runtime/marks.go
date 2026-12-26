package runtime

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"alma-herdr/core"
)

const (
	markInterval = 20 * time.Second
	markSessions = 40 // the newest of the project, and as many of the others
	markAtOnce   = 4  // folders looked at together
)

// markLoop keeps the sessions told what became of their work, as long as someone
// looks at the list.
func (b *LiveBackend) markLoop(ctx context.Context) {
	defer b.loopWG.Done()
	ticker := time.NewTicker(markInterval)
	defer ticker.Stop()
	for {
		if since := time.Since(time.Unix(0, b.listedAt.Load())); since < 3*markInterval {
			b.markSessions(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-b.listed:
		case <-ticker.C:
		}
	}
}

// looked notes that the list was asked for, and wakes markLoop when it was left
// alone for a while.
func (b *LiveBackend) looked() {
	now := time.Now().UnixNano()
	if was := b.listedAt.Swap(now); now-was > int64(3*markInterval) {
		select {
		case b.listed <- struct{}{}:
		default:
		}
	}
}

// markSessions asks git about each folder once, and gh about each branch.
func (b *LiveBackend) markSessions(ctx context.Context) {
	type marked struct {
		id, branch    string
		since, active time.Time
	}
	folders := map[string][]marked{}
	left := map[bool]int{true: markSessions, false: markSessions}
	for _, s := range b.visible() {
		own := b.cfg.Project != "" && filepath.Clean(s.Cwd) == filepath.Clean(b.cfg.Project)
		if s.Cwd == "" || left[own] == 0 {
			continue
		}
		left[own]--
		b.mu.RLock()
		var since time.Time
		if st := b.sessions[s.ID]; st != nil {
			since = st.startedAt
		}
		b.mu.RUnlock()
		folders[s.Cwd] = append(folders[s.Cwd], marked{id: s.ID, branch: s.EffectiveGitBranch(), since: since, active: s.LastActive})
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, markAtOnce)
	for dir, list := range folders {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			f, ok := b.repos.Folder(ctx, dir)
			prs := map[string]*core.PullRequest{}
			for _, m := range list {
				var landed *core.Landed
				var pr *core.PullRequest
				if ok {
					if l, on := f.For(m.branch, m.since, m.active); on {
						landed = &l
					}
					branch := m.branch
					if branch == "" {
						branch = f.Branch
					}
					found, asked := prs[branch]
					if !asked {
						if p, on := b.repos.PullRequest(ctx, dir, f, branch); on {
							found = &p
						}
						prs[branch] = found
					}
					pr = found
				}
				if ctx.Err() != nil {
					return
				}
				b.mark(m.id, landed, pr)
			}
		})
	}
	wg.Wait()
}

func (b *LiveBackend) mark(id string, landed *core.Landed, pr *core.PullRequest) {
	b.mu.Lock()
	st := b.sessions[id]
	if st == nil || same(st.session.Landed, landed) && same(st.session.PullRequest, pr) {
		b.mu.Unlock()
		return
	}
	st.session.Landed, st.session.PullRequest = landed, pr
	b.mu.Unlock()
	b.emit(core.SnapshotEvent{SessionID: id, Kind: "sessions"})
}

func same[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}
