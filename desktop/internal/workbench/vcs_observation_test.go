package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

type vcsStubWatchRecord struct {
	dir   string
	watch *stubGitDirWatch
}

func openObservedVcsProject(t *testing.T, h *harness, dir string) *project {
	t.Helper()
	h.open(dir)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	awaitStateWithin(t, h, 20*time.Second, "the plugin's version control window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	p := h.app.project
	awaitStateWithin(t, h, 20*time.Second, "initial vcs detection settled", func() bool {
		return !p.vcs.detecting && p.vcs.detected
	})
	return p
}

func installVcsStubWatches(t *testing.T, h *harness, p *project, now func() time.Time, debounce, cooldown *time.Duration) (func() []vcsStubWatchRecord, func(string) *stubGitDirWatch) {
	t.Helper()
	awaitStateWithin(t, h, 20*time.Second, "initial vcs detection settled", func() bool { return !p.vcs.detecting && p.vcs.detected })
	h.settle()
	h.app.closeVcsObservation(p)
	var mu sync.Mutex
	var records []vcsStubWatchRecord
	byDir := map[string]*stubGitDirWatch{}
	p.vcs.observe.openWatch = func(dir string, wake func()) (documentDirectoryWatch, error) {
		w := &stubGitDirWatch{wake: wake}
		mu.Lock()
		records = append(records, vcsStubWatchRecord{dir: dir, watch: w})
		byDir[dir] = w
		mu.Unlock()
		return w, nil
	}
	p.vcs.observe.now = now
	p.vcs.observe.debounce = debounce
	p.vcs.observe.cooldown = cooldown
	list := func() []vcsStubWatchRecord {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(records)
	}
	forDir := func(dir string) *stubGitDirWatch {
		clean := filepath.Clean(dir)
		if eval, err := filepath.EvalSymlinks(clean); err == nil {
			clean = eval
		}
		mu.Lock()
		defer mu.Unlock()
		return byDir[clean]
	}
	return list, forDir
}

func awaitVcsWatchSlotsReady(t *testing.T, h *harness, p *project, wantCount int) {
	t.Helper()
	h.await("vcs metadata watches installed", func() bool {
		if len(p.vcs.observe.watches) != wantCount {
			return false
		}
		for _, entry := range p.vcs.observe.watches {
			entry.slot.mu.Lock()
			installed := (entry.slot.watch != nil || entry.slot.err != nil) && !entry.slot.ready
			entry.slot.mu.Unlock()
			if !installed {
				return false
			}
		}
		return !p.vcs.observe.running
	})
}

func awaitVcsWatchesInstalled(t *testing.T, h *harness, p *project, wantCount int) {
	t.Helper()
	awaitVcsWatchSlotsReady(t, h, p, wantCount)
	h.settleChain()
}

func openVcsWindowAndAwaitInitialStatus(t *testing.T, h *harness, p *project) {
	t.Helper()
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	awaitStateWithin(t, h, 30*time.Second, "initial status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		return view != nil && view.roots[""] != nil && !view.roots[""].loading && view.roots[""].status != nil
	})
}

type gatedVcsStatusKernel struct {
	*testKernel
	gate  atomic.Pointer[blockingGate]
	err   error
	calls atomic.Int32
}

func (k *gatedVcsStatusKernel) VcsDecodeReply(ctx context.Context, operation string, capabilities map[string]int, request, reply json.RawMessage) (json.RawMessage, error) {
	if operation == core.VcsStatus {
		k.calls.Add(1)
		if gate := k.gate.Load(); gate != nil {
			if err := gate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			if k.err != nil {
				return nil, k.err
			}
		}
	}
	return k.testKernel.VcsDecodeReply(ctx, operation, capabilities, request, reply)
}

