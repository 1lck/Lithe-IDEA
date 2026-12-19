package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginsettings"
	"github.com/1lck/Lithe-IDEA/desktop/internal/searchprefs"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type blockingGitIdentitySource struct {
	*fakeGitIdentitySource
	blockWrites atomic.Bool
	writeCalls  atomic.Int32
	started     chan struct{}
	release     chan struct{}
	startOnce   sync.Once
	releaseOnce sync.Once
}

// Callers must register t.Cleanup(src.Release) after opening the window driver so LIFO cleanup
// unblocks any in-flight write before driver.Close waits for teardown.
func newBlockingGitIdentitySource(t testing.TB, base *fakeGitIdentitySource) *blockingGitIdentitySource {
	t.Helper()
	return &blockingGitIdentitySource{
		fakeGitIdentitySource: base,
		started:               make(chan struct{}),
		release:               make(chan struct{}),
	}
}

func (s *blockingGitIdentitySource) Release() {
	s.releaseOnce.Do(func() { close(s.release) })
}

func (s *blockingGitIdentitySource) AwaitWriteStarted(t testing.TB) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.started:
	case <-timer.C:
		t.Fatal("timed out waiting for Git identity write to start")
	}
}

func assertSettingsDisabledControlRejectsEdits(t testing.TB, d *windowDriver, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	hit := d.hit(label)
	if hit.Role != gfx.RoleTextField || !hit.Disabled {
		t.Fatalf("%q hit = role %v disabled %v, want RoleTextField disabled=true", label, hit.Role, hit.Disabled)
	}
	if !priorFocusID.IsZero() {
		if hit.ID != priorFocusID {
			t.Fatalf("%q hit ID = %v, want previously focused ID %v", label, hit.ID, priorFocusID)
		}
		if focused := d.driver.Snapshot().Focused; focused == priorFocusID {
			t.Fatalf("%q retained focus after becoming disabled (snapshot.Focused=%v)", label, focused)
		}
		if err := d.driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q after focused->disabled accepted typing: %v (want app.ErrNoTextInput)", label, err)
		}
		d.key(gfx.KeyBackspace)
		if got := current(); got != want {
			t.Fatalf("%q changed after focused->disabled: got %q, want %q", label, got, want)
		}
	} else if d.driver.Snapshot().Focused == hit.ID {
		t.Fatalf("%q disabled hit unexpectedly holds focus", label)
	}

	d.clickHit(hit)
	if d.driver.Snapshot().Focused == hit.ID {
		t.Fatalf("%q gained focus after click while disabled", label)
	}
	if err := d.driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("%q after click while disabled accepted typing: %v (want app.ErrNoTextInput)", label, err)
	}
	d.key(gfx.KeyBackspace)
	if got := current(); got != want {
		t.Fatalf("%q changed after click+disabled: got %q, want %q", label, got, want)
	}
}

