package settingswindow

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// updatesPage is the About page's update card of a build packaged for installed, showing
// status as the test changes it, and recording what the card asked the updater to do.
type updatesPage struct {
	status          UpdateStatus
	switches        []string
	sources         []string
	downloadSources []string
	autoChecks      []bool
	openedURLs      []string
	checks          int
	cancels         int
	shown           int
	updates         int
}

func newUpdatesPage(t *testing.T, version string, status UpdateStatus) (*updatesPage, *windowDriver) {
	t.Helper()
	return newUpdatesPageWithValues(t, version, status, Values{})
}

func newUpdatesPageWithValues(t *testing.T, version string, status UpdateStatus, values Values) (*updatesPage, *windowDriver) {
	t.Helper()
	p := &updatesPage{status: status}
	if p.status.Channel == "" {
		p.status.Channel = p.status.Installed
	}
	p.status.Sources = nil
	for _, channel := range buildinfo.Channels {
		p.status.Sources = append(p.status.Sources, UpdateSource{Channel: channel, URL: buildinfo.FeedURLForSource(channel, p.status.effectiveDownloadSource())})
	}
	w := newWindow(NewController(Options{
		Version:             version,
		UpdateStatus:        func() UpdateStatus { return p.status },
		CheckForUpdates:     func() { p.checks++ },
		UpdateNow:           func() { p.updates++ },
		CancelUpdate:        func() { p.cancels++ },
		SetAutoCheckUpdates: func(on bool) { p.autoChecks = append(p.autoChecks, on) },
		ShowUpdate:          func() { p.shown++ },
		OpenURL:             func(address string) { p.openedURLs = append(p.openedURLs, address) },
		SetUpdateChannel: func(channel string, now, restore bool) {
			p.switches = append(p.switches, fmt.Sprintf("%s now=%v restore=%v", channel, now, restore))
			p.status.Channel = channel
		},
		SetUpdateSource: func(channel, address string) {
			p.sources = append(p.sources, channel+" "+address)
			for i := range p.status.Sources {
				if p.status.Sources[i].Channel == channel {
					p.status.Sources[i].Custom = address != ""
					p.status.Sources[i].URL = buildinfo.FeedURLForSource(channel, p.status.effectiveDownloadSource())
					if address != "" {
						p.status.Sources[i].URL = address
					}
				}
			}
		},
		SetDownloadSource: func(mode string) {
			p.downloadSources = append(p.downloadSources, mode)
			p.status.DownloadSource = mode
			p.status.ResolvedDownloadSource = mode
			for i := range p.status.Sources {
				if !p.status.Sources[i].Custom {
					p.status.Sources[i].URL = buildinfo.FeedURLForSource(p.status.Sources[i].Channel, p.status.effectiveDownloadSource())
				}
			}
		},
	}), values)
	w.sess.page = pageAbout
	return p, openWindow(t, w)
}

// showsWrapped reports whether the frame shows text, which may wrap over lines: the lines of
// the frame, joined with the space each break took, contain it.
func (d *windowDriver) showsWrapped(text string) bool {
	var lines []string
	for _, run := range d.driver.Snapshot().Texts {
		lines = append(lines, run.Value)
	}
	return strings.Contains(strings.Join(lines, " "), text)
}

// pick chooses channel in the page's channel list, by the entry the list shows for it.
func (d *windowDriver) pick(channel string) {
	d.t.Helper()
	d.click(i18n.Shared(i18n.English, "desktop.settings.updates.channel"))
	d.click(channelEntry(i18n.English, channel, d.w.ctrl.opts.UpdateStatus().Installed))
	d.pump()
}

