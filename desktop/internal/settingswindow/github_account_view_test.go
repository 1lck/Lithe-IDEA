package settingswindow

import (
	"errors"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestGitHubPageAccountAndDeviceFlowActions(t *testing.T) {
	savedCopy := copyText
	t.Cleanup(func() { copyText = savedCopy })
	var copied string
	var copyError error
	copyText = func(code string) error { copied = code; return copyError }
	state := GitHubState{Available: true}
	var signIns, signOuts, cancels int
	var opened string
	var reported []string
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(i18n.English) }, Language: func() i18n.Language { return i18n.English },
		OpenURL:       func(url string) { opened = url },
		SettingsError: func(operation string, _ error) { reported = append(reported, operation) },
		GitHub: &GitHubAccount{
			Snapshot: func() GitHubState { return state },
			SignIn:   func() { signIns++ }, SignOut: func() { signOuts++ }, Cancel: func() { cancels++ },
		},
	}), Values{Language: "en-US", Theme: "dark"})
	w.sess.page = pageGitHub
	d := openWindow(t, w)
	text := func(key string) string { return i18n.Shared(i18n.English, key) }
	if signIns != 0 || !d.text(text("desktop.github.disconnected")) {
		t.Fatal("opening account page triggered sign-in or omitted disconnected state")
	}
	d.clickHit(d.contentHit(text("desktop.github.signIn")))
	if signIns != 1 {
		t.Fatal("sign-in action not called")
	}
	state = GitHubState{Available: true, Waiting: true, UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}
	w.inv.Invalidate()
	d.pump()
	if !d.text(state.UserCode) || !d.has(text("desktop.github.copyCode")) {
		t.Fatal("device flow missing code or copy action")
	}
	d.click(text("desktop.github.copyCode"))
	if copied != state.UserCode {
		t.Fatalf("copied code %q", copied)
	}
	copyError = errors.New("clipboard unavailable")
	d.click(text("desktop.github.copyCode"))
	d.pump()
	if w.gitHubCopyError == "" || len(reported) != 1 || reported[0] != "settings_github_copy" {
		t.Fatal("copy failure was not displayed and logged")
	}
	d.clickHit(d.contentHit(text("desktop.github.openInBrowser")))
	if opened != state.VerificationURI {
		t.Fatalf("opened %q", opened)
	}
	d.clickHit(d.first(text("desktop.github.cancelSignIn")))
	if cancels != 1 {
		t.Fatal("cancel action not called")
	}
	state = GitHubState{Available: true, Connected: true, Login: "test-account"}
	w.inv.Invalidate()
	d.pump()
	if w.gitHubCopyError != "" {
		t.Fatal("copy failure survived the device flow")
	}
	if !d.text(state.Login) || !d.text(text("desktop.github.connectedBadge")) || d.has(text("desktop.github.signIn")) {
		t.Fatal("connected state did not replace device flow")
	}
	d.clickHit(d.contentHit(text("desktop.github.signOut")))
	if signOuts != 1 {
		t.Fatal("sign-out action not called")
	}
	state = GitHubState{Available: true, Error: "upstream error"}
	w.inv.Invalidate()
	d.pump()
	if !d.wrapped(state.Error) || !d.has(text("desktop.github.signIn")) {
		t.Fatal("error state missing retry action or upstream diagnostic")
	}
	if pageNamed("github") != pageGitHub || pageNames[pageGitHub] != "github" {
		t.Fatal("GitHub page cannot restore its stable name")
	}
}

func TestGitHubPageUnavailableStartingAndValidatingStates(t *testing.T) {
	state := GitHubState{Available: false}
	var cancels int
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(i18n.English) }, Language: func() i18n.Language { return i18n.English },
		GitHub: &GitHubAccount{
			Snapshot: func() GitHubState { return state },
			SignIn:   func() {},
			SignOut:  func() {},
			Cancel:   func() { cancels++ },
		},
	}), Values{Language: "en-US", Theme: "dark"})
	w.sess.page = pageGitHub
	d := openWindow(t, w)
	text := func(key string) string { return i18n.Shared(i18n.English, key) }

	if !d.text(text("desktop.github.unavailable")) || d.has(text("desktop.github.signIn")) {
		t.Fatal("unavailable state did not show unavailable hint or hide sign-in button")
	}

	for _, phase := range []struct {
		name  string
		state GitHubState
		want  int
	}{
		{name: "starting", state: GitHubState{Available: true, Starting: true}, want: 1},
		{name: "validating", state: GitHubState{Available: true, Validating: true}, want: 2},
	} {
		state = phase.state
		w.inv.Invalidate()
		d.pump()
		if !d.text(text("desktop.github.working")) {
			t.Fatalf("%s state did not render working label", phase.name)
		}
		d.clickHit(d.first(text("desktop.github.cancelSignIn")))
		if cancels != phase.want {
			t.Fatalf("%s cancel count = %d, want %d", phase.name, cancels, phase.want)
		}
	}
}

func TestGitHubPageInboxColorCard(t *testing.T) {
	var set, reset string
	colors := &GitHubInboxColors{
		Snapshot: func() []GitHubStatusColor {
			return []GitHubStatusColor{
				{Status: "reReviewRequested", DefaultHex: "#e8710a"},
				{Status: "open", DefaultHex: "#2e9e4f"},
			}
		},
		Set:   func(status, hex string) { set = status + "=" + hex },
		Reset: func() { reset = "reset" },
	}
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(i18n.English) }, Language: func() i18n.Language { return i18n.English },
		GitHub: &GitHubAccount{Snapshot: func() GitHubState { return GitHubState{Available: true} }, InboxColors: colors},
	}), Values{Language: "en-US", Theme: "dark"})
	w.sess.page = pageGitHub
	d := openWindow(t, w)
	text := func(key string) string { return i18n.Shared(i18n.English, key) }
	if !d.text(text("desktop.github.inbox.colorsTitle")) || !d.text(text("desktop.github.inbox.statusOpen")) {
		t.Fatal("GitHub page omitted the inbox status colors card")
	}
	d.clickHit(d.contentHit(text("desktop.github.inbox.color.orange")))
	if set != "reReviewRequested=#e8710a" {
		t.Fatalf("set = %q", set)
	}
	d.clickHit(d.contentHit(text("desktop.github.inbox.colorsReset")))
	if reset != "reset" {
		t.Fatalf("reset = %q", reset)
	}
}
