package nativeplugin

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Read the actual screenshot: both the icon and the label background must
// change. A theme call outside a paint scope silently leaves a light label.
func verifyPalette(t *testing.T, name string, dark bool) {
	t.Helper()
	f, err := os.Open(filepath.Join(os.Getenv("GITHUB_PANEL_SHOTS"), name+".png"))
	check(t, err)
	defer f.Close()
	img, err := png.Decode(f)
	check(t, err)
	bg := uint32(0xd8f2ed)
	if dark {
		bg = 0x0c2e28
	}
	icon, label := 0, 0
	for y := 0; y < img.Bounds().Dy()/2; y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			switch (r>>8)<<16 | (g>>8)<<8 | (b >> 8) {
			case 0x00aa88:
				icon++
			case bg:
				label++
			}
		}
	}
	if icon == 0 || label == 0 {
		t.Fatalf("%s: icon=%d background=%d (%06x)", name, icon, label, bg)
	}
}

func TestAccountAndPalette(t *testing.T) {
	for _, tc := range []struct{ locale, account, colors, color, save, newPR, title, description, preview, edit, create, composer string }{
		{"en-US", "GitHub account", "Status colors", "ⓘ Icon color · #RRGGBB", "Save color", "New PR", "Title", "Description", "Preview", "Edit", "Create", "Leave a comment"},
		{"zh-CN", "GitHub 账号", "状态配色", "ⓘ 图标颜色 · #RRGGBB", "保存颜色", "新建 PR", "标题", "描述", "预览", "编辑", "创建", "发表评论"},
	} {
		for _, theme := range []string{"light", "dark"} {
			prefix := tc.locale + "-" + theme
			t.Run(prefix, func(t *testing.T) {
				p := openPanel(t, tc.locale, theme == "dark")
				rows := strings.Replace(pulls, `"number":73`, `"number":73,"reviewStatus":"reviewRequested"`, 1)
				p.answer(t, p.answerRepos(t, noRepos), rows, "Add keyboard navigation")
				p.icon(t, tc.account)
				p.expect(t, "dev")
				p.shot(t, prefix+"-account")
				p.press(t, tc.colors)
				check(t, p.Frame())
				check(t, p.ClickLabel(tc.color))
				check(t, p.Keys("cmd+a"))
				check(t, p.Type("#00AA88"))
				check(t, p.Frame())
				p.shot(t, prefix+"-palette")
				p.press(t, tc.save)
				r := receive(t, p.requests)
				if args := decode(t, r); r.name != "github.repos" || args["action"] != "color" || args["status"] != "reviewRequested" || args["color"] != "#00AA88" || args["previous"] != "" {
					t.Fatalf("unexpected color request: %s %s", r.name, r.args)
				}
				p.answer(t, r, `{"registered":[],"selected":"","colors":{"reviewRequested":"#00AA88"}}`, "Add keyboard navigation")
				p.shot(t, prefix+"-palette-applied")
				verifyPalette(t, prefix+"-palette-applied", theme == "dark")
				p.icon(t, tc.newPR)
				p.answer(t, receive(t, p.requests), `{"branch":"topic","published":true,"base":"main"}`, tc.title)
				check(t, p.ClickLabel(tc.title))
				check(t, p.Type("Release notes"))
				check(t, p.ClickLabel(tc.description))
				check(t, p.Type("## Summary\nFixes #42 by @dev"))
				check(t, p.Frame())
				p.press(t, tc.preview)
				check(t, p.Frame())
				p.expect(t, "Summary")
				p.expect(t, "topic → main")
				p.shot(t, prefix+"-create-preview")
				p.press(t, tc.edit)
				check(t, p.Frame())
				p.press(t, tc.create)
				cr := receive(t, p.requests)
				if args := decode(t, cr); args["action"] != "create" || args["body"] != "## Summary\nFixes #42 by @dev" || args["head"] != "topic" || args["base"] != "main" || args["title"] != "Release notes" {
					t.Fatalf("draft changed: %s", cr.args)
				}
				editor := openSurface(t, tc.locale, theme == "dark", "PR #73 · demo/repo")
				editor.answer(t, receive(t, editor.requests), detail, "Navigate the list with arrow keys.")
				check(t, editor.ClickLabel(tc.composer))
				check(t, editor.Type("**Feedback** on #42"))
				check(t, editor.Frame())
				editor.press(t, tc.preview)
				check(t, editor.Frame())
				editor.expect(t, "Feedback")
				editor.shot(t, prefix+"-comment-preview")
				editor.press(t, "#42")
				link := receive(t, editor.requests)
				if link.name != "github.openUrl" || decode(t, link)["url"] != "https://github.com/demo/repo/issues/42" {
					t.Fatal(link.name, string(link.args))
				}
				editor.answer(t, link, `{"ok":true}`, "Feedback")
				editor.press(t, tc.edit)
				check(t, editor.Frame())
				editor.expect(t, "**Feedback** on #42")
			})
		}
	}
}