func writeFakeVcsLiveStatus(t *testing.T, fakeDir, rev string, changes []map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"revision": rev,
		"changes":  changes,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "live_status.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readStatusCount(t *testing.T, fakeDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fakeDir, "status_count.txt"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func TestVcsWatchMatcherAndMarkerCandidates(t *testing.T) {
	if got := vcsWatchTopSegment("./db"); got != "db" {
		t.Fatalf("vcsWatchTopSegment(./db) = %q, want db", got)
	}
	if got := vcsWatchTopSegment("/nested/item"); got != "nested" {
		t.Fatalf("vcsWatchTopSegment(/nested/item) = %q, want nested", got)
	}
	if got := vcsWatchTopSegment("."); got != "" {
		t.Fatalf("vcsWatchTopSegment(.) = %q, want empty", got)
	}

	fileMatcher := vcsWatchMatcher{key: vcsRootKey{vcs: "fakevcs"}, entries: []string{"wc.db", "entries"}}
	for _, match := range []string{"wc.db", "wc.db-wal", "wc.db-journal", "wc.db-shm", "entries"} {
		if dirty, resync := fileMatcher.match(match, false); !dirty || resync {
			t.Fatalf("expected file matcher to mark dirty without resync for %q, got (%v, %v)", match, dirty, resync)
		}
	}
	for _, miss := range []string{"wc.db.bak", "status_count.txt", "entries-wal.tmp", "."} {
		if dirty, resync := fileMatcher.match(miss, false); dirty || resync {
			t.Fatalf("did not expect file matcher to match %q, got (%v, %v)", miss, dirty, resync)
		}
	}
	if dirty, _ := fileMatcher.match("WC.DB-WAL", true); !dirty {
		t.Fatal("expected case-insensitive match for WC.DB-WAL")
	}
	if dirty, _ := fileMatcher.match("WC.DB-WAL", false); dirty {
		t.Fatal("did not expect case-sensitive match for WC.DB-WAL")
	}

	// Merged matcher combining existing file entries + missing subdir resync entries keeps
	// SQLite companion matching on wc.db while preventing companion suffixes on nested.
	mixed := map[string][]vcsWatchMatcher{}
	key := vcsRootKey{vcs: "fakevcs"}
	addDesiredVcsMatcher(mixed, "/repo/.fakevcs", vcsWatchMatcher{key: key, entries: []string{"wc.db"}})
	addDesiredVcsMatcher(mixed, "/repo/.fakevcs", vcsWatchMatcher{key: key, resyncEntries: []string{"nested"}})
	m := mixed[filepath.Clean("/repo/.fakevcs")][0]
	if dirty, resync := m.match("wc.db-wal", false); !dirty || resync {
		t.Fatalf("wc.db-wal = (%v, %v), want (true, false)", dirty, resync)
	}
	if dirty, resync := m.match("nested", false); !dirty || !resync {
		t.Fatalf("nested = (%v, %v), want (true, true)", dirty, resync)
	}
	if dirty, resync := m.match("nested-wal", false); dirty || resync {
		t.Fatalf("nested-wal = (%v, %v), want (false, false)", dirty, resync)
	}

	// Merged matcher combining matchAll directory + missing subdir keeps resyncEntries intact.
	mixedAll := map[string][]vcsWatchMatcher{}
	addDesiredVcsMatcher(mixedAll, "/repo/.fakevcs", vcsWatchMatcher{key: key, matchAll: true})
	addDesiredVcsMatcher(mixedAll, "/repo/.fakevcs", vcsWatchMatcher{key: key, resyncEntries: []string{"nested"}})
	allMatcher := mixedAll[filepath.Clean("/repo/.fakevcs")][0]
	if dirty, resync := allMatcher.match("anything", false); !dirty || resync {
		t.Fatalf("matchAll unrelated = (%v, %v), want (true, false)", dirty, resync)
	}
	if dirty, resync := allMatcher.match("nested", false); !dirty || !resync {
		t.Fatalf("matchAll nested = (%v, %v), want (true, true)", dirty, resync)
	}
	if dirty, resync := allMatcher.match("", false); dirty || resync {
		t.Fatalf("matchAll empty = (%v, %v), want (false, false)", dirty, resync)
	}

	rootID, markerName, markerRel, exact, ok := vcsWorkspaceMarkerCandidate(".fakevcs", []string{".fakevcs"}, false)
	if !ok || rootID != "" || markerName != ".fakevcs" || markerRel != ".fakevcs" || !exact {
		t.Fatalf("workspace marker = (%q, %q, %q, %v, %v)", rootID, markerName, markerRel, exact, ok)
	}
	rootID, markerName, markerRel, exact, ok = vcsWorkspaceMarkerCandidate("sub/.fakevcs/wc.db", []string{".fakevcs"}, false)
	if !ok || rootID != "sub" || markerName != ".fakevcs" || markerRel != "sub/.fakevcs" || exact {
		t.Fatalf("nested child = (%q, %q, %q, %v, %v)", rootID, markerName, markerRel, exact, ok)
	}
	if _, _, _, _, ok := vcsWorkspaceMarkerCandidate("src/main.go", []string{".fakevcs"}, false); ok {
		t.Fatal("unrelated path matched marker")
	}
}

