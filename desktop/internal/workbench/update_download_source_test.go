package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	appupdate "github.com/vivaui/viva/update"
)

type gatedUpdateSource struct {
	mu          sync.Mutex
	feed        *appupdate.Feed
	checkErr    error
	archive     string
	downloadErr error
	onCheck     func(context.Context) (*appupdate.Feed, error)
}

func (g *gatedUpdateSource) Check(ctx context.Context) (*appupdate.Feed, error) {
	if g.onCheck != nil {
		return g.onCheck(ctx)
	}
	g.mu.Lock()
	feed, err := g.feed, g.checkErr
	g.mu.Unlock()
	return feed, err
}

func (g *gatedUpdateSource) Download(ctx context.Context, _ appupdate.Asset, _ string, progress func(done, total int64)) (string, error) {
	g.mu.Lock()
	archive, err := g.archive, g.downloadErr
	g.mu.Unlock()
	return heldDownload(ctx, archive, err, progress)
}

func (g *gatedUpdateSource) DownloadPatch(ctx context.Context, _ appupdate.Asset, _ appupdate.Patch, _ string, progress func(done, total int64)) (string, error) {
	return heldDownload(ctx, "", errors.New("no patch"), progress)
}

func setupMirrorRaceHarness(t *testing.T, installed, version string, grace time.Duration, sources map[string]updateSource) (*harness, *treeRecordingLog) {
	t.Helper()
	h := newUpdateHarness(t, &fakeUpdateSource{})
	h.app.version = version
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	openUpdateSource(h, installed, func(target updateTarget) (updateSource, error) {
		if src, ok := sources[target.feedURL]; ok {
			return src, nil
		}
		return nil, errors.New("unexpected feed URL: " + target.feedURL)
	})
	h.app.updates.mu.Lock()
	h.app.updates.raceMirrors = true
	h.app.updates.raceGrace = grace
	h.app.updates.mu.Unlock()
	return h, logger
}

func TestAutoRaceFasterCNBWinsAndUpdatesNotes(t *testing.T) {
	ghCancelled := make(chan struct{})
	var cancelOnce sync.Once
	sources := map[string]updateSource{
		buildinfo.DefaultFeedURL(buildinfo.ChannelStable): &gatedUpdateSource{
			onCheck: func(ctx context.Context) (*appupdate.Feed, error) {
				<-ctx.Done()
				cancelOnce.Do(func() { close(ghCancelled) })
				return nil, ctx.Err()
			},
		},
		buildinfo.FeedURLForSource(buildinfo.ChannelStable, buildinfo.DownloadSourceCNB): &gatedUpdateSource{
			feed: updateFeed("0.8.0"),
		},
	}
	h, logger := setupMirrorRaceHarness(t, buildinfo.ChannelStable, "0.7.0", -1, sources)

	var notesURL string
	replaceUpdateNotes(t, func(_ context.Context, address string, _ int64) ([]byte, error) {
		notesURL = address
		return []byte("<!-- lithe-update-notes version=0.8.0 -->\nCNB notes"), nil
	})

	h.app.checkForUpdates(true)
	h.await("CNB win and notes", func() bool {
		st := h.app.updateStatus()
		return st.Available == "0.8.0" && !st.NotesLoading && st.Notes == "CNB notes"
	})

	select {
	case <-ghCancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("slower GitHub branch was not cancelled after CNB won")
	}

	st := h.app.updateStatus()
	if st.ResolvedDownloadSource != buildinfo.DownloadSourceCNB {
		t.Fatalf("ResolvedDownloadSource = %q, want %q", st.ResolvedDownloadSource, buildinfo.DownloadSourceCNB)
	}
	if wantNotes := "https://cnb.cool/lithe-idea/Lithe-IDEA/-/releases/download/desktop-update-feed/stable.notes.md"; notesURL != wantNotes {
		t.Fatalf("notesURL = %q, want %q", notesURL, wantNotes)
	}
	if events := loggedEvents(logger, backgroundFailedEvent); len(events) != 0 {
		t.Fatalf("expected no fallback error events on clean race win, got %+v", events)
	}
}

