package settingswindow

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
)

func indexOf(ids ...string) marketplace.Snapshot {
	plugins := make([]core.MarketplacePlugin, len(ids))
	for i, id := range ids {
		plugins[i] = core.MarketplacePlugin{ID: id, Name: id}
	}
	return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: plugins}}
}

func TestMarketplaceBundledOfficial(t *testing.T) {
	const id = "dev.lithe.test.local"
	local := core.MarketplacePlugin{ID: id, Name: "Local", Bundled: true, Availability: core.MarketplaceAvailability{Status: "available", Version: "1.0.0"}}
	offline := true
	var installed core.MarketplacePlugin
	w := newWindow(NewController(Options{
		MarketplaceBundled: []core.MarketplacePlugin{local},
		Marketplace:        func(context.Context) (marketplace.Snapshot, error) { return indexOf(id), nil },
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) {
			if offline {
				return marketplace.Snapshot{}, errors.New("offline")
			}
			remote := indexOf(id, "dev.lithe.test.remote")
			remote.Index.Plugins[0].Availability = core.MarketplaceAvailability{Status: "available", Version: "2.0.0"}
			remote.Index.Plugins[0].Versions = []core.MarketplaceVersion{{Version: "2.0.0"}, {Version: "1.0.0"}}
			return remote, nil
		},
		InstallPlugin: func(p core.MarketplacePlugin, feedback PluginInstallFeedback) { installed = p; feedback.Preparing() },
	}), Values{})
	w.sess.page, w.pluginTab = pagePlugins, pluginTabMarketplace
	w.market.chooseSource(1)
	if w.market.status != marketReady || w.market.selected != id {
		t.Fatal("blocked on remote index")
	}
	d := openWindow(t, w)
	d.until("offline fallback", func() bool { return !w.market.active })
	if w.market.status != marketReady || w.market.selected != id {
		t.Fatal("lost offline listing")
	}
	d.click(i18n.Shared(w.marketLanguage(), "desktop.marketplace.install"))
	d.until("local review", func() bool { return installed.Bundled })
	if w.install.marketplace || w.install.download != nil {
		t.Fatal("offered a download for a local package")
	}
	w.dismissPluginInstall()
	offline = false
	w.market.start()
	d.until("remote supplement", func() bool { return !w.market.active })
	if plugins := w.market.snapshot.Index.Plugins; len(plugins) != 2 || plugins[0].Bundled || !newerOffered(plugins[0], "1.0.0") || plugins[1].Bundled {
		t.Fatal("remote update hidden", plugins)
	}
	installed = core.MarketplacePlugin{}
	d.click(i18n.Shared(w.marketLanguage(), "desktop.marketplace.installBundled"))
	d.until("explicit local alternative", func() bool { return installed.Bundled && installed.Availability.Version == "1.0.0" })
	w.dismissPluginInstall()
	w.market.chooseSource(0)
	d.until("community only", func() bool { return !w.market.active })
	if plugins := w.market.snapshot.Index.Plugins; len(plugins) != 1 || plugins[0].Bundled {
		t.Fatal(plugins)
	}
}

func TestMarketplaceSourceSwitchCancelsAndIgnoresLateResult(t *testing.T) {
	started, release, oldDone := make(chan struct{}), make(chan struct{}), make(chan bool, 1)
	var once sync.Once
	releaseOld := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseOld)
	w := newWindow(NewController(Options{
		Marketplace: func(ctx context.Context) (marketplace.Snapshot, error) {
			close(started)
			<-release // A transport can finish after cancellation; the request must still lose.
			oldDone <- ctx.Err() != nil
			return indexOf("community"), nil
		},
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) { return indexOf("official"), nil },
	}), Values{})
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	d := openWindow(t, w)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("community fetch did not start")
	}
	w.market.chooseSource(1)
	d.until("the official index", func() bool { return w.market.status == marketReady && w.market.selected == "official" })
	if w.market.source != 1 {
		t.Fatalf("selected source=%d plugin=%q", w.market.source, w.market.selected)
	}
	releaseOld()
	select {
	case cancelled := <-oldDone:
		if !cancelled {
			t.Fatal("old fetch was not cancelled")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled community fetch did not finish")
	}
	for range 3 {
		time.Sleep(5 * time.Millisecond)
		w.inv.Invalidate()
		d.pump()
	}
	if w.market.source != 1 || w.market.selected != "official" {
		t.Fatal("late community result replaced the official index")
	}
}