func TestAccountLifecycle(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.icon(t, "GitHub account")
	p.press(t, "Sign out locally")
	check(t, p.Frame())
	p.shot(t, "en-US-signout")
	p.press(t, "Confirm sign out")
	out := receive(t, p.requests)
	if args := decode(t, out); out.name != "github.account" || args["action"] != "logout" || args["login"] != "dev" {
		t.Fatal(out.name, string(out.args))
	}
	p.answer(t, out, `{"ok":true}`, "")
	status := receive(t, p.requests)
	if decode(t, status)["action"] != "status" {
		t.Fatal(status.name)
	}
	p.answer(t, status, `{"login":""}`, "Not signed in to github.com")
	if p.shows(t, "Add keyboard navigation") {
		t.Fatal("stale account data")
	}
	p.press(t, "GitHub account")
	check(t, p.Frame())
	p.press(t, "Sign in with GitHub")
	login := receive(t, p.requests)
	if login.name != "github.account" || decode(t, login)["action"] != "login" {
		t.Fatal(login.name)
	}
	p.answer(t, login, `{"userCode":"TEST-ONLY"}`, "TEST-ONLY")
	wait := receive(t, p.requests)
	if args := decode(t, wait); args["action"] != "wait" || args["userCode"] != "TEST-ONLY" {
		t.Fatal(string(wait.args))
	}
	p.shot(t, "en-US-device")
	p.answer(t, wait, `{"ok":true}`, "")
	p.answer(t, receive(t, p.requests), `{"login":"other"}`, "")
	p.answer(t, p.answerRepos(t, noRepos), empty, "No matching pull requests or issues.")
	p.icon(t, "GitHub account")
	p.expect(t, "other")
}

func (p *panel) advanceRefresh(t *testing.T, duration time.Duration) {
	t.Helper()
	check(t, p.Advance(duration))
	check(t, p.Frame())
	check(t, p.Frame())
}

func TestHiddenSurfaceSkipsRefresh(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.hidden = true
	check(t, p.Frame())
	p.advanceRefresh(t, 6*time.Minute)
	if len(p.requests) != 0 || p.shows(t, "Add keyboard navigation") {
		t.Fatal("hidden surface refreshed")
	}
	p.hidden = false
	p.advanceRefresh(t, 6*time.Minute)
	p.expect(t, "Add keyboard navigation")
	if len(p.requests) != 0 {
		t.Fatal("idle poll")
	}
}