func TestVcsMetadataWatchRefreshesOnlyMatchingActiveRoot(t *testing.T) {
	multiPathManifest := strings.Replace(vcsFixtureManifest,
		`"metadataPaths": [".fakevcs/db"]`,
		`"metadataPaths": [".fakevcs/db", ".fakevcs/entries"]`,
		1,
	)
	dir := t.TempDir()
	rootFake := filepath.Join(dir, ".fakevcs")
	subFake := filepath.Join(dir, "sub", ".fakevcs")
	for _, fakeDir := range []string{rootFake, subFake} {
		if err := os.MkdirAll(fakeDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fakeDir, "db"), []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, nil, nil)
	// Override the installed manifest so multiple metadataPaths share one directory.
	installedManifest := filepath.Join(h.app.plugins.Root, "dev.lithe.test.provider-tests", "1.0.0", "plugin.json")
	if err := os.WriteFile(installedManifest, []byte(multiPathManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.reloadPluginLanguages()
	h.settle()
	h.open(dir)
	p := h.app.project

	zero := time.Duration(0)
	_, watchForDir := installVcsStubWatches(t, h, p, nil, &zero, &zero)
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 2)

	// Two metadataPaths in the same directory share one watch slot with merged matchers.
	rootWatch := watchForDir(rootFake)
	subWatch := watchForDir(subFake)
	if rootWatch == nil || subWatch == nil {
		t.Fatalf("missing watches: root=%v sub=%v", rootWatch, subWatch)
	}

	// Lazy startup invariant: before any VCS consumer opens, metadata writes do not start sessions.
	rootWatch.push(app.DirectoryChanges{Names: []string{"db"}})
	h.settleChain()
	if p.vcs.sessions != nil || p.vcs.views[vcsFixtureID] != nil {
		t.Fatalf("metadata event started provider lazily before first use: sessions=%v view=%v", p.vcs.sessions, p.vcs.views[vcsFixtureID])
	}

	// Open the VCS window: root "" loads once while "sub" stays inactive.
	openVcsWindowAndAwaitInitialStatus(t, h, p)
	if got := readStatusCount(t, rootFake); got != "1" {
		t.Fatalf("initial root status count = %q, want 1", got)
	}

	// Unrelated sibling inside .fakevcs does not trigger refresh; inactive "sub" also does not start.
	rootWatch.push(app.DirectoryChanges{Names: []string{"unrelated.tmp"}})
	subWatch.push(app.DirectoryChanges{Names: []string{"db"}})
	h.settleChain()
	if got := readStatusCount(t, rootFake); got != "1" {
		t.Fatalf("unrelated file triggered refresh: count=%q", got)
	}
	if p.vcs.views[vcsFixtureID].roots["sub"] != nil {
		t.Fatal("metadata event refreshed inactive nested root")
	}

	// SQLite WAL companion triggers refresh for active root "".
	writeFakeVcsLiveStatus(t, rootFake, "12", nil)
	rootWatch.push(app.DirectoryChanges{Names: []string{"db-wal"}})
	h.await("root refreshed from db-wal", func() bool {
		st := p.vcs.views[vcsFixtureID].roots[""]
		return st.status != nil && st.status.Head.Revision != nil && st.status.Head.Revision.ID == "12"
	})

	// Activate "sub" by selecting it, load it, then switch view back to "" and verify a write
	// to sub/.fakevcs/entries refreshes "sub" without changing view.root from "".
	view := p.vcs.views[vcsFixtureID]
	h.app.post(func(*App) { view.selectRoot("sub") })
	h.settle()
	h.await("sub status loaded", func() bool {
		st := view.roots["sub"]
		return st != nil && !st.loading && st.status != nil
	})
	h.app.post(func(*App) { view.selectRoot("") })
	h.settle()
	writeFakeVcsLiveStatus(t, subFake, "25", nil)
	subWatch.push(app.DirectoryChanges{Names: []string{"entries"}})
	h.await("sub refreshed without stealing active root", func() bool {
		st := view.roots["sub"]
		return st.status != nil && st.status.Head.Revision != nil && st.status.Head.Revision.ID == "25"
	})
	if view.root != "" {
		t.Fatalf("background refresh changed selected root to %q, want empty", view.root)
	}
}

func TestVcsMetadataWatchSuppressesHostWriteSelfTriggerAndCooldown(t *testing.T) {
	dir := t.TempDir()
	fakeDir := filepath.Join(dir, ".fakevcs")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &blockingVcsKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newVcsDisabledHarness(t, kernel, nil, nil)
	p := openObservedVcsProject(t, h, dir)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()

	var clockMu sync.Mutex
	clock := time.Unix(1_700_000_000, 0)
	now := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		clock = clock.Add(d)
		clockMu.Unlock()
	}
	zero := time.Duration(0)
	cooldown := 500 * time.Millisecond
	_, watchForDir := installVcsStubWatches(t, h, p, now, &zero, &cooldown)
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 1)

	openVcsWindowAndAwaitInitialStatus(t, h, p)
	if got := readStatusCount(t, fakeDir); got != "1" {
		t.Fatalf("initial status count = %q, want 1", got)
	}

	gate := newBlockingGate(t)
	kernel.gate.Store(gate)

	view := p.vcs.views[vcsFixtureID]
	h.app.post(func(*App) { view.message.SetText("Commit message") })
	h.settle()
	h.sendClick(center(h.vcsCommitButton("notes.txt")))
	h.await("vcs commit started checkin", func() bool { return view.busy == core.VcsCheckin && !view.checking })
	gate.AwaitStarted(t, "checkin decode")

	// Metadata event during an active host write must be suppressed.
	w := watchForDir(fakeDir)
	key := vcsRootKey{vcs: "fakevcs", rootID: ""}
	w.push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("stub watch drained during write", func() bool {
		w.mu.Lock()
		empty := len(w.pending.Names) == 0 && !w.pending.Resync
		w.mu.Unlock()
		return empty && !p.vcs.observe.running
	})
	if p.vcs.observe.dirty[key] {
		t.Fatal("metadata event while writeInFlight was not suppressed")
	}

	kernel.gate.Store(nil)
	gate.Release()
	h.await("checkin and single post-write refresh finished", func() bool {
		return view.busy == "" && view.roots[""] != nil && !view.roots[""].loading && readStatusCount(t, fakeDir) == "2"
	})

	// Metadata event within cooldown window must still be suppressed.
	advance(200 * time.Millisecond)
	w.push(app.DirectoryChanges{Names: []string{"db"}})
	h.settleChain()
	if got := readStatusCount(t, fakeDir); got != "2" {
		t.Fatalf("cooldown violation triggered extra status refresh: count=%q", got)
	}

	// Past cooldown window, external metadata update refreshes normally.
	advance(400 * time.Millisecond)
	w.push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("refresh after cooldown expired", func() bool {
		return readStatusCount(t, fakeDir) == "3" && !view.roots[""].loading
	})
}

func TestVcsMetadataWatchCoalescesWhileStatusLoading(t *testing.T) {
	dir := t.TempDir()
	fakeDir := filepath.Join(dir, ".fakevcs")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &gatedVcsStatusKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newVcsDisabledHarness(t, kernel, nil, nil)
	p := openObservedVcsProject(t, h, dir)

	zero := time.Duration(0)
	_, watchForDir := installVcsStubWatches(t, h, p, nil, &zero, &zero)
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 1)

	openVcsWindowAndAwaitInitialStatus(t, h, p)

	gate := newBlockingGate(t)
	kernel.gate.Store(gate)

	view := p.vcs.views[vcsFixtureID]
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing vcs target")
	}
	h.app.refreshVcsStatus(p, target)
	gate.AwaitStarted(t, "in-flight status")

	w := watchForDir(fakeDir)
	key := vcsRootKey{vcs: "fakevcs", rootID: ""}
	w.push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("pendingRefresh queued while loading", func() bool {
		return p.vcs.observe.pendingRefresh[key]
	})

	// Release the in-flight status cleanly: one follow-up refresh must run and clear pendingRefresh.
	kernel.gate.Store(nil)
	gate.Release()
	h.await("coalesced follow-up status finished", func() bool {
		return !view.roots[""].loading && !p.vcs.observe.pendingRefresh[key] && readStatusCount(t, fakeDir) == "3"
	})

	// Failure path must clear pendingRefresh without looping indefinitely.
	gateErr := newBlockingGate(t)
	kernel.err = errors.New("boom")
	kernel.gate.Store(gateErr)
	h.app.refreshVcsStatus(p, target)
	gateErr.AwaitStarted(t, "failing status")
	w.push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("pendingRefresh queued before failure", func() bool {
		return p.vcs.observe.pendingRefresh[key]
	})
	kernel.gate.Store(nil)
	gateErr.Release()
	h.await("failing status cleared pendingRefresh without retry loop", func() bool {
		return !view.roots[""].loading && !p.vcs.observe.pendingRefresh[key] && view.roots[""].failure != ""
	})
	if got := kernel.calls.Load(); got != 4 {
		t.Fatalf("status decode calls = %d, want 4", got)
	}
}