func TestMarketplaceReportsDiscardedSourceFailure(t *testing.T) {
	want := errors.New("source failed")
	reported := make(chan error, 1)
	started := make(chan struct{})
	w := newWindow(NewController(Options{
		Marketplace: func(ctx context.Context) (marketplace.Snapshot, error) {
			close(started)
			<-ctx.Done()
			return marketplace.Snapshot{}, want
		},
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) { return indexOf("official"), nil },
		MarketplaceError:    func(err error) { reported <- err },
	}), Values{})
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	d := openWindow(t, w)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("community fetch did not start")
	}
	w.market.chooseSource(1)
	d.until("the official index", func() bool { return w.market.status == marketReady })
	select {
	case err := <-reported:
		if !errors.Is(err, want) {
			t.Fatalf("discarded failure = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the failure of the replaced source was not reported")
	}
}

// Rapid switching keeps one fetch per source in flight: a request replaced before it ended
// is cancelled by its effect, and the source chosen last is the one that ends up shown.
func TestMarketplaceRapidSwitchingKeepsOneFetchPerSource(t *testing.T) {
	// A cancelled fetch returns on its own goroutine's schedule, so how many goroutines are
	// still inside the transport says nothing about the effect. What the effect owns is that
	// at most one fetch per source is not yet cancelled when another one starts.
	var mu sync.Mutex
	var live [2]map[int]context.Context
	var serial int
	var peak [2]int
	var total atomic.Int32
	fetch := func(source int, id string) func(context.Context) (marketplace.Snapshot, error) {
		return func(ctx context.Context) (marketplace.Snapshot, error) {
			total.Add(1)
			mu.Lock()
			if live[source] == nil {
				live[source] = map[int]context.Context{}
			}
			serial++
			me := serial
			live[source][me] = ctx
			defer func() {
				mu.Lock()
				delete(live[source], me)
				mu.Unlock()
			}()
			uncancelled := 0
			for _, other := range live[source] {
				if other.Err() == nil {
					uncancelled++
				}
			}
			peak[source] = max(peak[source], uncancelled)
			mu.Unlock()
			select {
			case <-ctx.Done():
				return marketplace.Snapshot{}, ctx.Err()
			case <-time.After(30 * time.Millisecond):
				return indexOf(id), nil
			}
		}
	}
	w := newWindow(NewController(Options{Marketplace: fetch(0, "community"), MarketplaceOfficial: fetch(1, "official")}), Values{})
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	d := openWindow(t, w)
	for _, source := range []int{1, 0, 1, 0, 1} {
		w.market.chooseSource(source)
		w.inv.Invalidate()
		d.pump()
	}
	d.until("the last source", func() bool { return w.market.status == marketReady && w.market.selected == "official" })
	mu.Lock()
	community, official := peak[0], peak[1]
	mu.Unlock()
	if community > 1 || official > 1 {
		t.Fatalf("uncancelled fetches at once: community %d, official %d", community, official)
	}
	if w.market.source != 1 {
		t.Fatalf("final source = %d", w.market.source)
	}
}

func TestMarketplaceFetchIsLazyAndCloseCancels(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	w := newWindow(NewController(Options{Marketplace: func(ctx context.Context) (marketplace.Snapshot, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return marketplace.Snapshot{}, ctx.Err()
	}}), Values{})
	d := openWindow(t, w)
	select {
	case <-started:
		t.Fatal("marketplace fetched before opening")
	default:
	}
	w.pluginTab = pluginTabMarketplace
	w.requestPage(pagePlugins)
	d.pump()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("marketplace did not start")
	}
	// An open marketplace page starts its fetch again, so it is closed as the page is left.
	w.market.close()
	w.sess.page = pageGeneral
	w.inv.Invalidate()
	d.pump()
	stopsWithin(t, stopped, "the marketplace fetch")
	if w.market.status != marketIdle {
		t.Fatalf("closed state = %v", w.market.status)
	}
}

func TestMarketplaceSelectionSurvivesRefresh(t *testing.T) {
	m := newMarketplaceState(nil)
	m.apply(indexOf("a", "b"), nil)
	m.selected = "b"
	m.apply(indexOf("c", "b"), nil)
	if m.selected != "b" {
		t.Fatalf("selection = %q", m.selected)
	}
	if i := m.index[m.selected]; i != 1 || m.snapshot.Index.Plugins[i].ID != "b" {
		t.Fatal("refreshed selection points at the wrong plugin")
	}
	m.apply(indexOf("c"), nil)
	if m.selected != "c" {
		t.Fatalf("removed selection = %q", m.selected)
	}
}