// TestChannelListMarksTheBuildsOwnChannelAutomatic shows a stable build following its own
// channel: the list reads Automatic (Stable) and offers AutoBuild by name. Once the user has
// switched to AutoBuild, the list shows that explicit choice and no Automatic entry as the value.
func TestChannelListMarksTheBuildsOwnChannelAutomatic(t *testing.T) {
	_, d := newUpdatesPage(t, "0.7.0", UpdateStatus{Configured: true, Installed: buildinfo.ChannelStable, UpToDate: true})
	automatic := i18n.SharedFormat(i18n.English, "desktop.settings.updates.channelFollowsBuild", map[string]string{
		"channel": ChannelName(i18n.English, buildinfo.ChannelStable),
	})
	if automatic != "Automatic (Stable)" {
		t.Fatalf("the build's own channel reads %q, want Automatic (Stable)", automatic)
	}
	if !d.showsWrapped(automatic) {
		t.Fatalf("a build following its own channel shows no %q", automatic)
	}

	d.pick(buildinfo.ChannelAutoBuild)
	d.click(i18n.Shared(i18n.English, "desktop.settings.updates.toAutoBuild.confirm"))
	d.pump()
	if d.showsWrapped(automatic) {
		t.Fatalf("after switching to AutoBuild the list still shows %q as the value", automatic)
	}
	d.click(i18n.Shared(i18n.English, "desktop.settings.updates.channel"))
	d.pump()
	if !d.has(automatic) || !d.has(ChannelName(i18n.English, buildinfo.ChannelAutoBuild)) {
		t.Fatalf("the open list has %q = %v and AutoBuild = %v, want both entries",
			automatic, d.has(automatic), d.has(ChannelName(i18n.English, buildinfo.ChannelAutoBuild)))
	}
}

// TestSwitchingToAutoBuildAsksFirst picks AutoBuild on a stable build: a dialog says what
// AutoBuild is, Cancel keeps stable, and Confirm switches without anything else.
func TestSwitchingToAutoBuildAsksFirst(t *testing.T) {
	p, d := newUpdatesPage(t, "0.7.0", UpdateStatus{Configured: true, Installed: buildinfo.ChannelStable, UpToDate: true})
	title := i18n.Shared(i18n.English, "desktop.settings.updates.toAutoBuild.title")

	d.pick(buildinfo.ChannelAutoBuild)
	if !d.text(title) || len(p.switches) != 0 {
		t.Fatalf("picking AutoBuild shows the dialog %v and switched %v, want the dialog alone", d.text(title), p.switches)
	}
	d.click(d.w.text.Settings.Cancel)
	d.pump()
	if d.text(title) || len(p.switches) != 0 {
		t.Fatalf("Cancel left the dialog %v and switched %v, want neither", d.text(title), p.switches)
	}

	d.pick(buildinfo.ChannelAutoBuild)
	d.click(i18n.Shared(i18n.English, "desktop.settings.updates.toAutoBuild.confirm"))
	d.pump()
	if want := []string{"autobuild now=false restore=false"}; !slices.Equal(p.switches, want) || d.text(title) {
		t.Fatalf("Confirm switched %v with the dialog %v, want %v and the dialog closed", p.switches, d.text(title), want)
	}
}

// TestBackToStableWaitsOrSwitchesNow takes an AutoBuild build back to stable: the dialog
// offers to wait for the next stable release or take the latest at once, and to bring back the
// settings kept of stable, which stays off unless the user ticks it. Picking the build's own
// channel switches at once.
func TestBackToStableWaitsOrSwitchesNow(t *testing.T) {
	p, d := newUpdatesPage(t, "0.8.0-autobuild.20261116", UpdateStatus{
		Configured: true, Installed: buildinfo.ChannelAutoBuild, UpToDate: true, Restorable: []string{buildinfo.ChannelStable},
	})
	body := i18n.SharedFormat(i18n.English, "desktop.settings.updates.toStable.body", map[string]string{"version": "0.8.0"})
	restore := i18n.SharedFormat(i18n.English, "desktop.settings.updates.restore", map[string]string{
		"channel": ChannelName(i18n.English, buildinfo.ChannelStable),
	})

	d.pick(buildinfo.ChannelStable)
	if !d.showsWrapped(body) || !d.has(restore) {
		t.Fatalf("the dialog says %q = %v with the restore box %v, want both", body, d.showsWrapped(body), d.has(restore))
	}
	d.click(i18n.Shared(i18n.English, "desktop.settings.updates.toStable.wait"))
	d.pump()

	d.pick(buildinfo.ChannelAutoBuild)
	d.pick(buildinfo.ChannelStable)
	d.click(restore)
	d.pump()
	d.click(i18n.Shared(i18n.English, "desktop.settings.updates.toStable.now"))
	d.pump()
	want := []string{"stable now=false restore=false", "autobuild now=false restore=false", "stable now=true restore=true"}
	if !slices.Equal(p.switches, want) {
		t.Fatalf("the switches were %v, want %v", p.switches, want)
	}
}