func TestVcsMetadataWatchCoversEnclosingRootAndSafeModeAndCleanup(t *testing.T) {
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parentFake := filepath.Join(sandbox, ".fakevcs")
	childDir := filepath.Join(sandbox, "app")
	if err := os.MkdirAll(parentFake, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(childDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parentFake, "db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, nil, nil)
	p := openObservedVcsProject(t, h, childDir)

	zero := time.Duration(0)
	records, watchForDir := installVcsStubWatches(t, h, p, nil, &zero, &zero)
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 1)

	if len(p.vcs.roots("fakevcs")) != 1 || p.vcs.roots("fakevcs")[0].ID != ".." {
		t.Fatalf("roots = %+v, want enclosing .. root", p.vcs.roots("fakevcs"))
	}
	w1 := watchForDir(parentFake)
	if w1 == nil {
		t.Fatalf("expected watch on enclosing metadata dir %s; got %+v", parentFake, records())
	}

	// Safe mode closes watches immediately; trusting again re-installs them.
	h.app.applyProjectTrust(p, false)
	if !w1.isClosed() || len(p.vcs.observe.watches) != 0 {
		t.Fatalf("safe mode left watches open: closed=%v len=%d", w1.isClosed(), len(p.vcs.observe.watches))
	}
	h.app.applyProjectTrust(p, true)
	awaitVcsWatchesInstalled(t, h, p, 1)
	if len(records()) != 2 {
		t.Fatalf("expected second watch after trust restored, got %d", len(records()))
	}
	w2 := records()[1].watch

	// invalidateVcs closes active watches.
	h.app.invalidateVcs(p)
	if !w2.isClosed() || len(p.vcs.observe.watches) != 0 {
		t.Fatalf("invalidateVcs left watches open: closed=%v len=%d", w2.isClosed(), len(p.vcs.observe.watches))
	}

	// stopVcs must close metadata watches even when p.vcs.sessions == nil.
	var w3 *stubGitDirWatch
	p.vcs.observe.openWatch = func(dir string, wake func()) (documentDirectoryWatch, error) {
		w := &stubGitDirWatch{wake: wake}
		w3 = w
		return w, nil
	}
	p.vcs.observe.debounce = &zero
	p.vcs.observe.cooldown = &zero
	h.app.detectVcsRoots(p)
	h.await("re-detected enclosing root", func() bool { return !p.vcs.detecting && p.vcs.detected && len(p.vcs.observe.watches) == 1 })
	awaitVcsWatchesInstalled(t, h, p, 1)
	if p.vcs.sessions != nil {
		t.Fatal("expected nil sessions before stopVcs")
	}
	if w3 == nil {
		t.Fatal("expected third watch installed before stopVcs")
	}
	h.app.stopVcs(p)
	if !w3.isClosed() || len(p.vcs.observe.watches) != 0 {
		t.Fatalf("stopVcs with nil sessions left watches open: closed=%v len=%d", w3.isClosed(), len(p.vcs.observe.watches))
	}
}

func TestVcsMetadataWatchHandlesResyncAndMissingIntermediateDir(t *testing.T) {
	nestedManifest := strings.Replace(vcsFixtureManifest,
		`"metadataPaths": [".fakevcs/db"]`,
		`"metadataPaths": [".fakevcs/nested/db"]`,
		1,
	)
	dir := t.TempDir()
	fakeDir := filepath.Join(dir, ".fakevcs")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, nil, nil)
	installedManifest := filepath.Join(h.app.plugins.Root, "dev.lithe.test.provider-tests", "1.0.0", "plugin.json")
	if err := os.WriteFile(installedManifest, []byte(nestedManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.reloadPluginLanguages()
	h.settle()
	h.open(dir)
	p := h.app.project

	zero := time.Duration(0)
	_, watchForDir := installVcsStubWatches(t, h, p, nil, &zero, &zero)
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 1)

	parentWatch := watchForDir(fakeDir)
	if parentWatch == nil {
		t.Fatal("expected fallback watch on .fakevcs when .fakevcs/nested does not exist yet")
	}

	// Open the VCS window so active root refreshes on Resync.
	openVcsWindowAndAwaitInitialStatus(t, h, p)

	// Create intermediate directory and notify parent watch -> promotes to direct watch on nested/.
	nestedDir := filepath.Join(fakeDir, "nested")
	if err := os.MkdirAll(nestedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedDir, "db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	parentWatch.push(app.DirectoryChanges{Names: []string{"nested"}})
	h.await("promoted watch on .fakevcs/nested", func() bool {
		return parentWatch.isClosed() && watchForDir(nestedDir) != nil && !p.vcs.observe.running
	})
	awaitVcsWatchesInstalled(t, h, p, 1)

	// Resync on promoted watch closes the old watch, installs a replacement, and refreshes status.
	beforeCount := readStatusCount(t, fakeDir)
	promoted := watchForDir(nestedDir)
	promoted.push(app.DirectoryChanges{Resync: true})
	h.await("resync replaced watch and refreshed status", func() bool {
		return promoted.isClosed() && watchForDir(nestedDir) != promoted && watchForDir(nestedDir) != nil && readStatusCount(t, fakeDir) != beforeCount
	})

	// Ready error fs.ErrNotExist on watch open removes the dead slot and triggers redetect without
	// logging background failure.
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })
	h.app.closeVcsObservation(p)
	p.vcs.observe.openWatch = func(string, func()) (documentDirectoryWatch, error) {
		return nil, fs.ErrNotExist
	}
	beforeGen := p.vcs.generation
	h.app.startVcsWatch(p, filepath.Join(dir, "missing"), []vcsWatchMatcher{{key: vcsRootKey{vcs: "fakevcs"}, matchAll: true}})
	h.await("missing watch error triggered redetect", func() bool {
		return len(p.vcs.observe.watches) == 0 && p.vcs.generation > beforeGen
	})
	if fails := loggedEvents(logger, "app.background.operation_failed"); len(fails) != 0 {
		t.Fatalf("unexpected background failure on fs.ErrNotExist watch ready: %+v", fails)
	}
}