func TestAutoRaceNewerVersionWithinGraceWins(t *testing.T) {
	ghChecked := make(chan struct{})
	cnbRelease := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-cnbRelease:
		default:
			close(cnbRelease)
		}
	})

	sources := map[string]updateSource{
		buildinfo.DefaultFeedURL(buildinfo.ChannelStable): &gatedUpdateSource{
			onCheck: func(context.Context) (*appupdate.Feed, error) {
				close(ghChecked)
				return updateFeed("0.7.1"), nil
			},
		},
		buildinfo.FeedURLForSource(buildinfo.ChannelStable, buildinfo.DownloadSourceCNB): &gatedUpdateSource{
			onCheck: func(ctx context.Context) (*appupdate.Feed, error) {
				select {
				case <-cnbRelease:
					return updateFeed("0.7.2"), nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		},
	}
	h, _ := setupMirrorRaceHarness(t, buildinfo.ChannelStable, "0.7.0", 5*time.Second, sources)

	h.app.checkForUpdates(true)
	select {
	case <-ghChecked:
		close(cnbRelease)
	case <-time.After(5 * time.Second):
		t.Fatal("GitHub check did not run")
	}

	h.await("newer CNB release chosen within grace", func() bool {
		return h.app.updateStatus().Available == "0.7.2"
	})
	if got := h.app.updateStatus().ResolvedDownloadSource; got != buildinfo.DownloadSourceCNB {
		t.Fatalf("ResolvedDownloadSource = %q, want %q", got, buildinfo.DownloadSourceCNB)
	}
}

func TestAutoRaceLogsFallbackWhenOneMirrorFails(t *testing.T) {
	sources := map[string]updateSource{
		buildinfo.DefaultFeedURL(buildinfo.ChannelStable): &gatedUpdateSource{
			checkErr: errors.New("github unreachable"),
		},
		buildinfo.FeedURLForSource(buildinfo.ChannelStable, buildinfo.DownloadSourceCNB): &gatedUpdateSource{
			feed: updateFeed("0.8.0"),
		},
	}
	h, logger := setupMirrorRaceHarness(t, buildinfo.ChannelStable, "0.7.0", 5*time.Second, sources)

	h.app.checkForUpdates(true)
	h.await("CNB fallback after GitHub failure", func() bool {
		return h.app.updateStatus().Available == "0.8.0"
	})

	events := loggedEvents(logger, backgroundFailedEvent)
	if len(events) != 1 || events[0].Fields["operation"] != updateSourceFallbackOperation {
		t.Fatalf("expected 1 %q event, got %+v", updateSourceFallbackOperation, events)
	}
}

func TestAutoDownloadFallsBackToAlternateMirror(t *testing.T) {
	ghArchive := filepath.Join(t.TempDir(), "lithe-0.8.0.zip")
	if err := os.WriteFile(ghArchive, []byte("zip"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Both mirrors list the same version, so the race keeps whichever answers first. GitHub's
	// first check, the one in the race, answers only once the race has cancelled it: CNB always
	// wins, and the download looks GitHub up again when CNB's archive fails.
	var ghChecks atomic.Int32
	sources := map[string]updateSource{
		buildinfo.FeedURLForSource(buildinfo.ChannelStable, buildinfo.DownloadSourceCNB): &gatedUpdateSource{
			feed:        updateFeed("0.8.0"),
			downloadErr: errors.New("cnb download failed"),
		},
		buildinfo.DefaultFeedURL(buildinfo.ChannelStable): &gatedUpdateSource{
			archive: ghArchive,
			onCheck: func(ctx context.Context) (*appupdate.Feed, error) {
				if ghChecks.Add(1) == 1 {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return updateFeed("0.8.0"), nil
			},
		},
	}
	h, logger := setupMirrorRaceHarness(t, buildinfo.ChannelStable, "0.7.0", -1, sources)
	fakeInst := installFakes(t)

	h.app.checkForUpdates(true)
	h.await("available version found", func() bool {
		return h.app.updateStatus().Available == "0.8.0"
	})

	h.app.updateNow()
	h.await("fallback download installed", func() bool {
		fakeInst.mu.Lock()
		defer fakeInst.mu.Unlock()
		return len(fakeInst.installs) == 1
	})

	if got := h.app.updateStatus().ResolvedDownloadSource; got != buildinfo.DownloadSourceGitHub {
		t.Fatalf("ResolvedDownloadSource after download fallback = %q, want %q", got, buildinfo.DownloadSourceGitHub)
	}
	events := loggedEvents(logger, backgroundFailedEvent)
	found := false
	for _, ev := range events {
		if ev.Fields["operation"] == updateDownloadFallbackOperation {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected %q log event, got %+v", updateDownloadFallbackOperation, events)
	}
}

func TestExplicitDownloadSourcePersistsAndRoutesDownloadsURL(t *testing.T) {
	var seen []string
	sources := map[string]updateSource{
		buildinfo.CNBStableFeedURL: &gatedUpdateSource{
			onCheck: func(context.Context) (*appupdate.Feed, error) {
				seen = append(seen, buildinfo.CNBStableFeedURL)
				return updateFeed("0.8.0"), nil
			},
		},
		buildinfo.StableFeedURL: &gatedUpdateSource{
			onCheck: func(context.Context) (*appupdate.Feed, error) {
				seen = append(seen, buildinfo.StableFeedURL)
				return nil, nil
			},
		},
	}
	h, _ := setupMirrorRaceHarness(t, buildinfo.ChannelStable, "0.7.0", -1, sources)

	previousOpen := openURL
	var opened []string
	openURL = func(address string) error {
		opened = append(opened, address)
		return nil
	}
	t.Cleanup(func() { openURL = previousOpen })

	h.app.setDownloadSource(buildinfo.DownloadSourceCNB)
	h.await("CNB check completed", func() bool {
		return h.app.updateStatus().Available == "0.8.0"
	})

	if len(seen) != 1 || seen[0] != buildinfo.CNBStableFeedURL {
		t.Fatalf("expected only CNBStableFeedURL to be checked, got %v", seen)
	}
	saved := savedSettings(t, h)
	if saved.DownloadSource != buildinfo.DownloadSourceCNB {
		t.Fatalf("saved DownloadSource = %q, want %q", saved.DownloadSource, buildinfo.DownloadSourceCNB)
	}
	if restarted := newUpdater(saved); restarted.downloadSource != buildinfo.DownloadSourceCNB {
		t.Fatalf("restarted downloadSource = %q, want %q", restarted.downloadSource, buildinfo.DownloadSourceCNB)
	}

	h.app.openUpdateDownloads()
	if len(opened) != 1 || opened[0] != buildinfo.CNBDownloadsURL {
		t.Fatalf("opened downloads URL = %v, want %q", opened, buildinfo.CNBDownloadsURL)
	}
}

func TestMarketplaceMirrorPolicyTracksUpdaterDownloadSource(t *testing.T) {
	h := newUpdateHarness(t, &fakeUpdateSource{})
	h.app.setDownloadSource(buildinfo.DownloadSourceCNB)
	opts := h.app.marketplaceMirrorOptions()
	if opts.Mode != buildinfo.DownloadSourceCNB || opts.Preferred != buildinfo.DownloadSourceCNB {
		t.Fatalf("mirror options = %+v, want CNB", opts)
	}

	h.app.setDownloadSource(buildinfo.DownloadSourceAuto)
	opts = h.app.marketplaceMirrorOptions()
	opts.OnResolved(buildinfo.DownloadSourceCNB)
	h.settle()

	mode, resolved := h.app.downloadSourcePolicy()
	if mode != buildinfo.DownloadSourceAuto || resolved != buildinfo.DownloadSourceCNB {
		t.Fatalf("downloadSourcePolicy = (%q, %q), want (\"\", \"cnb\")", mode, resolved)
	}
	if st := h.app.updateStatus(); st.ResolvedDownloadSource != buildinfo.DownloadSourceCNB {
		t.Fatalf("ResolvedDownloadSource = %q, want %q", st.ResolvedDownloadSource, buildinfo.DownloadSourceCNB)
	}

	// Sanity check Core client compiles cleanly alongside workbench tests.
	_ = core.MarketplaceThirdParty
}