// TestUpdateSourceSavesAndResets edits the channel's feed: an address that is not HTTPS is
// refused with a word, a good one is saved, and Reset puts the default back.
func TestUpdateSourceSavesAndResets(t *testing.T) {
	p, d := newUpdatesPage(t, "0.7.0", UpdateStatus{Configured: true, Installed: buildinfo.ChannelStable, UpToDate: true})
	field := i18n.SharedFormat(i18n.English, "desktop.settings.updates.source", map[string]string{
		"channel": ChannelName(i18n.English, buildinfo.ChannelStable),
	})
	save := i18n.Shared(i18n.English, "desktop.settings.updates.sourceSave")
	reset := i18n.Shared(i18n.English, "desktop.settings.updates.sourceReset")
	enter := func(address string) {
		t.Helper()
		d.click(field)
		if err := d.driver.SelectText(0, len([]rune(d.w.updates.source.Text()))); err != nil {
			t.Fatal(err)
		}
		d.typeText(address)
		d.pump()
	}
	if !d.text(i18n.SharedFormat(i18n.English, "desktop.settings.updates.sourceDefault", map[string]string{"repo": "1lck/Lithe-IDEA"})) {
		t.Fatal("the default feed is not said to be the project's")
	}
	if d.has(reset) {
		t.Fatal("the default feed offers Reset")
	}

	enter("http://feeds.example.com/stable.json")
	if !d.text(i18n.Shared(i18n.English, "desktop.settings.updates.sourceInvalid")) {
		t.Fatal("an address that is not HTTPS is not refused")
	}
	d.click(save)
	d.pump()
	if len(p.sources) != 0 {
		t.Fatalf("Save took the refused address: %v", p.sources)
	}

	enter("https://feeds.example.com/stable.json")
	d.click(save)
	d.pump()
	d.click(reset)
	d.pump()
	want := []string{"stable https://feeds.example.com/stable.json", "stable "}
	if !slices.Equal(p.sources, want) || d.w.updates.source.Text() != buildinfo.DefaultFeedURL(buildinfo.ChannelStable) {
		t.Fatalf("the sources set were %v and the field reads %q, want %v and the default back", p.sources, d.w.updates.source.Text(), want)
	}
}

// TestViewChangesOpensTheUpdateDialog finds a version on the page: its button opens the
// update dialog, which says what changed, instead of downloading it.
func TestViewChangesOpensTheUpdateDialog(t *testing.T) {
	p, d := newUpdatesPage(t, "0.7.0", UpdateStatus{Configured: true, Installed: buildinfo.ChannelStable, Available: "0.8.0"})
	d.click(i18n.Shared(i18n.English, "desktop.updates.viewChanges"))
	d.pump()
	if p.shown != 1 || p.updates != 0 {
		t.Fatalf("View Changes opened the dialog %d times and downloaded %d times, want the dialog once", p.shown, p.updates)
	}
}