func waitSettingsEffect(t testing.TB, d *windowDriver, what string, ready func() bool) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	d.w.inv.Invalidate()
	d.pump()
	for !ready() {
		select {
		case <-d.driver.Wakes():
			d.pump()
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
	d.pump()
}

// waitSettingsSignal waits for ch to receive or close while still pumping any window wakes.
// Tests must use this instead of polling a channel inside waitSettingsEffect, because a goroutine
// that closes ch without invalidating the window can otherwise miss the initial check and hang.
func waitSettingsSignal(t testing.TB, d *windowDriver, what string, ch <-chan struct{}) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	d.w.inv.Invalidate()
	d.pump()
	for {
		select {
		case <-ch:
			d.w.inv.Invalidate()
			d.pump()
			return
		case <-d.driver.Wakes():
			d.pump()
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// waitSettingsValue waits for one value from ch while still pumping any window wakes.
func waitSettingsValue[T any](t testing.TB, d *windowDriver, what string, ch <-chan T) T {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	d.w.inv.Invalidate()
	d.pump()
	for {
		select {
		case value, ok := <-ch:
			if !ok {
				var zero T
				t.Fatalf("%s channel closed without a value", what)
				return zero
			}
			d.w.inv.Invalidate()
			d.pump()
			return value
		case <-d.driver.Wakes():
			d.pump()
		case <-deadline.C:
			var zero T
			t.Fatalf("timed out waiting for %s", what)
			return zero
		}
	}
}

type blockingSearchPreferencesSource struct {
	blockSaves atomic.Bool
	saveCalls  atomic.Int32
	started    chan struct{}
	release    chan struct{}
	startOnce  sync.Once
	relOnce    sync.Once
	mu         sync.Mutex
	snapshot   searchprefs.Snapshot
}

func newBlockingSearchPreferencesSource() *blockingSearchPreferencesSource {
	return &blockingSearchPreferencesSource{
		started: make(chan struct{}),
		release: make(chan struct{}),
		snapshot: searchprefs.Snapshot{
			Path: "/tmp/search-prefs.json",
			Effective: core.SearchPreferences{
				MaxFileBytes:            2 << 20,
				ReplacementMaxFileBytes: 4 << 20,
				MaximumFileBytes:        64 << 20,
			},
		},
	}
}

func (s *blockingSearchPreferencesSource) Release() {
	s.relOnce.Do(func() { close(s.release) })
}

func (s *blockingSearchPreferencesSource) AwaitSaveStarted(t testing.TB) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.started:
	case <-timer.C:
		t.Fatal("timed out waiting for search preferences save to start")
	}
}

func (s *blockingSearchPreferencesSource) Load(context.Context) (searchprefs.Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot, nil
}

func (s *blockingSearchPreferencesSource) Save(ctx context.Context, _ searchprefs.Snapshot, stored core.StoredSearchPreferences) (searchprefs.Snapshot, error) {
	s.saveCalls.Add(1)
	if s.blockSaves.Load() {
		s.startOnce.Do(func() { close(s.started) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return searchprefs.Snapshot{}, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot.Stored = stored
	if stored.MaxFileBytes != nil {
		s.snapshot.Effective.MaxFileBytes = *stored.MaxFileBytes
	} else {
		s.snapshot.Effective.MaxFileBytes = 16 << 20
	}
	if stored.ReplacementMaxFileBytes != nil {
		s.snapshot.Effective.ReplacementMaxFileBytes = *stored.ReplacementMaxFileBytes
	} else {
		s.snapshot.Effective.ReplacementMaxFileBytes = s.snapshot.Effective.MaxFileBytes
	}
	return s.snapshot, nil
}

func TestSearchSettingsDisabledFieldsRejectInputWhileBusy(t *testing.T) {
	src := newBlockingSearchPreferencesSource()
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:              func() *i18n.Messages { return i18n.For(language) },
		Language:          func() i18n.Language { return language },
		SystemLanguage:    language,
		SearchPreferences: src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageSearch
	d := openWindow(t, w)
	// Release blocking save before openWindow's driver.Close in LIFO order.
	t.Cleanup(src.Release)
	waitSettingsEffect(t, d, "search preferences load", func() bool {
		return w.searchDraft.ready && !w.searchDraft.busy
	})

	searchLabel := i18n.Shared(language, "desktop.search.settings.search")
	replaceLabel := i18n.Shared(language, "desktop.search.settings.replace")
	searchHit := d.hit(searchLabel)
	replaceHit := d.hit(replaceLabel)
	if searchHit.Disabled || replaceHit.Disabled {
		t.Fatalf("search budget fields disabled while idle: search=%v replace=%v", searchHit.Disabled, replaceHit.Disabled)
	}

	d.clickHit(searchHit)
	d.typeText("4")
	d.pump()
	if got := w.searchDraft.search.Text(); got != "24" {
		t.Fatalf("search budget while idle = %q, want %q", got, "24")
	}
	searchFocusID := d.driver.Snapshot().Focused
	if searchFocusID != d.hit(searchLabel).ID {
		t.Fatalf("focused ID = %v, want search budget field %v", searchFocusID, d.hit(searchLabel).ID)
	}

	// Start saving while the search budget field holds focus so we exercise the focused->disabled transition.
	src.blockSaves.Store(true)
	w.applySearchPreferences(false)
	w.inv.Invalidate()
	d.pump()
	src.AwaitSaveStarted(t)
	w.inv.Invalidate()
	d.pump()
	if !w.searchDraft.busy {
		t.Fatal("search preferences did not enter busy state while saving")
	}

	assertSettingsDisabledControlRejectsEdits(t, d, searchLabel, searchFocusID, w.searchDraft.search.Text, "24")
	assertSettingsDisabledControlRejectsEdits(t, d, replaceLabel, gfx.ID{}, w.searchDraft.replace.Text, "4")

	for _, action := range []string{
		i18n.Shared(language, "desktop.buildSettings.apply"),
		i18n.Shared(language, "ui.refresh"),
	} {
		if !d.hit(action).Disabled {
			t.Fatalf("button %q remained enabled while search save is busy", action)
		}
	}
	// Restore Defaults also appears in the settings window footer; use d.first for the Search page's button.
	if !d.first(w.text.Settings.RestoreDefaults).Disabled {
		t.Fatalf("button %q remained enabled while search save is busy", w.text.Settings.RestoreDefaults)
	}
	if got := src.saveCalls.Load(); got != 1 {
		t.Fatalf("Save calls while busy = %d, want 1", got)
	}

	src.Release()
	waitSettingsEffect(t, d, "search preferences save", func() bool { return !w.searchDraft.busy })
	if got := w.searchDraft.snapshot.Effective.MaxFileBytes; got != 24<<20 {
		t.Fatalf("saved MaxFileBytes = %d, want %d", got, 24<<20)
	}
	replaceHit = d.hit(replaceLabel)
	if replaceHit.Disabled {
		t.Fatal("replace budget field remained disabled after save finished")
	}
	d.clickHit(replaceHit)
	d.typeText("8")
	d.pump()
	if got := w.searchDraft.replace.Text(); got != "48" {
		t.Fatalf("replace budget after recovery = %q, want %q", got, "48")
	}
}

func TestUpdatesSourceDisabledFieldRejectsInputWhileBusy(t *testing.T) {
	p, d := newUpdatesPage(t, "0.7.0", UpdateStatus{
		Configured: true,
		Installed:  buildinfo.ChannelStable,
		UpToDate:   true,
	})
	d.pump()

	language := i18n.English
	sourceLabel := i18n.SharedFormat(language, "desktop.settings.updates.source", map[string]string{
		"channel": ChannelName(language, buildinfo.ChannelStable),
	})
	sourceHit := d.hit(sourceLabel)
	if sourceHit.Disabled {
		t.Fatal("updates feed source field disabled while idle")
	}
	d.clickHit(sourceHit)
	if err := d.driver.SelectText(0, len([]rune(d.w.updates.source.Text()))); err != nil {
		t.Fatal(err)
	}
	wantSource := "https://updates.example.com/custom.json"
	d.typeText(wantSource)
	d.pump()
	if got := d.w.updates.source.Text(); got != wantSource {
		t.Fatalf("updates feed source while idle = %q, want %q", got, wantSource)
	}
	sourceFocusID := d.driver.Snapshot().Focused
	if sourceFocusID != d.hit(sourceLabel).ID {
		t.Fatalf("focused ID = %v, want updates source field %v", sourceFocusID, d.hit(sourceLabel).ID)
	}

	// Transition to busy while the feed TextField retains focus.
	p.status.Downloading = true
	d.w.inv.Invalidate()
	d.pump()

	assertSettingsDisabledControlRejectsEdits(t, d, sourceLabel, sourceFocusID, d.w.updates.source.Text, wantSource)
	for _, control := range []string{
		i18n.Shared(language, "desktop.settings.updates.sourceSave"),
		i18n.Shared(language, "desktop.settings.updates.channel"),
		i18n.Shared(language, "desktop.settings.updates.downloadSource"),
	} {
		if !d.hit(control).Disabled {
			t.Fatalf("control %q remained enabled while update download is busy", control)
		}
	}
	if !d.wrapped(i18n.Shared(language, "desktop.settings.updates.channelBusy")) {
		t.Fatal("updates busy notice did not appear while downloading")
	}

	p.status.Downloading = false
	p.status.Applying = true
	d.w.inv.Invalidate()
	d.pump()
	if !d.hit(sourceLabel).Disabled {
		t.Fatal("updates feed source field enabled while applying delta")
	}

	p.status.Applying = false
	p.status.Installing = true
	d.w.inv.Invalidate()
	d.pump()
	if !d.hit(sourceLabel).Disabled {
		t.Fatal("updates feed source field enabled while installing update")
	}

	p.status.Installing = false
	d.w.inv.Invalidate()
	d.pump()
	sourceHit = d.hit(sourceLabel)
	if sourceHit.Disabled {
		t.Fatal("updates feed source field remained disabled after update finished")
	}
	d.clickHit(sourceHit)
	if err := d.driver.SelectText(0, len([]rune(d.w.updates.source.Text()))); err != nil {
		t.Fatal(err)
	}
	wantRecovered := "https://updates.example.com/v2.json"
	d.typeText(wantRecovered)
	d.pump()
	if got := d.w.updates.source.Text(); got != wantRecovered {
		t.Fatalf("updates feed source after recovery = %q, want %q", got, wantRecovered)
	}
}

func TestKeymapImportDisabledNameFieldRejectsInputWhileBusy(t *testing.T) {
	w, saved := importWindow(t)
	preview := importPreview(t, w, shortcutImportFile(t))
	w.keyImport.name.SetText("Imported keys")

	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, relOnce sync.Once
	var applyCalls atomic.Int32
	stop := func() { relOnce.Do(func() { close(release) }) }
	w.keyImport.effect = ui.NewEffectKeyed[keymapImportResult, *keymapImportWork](func(ctx context.Context, work *keymapImportWork) (keymapImportResult, error) {
		if work.Apply {
			applyCalls.Add(1)
			startOnce.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return keymapImportResult{}, ctx.Err()
			}
			// Return a stale-source error so the modal remains open for post-busy input verification.
			return keymapImportResult{}, keymapimport.ErrChanged
		}
		return runKeymapImport(ctx, work)
	})

	d := openWindow(t, w)
	// Release blocking apply before driver.Close in LIFO order.
	t.Cleanup(stop)
	d.pump()

	language := i18n.English
	nameLabel := i18n.Shared(language, "desktop.keymapImport.name")
	nameHit := d.hit(nameLabel)
	if nameHit.Disabled {
		t.Fatal("keymap import name field disabled while idle")
	}
	d.clickHit(nameHit)
	d.typeText(" Team")
	d.pump()
	if got := w.keyImport.name.Text(); got != "Imported keys Team" {
		t.Fatalf("keymap import name while idle = %q, want %q", got, "Imported keys Team")
	}
	nameFocusID := d.driver.Snapshot().Focused
	if nameFocusID != d.hit(nameLabel).ID {
		t.Fatalf("focused ID = %v, want keymap import name field %v", nameFocusID, d.hit(nameLabel).ID)
	}

	previous := w.keyImport.request
	w.startKeymapImport(&keymapImportWork{
		Format:   w.keyImport.format,
		Name:     w.keyImport.name.Text(),
		Snapshot: preview.Snapshot,
		State:    previous.State,
		Current:  previous.Current,
		Apply:    true,
	})
	w.inv.Invalidate()
	d.pump()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-started:
	case <-timer.C:
		t.Fatal("timed out waiting for keymap import apply to start")
	}
	w.inv.Invalidate()
	d.pump()
	if !w.keyImport.busy {
		t.Fatal("keymap import dialog did not enter busy state during apply")
	}
	if !d.wrapped(i18n.Shared(language, "desktop.keymapImport.working")) {
		t.Fatal("keymap import working notice did not render while busy")
	}

	assertSettingsDisabledControlRejectsEdits(t, d, nameLabel, nameFocusID, w.keyImport.name.Text, "Imported keys Team")
	for _, control := range []string{
		i18n.Shared(language, "desktop.keymapImport.source"),
		i18n.Shared(language, "desktop.keymapImport.chooseFile"),
		i18n.Shared(language, "desktop.keymapImport.apply"),
	} {
		if !d.hit(control).Disabled {
			t.Fatalf("control %q remained enabled while keymap import is busy", control)
		}
	}
	if got := applyCalls.Load(); got != 1 {
		t.Fatalf("keymap import apply calls = %d, want 1", got)
	}
	if len(*saved) != 0 {
		t.Fatalf("keymap schemes saved prematurely: %+v", *saved)
	}

	stop()
	waitSettingsEffect(t, d, "keymap import recovery", func() bool { return !w.keyImport.busy })
	if !w.keyImport.open {
		t.Fatal("keymap import dialog closed on expected ErrChanged")
	}
	nameHit = d.hit(nameLabel)
	if nameHit.Disabled {
		t.Fatal("keymap import name field remained disabled after apply finished")
	}
	d.clickHit(nameHit)
	d.typeText(" 2")
	d.pump()
	if got, want := w.keyImport.name.Text(), "Imported keys Team 2"; got != want {
		t.Fatalf("keymap import name after recovery = %q, want %q", got, want)
	}
}

type blockingDirectoryMarksSource struct {
	*fixedDirectoryMarks
	blockSaves atomic.Bool
	saveCalls  atomic.Int32
	started    chan struct{}
	release    chan struct{}
	startOnce  sync.Once
	relOnce    sync.Once
}

func newBlockingDirectoryMarksSource(base *fixedDirectoryMarks) *blockingDirectoryMarksSource {
	return &blockingDirectoryMarksSource{
		fixedDirectoryMarks: base,
		started:             make(chan struct{}),
		release:             make(chan struct{}),
	}
}

func (s *blockingDirectoryMarksSource) Release() {
	s.relOnce.Do(func() { close(s.release) })
}

func (s *blockingDirectoryMarksSource) AwaitSaveStarted(t testing.TB) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.started:
	case <-timer.C:
		t.Fatal("timed out waiting for directory marks save to start")
	}
}