// Force only this test's own view helper to exit. Its replacement must read
// the current identity, not replay the previously visible account's list.
func TestHelperRestoresCurrentAccount(t *testing.T) {
	t.Setenv("GITHUB_PANEL_ISOLATED", "1")
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	v := p.native.(*viewProcess)
	old := v.link
	p.restart = true
	old.kill()
	select {
	case <-old.dead:
	case <-time.After(5 * time.Second):
		t.Fatal("test helper did not exit")
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		check(t, p.Frame())
		if !p.restart && len(p.requests) > 0 {
			break
		}
		select {
		case <-p.wake:
		case <-deadline.C:
			t.Fatal("no identity recheck after restart")
		}
	}
	r := receive(t, p.requests)
	if v.link == old || r.name != "github.account" || decode(t, r)["action"] != "status" {
		t.Fatal("replacement did not restore from the backend")
	}
	p.answer(t, r, `{"login":""}`, "Not signed in to github.com")
	if p.shows(t, "Add keyboard navigation") {
		t.Fatal("stale list after restart")
	}
}

// Send duplicate notifications while the real view is hidden.
func deliverChange(t *testing.T, target *panel, topic string) {
	t.Helper()
	if !target.native.Notify(topic, nil) {
		t.Fatalf("view rejected %q", topic)
	}
}

func TestHiddenViewRechecksIdentity(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.hidden = true
	check(t, p.Frame())
	deliverChange(t, p, "account")
	deliverChange(t, p, "account")
	check(t, p.Frame())
	if len(p.requests) != 0 {
		t.Fatal("hidden view reloaded")
	}
	p.hidden = false
	check(t, p.Frame())
	r := receive(t, p.requests)
	if r.name != "github.account" || decode(t, r)["action"] != "status" || decode(t, r)["previousLogin"] != nil {
		t.Fatal("recheck must not echo the invalidation")
	}
	p.answer(t, r, `{"login":""}`, "Not signed in to github.com")
	if len(p.requests) != 0 || p.shows(t, "Add keyboard navigation") {
		t.Fatal("duplicate recheck or stale account data")
	}
}

func TestRevocationWakesOtherSurface(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	editor := openSurface(t, "en-US", false, "PR #73 · demo/repo")
	pending := receive(t, editor.requests)
	p.icon(t, "Refresh")
	refresh := receive(t, p.requests)
	p.answer(t, refresh, broadcastFromBackend(t, refresh, editor, 401, `{}`, "account"), "Not signed in to github.com")
	check(t, editor.Frame())
	if !receive(t, pending.cancelled) {
		t.Fatal("old request not cancelled")
	}
	status := receive(t, editor.requests)
	if status.name != "github.account" || decode(t, status)["action"] != "status" {
		t.Fatal(status.name)
	}
	editor.answer(t, status, `{"login":""}`, "Not signed in to github.com")
	if editor.shows(t, "Add keyboard navigation") {
		t.Fatal("old identity survived revocation")
	}
}