// TestDownloadSourceShowsEffectiveValueAndSwitches verifies that Automatic always displays its
// resolved source and switching to CNB updates the displayed default feed URL.
func TestDownloadSourceShowsEffectiveValueAndSwitches(t *testing.T) {
	p, d := newUpdatesPage(t, "0.7.0", UpdateStatus{
		Configured:             true,
		Installed:              buildinfo.ChannelStable,
		UpToDate:               true,
		ResolvedDownloadSource: buildinfo.DownloadSourceCNB,
	})
	autoCNB := i18n.SharedFormat(i18n.English, "desktop.settings.updates.downloadSourceAuto", map[string]string{
		"source": i18n.Shared(i18n.English, "desktop.settings.updates.downloadSourceCNB"),
	})
	if !d.showsWrapped(autoCNB) {
		t.Fatalf("expected Automatic label %q to appear", autoCNB)
	}
	d.click(i18n.Shared(i18n.English, "desktop.settings.updates.downloadSource"))
	d.click(i18n.Shared(i18n.English, "desktop.settings.updates.downloadSourceCNB"))
	d.pump()
	if want := []string{buildinfo.DownloadSourceCNB}; !slices.Equal(p.downloadSources, want) {
		t.Fatalf("downloadSources = %v, want %v", p.downloadSources, want)
	}
	if d.w.updates.source.Text() != buildinfo.CNBStableFeedURL {
		t.Fatalf("feed field = %q, want %q", d.w.updates.source.Text(), buildinfo.CNBStableFeedURL)
	}
	if !d.text(i18n.SharedFormat(i18n.English, "desktop.settings.updates.sourceDefault", map[string]string{"repo": "cnb.cool"})) {
		t.Fatal("expected default feed label to show cnb.cool")
	}
}

// TestUpdatesCardLocalAndUnconfiguredStates checks that local development builds and
// builds without update keys show only their explanatory text and omit update controls.
func TestUpdatesCardLocalAndUnconfiguredStates(t *testing.T) {
	t.Run("local", func(t *testing.T) {
		_, d := newUpdatesPage(t, "0.7.0", UpdateStatus{Local: true, Configured: false})
		if !d.showsWrapped(i18n.Shared(i18n.English, "desktop.settings.updates.local")) {
			t.Fatal("local build notice not shown")
		}
		if d.has(i18n.Shared(i18n.English, "desktop.settings.updates.check")) || d.has(i18n.Shared(i18n.English, "desktop.settings.updates.auto")) {
			t.Fatal("local build should not offer Check Now or automatic updates switch")
		}
	})
	t.Run("unconfigured", func(t *testing.T) {
		_, d := newUpdatesPage(t, "0.7.0", UpdateStatus{Local: false, Configured: false, Installed: buildinfo.ChannelStable})
		if !d.showsWrapped(i18n.Shared(i18n.English, "desktop.settings.updates.notConfigured")) {
			t.Fatal("unconfigured build notice not shown")
		}
		if d.has(i18n.Shared(i18n.English, "desktop.settings.updates.check")) || d.has(i18n.Shared(i18n.English, "desktop.settings.updates.auto")) {
			t.Fatal("unconfigured build should not offer Check Now or automatic updates switch")
		}
	})
}