func (s *blockingDirectoryMarksSource) Save(ctx context.Context, next DirectoryMarksSnapshot) (DirectoryMarksSnapshot, error) {
	s.saveCalls.Add(1)
	if s.blockSaves.Load() {
		s.startOnce.Do(func() { close(s.started) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return DirectoryMarksSnapshot{}, ctx.Err()
		}
	}
	return s.fixedDirectoryMarks.Save(ctx, next)
}

func unlabeledEditableTextFields(d *windowDriver) ([]gfx.Hit, int) {
	var editable []gfx.Hit
	readOnlyCount := 0
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.IsLabel || hit.Backdrop || hit.ID.IsZero() || hit.Role != gfx.RoleTextField || hit.Label != "" {
			continue
		}
		if hit.ReadOnly {
			readOnlyCount++
			continue
		}
		editable = append(editable, hit)
	}
	return editable, readOnlyCount
}

func TestDirectoryMarksDisabledFieldsRejectInputWhileBusy(t *testing.T) {
	src := newBlockingDirectoryMarksSource(&fixedDirectoryMarks{
		snap: DirectoryMarksSnapshot{
			HasWorkspace:        true,
			LocalConfigPath:     "/repo/.lithe/local-directories.json",
			SharedConfigEnabled: true,
			SharedConfigPath:    ".lithe/directories.json",
			CustomTypes: []core.CustomDirectoryType{{
				ID:        "custom.gen",
				Name:      "Generated",
				Tag:       "gen",
				Icon:      "folder",
				Color:     "#4e8df5",
				MatchGlob: "**/gen",
			}},
		},
	})
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(language) },
		Language:       func() i18n.Language { return language },
		SystemLanguage: language,
		DirectoryMarks: src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageDirectoryMarks
	d := openWindow(t, w, func(cfg *app.Config) {
		cfg.Width = 1120
		cfg.Height = 1400
	})
	// Release blocking save before driver.Close in LIFO order.
	t.Cleanup(src.Release)
	waitSettingsEffect(t, d, "directory marks load", func() bool {
		return w.dirMarksDraft.ready && !w.dirMarksDraft.busy
	})
	if w.dirMarksDraft.selectedID != "custom.gen" {
		t.Fatalf("selected directory type = %q, want %q", w.dirMarksDraft.selectedID, "custom.gen")
	}

	// Open the icon picker so all 6 busy-disabled TextFields are mounted in the frame.
	d.click(i18n.Shared(language, "desktop.directoryMarks.settings.chooseIcon"))
	d.pump()
	if !w.dirMarksDraft.iconPickerOpen {
		t.Fatal("icon picker did not open after clicking Choose Icon")
	}

	sharedLabel := ".lithe/directories.json"
	colorLabel := "#4e8df5"
	globLabel := "**/fixtures, legacy/**"
	importLabel := i18n.Shared(language, "desktop.directoryMarks.settings.importIconPath")
	for _, label := range []string{sharedLabel, colorLabel, globLabel, importLabel} {
		if d.hit(label).Disabled {
			t.Fatalf("directory marks field %q disabled while idle", label)
		}
	}
	unlabeledIdle, readOnlyCount := unlabeledEditableTextFields(d)
	if len(unlabeledIdle) != 2 || readOnlyCount != 1 {
		t.Fatalf("unlabeled TextFields while idle = %d editable, %d read-only, want 2 editable (name/tag) and 1 read-only (local-path)", len(unlabeledIdle), readOnlyCount)
	}
	for i, hit := range unlabeledIdle {
		if hit.Disabled {
			t.Fatalf("unlabeled custom type field %d disabled while idle", i)
		}
	}

	sharedHit := d.hit(sharedLabel)
	d.clickHit(sharedHit)
	d.typeText(".local")
	d.pump()
	wantShared := w.dirMarksDraft.sharedPathField.Text()
	if wantShared != ".lithe/directories.json.local" {
		t.Fatalf("shared path while idle = %q, want %q", wantShared, ".lithe/directories.json.local")
	}
	sharedFocusID := d.driver.Snapshot().Focused
	if sharedFocusID != d.hit(sharedLabel).ID {
		t.Fatalf("focused ID = %v, want shared path field %v", sharedFocusID, d.hit(sharedLabel).ID)
	}

	// Start Save while shared-path holds focus so we cover both focused->disabled and click+disabled across all 6 fields.
	src.blockSaves.Store(true)
	w.dirMarksDraft.pullTypeFields()
	next := cloneDirectoryMarksSnapshot(w.dirMarksDraft.working)
	w.startDirectoryMarks(&directoryMarksWork{save: &next})
	w.inv.Invalidate()
	d.pump()
	src.AwaitSaveStarted(t)
	w.inv.Invalidate()
	d.pump()
	if !w.dirMarksDraft.busy {
		t.Fatal("directory marks did not enter busy state while saving")
	}

	assertSettingsDisabledControlRejectsEdits(t, d, sharedLabel, sharedFocusID, w.dirMarksDraft.sharedPathField.Text, wantShared)
	assertSettingsDisabledControlRejectsEdits(t, d, colorLabel, gfx.ID{}, w.dirMarksDraft.colorField.Text, "#4e8df5")
	assertSettingsDisabledControlRejectsEdits(t, d, globLabel, gfx.ID{}, w.dirMarksDraft.globField.Text, "**/gen")
	assertSettingsDisabledControlRejectsEdits(t, d, importLabel, gfx.ID{}, w.dirMarksDraft.iconImportField.Text, "")

	unlabeledBusy, _ := unlabeledEditableTextFields(d)
	if len(unlabeledBusy) != 2 {
		t.Fatalf("unlabeled editable TextFields while busy = %d, want 2 (name/tag)", len(unlabeledBusy))
	}
	for i, hit := range unlabeledBusy {
		if !hit.Disabled {
			t.Fatalf("unlabeled custom type field %d remained enabled while busy", i)
		}
		d.clickHit(hit)
		if d.driver.Snapshot().Focused == hit.ID {
			t.Fatalf("unlabeled custom type field %d gained focus while disabled", i)
		}
		if err := d.driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("unlabeled custom type field %d accepted typing while disabled: %v", i, err)
		}
		d.key(gfx.KeyBackspace)
	}
	if got := w.dirMarksDraft.nameField.Text(); got != "Generated" {
		t.Fatalf("custom type name changed while busy: got %q, want %q", got, "Generated")
	}
	if got := w.dirMarksDraft.tagField.Text(); got != "gen" {
		t.Fatalf("custom type tag changed while busy: got %q, want %q", got, "gen")
	}

	for _, action := range []string{
		i18n.Shared(language, "desktop.buildSettings.apply"),
		i18n.Shared(language, "desktop.directoryMarks.settings.discard"),
		i18n.Shared(language, "ui.refresh"),
	} {
		if !d.hit(action).Disabled {
			t.Fatalf("button %q remained enabled while directory marks save is busy", action)
		}
	}
	if got := src.saveCalls.Load(); got != 1 {
		t.Fatalf("Save calls while busy = %d, want 1", got)
	}

	src.Release()
	waitSettingsEffect(t, d, "directory marks save", func() bool { return !w.dirMarksDraft.busy })
	sharedHit = d.hit(sharedLabel)
	if sharedHit.Disabled {
		t.Fatal("shared path field remained disabled after save finished")
	}
	d.clickHit(sharedHit)
	d.typeText(".ok")
	d.pump()
	if got, want := w.dirMarksDraft.sharedPathField.Text(), wantShared+".ok"; got != want {
		t.Fatalf("shared path after recovery = %q, want %q", got, want)
	}
}