func TestPreferenceSyncKeepsCreateTarget(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.icon(t, "New PR")
	p.answer(t, receive(t, p.requests), `{"branch":"topic","published":true,"base":"main"}`, "Title")
	check(t, p.ClickLabel("Title"))
	check(t, p.Type("Local draft"))
	check(t, p.Frame())
	other := openPanel(t, "en-US", true)
	other.answer(t, other.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	other.icon(t, "Add repositories")
	check(t, other.ClickLabel("Repositories"))
	check(t, other.Type("other/project"))
	check(t, other.Frame())
	other.press(t, "Add")
	write := receive(t, other.requests)
	changed := broadcastFromBackend(t, write, p, 0, "", "preferences")
	other.answer(t, write, changed, "")
	check(t, p.Frame())
	p.press(t, "Preview")
	check(t, p.Frame())
	p.expect(t, "demo/repo")
	p.expect(t, "Local draft")
	p.press(t, "Cancel")
	check(t, p.Frame())
	r := receive(t, p.requests)
	if r.name != "github.repos" || decode(t, r)["action"] != "get" {
		t.Fatal(r.name, string(r.args))
	}
	p.answer(t, r, changed, "")
	list := receive(t, p.requests)
	if list.name != "github.list" || decode(t, list)["repo"] != "other/project" {
		t.Fatal(string(list.args))
	}
}

func TestSyncFailurePreservesListAndDisablesWrites(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.icon(t, "GitHub account")
	p.press(t, "Refresh account")
	p.answer(t, receive(t, p.requests), "", "Refresh account")
	p.press(t, "Cancel")
	check(t, p.Rest())
	p.expect(t, "Add keyboard navigation")
	if p.hasButton("New PR") {
		t.Fatal("write still enabled after failed identity probe")
	}
	p.press(t, "Refresh account")
	p.answer(t, receive(t, p.requests), `{"login":"dev"}`, "")
	p.answer(t, receive(t, p.requests), noRepos, "Add keyboard navigation")
	p.icon(t, "New PR")
}

func TestAccountChangeDropsDraft(t *testing.T) {
	p := openSurface(t, "en-US", false, "PR #73 · demo/repo")
	p.answer(t, receive(t, p.requests), detail, "PR checks")
	check(t, p.ClickLabel("Leave a comment"))
	check(t, p.Type("unsent"))
	check(t, p.Frame())
	other := openPanel(t, "en-US", true)
	other.answer(t, other.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	other.icon(t, "GitHub account")
	other.press(t, "Refresh account")
	probe := receive(t, other.requests)
	if decode(t, probe)["previousLogin"] != "dev" {
		t.Fatal("manual refresh lost the previous account")
	}
	other.answer(t, probe, broadcastFromBackend(t, probe, p, 200, `{"login":"new"}`, "account"), "")
	check(t, p.Frame())
	p.answer(t, receive(t, p.requests), `{"login":"new"}`, "")
	p.answer(t, receive(t, p.requests), detail, "Comment")
	if p.shows(t, "unsent") {
		t.Fatal("draft leaked across accounts")
	}
}

func TestRemoteComparison(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.icon(t, "New PR")
	p.answer(t, receive(t, p.requests), `{"branch":"topic","published":true,"base":"main"}`, "Title")
	check(t, p.ClickLabel("Title"))
	check(t, p.Type("Work in progress"))
	check(t, p.Frame())
	p.press(t, "Compare remote branches")
	compare := receive(t, p.requests)
	if args := decode(t, compare); compare.name != "github.compare" || args["repo"] != "demo/repo" || args["base"] != "main" || args["head"] != "topic" {
		t.Fatal(string(compare.args))
	}
	p.answer(t, compare, `{"base":"main","ahead":1,"behind":0,"partial":false,"commits":["Keyboard focus"],"files":[{"path":"focus.go","additions":1,"deletions":1,"patch":"@@ -1 +1 @@\n-old\n+new"}]}`, "Keyboard focus")
	p.shot(t, "en-US-remote-diff")
	p.press(t, "+1 −1  focus.go")
	diff := receive(t, p.requests)
	if diff.name != "github.showDiff" || decode(t, diff)["title"] != "focus.go" {
		t.Fatal(diff.name)
	}
	p.answer(t, diff, `{"ok":true}`, "Edit")
	p.press(t, "Edit")
	check(t, p.Frame())
	p.expect(t, "Work in progress")
}

func TestRunningChecksRefresh(t *testing.T) {
	p := openSurface(t, "en-US", false, "PR #73 · demo/repo")
	p.answer(t, receive(t, p.requests), detail, "PR checks")
	p.press(t, "PR checks")
	const checks = `{"repo":"demo/repo","items":[{"number":11,"title":"Unit tests","state":"in_progress","author":"dev","url":""}],"hasNext":false}`
	p.answer(t, receive(t, p.requests), checks, "Unit tests")
	p.advanceRefresh(t, 20*time.Second)
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.list" || args["kind"] != "checks" || args["number"] != float64(73) {
		t.Fatal(r.name, string(r.args))
	}
	p.answer(t, r, strings.Replace(checks, "in_progress", "success", 1), "Unit tests")
	p.advanceRefresh(t, 20*time.Second)
	p.icon(t, "Refresh")
	manual := receive(t, p.requests)
	if manual.name != "github.list" {
		t.Fatal(manual.name)
	}
}
