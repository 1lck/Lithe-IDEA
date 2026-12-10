package settingswindow

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// TestNetworkPageChecksTheDraftAndSaysWhatItFound walks the Network page's connection check:
// it sends the unsaved draft off the window thread and says so while it runs, then shows the
// time an answer took, the status of an answer that is not one, or why none came, followed by
// the exclusion entries Core ignored. A draft
// without a server is answered at once without a request, Revert forgets the outcome, and only
// a custom server offers the check.
func TestNetworkPageChecksTheDraftAndSaysWhatItFound(t *testing.T) {
	var mu sync.Mutex
	var drafts []NetworkSettings
	var passwords []*string
	next := NetworkCheck{Status: 204, Elapsed: 42 * time.Millisecond}
	release := make(chan struct{})
	w := newWindow(NewController(Options{
		SetNetwork: func(NetworkSettings, *string) {},
		CheckNetwork: func(ctx context.Context, draft NetworkSettings, password *string) NetworkCheck {
			mu.Lock()
			drafts, passwords = append(drafts, draft), append(passwords, password)
			outcome, first := next, len(drafts) == 1
			mu.Unlock()
			if first {
				select {
				case <-release:
				case <-ctx.Done():
					return NetworkCheck{Err: ctx.Err()}
				}
			}
			return outcome
		},
	}), Values{Network: NetworkSettings{Mode: "custom", Host: "proxy.example.com", Port: 8080, Username: "ada", HasPassword: true}})
	w.sess.page = pageNetwork
	d := openWindow(t, w)
	text := func(id string) string { return i18n.Shared(i18n.English, id) }
	format := func(id, value string) string {
		return i18n.SharedFormat(i18n.English, id, map[string]string{"arg1": value})
	}
	calls := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(drafts)
	}
	set := func(outcome NetworkCheck) {
		mu.Lock()
		next = outcome
		mu.Unlock()
	}

	d.click(text("settings.network.testConnection"))
	d.until("the running check", func() bool { return d.has(text("settings.network.testing")) })
	close(release)
	succeeded := format("settings.network.connectionSucceeded", "42")
	d.until("the answer's time", func() bool { return d.text(succeeded) })
	mu.Lock()
	if drafts[0].Host != "proxy.example.com" || drafts[0].Port != 8080 || drafts[0].Username != "ada" || passwords[0] != nil {
		t.Fatalf("the check was handed %+v with password %v, want the draft keeping the saved password", drafts[0], passwords[0])
	}
	mu.Unlock()

	set(NetworkCheck{Status: 407, Elapsed: time.Millisecond})
	d.click(text("settings.network.testConnection"))
	d.until("the proxy's status", func() bool { return d.text(format("settings.network.proxyAnsweredWithHTTP", "407")) })

	set(NetworkCheck{Status: 204, Elapsed: 42 * time.Millisecond, IgnoredExclusions: []string{"*", "a..b"}})
	d.click(text("settings.network.testConnection"))
	ignored := succeeded + " " + i18n.SharedFormat(i18n.English, "desktop.settings.network.ignoredExclusions", map[string]string{"entries": "*, a..b"})
	d.until("the ignored exclusions", func() bool { return d.text(ignored) })

	set(NetworkCheck{Err: errors.New("connection refused")})
	d.click(text("settings.network.testConnection"))
	d.until("the cause", func() bool { return d.text(text("settings.network.checkFailed") + " connection refused") })

	d.click(text("desktop.settings.network.revert"))
	d.pump()
	if d.text(text("settings.network.checkFailed") + " connection refused") {
		t.Fatal("Revert kept the outcome of the draft it threw away")
	}

	w.network.host.SetText("")
	d.pump()
	before := calls()
	d.click(text("settings.network.testConnection"))
	d.pump()
	if !d.text(text("settings.network.enterAddressAndPort")) || calls() != before {
		t.Fatalf("a draft without a server: shown %v, checks %d → %d", d.text(text("settings.network.enterAddressAndPort")), before, calls())
	}

	w.network.mode = "direct"
	d.until("the page without a custom server", func() bool { return !d.has(text("desktop.settings.network.host")) })
	if d.has(text("settings.network.testConnection")) || d.text(text("settings.network.enterAddressAndPort")) {
		t.Fatal("the check is offered without a custom server")
	}
}