func (s *blockingGitIdentitySource) Configure(ctx context.Context, req core.GitConfigureIdentityRequest) (core.GitSetupState, error) {
	s.writeCalls.Add(1)
	if s.blockWrites.Load() {
		s.startOnce.Do(func() { close(s.started) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return core.GitSetupState{}, ctx.Err()
		}
	}
	return s.fakeGitIdentitySource.Configure(ctx, req)
}

func TestGitIdentityDisabledFieldsRejectInputWhileBusy(t *testing.T) {
	src := newBlockingGitIdentitySource(t, &fakeGitIdentitySource{
		isRepo:      true,
		globalName:  strPtr("Global Alice"),
		globalEmail: strPtr("alice@example.com"),
		localFile:   "/repo/.git/config",
		globalFile:  "/home/alice/.gitconfig",
	})
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(language) },
		Language:       func() i18n.Language { return language },
		SystemLanguage: language,
		GitIdentity:    src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	// Release blocking write before openWindow's driver.Close in LIFO order.
	t.Cleanup(src.Release)
	waitGitIdentity(t, d, func() bool { return w.gitIdentity.ready && !w.gitIdentity.busy })

	nameLabel := i18n.Shared(language, "desktop.git.settings.identityName")
	emailLabel := i18n.Shared(language, "desktop.git.settings.identityEmail")
	signingKeyLabel := i18n.Shared(language, "desktop.git.settings.signingKeyPlaceholderGPG")

	nameHit := d.hit(nameLabel)
	emailHit := d.hit(emailLabel)
	if nameHit.Disabled || emailHit.Disabled {
		t.Fatalf("identity fields disabled while idle: name=%v email=%v", nameHit.Disabled, emailHit.Disabled)
	}

	d.clickHit(nameHit)
	d.typeText(" Jr")
	d.pump()
	wantName := w.gitIdentity.name.Text()
	wantEmail := w.gitIdentity.email.Text()
	if wantName != "Global Alice Jr" {
		t.Fatalf("name draft while idle = %q, want %q", wantName, "Global Alice Jr")
	}
	nameFocusID := d.driver.Snapshot().Focused
	if nameFocusID != d.hit(nameLabel).ID {
		t.Fatalf("focused ID = %v, want identity name field %v", nameFocusID, d.hit(nameLabel).ID)
	}

	// Start the write while the author name field retains keyboard focus so we exercise the focused->disabled path.
	src.blockWrites.Store(true)
	w.startGitIdentityWrite(core.GitIdentityName, strPtr(wantName), w.gitIdentity.state.ConfiguredName)
	w.inv.Invalidate()
	d.pump()
	src.AwaitWriteStarted(t)
	w.inv.Invalidate()
	d.pump()
	if !w.gitIdentity.busy {
		t.Fatal("git identity state did not enter busy state while saving")
	}

	assertSettingsDisabledControlRejectsEdits(t, d, nameLabel, nameFocusID, w.gitIdentity.name.Text, wantName)
	assertSettingsDisabledControlRejectsEdits(t, d, emailLabel, gfx.ID{}, w.gitIdentity.email.Text, wantEmail)
	assertSettingsDisabledControlRejectsEdits(t, d, signingKeyLabel, gfx.ID{}, w.gitIdentity.signingKey.Text, "")

	if got := src.writeCalls.Load(); got != 1 {
		t.Fatalf("Configure calls while busy = %d, want 1", got)
	}

	src.Release()
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
	emailHit = d.hit(emailLabel)
	if emailHit.Disabled {
		t.Fatal("email field remained disabled after save completed")
	}
	d.clickHit(emailHit)
	d.typeText(".test")
	d.pump()
	if got, want := w.gitIdentity.email.Text(), wantEmail+".test"; got != want {
		t.Fatalf("email field after recovery = %q, want %q", got, want)
	}
}