func TestVcsWorkspaceMarkerWatchDetectsNewAndRemovedWorkingCopy(t *testing.T) {
	dir := t.TempDir()
	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, nil, nil)
	p := openObservedVcsProject(t, h, dir)
	if len(p.vcs.roots("fakevcs")) != 0 {
		t.Fatalf("expected 0 initial roots, got %+v", p.vcs.roots("fakevcs"))
	}

	// Creating sub/.fakevcs triggers root re-detection and detects "sub".
	subFake := filepath.Join(dir, "sub", ".fakevcs")
	if err := os.MkdirAll(subFake, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subFake, "db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.observeVcsWorkspaceChanges(p, []string{"sub/.fakevcs/db"}, false)
	h.await("new nested working copy detected", func() bool {
		return !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 1 && p.vcs.roots("fakevcs")[0].ID == "sub"
	})
	h.await("metadata watch installed for new working copy", func() bool {
		return len(p.vcs.observe.watches) == 1
	})

	// Child writes inside known marker or directory-mtime bumps while marker still exists do not redetect.
	stableGen := p.vcs.generation
	h.app.observeVcsWorkspaceChanges(p, []string{"sub/.fakevcs/db"}, false)
	h.app.observeVcsWorkspaceChanges(p, []string{"sub/.fakevcs"}, false)
	h.settleChain()
	if p.vcs.generation != stableGen {
		t.Fatalf("spurious redetection ran: gen=%d, want %d", p.vcs.generation, stableGen)
	}

	// Deleting sub/.fakevcs triggers re-detection and closes the metadata watch.
	if err := os.RemoveAll(subFake); err != nil {
		t.Fatal(err)
	}
	h.app.observeVcsWorkspaceChanges(p, []string{"sub/.fakevcs"}, false)
	h.await("removed working copy cleared", func() bool {
		return !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 0 && len(p.vcs.observe.watches) == 0
	})
}