// TestNetworkPageModesApplyValidationAndRevert walks the Network page's mode selection,
// SOCKS5/HTTP type switching, exclusions normalization, password write/keep/clear semantics
// without exposing stored secrets, invalid port rejection, and Revert.
func TestNetworkPageModesApplyValidationAndRevert(t *testing.T) {
	type appliedCall struct {
		settings NetworkSettings
		password *string
	}
	var mu sync.Mutex
	var applied []appliedCall
	w := newWindow(NewController(Options{
		SetNetwork: func(next NetworkSettings, password *string) {
			var pwCopy *string
			if password != nil {
				v := *password
				pwCopy = &v
			}
			mu.Lock()
			applied = append(applied, appliedCall{settings: next, password: pwCopy})
			mu.Unlock()
		},
	}), Values{})
	w.sess.page = pageNetwork
	d := openWindow(t, w)
	text := func(id string) string { return i18n.Shared(i18n.English, id) }
	applyCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(applied)
	}

	if d.has(text("desktop.settings.network.host")) || d.has(text("settings.network.testConnection")) {
		t.Fatal("system mode exposed custom proxy fields")
	}

	d.click(text("desktop.settings.network.mode"))
	d.click(text("desktop.settings.network.direct"))
	d.pump()
	if d.has(text("desktop.settings.network.host")) {
		t.Fatal("direct mode exposed custom proxy fields")
	}
	d.click(text("desktop.settings.network.apply"))
	d.pump()
	if applyCount() != 1 || applied[0].settings.Mode != "direct" || applied[0].password != nil {
		t.Fatalf("direct apply = %+v", applied)
	}

	d.click(text("desktop.settings.network.mode"))
	d.click(text("desktop.settings.network.custom"))
	d.pump()
	d.click(text("desktop.settings.network.type"))
	d.click("SOCKS5")
	d.pump()
	w.network.host.SetText("  proxy.internal  ")
	w.network.port.SetText(" 1080 ")
	w.network.username.SetText(" ada ")
	w.network.password.SetText("s3cr3t")
	w.network.exclusions.SetText(" localhost, *.corp; 10.0.0.0/8\nlocalhost ;  ")
	d.pump()

	d.click(text("desktop.settings.network.apply"))
	d.pump()
	if applyCount() != 2 {
		t.Fatalf("apply count = %d, want 2", applyCount())
	}
	got := applied[1]
	if got.settings.Mode != "custom" || got.settings.ProxyType != "socks5" ||
		got.settings.Host != "proxy.internal" || got.settings.Port != 1080 ||
		got.settings.Username != "ada" || !got.settings.HasPassword ||
		!reflect.DeepEqual(got.settings.Exclusions, []string{"localhost", "*.corp", "10.0.0.0/8"}) ||
		got.password == nil || *got.password != "s3cr3t" {
		t.Fatalf("custom apply = %+v (pw=%v)", got.settings, got.password)
	}
	if w.network.password.Text() != "" || d.text("s3cr3t") {
		t.Fatal("stored password remained visible in the page after Apply")
	}
	if !d.has(text("desktop.settings.network.clearPassword")) {
		t.Fatal("clear password action missing when a stored password exists")
	}

	// Changing host with an empty password field preserves the stored password (password == nil).
	w.network.host.SetText("proxy2.internal")
	d.pump()
	d.click(text("desktop.settings.network.apply"))
	d.pump()
	if applyCount() != 3 || applied[2].settings.Host != "proxy2.internal" || !applied[2].settings.HasPassword || applied[2].password != nil {
		t.Fatalf("host edit keeping password = %+v", applied[2])
	}

	// Clearing the password marks it for deletion with an empty non-nil string.
	d.click(text("desktop.settings.network.clearPassword"))
	d.pump()
	if d.has(text("desktop.settings.network.clearPassword")) {
		t.Fatal("clear password button stayed visible after clearing")
	}
	d.click(text("desktop.settings.network.apply"))
	d.pump()
	if applyCount() != 4 || applied[3].settings.HasPassword || applied[3].password == nil || *applied[3].password != "" {
		t.Fatalf("clear password apply = %+v", applied[3])
	}

	// Invalid ports are rejected without saving, and Revert restores stored values and clears the error.
	for _, badPort := range []string{"0", "65536", "abc", "-1"} {
		w.network.port.SetText(badPort)
		d.pump()
		d.click(text("desktop.settings.network.apply"))
		d.pump()
		if applyCount() != 4 || !d.wrapped(text("desktop.settings.network.invalidPort")) {
			t.Fatalf("bad port %q: apply count = %d, invalidPort shown = %v",
				badPort, applyCount(), d.wrapped(text("desktop.settings.network.invalidPort")))
		}
	}
	d.click(text("desktop.settings.network.revert"))
	d.pump()
	if d.wrapped(text("desktop.settings.network.invalidPort")) || w.network.port.Text() != "1080" || applyCount() != 4 {
		t.Fatalf("after Revert: invalidPort=%v port=%q applyCount=%d",
			d.wrapped(text("desktop.settings.network.invalidPort")), w.network.port.Text(), applyCount())
	}
}

