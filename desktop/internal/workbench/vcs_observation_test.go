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

func awaitVcsWatchesInstalled(t *testing.T, h *harness, p *project, wantCount int) {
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
	h.settleChain()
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
		if !fileMatcher.matches(match, false) {
			t.Fatalf("expected file matcher to match %q", match)
		}
	}
	for _, miss := range []string{"wc.db.bak", "status_count.txt", "entries-wal.tmp", "."} {
		if fileMatcher.matches(miss, false) {
			t.Fatalf("did not expect file matcher to match %q", miss)
		}
	}
	if !fileMatcher.matches("WC.DB-WAL", true) || fileMatcher.matches("WC.DB-WAL", false) {
		t.Fatal("unexpected case-sensitivity behavior on file matcher")
	}

	parentMatcher := vcsWatchMatcher{key: vcsRootKey{vcs: "fakevcs"}, entries: []string{"nested"}, triggerResync: true}
	if !parentMatcher.matches("nested", false) || parentMatcher.matches("nested-wal", false) {
		t.Fatal("triggerResync matcher must match exact directory segment only, not SQLite companions")
	}

	allMatcher := vcsWatchMatcher{key: vcsRootKey{vcs: "fakevcs"}, matchAll: true}
	if !allMatcher.matches("anything", false) || allMatcher.matches("", false) {
		t.Fatal("unexpected matchAll behavior")
	}

	rootID, markerRel, exact, ok := vcsWorkspaceMarkerCandidate(".fakevcs", []string{".fakevcs"}, false)
	if !ok || rootID != "" || markerRel != ".fakevcs" || !exact {
		t.Fatalf("workspace marker = (%q, %q, %v, %v)", rootID, markerRel, exact, ok)
	}
	rootID, markerRel, exact, ok = vcsWorkspaceMarkerCandidate("sub/.fakevcs/wc.db", []string{".fakevcs"}, false)
	if !ok || rootID != "sub" || markerRel != "sub/.fakevcs" || exact {
		t.Fatalf("nested child = (%q, %q, %v, %v)", rootID, markerRel, exact, ok)
	}
	if _, _, _, ok := vcsWorkspaceMarkerCandidate("src/main.go", []string{".fakevcs"}, false); ok {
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
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.await("root status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[""]
		return st != nil && !st.loading && st.status != nil
	})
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

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.await("initial status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		return view != nil && view.roots[""] != nil && !view.roots[""].loading && view.roots[""].status != nil
	})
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

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.await("initial status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		return view != nil && view.roots[""] != nil && !view.roots[""].loading && view.roots[""].status != nil
	})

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
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	h.await("initial status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		return view != nil && view.roots[""] != nil && !view.roots[""].loading && view.roots[""].status != nil
	})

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
	if !h.shows("r9") || !h.shows(i18n.Shared(h.app.language(), "native.added")) {
		t.Fatalf("expected refreshed r9 and Added row in UI, got revision=%v change=%+v", state.status.Head.Revision, state.change("src/updated.txt"))
	}
}
