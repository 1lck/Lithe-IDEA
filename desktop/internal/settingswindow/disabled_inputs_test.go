package settingswindow

import (
	"context"
	"errors"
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

	// Enable the write gate and explicitly click the enabled Save button for Name.
	src.blockWrites.Store(true)
	d.clickHit(d.first(i18n.Shared(language, "desktop.git.settings.identitySave")))
	src.AwaitWriteStarted(t)
	w.inv.Invalidate()
	d.pump()
	if !w.gitIdentity.busy {
		t.Fatal("git identity state did not enter busy state while saving")
	}

	for _, tc := range []struct {
		label   string
		current func() string
		want    string
	}{
		{label: nameLabel, current: w.gitIdentity.name.Text, want: wantName},
		{label: emailLabel, current: w.gitIdentity.email.Text, want: wantEmail},
	} {
		hit := d.hit(tc.label)
		if hit.Role != gfx.RoleTextField || !hit.Disabled {
			t.Fatalf("%q hit = role %v disabled %v, want RoleTextField disabled=true", tc.label, hit.Role, hit.Disabled)
		}
		if err := d.driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q while still focused accepted typing: %v (want app.ErrNoTextInput)", tc.label, err)
		}
		d.key(gfx.KeyBackspace)
		if got := tc.current(); got != tc.want {
			t.Fatalf("%q changed while focused+disabled: got %q, want %q", tc.label, got, tc.want)
		}

		d.clickHit(hit)
		if err := d.driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q after click while disabled accepted typing: %v (want app.ErrNoTextInput)", tc.label, err)
		}
		d.key(gfx.KeyBackspace)
		if got := tc.current(); got != tc.want {
			t.Fatalf("%q changed after click+disabled: got %q, want %q", tc.label, got, tc.want)
		}
	}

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