// TestVcsMetadataWatchEndToEndRefreshesLiveProviderStatus exercises real provider launch and
// native OS directory watching: writes to an unrelated sibling inside .fakevcs do not reload,
// while updating the declared metadataPaths entry (.fakevcs/db) automatically refreshes the
// active VCS tool window status without a manual click.
func TestVcsMetadataWatchEndToEndRefreshesLiveProviderStatus(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	root := t.TempDir()
	fakeDir := filepath.Join(root, ".fakevcs")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "db"), []byte("rev7"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsLiveStatus(t, fakeDir, "7", []map[string]any{
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("base line\nnew line\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()

	p := h.app.project
	awaitStateWithin(t, h, 20*time.Second, "the plugin's version control window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	awaitVcsWatchesInstalled(t, h, p, 1)
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))

	var state *vcsRootView
	awaitStateWithin(t, h, 60*time.Second, "initial provider status r7", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		state = view.roots[view.root]
		return state != nil && !state.loading && state.status != nil && state.status.Head.Revision != nil && state.status.Head.Revision.ID == "7"
	})

	// Writing an unrelated file inside .fakevcs does not change revision or trigger reload.
	if err := os.WriteFile(filepath.Join(fakeDir, "unrelated.tmp"), []byte("noise"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if state.status.Head.Revision.ID != "7" {
		t.Fatalf("unrelated file refreshed status to %q", state.status.Head.Revision.ID)
	}
	if got := readStatusCount(t, fakeDir); got != "1" {
		t.Fatalf("unrelated file incremented status count to %q, want 1", got)
	}

	// Update live status and touch the watched metadata file (.fakevcs/db).
	writeFakeVcsLiveStatus(t, fakeDir, "9", []map[string]any{
		{"path": "src/updated.txt", "oldPath": nil, "status": "added", "flags": []string{}},
	})
	if err := os.WriteFile(filepath.Join(fakeDir, "db"), []byte("rev9"), 0o600); err != nil {
		t.Fatal(err)
	}

	awaitStateWithin(t, h, 15*time.Second, "refreshed provider status r9 after metadata write", func() bool {
		return state.status != nil && state.status.Head.Revision != nil && state.status.Head.Revision.ID == "9" && state.change("src/updated.txt") != nil
	})
	if got := readStatusCount(t, fakeDir); got == "" || got == "1" {
		t.Fatalf("expected status count to advance past 1 after metadata write, got %q", got)
	}
	if !h.shows("r9") || !h.shows(i18n.Shared(h.app.language(), "native.added")) {
		t.Fatalf("expected refreshed r9 and Added row in UI, got revision=%v change=%+v", state.status.Head.Revision, state.change("src/updated.txt"))
	}
}

func TestVcsMetadataWatchSurvivesRedetectAndSyncDuringDebounce(t *testing.T) {
	dir := t.TempDir()
	fakeDir := filepath.Join(dir, ".fakevcs")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, nil, nil)
	p := openObservedVcsProject(t, h, dir)

	zero := time.Duration(0)
	_, watchForDir := installVcsStubWatches(t, h, p, nil, &zero, &zero)
	gate := newBlockingGate(t)
	var gateActive atomic.Bool
	gateActive.Store(true)
	p.vcs.observe.debounceWait = func(ctx context.Context, delay time.Duration) bool {
		if !gateActive.Load() {
			return ctx.Err() == nil
		}
		return gate.SignalAndWait(ctx) == nil
	}
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 1)

	openVcsWindowAndAwaitInitialStatus(t, h, p)

	w := watchForDir(fakeDir)
	w.push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("debounce scheduled", func() bool { return p.vcs.observe.running })
	gate.AwaitStarted(t, "in-flight debounce wait")
	if !p.vcs.observe.running {
		t.Fatal("expected observe.running=true while debounce is in flight")
	}

	// Trigger both detectVcsRoots (p.vcs.generation++) and syncVcsObservation (o.gen++) during debounce.
	beforeDetectGen := p.vcs.generation
	beforeObserveGen := p.vcs.observe.gen
	h.app.detectVcsRoots(p)
	h.await("redetect and watch sync finished during debounce", func() bool {
		return p.vcs.generation > beforeDetectGen && !p.vcs.detecting && p.vcs.observe.gen > beforeObserveGen
	})
	if !p.vcs.observe.running {
		t.Fatal("expected observe.running to remain true until blocked debounce completes")
	}

	// Releasing debounce must clear o.running and refresh status rather than wedging observation.
	gateActive.Store(false)
	gate.Release()
	h.await("debounce flushed and refreshed after redetect", func() bool {
		return !p.vcs.observe.running && readStatusCount(t, fakeDir) == "2" && !p.vcs.views[vcsFixtureID].roots[""].loading
	})

	// Subsequent metadata writes must still schedule and refresh cleanly.
	watchForDir(fakeDir).push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("subsequent metadata write refreshed cleanly", func() bool {
		return readStatusCount(t, fakeDir) == "3" && !p.vcs.views[vcsFixtureID].roots[""].loading
	})
}

func TestVcsMetadataWatchSuppressionSurvivesRedetectAndSafeModeCycle(t *testing.T) {
	dir := t.TempDir()
	fakeDir := filepath.Join(dir, ".fakevcs")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &blockingVcsKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newVcsDisabledHarness(t, kernel, nil, nil)
	p := openObservedVcsProject(t, h, dir)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()

	var clockMu sync.Mutex
	clock := time.Unix(1_700_000_000, 0)
	now := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		clock = clock.Add(d)
		clockMu.Unlock()
	}
	zero := time.Duration(0)
	cooldown := 500 * time.Millisecond
	_, watchForDir := installVcsStubWatches(t, h, p, now, &zero, &cooldown)
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 1)

	openVcsWindowAndAwaitInitialStatus(t, h, p)

	key := vcsRootKey{vcs: "fakevcs", rootID: ""}
	view := p.vcs.views[vcsFixtureID]

	// Part 1: detectVcsRoots during write must NOT strand writeInFlight > 0.
	gate1 := newBlockingGate(t)
	kernel.gate.Store(gate1)
	h.app.post(func(*App) { view.message.SetText("First write") })
	h.settle()
	h.sendClick(center(h.vcsCommitButton("notes.txt")))
	h.await("first checkin busy", func() bool { return view.busy == core.VcsCheckin && !view.checking })
	gate1.AwaitStarted(t, "first checkin")

	beforeGen := p.vcs.generation
	h.app.detectVcsRoots(p)
	h.await("redetect during write settled", func() bool { return p.vcs.generation > beforeGen && !p.vcs.detecting })
	kernel.gate.Store(nil)
	gate1.Release()
	h.await("first checkin and post-write refresh settled", func() bool {
		return view.busy == "" && !view.roots[""].loading && readStatusCount(t, fakeDir) == "2"
	})
	if p.vcs.observe.writeInFlight[key] != 0 {
		t.Fatalf("writeInFlight leaked after redetect during write: %d", p.vcs.observe.writeInFlight[key])
	}
	advance(600 * time.Millisecond)
	watchForDir(fakeDir).push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("external metadata write works after redetect+write", func() bool {
		return readStatusCount(t, fakeDir) == "3" && !view.roots[""].loading
	})

	// Part 2: Safe mode cycle (trust off -> on) during an older write must NOT let the stale
	// write inject cooldown into the new trusted session.
	gate2 := newBlockingGate(t)
	kernel.gate.Store(gate2)
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing vcs target")
	}
	h.app.runVcsOperation(p, target, core.VcsCheckin, map[string]any{"paths": []string{"src/main.txt"}, "message": "stale"}, nil)
	h.await("second checkin busy", func() bool { return view.busy == core.VcsCheckin })
	gate2.AwaitStarted(t, "second checkin")

	h.app.applyProjectTrust(p, false)
	h.app.applyProjectTrust(p, true)
	awaitVcsWatchSlotsReady(t, h, p, 1)

	kernel.gate.Store(nil)
	gate2.Release()
	h.await("stale checkin completion drained", func() bool {
		return view.busy == "" && !view.roots[""].loading
	})
	if !p.vcs.observe.suppressUntil[key].IsZero() {
		t.Fatalf("stale pre-safe-mode write injected cooldown into new session: %v", p.vcs.observe.suppressUntil[key])
	}
	countBefore := readStatusCount(t, fakeDir)
	watchForDir(fakeDir).push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("new session refreshes without advancing cooldown", func() bool {
		got := readStatusCount(t, fakeDir)
		return got != countBefore && !view.roots[""].loading
	})
}

type blockingVcsBaseAndStatusKernel struct {
	*testKernel
	statusGate      atomic.Pointer[blockingGate]
	baseCalls       atomic.Int32
	failBaseContent bool
}

func (k *blockingVcsBaseAndStatusKernel) VcsDecodeReply(ctx context.Context, operation string, capabilities map[string]int, request, reply json.RawMessage) (json.RawMessage, error) {
	switch operation {
	case core.VcsStatus:
		if gate := k.statusGate.Load(); gate != nil {
			if err := gate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
		}
	case core.VcsBaseContent:
		k.baseCalls.Add(1)
		if k.failBaseContent {
			return nil, errors.New("base content failed")
		}
	}
	return k.testKernel.VcsDecodeReply(ctx, operation, capabilities, request, reply)
}

