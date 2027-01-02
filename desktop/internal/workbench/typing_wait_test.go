package workbench

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pacing"
)

// A search cancelled while it waited for the next key has not touched the index, so its file
// changes are applied by the next one rather than answered with a rebuild of the whole index.
func TestCancelledWaitKeepsTheFileChanges(t *testing.T) {
	taken := []string{"/p/a.go", "/p/b.go"}
	if got, want := requeueSearchChanges(taken[:1], []string{"/p/c.go"}, false), []string{"/p/a.go", "/p/c.go"}; !slices.Equal(got, want) {
		t.Fatalf("requeued %v, want %v", got, want)
	}
	if taken[1] != "/p/b.go" {
		t.Fatalf("requeueing overwrote the taken changes: %v", taken)
	}
	if got := requeueSearchChanges(taken, nil, true); got != nil {
		t.Fatalf("a full read keeps %v", got)
	}
}

func TestSearchWaitsInFullBeforeReadingTheFolderAgain(t *testing.T) {
	var pace pacing.Pace
	pace.Took(5*time.Millisecond, true)
	if got := searchWait(&pace, searchDebounce, false); got != 5*time.Millisecond {
		t.Fatalf("a search of a ready index waits %v", got)
	}
	if got := searchWait(&pace, searchDebounce, true); got != searchDebounce {
		t.Fatalf("a search that rebuilds the index waits %v", got)
	}
}

// everywhereContentScope is the index of the Text tab.
const everywhereContentScope = 5

// BenchmarkTypingAnswer is the time from a changed query, or another selected commit, to its
// results with the waits the product uses, which most of the other benchmarks turn off.
func BenchmarkTypingAnswer(b *testing.B) {
	queries := [2]string{"alphaNeedle", "betaNeedle"}
	open := func(b *testing.B) (*harness, *project) {
		h := perfHarness(b)
		h.app.searchView.delay, h.app.everywhereView.delay = -1, -1
		h.open(perfSourceProject(b, 1000))
		h.treeAtRest(h.app.project)
		return h, h.app.project
	}
	run := func(b *testing.B, h *harness, ask func(query string), answered func() bool) {
		turn := func(i int) {
			ask(queries[i%2])
			h.awaitWithin(time.Minute, "results", answered)
		}
		for i := range 4 { // the first searches build the index
			turn(i)
		}
		b.ReportAllocs()
		for i := 0; b.Loop(); i++ {
			turn(i)
		}
	}
	b.Run("findInFiles", func(b *testing.B) {
		h, p := open(b)
		run(b, h, func(query string) { h.app.updateProjectSearch(p, searchQuery{text: query}) },
			func() bool { return !p.search.loading && len(p.search.matches) > 0 })
	})
	b.Run("searchEverywhere", func(b *testing.B) {
		h, p := open(b)
		h.app.openEverywhere(p)
		h.app.everywhereView.scope = everywhereContentScope
		run(b, h, func(query string) {
			h.app.everywhereView.query.SetText(query)
			h.app.updateEverywhere(p, query, everywhereContentScope)
		}, func() bool { return !p.everywhere.loading && len(p.everywhere.matches) > 0 })
	})
	b.Run("selectCommit", func(b *testing.B) {
		root := newTestRepository(b)
		gitRun(b, root, "commit", "-qam", "second")
		hashes := strings.Fields(gitRun(b, root, "log", "--format=%H"))
		h, p := openGitLogFixture(b, root)
		h.app.delays = defaultLogDelays
		run(b, h, func(query string) {
			h.app.selectCommit(p, hashes[slices.Index(queries[:], query)])
		}, func() bool { return p.log.filesState == logFilesReady && p.log.detail != nil })
	})
}
