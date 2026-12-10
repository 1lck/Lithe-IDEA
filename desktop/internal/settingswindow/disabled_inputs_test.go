package settingswindow

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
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