func TestVcsMetadataWatchPendingRefreshSurvivesRedetectAndAutoDiffLogsBackgroundFailure(t *testing.T) {
	dir := t.TempDir()
	fakeDir := filepath.Join(dir, ".fakevcs")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	kernel := &blockingVcsBaseAndStatusKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newVcsDisabledHarness(t, kernel, nil, nil)
	p := openObservedVcsProject(t, h, dir)

	zero := time.Duration(0)
	_, watchForDir := installVcsStubWatches(t, h, p, nil, &zero, &zero)
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 1)

	openVcsWindowAndAwaitInitialStatus(t, h, p)

	// Start status load gated, queue pendingRefresh via watch, and trigger detectVcsRoots before status returns.
	target, ok := p.vcsTarget(vcsFixtureID, h.app.vcsWindowsShown()[0])
	if !ok {
		t.Fatal("missing vcs target")
	}
	gate := newBlockingGate(t)
	kernel.statusGate.Store(gate)
	h.app.refreshVcsStatus(p, target)
	gate.AwaitStarted(t, "status decode")

	key := vcsRootKey{vcs: "fakevcs", rootID: ""}
	watchForDir(fakeDir).push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("pendingRefresh recorded", func() bool { return p.vcs.observe.pendingRefresh[key] })

	beforeGen := p.vcs.generation
	h.app.detectVcsRoots(p)
	h.await("redetect during loading finished", func() bool { return p.vcs.generation > beforeGen && !p.vcs.detecting })

	kernel.statusGate.Store(nil)
	gate.Release()
	h.await("follow-up automatic refresh consumed pendingRefresh", func() bool {
		return !target.state.loading && !p.vcs.observe.pendingRefresh[key] && readStatusCount(t, fakeDir) == "3"
	})
	h.settleChain()
	if len(p.vcs.observe.pendingRefresh) != 0 {
		t.Fatalf("expected pendingRefresh drained, got %+v", p.vcs.observe.pendingRefresh)
	}

	// Open a plugin VCS diff tab and make VcsBaseContent fail so auto-refresh logs vcs_diff via backgroundFailed.
	diffTab := &diffTab{
		root:   target.root.Path,
		commit: vcsDiffKey(target.window),
		change: core.GitChange{Path: "notes.txt", Status: "M"},
		saved:  &savedSource{},
	}
	p.diffs.list = append(p.diffs.list, diffTab)
	kernel.failBaseContent = true
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	watchForDir(fakeDir).push(app.DirectoryChanges{Names: []string{"db"}})
	h.await("automatic refresh attempted diff reload", func() bool {
		return kernel.baseCalls.Load() > 0 && diffTab.err != "" && !target.state.loading
	})
	h.settleChain()
	if errs := loggedEvents(logger, operationFailedEvent); len(errs) != 0 {
		t.Fatalf("automatic diff reload must not log ERROR operation_failed: %+v", errs)
	}
	bgFails := loggedEvents(logger, backgroundFailedEvent)
	if !slices.ContainsFunc(bgFails, func(e core.LogEvent) bool { return e.Fields["operation"] == "vcs_diff" }) {
		t.Fatalf("expected vcs_diff background_operation_failed, got %+v", bgFails)
	}
}