// TestNetworkPageDropsStaleCheckAndRejectsInvalidPortCheck verifies that Revert invalidates
// an in-flight connection check so its late response is ignored, and invalid ports fail fast
// without invoking CheckNetwork.
func TestNetworkPageDropsStaleCheckAndRejectsInvalidPortCheck(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }

	var callsMu sync.Mutex
	var calls int
	w := newWindow(NewController(Options{
		SetNetwork: func(NetworkSettings, *string) {},
		CheckNetwork: func(ctx context.Context, _ NetworkSettings, _ *string) NetworkCheck {
			callsMu.Lock()
			calls++
			callsMu.Unlock()
			startOnce.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return NetworkCheck{Err: ctx.Err()}
			}
			return NetworkCheck{Status: 204, Elapsed: 42 * time.Millisecond}
		},
	}), Values{Network: NetworkSettings{Mode: "custom", Host: "proxy.example.com", Port: 8080}})
	w.sess.page = pageNetwork
	d := openWindow(t, w)
	t.Cleanup(func() {
		unblock()
		if idle := w.network.check.idleChan(); idle != nil {
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-idle:
			case <-timer.C:
				t.Error("timed out waiting for connection check goroutine in cleanup")
			}
		}
	})
	text := func(id string) string { return i18n.Shared(i18n.English, id) }
	succeeded := i18n.SharedFormat(i18n.English, "settings.network.connectionSucceeded", map[string]string{"arg1": "42"})

	d.click(text("settings.network.testConnection"))
	d.pump()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-started:
	case <-timer.C:
		t.Fatal("timed out waiting for connection check to start")
	}

	d.click(text("desktop.settings.network.revert"))
	d.pump()
	unblock()
	if idle := w.network.check.idleChan(); idle != nil {
		wait := time.NewTimer(5 * time.Second)
		defer wait.Stop()
		select {
		case <-idle:
		case <-wait.C:
			t.Fatal("timed out waiting for stale connection check goroutine to exit")
		}
	}
	d.pump()
	if d.has(text("settings.network.testing")) || d.text(succeeded) {
		t.Fatal("stale connection check outcome appeared after Revert")
	}

	callsMu.Lock()
	beforeInvalid := calls
	callsMu.Unlock()
	w.network.port.SetText("99999")
	d.pump()
	d.click(text("settings.network.testConnection"))
	d.pump()
	callsMu.Lock()
	afterInvalid := calls
	callsMu.Unlock()
	if !d.text(text("settings.network.enterAddressAndPort")) || afterInvalid != beforeInvalid {
		t.Fatalf("invalid port check: shown=%v calls %d -> %d", d.text(text("settings.network.enterAddressAndPort")), beforeInvalid, afterInvalid)
	}
}