func TestGitExecutableDisabledFieldRejectsInputWhileBusy(t *testing.T) {
	var (
		blockProbe atomic.Bool
		probeCalls atomic.Int32
		started    = make(chan struct{})
		release    = make(chan struct{})
		startOnce  sync.Once
		relOnce    sync.Once
	)
	stop := func() { relOnce.Do(func() { close(release) }) }

	language := i18n.English
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(language) },
		Language:       func() i18n.Language { return language },
		SystemLanguage: language,
		ProbeGitExecutable: func(ctx context.Context, _ string) (core.GitExecutableInfo, error) {
			if blockProbe.Load() {
				probeCalls.Add(1)
				startOnce.Do(func() { close(started) })
				select {
				case <-release:
				case <-ctx.Done():
					return core.GitExecutableInfo{}, ctx.Err()
				}
			}
			return core.GitExecutableInfo{
				Executable: strPtr("/opt/homebrew/bin/git"),
				Version:    strPtr("git version 2.49.0"),
			}, nil
		},
		SetGitExecutable: func(string) {},
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	// Register gate release after openWindow so LIFO cleanup unblocks ProbeGitExecutable before window teardown.
	t.Cleanup(stop)
	waitGitIdentity(t, d, func() bool { return w.gitExecutable.ready && !w.gitExecutable.busy })

	execLabel := i18n.Shared(language, "desktop.git.settings.executable")
	execHit := d.hit(execLabel)
	if execHit.Disabled {
		t.Fatal("git executable field disabled while idle")
	}
	d.clickHit(execHit)
	d.typeText("/custom")
	d.pump()
	wantExec := w.gitExecutable.input.Text()
	execFocusID := d.driver.Snapshot().Focused
	if execFocusID != d.hit(execLabel).ID {
		t.Fatalf("focused ID = %v, want executable field %v", execFocusID, d.hit(execLabel).ID)
	}

	blockProbe.Store(true)
	w.startGitExecutableProbe(strings.TrimSpace(wantExec), true)
	w.inv.Invalidate()
	d.pump()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-started:
	case <-timer.C:
		t.Fatal("timed out waiting for git executable probe to start")
	}
	w.inv.Invalidate()
	d.pump()
	if !w.gitExecutable.busy {
		t.Fatal("git executable card did not enter busy state during probe")
	}

	assertSettingsDisabledControlRejectsEdits(t, d, execLabel, execFocusID, w.gitExecutable.input.Text, wantExec)
	testingHit := d.hit(i18n.Shared(language, "desktop.git.settings.executableTesting"))
	if !testingHit.Disabled {
		t.Fatal("Testing button remained enabled while executable probe is busy")
	}
	if got := probeCalls.Load(); got != 1 {
		t.Fatalf("probe calls while busy = %d, want 1", got)
	}

	stop()
	waitGitIdentity(t, d, func() bool { return !w.gitExecutable.busy })
	execHit = d.hit(execLabel)
	if execHit.Disabled {
		t.Fatal("git executable field remained disabled after probe finished")
	}
	d.clickHit(execHit)
	d.typeText("/v2")
	d.pump()
	if got, want := w.gitExecutable.input.Text(), wantExec+"/v2"; got != want {
		t.Fatalf("git executable field after recovery = %q, want %q", got, want)
	}
}

func assertSettingsReadOnlyControlRejectsEdits(t testing.TB, d *windowDriver, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	hit := d.hit(label)
	if hit.Role != gfx.RoleTextField || !hit.ReadOnly || hit.Disabled {
		t.Fatalf("%q hit = role %v readOnly=%v disabled=%v, want RoleTextField readOnly=true disabled=false", label, hit.Role, hit.ReadOnly, hit.Disabled)
	}
	if got := current(); got != want {
		t.Fatalf("%q value before readOnly probes = %q, want %q", label, got, want)
	}
	if priorFocusID != (gfx.ID{}) {
		if hit.ID != priorFocusID {
			t.Fatalf("%q hit ID after readOnly = %v, want preserved %v", label, hit.ID, priorFocusID)
		}
		if got := d.driver.Snapshot().Focused; got != hit.ID {
			t.Fatalf("%q lost focus across readOnly transition: got %v, want %v", label, got, hit.ID)
		}
		if err := d.driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q while focused+readOnly accepted typing: %v (want app.ErrNoTextInput)", label, err)
		}
		d.key(gfx.KeyBackspace)
		if got := current(); got != want {
			t.Fatalf("%q changed after focused+readOnly: got %q, want %q", label, got, want)
		}
	}

	d.clickHit(hit)
	if got := d.driver.Snapshot().Focused; got != hit.ID {
		t.Fatalf("%q focus after click = %v, want %v (readOnly field should allow focus)", label, got, hit.ID)
	}
	if err := d.driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("%q after click while readOnly accepted typing: %v (want app.ErrNoTextInput)", label, err)
	}
	d.key(gfx.KeyBackspace)
	if got := current(); got != want {
		t.Fatalf("%q changed after click+readOnly: got %q, want %q", label, got, want)
	}
}

type blockingFileTypeMappingsSource struct {
	*fakeFileTypeMappingsSource
	blockSaves atomic.Bool
	saveCalls  atomic.Int32
	started    chan struct{}
	release    chan struct{}
	startOnce  sync.Once
	relOnce    sync.Once
}

func newBlockingFileTypeMappingsSource(base *fakeFileTypeMappingsSource) *blockingFileTypeMappingsSource {
	return &blockingFileTypeMappingsSource{
		fakeFileTypeMappingsSource: base,
		started:                    make(chan struct{}),
		release:                    make(chan struct{}),
	}
}

func (s *blockingFileTypeMappingsSource) Release() {
	s.relOnce.Do(func() { close(s.release) })
}

func (s *blockingFileTypeMappingsSource) AwaitSaveStarted(t testing.TB) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.started:
	case <-timer.C:
		t.Fatal("timed out waiting for file type mappings save to start")
	}
}