func TestMarketplaceReadyOnlyForAcceptedSnapshot(t *testing.T) {
	ready := 0
	w := newWindow(NewController(Options{MarketplaceReady: func() { ready++ }}), Values{})
	w.market.status = marketReady
	w.reportMarket(false, nil)
	w.reportMarket(true, context.Canceled)
	if ready != 0 {
		t.Fatal("unfinished or failed refresh reported ready")
	}
	w.reportMarket(true, nil)
	if ready != 1 {
		t.Fatal("accepted snapshot not reported")
	}
}

func TestMarketplaceReportsRejectedEntries(t *testing.T) {
	var count atomic.Int32
	w := newWindow(NewController(Options{
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			return marketplace.Snapshot{Index: core.MarketplaceIndex{Rejected: []core.MarketplaceEntryRejection{{}}}}, nil
		},
		MarketplaceRejected: func(n int) { count.Add(int32(n)) },
	}), Values{})
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	d := openWindow(t, w)
	d.until("the index", func() bool { return w.market.status == marketReady })
	for range 3 {
		w.inv.Invalidate()
		d.pump()
	}
	if count.Load() != 1 {
		t.Fatalf("reported %d rejected entries, want one", count.Load())
	}
}

func TestInstalledMarketplaceSourceWorksWithoutRemoteFetch(t *testing.T) {
	w := newWindow(NewController(Options{
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			t.Error("offline installed source requested a remote index")
			return marketplace.Snapshot{}, errors.New("offline")
		},
		MarketplaceInstalled: func(context.Context) (marketplace.Snapshot, error) {
			return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: "local", Name: "Local", LatestVersion: "0.10.0"}}}}, nil
		},
	}), Values{})
	w.market.chooseSource(2)
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	d := openWindow(t, w)
	d.until("the installed index", func() bool { return w.market.status == marketReady })
	if w.market.source != 2 || w.market.selected != "local" {
		t.Fatalf("installed source=%d status=%d selected=%q error=%v", w.market.source, w.market.status, w.market.selected, w.market.err)
	}
}

func TestMarketplaceRefreshesStalePluginsInTheBackground(t *testing.T) {
	var calls, reported atomic.Int32
	var fail atomic.Bool
	w := newWindow(NewController(Options{
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			n := calls.Add(1)
			if n > 1 && fail.Load() {
				return marketplace.Snapshot{}, errors.New("store unreachable")
			}
			return indexOf(fmt.Sprintf("v%d", n)), nil
		},
		MarketplaceError: func(error) { reported.Add(1) },
	}), Values{})
	var clock atomic.Int64
	clock.Store(time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC).UnixNano())
	w.market.now = func() time.Time { return time.Unix(0, clock.Load()) }
	later := func() { clock.Add(int64(marketStaleAfter)) }
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	d := openWindow(t, w)
	d.until("the first index", func() bool { return w.market.status == marketReady })
	shown := func() string { return w.market.snapshot.Index.Plugins[0].ID }
	reenter := func() {
		w.sess.page = pageGeneral
		w.inv.Invalidate()
		d.pump()
		w.sess.page = pagePlugins
		w.inv.Invalidate()
		d.pump()
	}

	// Plugins read less than marketStaleAfter ago are not read again.
	reenter()
	if calls.Load() != 1 || w.market.active {
		t.Fatalf("fresh plugins were read again: %d fetches", calls.Load())
	}

	// Stale ones are, while the page keeps showing them.
	later()
	reenter()
	if !w.market.active || w.market.status != marketReady || shown() != "v1" {
		t.Fatalf("refresh: active=%v status=%v shown=%s", w.market.active, w.market.status, shown())
	}
	d.until("the refreshed index", func() bool { return shown() == "v2" })

	// Raising the window asks too; a refresh that fails keeps the plugins and is reported.
	later()
	fail.Store(true)
	w.raised.Store(true)
	w.inv.Invalidate()
	d.pump()
	d.until("the failed refresh", func() bool { return !w.market.active })
	if calls.Load() != 3 || w.market.status != marketReady || shown() != "v2" || reported.Load() != 1 {
		t.Fatalf("failed refresh: %d fetches, status=%v shown=%s reported=%d", calls.Load(), w.market.status, shown(), reported.Load())
	}
}

