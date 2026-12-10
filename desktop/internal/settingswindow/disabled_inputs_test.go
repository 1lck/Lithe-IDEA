package settingswindow

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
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

func newBlockingGitIdentitySource(t testing.TB, base *fakeGitIdentitySource) *blockingGitIdentitySource {
	t.Helper()
	src := &blockingGitIdentitySource{
		fakeGitIdentitySource: base,
		started:               make(chan struct{}),
		release:               make(chan struct{}),
	}
	t.Cleanup(src.Release)
	return src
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