func (s *blockingFileTypeMappingsSource) Save(ctx context.Context, base, next FileTypeMappingsSnapshot) (FileTypeMappingsSaveResult, error) {
	s.saveCalls.Add(1)
	if s.blockSaves.Load() {
		s.startOnce.Do(func() { close(s.started) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return FileTypeMappingsSaveResult{}, ctx.Err()
		}
	}
	return s.fakeFileTypeMappingsSource.Save(ctx, base, next)
}

func TestFileTypeMappingsDisabledFieldRejectsInputWhileBusy(t *testing.T) {
	src := newBlockingFileTypeMappingsSource(&fakeFileTypeMappingsSource{
		snap: FileTypeMappingsSnapshot{
			HasWorkspace:       false,
			GlobalConfigPath:   "/tmp/store/file-type-mappings.json",
			GlobalFingerprint:  "missing",
			ProjectFingerprint: "missing",
			KnownLanguageIDs:   []string{"toml", "json", "yaml"},
		},
	})
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:             func() *i18n.Messages { return i18n.For(language) },
		Language:         func() i18n.Language { return language },
		SystemLanguage:   language,
		FileTypeMappings: src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageFileTypeMappings
	d := openWindow(t, w)
	// Release blocking save before driver.Close in LIFO order.
	t.Cleanup(src.Release)
	waitSettingsEffect(t, d, "file type mappings load", func() bool {
		return w.fileTypeDraft.ready && !w.fileTypeDraft.busy
	})

	patternLabel := i18n.Shared(language, "desktop.fileTypeMappings.patternPlaceholder")
	patternHit := d.hit(patternLabel)
	if patternHit.Disabled {
		t.Fatal("file type pattern field disabled while idle")
	}

	// Add one rule so Save is enabled, then type a pattern draft and keep focus on the pattern field.
	d.clickHit(patternHit)
	d.typeText("*.lock")
	d.pump()
	d.click(i18n.Shared(language, "desktop.fileTypeMappings.add"))
	d.pump()
	if !w.fileTypeDraft.dirty {
		t.Fatal("file type draft did not become dirty after adding rule")
	}
	d.clickHit(d.hit(patternLabel))
	d.typeText("*.cfg")
	d.pump()
	if got := w.fileTypeDraft.patternField.Text(); got != "*.cfg" {
		t.Fatalf("pattern field while idle = %q, want %q", got, "*.cfg")
	}
	patternFocusID := d.driver.Snapshot().Focused
	if patternFocusID != d.hit(patternLabel).ID {
		t.Fatalf("focused ID = %v, want pattern field %v", patternFocusID, d.hit(patternLabel).ID)
	}

	// Trigger Save while patternField retains focus so focused->disabled is exercised.
	src.blockSaves.Store(true)
	saveSnap := cloneFileTypeMappingsSnapshot(w.fileTypeDraft.working)
	w.startFileTypeMappings(&fileTypeMappingsWork{
		source: src,
		base:   w.fileTypeDraft.snapshot,
		save:   &saveSnap,
	})
	w.inv.Invalidate()
	d.pump()
	src.AwaitSaveStarted(t)
	w.inv.Invalidate()
	d.pump()
	if !w.fileTypeDraft.busy {
		t.Fatal("file type mappings draft did not enter busy state while saving")
	}

	assertSettingsDisabledControlRejectsEdits(t, d, patternLabel, patternFocusID, w.fileTypeDraft.patternField.Text, "*.cfg")
	for _, action := range []string{
		i18n.Shared(language, "desktop.fileTypeMappings.save"),
		i18n.Shared(language, "desktop.fileTypeMappings.discard"),
		i18n.Shared(language, "desktop.fileTypeMappings.add"),
		i18n.Shared(language, "desktop.fileTypeMappings.refresh"),
	} {
		if !d.hit(action).Disabled {
			t.Fatalf("button %q remained enabled while file type mappings save is busy", action)
		}
	}
	if got := src.saveCalls.Load(); got != 1 {
		t.Fatalf("Save calls while busy = %d, want 1", got)
	}

	src.Release()
	waitSettingsEffect(t, d, "file type mappings save", func() bool { return !w.fileTypeDraft.busy })
	patternHit = d.hit(patternLabel)
	if patternHit.Disabled {
		t.Fatal("file type pattern field remained disabled after save finished")
	}
	d.clickHit(patternHit)
	d.typeText(".next")
	d.pump()
	if got := w.fileTypeDraft.patternField.Text(); got != "*.cfg.next" {
		t.Fatalf("pattern field after recovery = %q, want %q", got, "*.cfg.next")
	}

	// Switching to Project scope with no workspace also disables the pattern field.
	d.click(i18n.Shared(language, "desktop.fileTypeMappings.scopeProject"))
	d.pump()
	assertSettingsDisabledControlRejectsEdits(t, d, patternLabel, gfx.ID{}, w.fileTypeDraft.patternField.Text, "*.cfg.next")
}

func TestProcessTerminationStopTimeDisabledFieldRejectsInputWhileUnknown(t *testing.T) {
	var (
		ruleKnown atomic.Bool
		changes   []ProcessTermination
	)
	rule := StopTime{Default: 5, Min: 1, Max: 60}
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:                  func() *i18n.Messages { return i18n.For(language) },
		Language:              func() i18n.Language { return language },
		SystemLanguage:        language,
		SetProcessTermination: func(value ProcessTermination) { changes = append(changes, value) },
		StopTime: func() (StopTime, bool) {
			if !ruleKnown.Load() {
				return StopTime{}, false
			}
			return rule, true
		},
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageProcessTermination
	d := openWindow(t, w)
	d.pump()

	stopTimeLabel := i18n.Shared(language, "native.timeToExit")
	shorterLabel := i18n.Shared(language, "desktop.settings.processTermination.stopTimeShorter")
	longerLabel := i18n.Shared(language, "desktop.settings.processTermination.stopTimeLonger")

	// While StopTime is unknown, the stop time field and +/- controls are disabled.
	assertSettingsDisabledControlRejectsEdits(t, d, stopTimeLabel, gfx.ID{}, w.stopTimeField.Text, "")
	if !d.hit(shorterLabel).Disabled || !d.hit(longerLabel).Disabled {
		t.Fatalf("stop time buttons while unknown: shorter=%v longer=%v, want both disabled", d.hit(shorterLabel).Disabled, d.hit(longerLabel).Disabled)
	}
	if len(changes) != 0 {
		t.Fatalf("unexpected ProcessTermination changes while unknown: %+v", changes)
	}

	// Once Core supplies the rule, the field becomes enabled and accepts focus while showing Default.
	ruleKnown.Store(true)
	w.inv.Invalidate()
	d.pump()
	stopHit := d.hit(stopTimeLabel)
	if stopHit.Disabled || w.stopTimeField.Text() != "5" {
		t.Fatalf("stop time once known: disabled=%v text=%q", stopHit.Disabled, w.stopTimeField.Text())
	}
	d.clickHit(stopHit)
	d.pump()
	stopFocusID := d.driver.Snapshot().Focused
	if stopFocusID != stopTimeFieldID {
		t.Fatalf("focused ID = %v, want stopTimeFieldID %v", stopFocusID, stopTimeFieldID)
	}

	// Transitioning back to unknown while focused clears focus and rejects typing/backspace.
	ruleKnown.Store(false)
	w.inv.Invalidate()
	d.pump()
	assertSettingsDisabledControlRejectsEdits(t, d, stopTimeLabel, stopFocusID, w.stopTimeField.Text, "")
	if len(changes) != 0 {
		t.Fatalf("unexpected ProcessTermination changes after unknown transition: %+v", changes)
	}

	// Recovering known re-enables the stop time field and +/- controls cleanly
	// (focus + step button verified here; direct typing bug is tracked in #2908).
	ruleKnown.Store(true)
	w.inv.Invalidate()
	d.pump()
	stopHit = d.hit(stopTimeLabel)
	if stopHit.Disabled || w.stopTimeField.Text() != "5" {
		t.Fatalf("stop time field after recovery: disabled=%v text=%q", stopHit.Disabled, w.stopTimeField.Text())
	}
	d.clickHit(stopHit)
	d.pump()
	if got := d.driver.Snapshot().Focused; got != stopTimeFieldID {
		t.Fatalf("focused ID after recovery = %v, want stopTimeFieldID %v", got, stopTimeFieldID)
	}
	if d.hit(longerLabel).Disabled {
		t.Fatal("stop time longer button remained disabled after rule recovered")
	}
	d.click(longerLabel)
	d.pump()
	if len(changes) != 1 || changes[0].GracefulStopSeconds == nil || *changes[0].GracefulStopSeconds != 6 {
		t.Fatalf("ProcessTermination changes after recovery = %+v, want GracefulStopSeconds=6", changes)
	}
}

type blockingNativeFormFixture struct {
	*nativeFormFixture
	blockSaves atomic.Bool
	saveCalls  atomic.Int32
	started    chan struct{}
	release    chan struct{}
	startOnce  sync.Once
	relOnce    sync.Once
}

func newBlockingNativeFormFixture(base *nativeFormFixture) *blockingNativeFormFixture {
	return &blockingNativeFormFixture{
		nativeFormFixture: base,
		started:           make(chan struct{}),
		release:           make(chan struct{}),
	}
}

func (s *blockingNativeFormFixture) Release() {
	s.relOnce.Do(func() { close(s.release) })
}

func (s *blockingNativeFormFixture) AwaitSaveStarted(t testing.TB) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.started:
	case <-timer.C:
		t.Fatal("timed out waiting for source settings SaveSources to start")
	}
}