// TestUpdatesCardAutoCheckCheckNowCancelAndReadyControls drives the remaining About-page
// update card controls across idle, checking, downloading, applying, ready, and manual/error
// states.
func TestUpdatesCardAutoCheckCheckNowCancelAndReadyControls(t *testing.T) {
	checkLabel := i18n.Shared(i18n.English, "desktop.settings.updates.check")
	autoLabel := i18n.Shared(i18n.English, "desktop.settings.updates.auto")
	updateLabel := i18n.Shared(i18n.English, "desktop.settings.updates.update")
	notesLabel := i18n.Shared(i18n.English, "desktop.settings.updates.notes")
	viewLabel := i18n.Shared(i18n.English, "desktop.updates.viewChanges")

	p, d := newUpdatesPageWithValues(t, "0.7.0", UpdateStatus{
		Configured: true, Installed: buildinfo.ChannelStable, UpToDate: true,
	}, Values{AutoCheckUpdates: true})
	d.click(autoLabel)
	d.pump()
	d.click(autoLabel)
	d.pump()
	if want := []bool{false, true}; !slices.Equal(p.autoChecks, want) {
		t.Fatalf("autoChecks = %v, want %v", p.autoChecks, want)
	}
	d.click(checkLabel)
	d.pump()
	if p.checks != 1 {
		t.Fatalf("checks = %d, want 1", p.checks)
	}

	p, d = newUpdatesPage(t, "0.7.0", UpdateStatus{
		Configured: true, Installed: buildinfo.ChannelStable, Checking: true,
	})
	if hit, ok := d.find(checkLabel); ok {
		d.clickHit(hit)
		d.pump()
	}
	if p.checks != 0 {
		t.Fatalf("disabled Check Now fired %d times while Checking=true", p.checks)
	}

	p, d = newUpdatesPage(t, "0.7.0", UpdateStatus{
		Configured: true, Installed: buildinfo.ChannelStable, Available: "0.8.0", Downloading: true, Progress: 0.4,
	})
	if hit, ok := d.find(checkLabel); ok {
		d.clickHit(hit)
		d.pump()
	}
	if p.checks != 0 {
		t.Fatalf("disabled Check Now fired %d times while Downloading=true", p.checks)
	}
	// The settings window footer also renders a Cancel button after page content, so the update
	// card's Cancel button is the first Cancel hit in snapshot order.
	d.clickHit(d.first(d.w.text.Settings.Cancel))
	d.pump()
	if p.cancels != 1 {
		t.Fatalf("cancels = %d, want 1", p.cancels)
	}

	_, d = newUpdatesPage(t, "0.7.0", UpdateStatus{
		Configured: true, Installed: buildinfo.ChannelStable, Available: "0.8.0", Downloading: true, Applying: true,
	})
	cancelHits := 0
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.Label == d.w.text.Settings.Cancel && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			cancelHits++
		}
	}
	if cancelHits != 1 {
		t.Fatalf("Cancel hits = %d while Applying=true, want only the 1 window-footer Cancel button", cancelHits)
	}

	p, d = newUpdatesPage(t, "0.7.0", UpdateStatus{
		Configured: true, Installed: buildinfo.ChannelStable, Available: "0.8.0", Ready: true,
	})
	d.click(updateLabel)
	d.pump()
	if p.updates != 1 {
		t.Fatalf("updates = %d, want 1", p.updates)
	}

	p, d = newUpdatesPage(t, "0.7.0", UpdateStatus{
		Configured: true,
		Installed:  buildinfo.ChannelStable,
		Available:  "0.8.0",
		Ready:      true,
		Manual:     "Managed by system package manager",
		Failure:    "read-only",
		NotesURL:   "https://example.com/notes",
	})
	if d.has(updateLabel) {
		t.Fatal("Update button should be hidden when Manual guidance is set")
	}
	if !d.showsWrapped("Managed by system package manager") {
		t.Fatal("Manual guidance text was not shown")
	}
	failedText := i18n.SharedFormat(i18n.English, "desktop.settings.updates.failed", map[string]string{"reason": "read-only"})
	if !d.showsWrapped(failedText) {
		t.Fatalf("failure text %q was not shown", failedText)
	}
	d.click(viewLabel)
	d.pump()
	d.click(notesLabel)
	d.pump()
	if p.shown != 1 || !slices.Equal(p.openedURLs, []string{"https://example.com/notes"}) {
		t.Fatalf("shown=%d openedURLs=%v, want shown=1 and [https://example.com/notes]", p.shown, p.openedURLs)
	}
}