func TestMarketplaceAggregateFetchesConcurrentlyAndPreservesOrder(t *testing.T) {
	started := make(chan string, 3)
	release := make(chan struct{})
	waitBarrier := func(ctx context.Context, name string) error {
		started <- name
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	errOfficial := errors.New("official failed")
	run := aggregateRun([]namedRun{
		{name: "", run: func(ctx context.Context) (marketResult, error) {
			if err := waitBarrier(ctx, "community"); err != nil {
				return marketResult{}, err
			}
			return marketResult{snapshot: marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{
				{ID: "dup", Name: "Community Dup"},
				{ID: "unrev", Name: "Community Unreviewed", Unreviewed: true},
				{ID: "comm", Name: "Community Only"},
			}}}}, nil
		}},
		{name: "official", run: func(ctx context.Context) (marketResult, error) {
			if err := waitBarrier(ctx, "official"); err != nil {
				return marketResult{}, err
			}
			return marketResult{}, errOfficial
		}},
		{name: "https://example.test/index.json", run: func(ctx context.Context) (marketResult, error) {
			if err := waitBarrier(ctx, "custom"); err != nil {
				return marketResult{}, err
			}
			return marketResult{snapshot: marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{
				{ID: "dup", Name: "Custom Dup"},
				{ID: "unrev", Name: "Custom Reviewed"},
				{ID: "custom", Name: "Custom Only"},
			}}}}, nil
		}},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var releaseOnce sync.Once
	releaseAll := func() { releaseOnce.Do(func() { close(release) }) }
	done := make(chan struct {
		result marketResult
		err    error
	}, 1)
	go func() {
		res, err := run(ctx)
		done <- struct {
			result marketResult
			err    error
		}{res, err}
	}()
	finished := false
	defer func() {
		cancel()
		releaseAll()
		if !finished {
			<-done
		}
	}()

	seen := map[string]bool{}
	for range 3 {
		select {
		case name := <-started:
			seen[name] = true
		case <-ctx.Done():
			t.Fatalf("sources did not start concurrently; started=%v", seen)
		}
	}
	releaseAll()

	got := <-done
	finished = true
	if got.err != nil {
		t.Fatalf("aggregateRun error = %v", got.err)
	}
	var ids []string
	for _, p := range got.result.snapshot.Index.Plugins {
		ids = append(ids, p.ID)
	}
	wantIDs := []string{"dup", "comm", "unrev", "custom"}
	if fmt.Sprint(ids) != fmt.Sprint(wantIDs) {
		t.Fatalf("merged IDs = %v, want %v", ids, wantIDs)
	}
	if got.result.snapshot.Index.Plugins[0].Name != "Community Dup" {
		t.Fatalf("duplicate winner = %q, want Community Dup", got.result.snapshot.Index.Plugins[0].Name)
	}
	if got.result.snapshot.Index.Plugins[2].Name != "Custom Reviewed" {
		t.Fatalf("reviewed plugin must beat unreviewed: got %q", got.result.snapshot.Index.Plugins[2].Name)
	}
	if len(got.result.failures) != 1 || got.result.failures[0].name != "official" || !errors.Is(got.result.failures[0].err, errOfficial) {
		t.Fatalf("failures = %+v, want official failure", got.result.failures)
	}
}

func TestMarketplaceAggregateBundledOfficialFallsBackQuietlyAndLogs(t *testing.T) {
	remoteErr := errors.New("official remote timeout")
	var mu sync.Mutex
	var logged []error
	w := newWindow(NewController(Options{
		MarketplaceBundled: []core.MarketplacePlugin{
			{ID: "dev.lithe.test.bundled", Name: "Bundled Official", Bundled: true},
		},
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			return indexOf("community.one"), nil
		},
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) {
			return marketplace.Snapshot{}, remoteErr
		},
		MarketplaceError: func(err error) {
			mu.Lock()
			logged = append(logged, err)
			mu.Unlock()
		},
	}), Values{})
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	w.market.chooseSource(w.market.aggregateSource())
	d := openWindow(t, w)
	d.until("aggregate index", func() bool { return w.market.status == marketReady })
	if len(w.market.failures) != 0 {
		t.Fatalf("expected no source-unavailable banner when bundled official is present, got %+v", w.market.failures)
	}
	if _, ok := w.market.index["community.one"]; !ok {
		t.Fatal("community plugin missing from aggregate")
	}
	if _, ok := w.market.index["dev.lithe.test.bundled"]; !ok {
		t.Fatal("bundled official plugin missing from aggregate")
	}
	mu.Lock()
	gotLogged := append([]error(nil), logged...)
	mu.Unlock()
	if len(gotLogged) != 1 || !errors.Is(gotLogged[0], remoteErr) {
		t.Fatalf("logged errors = %v, want [%v]", gotLogged, remoteErr)
	}
}