func (s *blockingNativeFormFixture) SaveSources(ctx context.Context, editor pluginservice.SettingsEditor, action string, srcEditor pluginsettings.SourceEditor, edits []core.SourceSettingsEdits) (pluginsettings.SourceEditor, error) {
	s.saveCalls.Add(1)
	if s.blockSaves.Load() {
		s.startOnce.Do(func() { close(s.started) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return srcEditor, ctx.Err()
		}
	}
	return s.nativeFormFixture.SaveSources(ctx, editor, action, srcEditor, edits)
}

func sourceFormWindow(t *testing.T, source PluginSettingsLoader, theme string) *window {
	t.Helper()
	base := source.(*blockingNativeFormFixture).nativeFormFixture
	w := nativeFormWindow(t, base, i18n.English, theme)
	w.ctrl.opts.PluginSettings = source
	return w
}

func adjustSourceSettingsFields(writable bool) func(*core.SourceSettingsSnapshot) {
	return func(snapshot *core.SourceSettingsSnapshot) {
		snapshot.Sources[0].Writable = writable
		scalarVal, _ := json.Marshal("release")
		listVal, _ := json.Marshal([]string{"src/a.txt", "src/b.txt"})
		snapshot.Sources[0].Fields = append(snapshot.Sources[0].Fields,
			core.SourceSettingField{
				ID:              "output-name",
				Title:           "Output name",
				Kind:            "text",
				Value:           scalarVal,
				EffectiveValue:  scalarVal,
				EffectiveSource: "Workspace",
			},
		)
		for index := range snapshot.Sources[0].Fields {
			if field := &snapshot.Sources[0].Fields[index]; field.ID == "files" {
				field.Value, field.EffectiveValue = listVal, listVal
			}
		}
	}
}

func TestSourceSettingsReadOnlyControlsRejectInputWhileBusyAndUnwritable(t *testing.T) {
	language := i18n.English
	t.Run("busy_save", func(t *testing.T) {
		base := nativeFormSource(t, adjustSourceSettingsFields(true))
		src := newBlockingNativeFormFixture(base)
		w := sourceFormWindow(t, src, "dark")
		d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
		// Release blocking SaveSources before driver.Close in LIFO order.
		t.Cleanup(src.Release)
		openNativeForm(t, w, d)
		d.pump()

		p := w.pluginSettings.sources
		scalarHit := d.hit("Output name")
		listHit := d.hit("Referenced files")
		if scalarHit.ReadOnly || listHit.ReadOnly {
			t.Fatalf("source fields read-only while idle: scalar=%v list=%v", scalarHit.ReadOnly, listHit.ReadOnly)
		}

		// Edit Output name so Save is enabled and keep focus on it across busy transition.
		d.clickHit(scalarHit)
		d.typeText("-custom")
		d.pump()
		wantScalar := p.controls["root"]["output-name"].input.Text
		wantList := p.controls["root"]["files"].input.Text
		if wantScalar != "release-custom" {
			t.Fatalf("Output name while idle = %q, want %q", wantScalar, "release-custom")
		}
		scalarFocusID := d.hit("Output name").ID
		if d.driver.Snapshot().Focused != scalarFocusID {
			t.Fatalf("focused ID = %v, want Output name field %v", d.driver.Snapshot().Focused, scalarFocusID)
		}

		src.blockSaves.Store(true)
		p.start(false)
		w.inv.Invalidate()
		d.pump()
		src.AwaitSaveStarted(t)
		w.inv.Invalidate()
		d.pump()
		if !p.busy {
			t.Fatal("source settings form did not enter busy state while saving")
		}

		assertSettingsReadOnlyControlRejectsEdits(t, d, "Output name", scalarFocusID, func() string { return p.controls["root"]["output-name"].input.Text }, wantScalar)
		assertSettingsReadOnlyControlRejectsEdits(t, d, "Referenced files", gfx.ID{}, func() string { return p.controls["root"]["files"].input.Text }, wantList)
		// When busy, both root and child enum fields render as ReadOnly TextFields labeled "Target".
		enumText := i18n.SharedFormat(language, "desktop.sourceSettings.inherit", map[string]string{"value": "Version 1"})
		var targetValues []string
		for _, h := range d.driver.Snapshot().Hits {
			if h.Label == "Target" && h.Role == gfx.RoleTextField {
				if !h.ReadOnly || h.Disabled {
					t.Fatalf("busy Target hit = readOnly:%v disabled:%v, want readOnly=true disabled=false", h.ReadOnly, h.Disabled)
				}
				targetValues = append(targetValues, h.Value)
			}
		}
		if len(targetValues) != 2 || targetValues[0] != enumText || targetValues[1] != "Version 2" {
			t.Fatalf("busy Target readOnly values = %v, want [%q %q]", targetValues, enumText, "Version 2")
		}
		assertSettingsReadOnlyControlRejectsEdits(t, d, "Target", gfx.ID{}, func() string { return d.hit("Target").Value }, "Version 2")

		for _, action := range []string{
			i18n.Shared(language, "desktop.pluginSettings.save"),
			i18n.Shared(language, "desktop.pluginSettings.reload"),
			i18n.Shared(language, "desktop.sourceSettings.close"),
			i18n.Shared(language, "desktop.pluginSettings.reset"),
			i18n.Shared(language, "desktop.pluginSettings.browse"),
		} {
			matched := 0
			for _, hit := range d.driver.Snapshot().Hits {
				if hit.Label != action {
					continue
				}
				matched++
				if !hit.Disabled {
					t.Fatalf("button %q remained enabled while source settings save is busy", action)
				}
			}
			if matched == 0 {
				t.Fatalf("expected button %q to be rendered while source settings save is busy", action)
			}
		}
		if got := src.saveCalls.Load(); got != 1 {
			t.Fatalf("SaveSources calls while busy = %d, want 1", got)
		}

		src.Release()
		waitSettingsEffect(t, d, "source settings save", func() bool { return !p.busy })
		select {
		case <-base.saves:
		default:
			t.Fatal("SaveSources did not record submitted edits")
		}
		scalarHit = d.hit("Output name")
		listHit = d.hit("Referenced files")
		if scalarHit.ReadOnly || listHit.ReadOnly {
			t.Fatalf("source fields remained read-only after save: scalar=%v list=%v", scalarHit.ReadOnly, listHit.ReadOnly)
		}
		d.clickHit(scalarHit)
		n := len([]rune(p.controls["root"]["output-name"].input.Text))
		if err := d.driver.SelectText(n, n); err != nil {
			t.Fatal(err)
		}
		d.typeText("-v2")
		d.pump()
		if got := p.controls["root"]["output-name"].input.Text; got != "release-v2" {
			t.Fatalf("Output name after recovery = %q, want %q", got, "release-v2")
		}
	})

	t.Run("unwritable_source", func(t *testing.T) {
		base := nativeFormSource(t, adjustSourceSettingsFields(false))
		src := newBlockingNativeFormFixture(base)
		w := sourceFormWindow(t, src, "light")
		d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
		openNativeForm(t, w, d)
		d.pump()

		p := w.pluginSettings.sources
		wantScalar := p.controls["root"]["output-name"].input.Text
		wantList := p.controls["root"]["files"].input.Text
		enumText := i18n.SharedFormat(language, "desktop.sourceSettings.inherit", map[string]string{"value": "Version 1"})
		assertSettingsReadOnlyControlRejectsEdits(t, d, "Output name", gfx.ID{}, func() string { return p.controls["root"]["output-name"].input.Text }, wantScalar)
		assertSettingsReadOnlyControlRejectsEdits(t, d, "Referenced files", gfx.ID{}, func() string { return p.controls["root"]["files"].input.Text }, wantList)
		assertSettingsReadOnlyControlRejectsEdits(t, d, "Target", gfx.ID{}, func() string { return d.hit("Target").Value }, enumText)
	})
}

type blockingPluginSettingsSource struct {
	settingsFormSource
	blockSaves atomic.Bool
	saveCalls  atomic.Int32
	started    chan struct{}
	release    chan struct{}
	startOnce  sync.Once
	relOnce    sync.Once
}

func newBlockingPluginSettingsSource(base settingsFormSource) *blockingPluginSettingsSource {
	return &blockingPluginSettingsSource{
		settingsFormSource: base,
		started:            make(chan struct{}),
		release:            make(chan struct{}),
	}
}

func (s *blockingPluginSettingsSource) Release() {
	s.relOnce.Do(func() { close(s.release) })
}

func (s *blockingPluginSettingsSource) AwaitSaveStarted(t testing.TB) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.started:
	case <-timer.C:
		t.Fatal("timed out waiting for plugin settings save to start")
	}
}