// TestUpdateLineAndValidUpdateSource verifies every UpdateLine status branch in both
// English and Chinese, along with feed URL validation rules.
func TestUpdateLineAndValidUpdateSource(t *testing.T) {
	cases := []struct {
		name   string
		status UpdateStatus
		want   func(i18n.Language) string
	}{
		{
			name:   "installing",
			status: UpdateStatus{Installing: true},
			want:   func(lang i18n.Language) string { return i18n.Shared(lang, "desktop.settings.updates.installing") },
		},
		{
			name:   "applying",
			status: UpdateStatus{Applying: true, Available: "0.8.0"},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.applying", map[string]string{"version": "0.8.0"})
			},
		},
		{
			name:   "downloading_delta",
			status: UpdateStatus{Downloading: true, Delta: true, Available: "0.8.0", Progress: 0.42},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.downloadingDelta", map[string]string{"version": "0.8.0", "percent": "42"})
			},
		},
		{
			name:   "downloading_fallback",
			status: UpdateStatus{Downloading: true, FellBack: true, Available: "0.8.0", Progress: 0.55},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.downloadingFull", map[string]string{"version": "0.8.0", "percent": "55"})
			},
		},
		{
			name:   "downloading_full",
			status: UpdateStatus{Downloading: true, Available: "0.8.0", Progress: 0.75},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.downloading", map[string]string{"version": "0.8.0", "percent": "75"})
			},
		},
		{
			name:   "checking",
			status: UpdateStatus{Checking: true},
			want:   func(lang i18n.Language) string { return i18n.Shared(lang, "desktop.settings.updates.checking") },
		},
		{
			name:   "manual",
			status: UpdateStatus{Manual: "Install manually"},
			want:   func(i18n.Language) string { return "Install manually" },
		},
		{
			name:   "ready",
			status: UpdateStatus{Ready: true, Available: "0.8.0"},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.ready", map[string]string{"version": "0.8.0"})
			},
		},
		{
			name:   "skipped",
			status: UpdateStatus{Available: "0.8.0", Skipped: true},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.skipped", map[string]string{"version": "0.8.0"})
			},
		},
		{
			name:   "cross",
			status: UpdateStatus{Available: "0.8.0", Cross: true, Channel: buildinfo.ChannelAutoBuild},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.cross", map[string]string{
					"version": "0.8.0", "channel": ChannelName(lang, buildinfo.ChannelAutoBuild),
				})
			},
		},
		{
			name:   "available_delta",
			status: UpdateStatus{Available: "0.8.0", Delta: true, DeltaSize: 2 << 20, FullSize: 10 << 20},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.availableDelta", map[string]string{
					"version": "0.8.0", "size": "2 MB", "full": "10 MB",
				})
			},
		},
		{
			name:   "available_full",
			status: UpdateStatus{Available: "0.8.0"},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.available", map[string]string{"version": "0.8.0"})
			},
		},
		{
			name:   "waiting",
			status: UpdateStatus{Waiting: "0.8.0"},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.waiting", map[string]string{"version": "0.8.0"})
			},
		},
		{
			name:   "up_to_date",
			status: UpdateStatus{UpToDate: true},
			want: func(lang i18n.Language) string {
				return i18n.SharedFormat(lang, "desktop.settings.updates.upToDate", map[string]string{"version": "0.7.0"})
			},
		},
		{
			name:   "default_help",
			status: UpdateStatus{},
			want:   func(lang i18n.Language) string { return i18n.Shared(lang, "desktop.settings.updates.help") },
		},
	}
	for _, lang := range []i18n.Language{i18n.English, i18n.Chinese} {
		for _, tc := range cases {
			if got, want := UpdateLine(lang, tc.status, "0.7.0"), tc.want(lang); got != want {
				t.Errorf("UpdateLine(%v, %s) = %q, want %q", lang, tc.name, got, want)
			}
		}
	}

	for address, want := range map[string]bool{
		"https://example.com/feeds/stable.json":          true,
		"  https://mirror.example.com:8443/stable.json ": true,
		"":                                     false,
		"http://example.com/stable.json":       false,
		"https:///stable.json":                 false,
		"https://user:pass@example.com/s.json": false,
		"://not-a-url":                         false,
	} {
		if got := ValidUpdateSource(address); got != want {
			t.Errorf("ValidUpdateSource(%q) = %v, want %v", address, got, want)
		}
	}
}