func TestMarketplaceAggregatePartialFailureLogsError(t *testing.T) {
	remoteErr := errors.New("official unreachable")
	var mu sync.Mutex
	var logged []error
	w := newWindow(NewController(Options{
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			return indexOf("community.one"), nil
		},
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) {
			return marketplace.Snapshot{}, remoteErr
		},
		MarketplaceError: func(err error) {
			mu.Lock()
			logged = append(logged, err)
			mu.Unlock()
		},
	}), Values{})
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	w.market.chooseSource(w.market.aggregateSource())
	d := openWindow(t, w)
	d.until("aggregate index", func() bool { return w.market.status == marketReady })
	if len(w.market.failures) != 1 || w.market.failures[0].name != "official" {
		t.Fatalf("failures = %+v, want official failure", w.market.failures)
	}
	mu.Lock()
	gotLogged := append([]error(nil), logged...)
	mu.Unlock()
	if len(gotLogged) != 1 || !errors.Is(gotLogged[0], remoteErr) {
		t.Fatalf("logged errors = %v, want [%v]", gotLogged, remoteErr)
	}
	w.market.chooseSource(0)
	if len(w.market.failures) != 0 {
		t.Fatalf("switching source left stale failures: %+v", w.market.failures)
	}
}

func TestMarketplaceAggregateAllSourcesFailLogsEveryError(t *testing.T) {
	errCommunity := errors.New("community down")
	errOfficial := errors.New("official down")
	var mu sync.Mutex
	var logged []error
	w := newWindow(NewController(Options{
		Marketplace: func(context.Context) (marketplace.Snapshot, error) {
			return marketplace.Snapshot{}, errCommunity
		},
		MarketplaceOfficial: func(context.Context) (marketplace.Snapshot, error) {
			return marketplace.Snapshot{}, errOfficial
		},
		MarketplaceError: func(err error) {
			mu.Lock()
			logged = append(logged, err)
			mu.Unlock()
		},
	}), Values{})
	w.sess.page = pagePlugins
	w.pluginTab = pluginTabMarketplace
	w.market.chooseSource(w.market.aggregateSource())
	d := openWindow(t, w)
	d.until("aggregate failure", func() bool { return w.market.status == marketFailed })
	mu.Lock()
	gotLogged := append([]error(nil), logged...)
	mu.Unlock()
	if len(gotLogged) != 2 || !errors.Is(gotLogged[0], errCommunity) || !errors.Is(gotLogged[1], errOfficial) {
		t.Fatalf("logged errors = %v, want [%v %v]", gotLogged, errCommunity, errOfficial)
	}
}

func TestMarketplaceAggregateBundledOfficialCancelsCleanly(t *testing.T) {
	m := newMarketplaceState(func(context.Context) (marketplace.Snapshot, error) {
		return indexOf("community.one"), nil
	})
	m.bundled = []core.MarketplacePlugin{{ID: "dev.lithe.test.bundled", Name: "Bundled", Bundled: true}}
	m.official = func(ctx context.Context) (marketplace.Snapshot, error) {
		return marketplace.Snapshot{}, context.Canceled
	}
	m.buildEffects()
	run := m.runs[m.aggregateSource()]
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := run(ctx)
	if err != nil {
		t.Fatalf("aggregateRun error = %v, want nil (community succeeded)", err)
	}
	if len(res.backgroundErrors) != 0 {
		t.Fatalf("cancellation must not record backgroundErrors, got %v", res.backgroundErrors)
	}
	if len(res.failures) != 1 || !errors.Is(res.failures[0].err, context.Canceled) {
		t.Fatalf("expected official cancellation in failures, got %+v", res.failures)
	}
}