func (s *blockingPluginSettingsSource) Save(ctx context.Context, editor pluginservice.SettingsEditor, scope string, edits []core.PluginSettingEdit) (pluginsettings.SaveResult, error) {
	s.saveCalls.Add(1)
	if s.blockSaves.Load() {
		s.startOnce.Do(func() { close(s.started) })
		select {
		case <-s.release:
		case <-ctx.Done():
			return pluginsettings.SaveResult{}, ctx.Err()
		}
	}
	return s.settingsFormSource.Save(ctx, editor, scope, edits)
}

func pluginSettingsReadOnlyFixture(t *testing.T, theme string, language i18n.Language) (*window, *blockingPluginSettingsSource) {
	t.Helper()
	data, err := os.ReadFile(contractfixture.CoreFixture("plugins/settings-documents.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest json.RawMessage `json:"manifest"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(fixture.Manifest, &manifest); err != nil {
		t.Fatal(err)
	}
	const pluginID = "dev.example.settings-readonly"
	manifest["id"] = json.RawMessage(`"` + pluginID + `"`)
	manifest["settings"] = json.RawMessage(`[{"id":"count","type":"integer","title":"Count","default":3,"minimum":1,"maximum":10},{"id":"label","type":"text","title":"Label","default":"base","pattern":"[a-z]+","maxLength":8,"scope":"project"}]`)
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	src := newBlockingPluginSettingsSource(settingsFormSource{
		store:     pluginsettings.New(core.NewClient(), t.TempDir()),
		manifest:  encoded,
		workspace: t.TempDir(),
	})
	fetch := func(context.Context) (marketplace.Snapshot, error) {
		return marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: []core.MarketplacePlugin{{ID: pluginID, Name: "Settings Readonly", LatestVersion: "1.0.0"}}}}, nil
	}
	w := newWindow(NewController(Options{
		Text:                 func() *i18n.Messages { return i18n.For(language) },
		Language:             func() i18n.Language { return language },
		SystemLanguage:       language,
		SystemDark:           func() bool { return theme == "dark" },
		PluginSettings:       src,
		Marketplace:          fetch,
		MarketplaceInstalled: fetch,
		PluginState:          func(string) PluginState { return PluginState{Installed: true} },
		InstalledPlugins: func() []PluginFacts {
			return []PluginFacts{{ID: pluginID, Name: "Settings Readonly", Version: "1.0.0", Settings: 2}}
		},
	}), Values{Language: language.Code(), Theme: theme})
	w.sess.page = pagePlugins
	w.installed.tab = installedSettings
	return w, src
}

func TestPluginSettingsReadOnlyFieldRejectsInputWhileSaving(t *testing.T) {
	language := i18n.English
	w, src := pluginSettingsReadOnlyFixture(t, "dark", language)
	d := openWindow(t, w, func(config *app.Config) { config.Height = 1100 })
	// Release blocking save before driver.Close in LIFO order.
	t.Cleanup(src.Release)
	waitSettingsEffect(t, d, "plugin settings load", func() bool {
		if w.pluginSettings.failed != nil {
			t.Fatalf("plugin settings load failed: %v", w.pluginSettings.failed)
		}
		return w.pluginSettings.loaded && !w.pluginSettings.running
	})

	countHit := d.hit("Count")
	if countHit.ReadOnly || countHit.Disabled {
		t.Fatalf("Count field while idle: readOnly=%v disabled=%v", countHit.ReadOnly, countHit.Disabled)
	}
	d.clickHit(countHit)
	if err := d.driver.SelectText(0, len([]rune(w.pluginSettings.controls[0][0].text))); err != nil {
		t.Fatal(err)
	}
	d.typeText("7")
	d.pump()
	if got := w.pluginSettings.controls[0][0].text; got != "7" {
		t.Fatalf("Count while idle = %q, want %q", got, "7")
	}
	countFocusID := d.hit("Count").ID
	if d.driver.Snapshot().Focused != countFocusID {
		t.Fatalf("focused ID = %v, want Count field %v", d.driver.Snapshot().Focused, countFocusID)
	}

	// Start Save while Count retains focus so focused->readOnly is exercised.
	src.blockSaves.Store(true)
	w.pluginSettings.save()
	w.inv.Invalidate()
	d.pump()
	src.AwaitSaveStarted(t)
	w.inv.Invalidate()
	d.pump()
	if !w.pluginSettings.running {
		t.Fatal("plugin settings form did not enter running state while saving")
	}

	assertSettingsReadOnlyControlRejectsEdits(t, d, "Count", countFocusID, func() string { return w.pluginSettings.controls[0][0].text }, "7")
	words := func(key string) string { return i18n.Shared(language, "desktop.pluginSettings."+key) }
	for _, action := range []string{words("save"), words("discardReload")} {
		if !d.hit(action).Disabled {
			t.Fatalf("button %q remained enabled while plugin settings save is running", action)
		}
	}
	if !d.first(words("reset")).Disabled {
		t.Fatal("Reset button remained enabled while plugin settings save is running")
	}
	if got := src.saveCalls.Load(); got != 1 {
		t.Fatalf("Save calls while running = %d, want 1", got)
	}

	src.Release()
	waitSettingsEffect(t, d, "plugin settings save", func() bool { return !w.pluginSettings.running })
	countHit = d.hit("Count")
	if countHit.ReadOnly || countHit.Disabled {
		t.Fatalf("Count field after save: readOnly=%v disabled=%v", countHit.ReadOnly, countHit.Disabled)
	}
	d.clickHit(countHit)
	if err := d.driver.SelectText(0, len([]rune(w.pluginSettings.controls[0][0].text))); err != nil {
		t.Fatal(err)
	}
	d.typeText("8")
	d.pump()
	if got := w.pluginSettings.controls[0][0].text; got != "8" {
		t.Fatalf("Count after recovery = %q, want %q", got, "8")
	}

	// Discard draft so scope selector becomes available, then verify global-only Count in Project scope.
	d.click(words("discardReload"))
	waitSettingsEffect(t, d, "plugin settings reload", func() bool { return !w.pluginSettings.running && !w.pluginSettings.hasDraft() })
	d.click(words("scope"))
	d.click(words("project"))
	d.pump()
	assertSettingsReadOnlyControlRejectsEdits(t, d, "Count", gfx.ID{}, func() string { return w.pluginSettings.controls[1][0].text }, "7")
}