func TestVcsMetadataWatchPromotesMissingDirAndMixedMatchers(t *testing.T) {
	mixedManifest := strings.Replace(vcsFixtureManifest,
		`"metadataPaths": [".fakevcs/db"]`,
		`"metadataPaths": [".fakevcs", ".fakevcs/locks", ".fakevcs/nested/aux.db"]`,
		1,
	)
	dir := t.TempDir()
	fakeDir := filepath.Join(dir, ".fakevcs")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeDir, "count_status.txt"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, nil, nil)
	installedManifest := filepath.Join(h.app.plugins.Root, "dev.lithe.test.provider-tests", "1.0.0", "plugin.json")
	if err := os.WriteFile(installedManifest, []byte(mixedManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.reloadPluginLanguages()
	h.settle()
	h.open(dir)
	p := h.app.project

	zero := time.Duration(0)
	_, watchForDir := installVcsStubWatches(t, h, p, nil, &zero, &zero)
	h.app.syncVcsObservation(p)
	awaitVcsWatchesInstalled(t, h, p, 1)

	openVcsWindowAndAwaitInitialStatus(t, h, p)

	// .fakevcs watch combines matchAll + resyncEntries=["locks", "nested"].
	// Ordinary writes inside .fakevcs refresh status without triggering resync.
	fakeWatch := watchForDir(fakeDir)
	fakeWatch.push(app.DirectoryChanges{Names: []string{"regular.tmp"}})
	h.await("matchAll refreshed status", func() bool {
		return readStatusCount(t, fakeDir) == "2" && !p.vcs.views[vcsFixtureID].roots[""].loading
	})
	if len(p.vcs.observe.watches) != 1 || fakeWatch.isClosed() {
		t.Fatal("unrelated write should not have replaced single .fakevcs watch")
	}

	// Delayed creation of both .fakevcs/locks directory and .fakevcs/nested/aux.db promotes
	// dedicated directory watches even though .fakevcs already had matchAll.
	locksDir := filepath.Join(fakeDir, "locks")
	nestedDir := filepath.Join(fakeDir, "nested")
	if err := os.MkdirAll(locksDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(nestedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedDir, "aux.db"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeWatch.push(app.DirectoryChanges{Names: []string{"locks", "nested"}})
	awaitVcsWatchesInstalled(t, h, p, 3)

	locksWatch := watchForDir(locksDir)
	nestedWatch := watchForDir(nestedDir)
	if locksWatch == nil || nestedWatch == nil {
		t.Fatalf("missing promoted watches: locks=%v nested=%v", locksWatch, nestedWatch)
	}

	countBeforeLocks := readStatusCount(t, fakeDir)
	locksWatch.push(app.DirectoryChanges{Names: []string{"write.lock"}})
	h.await("promoted missing dir watch triggered refresh", func() bool {
		return readStatusCount(t, fakeDir) != countBeforeLocks && !p.vcs.views[vcsFixtureID].roots[""].loading
	})

	countBeforeWal := readStatusCount(t, fakeDir)
	nestedWatch.push(app.DirectoryChanges{Names: []string{"aux.db-wal"}})
	h.await("promoted aux.db SQLite companion triggered refresh", func() bool {
		return readStatusCount(t, fakeDir) != countBeforeWal && !p.vcs.views[vcsFixtureID].roots[""].loading
	})
}

func TestVcsWorkspaceMarkerWatchDetectsParentRemovalAndSecondMarker(t *testing.T) {
	dualManifest := `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.provider-tests",
  "displayName": "VCS Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"vcsProviders": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.vcs"],
  "activationEvents": ["onVcsRoot:fakevcs", "onVcsRoot:othervcs"],
  "languages": [],
  "vcsProviders": [
    {
      "id": "fakevcs",
      "displayName": "Fake VCS",
      "detection": {"markers": [{"name": ".fakevcs", "type": "directory"}]},
      "metadataPaths": [".fakevcs/db"],
      "launch": {"kind": "packaged", "path": "provider"},
      "arguments": ["-test.run=^TestVcsProviderFixture$"],
      "mayUseNetwork": false
    },
    {
      "id": "othervcs",
      "displayName": "Other VCS",
      "detection": {"markers": [{"name": ".othervcs", "type": "directory"}]},
      "metadataPaths": [],
      "launch": {"kind": "packaged", "path": "provider"},
      "arguments": ["-test.run=^TestVcsProviderFixture$"],
      "mayUseNetwork": false
    }
  ]
}`
	dir := t.TempDir()
	for _, rel := range []string{"parent/a/.fakevcs", "parent/b/.fakevcs"} {
		if err := os.MkdirAll(filepath.Join(dir, rel), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, nil, nil)
	installedManifest := filepath.Join(h.app.plugins.Root, "dev.lithe.test.provider-tests", "1.0.0", "plugin.json")
	if err := os.WriteFile(installedManifest, []byte(dualManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.reloadPluginLanguages()
	h.settle()
	h.open(dir)
	p := h.app.project
	awaitStateWithin(t, h, 20*time.Second, "initial nested roots parent/a and parent/b detected", func() bool {
		return !p.vcs.detecting && p.vcs.detected && len(p.vcs.roots("fakevcs")) == 2
	})

	// Adding a second plugin VCS marker inside parent/a turns it ambiguous; writes inside
	// .othervcs while ambiguous do not redetect.
	secondMarker := filepath.Join(dir, "parent", "a", ".othervcs")
	if err := os.MkdirAll(secondMarker, 0o700); err != nil {
		t.Fatal(err)
	}
	h.app.observeVcsWorkspaceChanges(p, []string{"parent/a/.othervcs"}, false)
	h.await("second marker turned parent/a ambiguous", func() bool {
		return !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 1 && len(p.vcs.detection.Ambiguous) == 1 && p.vcs.detection.Ambiguous[0].ID == "parent/a"
	})
	ambigGen := p.vcs.generation
	h.app.observeVcsWorkspaceChanges(p, []string{"parent/a/.othervcs/db"}, false)
	h.settleChain()
	if p.vcs.generation != ambigGen {
		t.Fatalf("spurious redetection inside ambiguous marker: gen=%d, want %d", p.vcs.generation, ambigGen)
	}

	// Adding .git inside unmapped parent/b moves it to ambiguous; .git/HEAD writes then stay
	// quiet until .git itself is removed.
	gitDir := filepath.Join(dir, "parent", "b", ".git")
	if err := os.MkdirAll(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	h.app.observeVcsWorkspaceChanges(p, []string{"parent/b/.git"}, false)
	h.await("adding .git moved parent/b to ambiguous", func() bool {
		return !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 0 && len(p.vcs.detection.Ambiguous) == 2
	})
	gitAmbigGen := p.vcs.generation
	h.app.observeVcsWorkspaceChanges(p, []string{"parent/b/.git/HEAD"}, false)
	h.settleChain()
	if p.vcs.generation != gitAmbigGen {
		t.Fatalf("spurious redetect on ambiguous .git/HEAD: gen=%d, want %d", p.vcs.generation, gitAmbigGen)
	}

	// Removing .othervcs and .git restores both fakevcs roots cleanly.
	if err := os.RemoveAll(secondMarker); err != nil {
		t.Fatal(err)
	}
	h.app.observeVcsWorkspaceChanges(p, []string{"parent/a/.othervcs"}, false)
	h.await("removing second marker restored parent/a", func() bool {
		return !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 1 && len(p.vcs.detection.Ambiguous) == 1
	})
	if err := os.RemoveAll(gitDir); err != nil {
		t.Fatal(err)
	}
	h.app.observeVcsWorkspaceChanges(p, []string{"parent/b/.git"}, false)
	h.await("removing .git restored parent/b", func() bool {
		return !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 2 && len(p.vcs.detection.Ambiguous) == 0
	})

	// Removing ancestor directory "parent" when OS reports only "parent" triggers redetect and
	// clears both descendant roots.
	if err := os.RemoveAll(filepath.Join(dir, "parent")); err != nil {
		t.Fatal(err)
	}
	h.app.observeVcsWorkspaceChanges(p, []string{"parent"}, false)
	h.await("ancestor deletion cleared nested roots", func() bool {
		return !p.vcs.detecting && len(p.vcs.roots("fakevcs")) == 0 && len(p.vcs.observe.watches) == 0
	})
}
