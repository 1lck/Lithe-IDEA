package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

const pulls = `{"repo":"demo/repo","items":[{"number":73,"title":"Add keyboard navigation","state":"open","author":"alex","url":"https://github.com/demo/repo/pull/73","pull":true,"headRef":"keys","baseRef":"main","updatedAt":"2026-12-19T10:00:00Z"},{"number":88,"title":"修复中文输入法焦点","state":"open","author":"lee","url":"","pull":true,"updatedAt":"2026-12-19T09:00:00Z"}],"hasNext":true}`
const empty = `{"repo":"demo/repo","items":[],"hasNext":false}`
const noRepos = `{"registered":[],"selected":""}`
const detail = `{"title":"Add keyboard navigation","body":"Navigate the list with arrow keys.","state":"open","author":"alex","url":"https://github.com/demo/repo/pull/73"}`

type requestProbe struct {
	name      string
	args      json.RawMessage
	reply     chan string
	cancelled chan bool
}

type panel struct {
	*headless.Session
	native   *Session
	requests chan requestProbe
	wake     chan struct{}
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("missing native bridge event")
		var zero T
		return zero
	}
}

func openPanel(t *testing.T, locale string, dark bool) *panel {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	p := &panel{requests: make(chan requestProbe, 8), wake: make(chan struct{}, 1)}
	o := options(t, locale)
	o.Wake = func() {
		select {
		case p.wake <- struct{}{}:
		default:
		}
	}
	o.Invoke = func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		if _, ok := ctx.Deadline(); ok {
			return nil, errors.New("unexpected native deadline")
		}
		r := requestProbe{name, args, make(chan string, 1), make(chan bool, 1)}
		select {
		case p.requests <- r:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
			return nil, errors.New("unexpected request burst")
		}
		select {
		case result := <-r.reply:
			return json.RawMessage(result), nil
		case <-ctx.Done():
			r.cancelled <- true
			return json.RawMessage(pulls), nil // A late success must not replace the new destination.
		case <-time.After(15 * time.Second):
			return nil, errors.New("test did not answer request")
		}
	}
	var err error
	p.native, err = Open(context.Background(), o)
	check(t, err)
	t.Cleanup(func() {
		if err := p.native.Close(); err != nil {
			t.Error(err)
		}
	})
	theme := gfx.LightTheme()
	if dark {
		theme = gfx.DarkTheme()
	}
	page := ui.NewPage(ui.PageConfig{Theme: &theme, View: func() {
		ui.Column().Fill().Children(func() {
			if err := p.native.View(); err != nil {
				t.Error(err, capi.LastError())
			}
		})
	}})
	p.Session, err = headless.Open(desktop.Configure(page, app.Config{Title: "GitHub", Width: 360, Height: 520}), nil, headless.Options{Scale: 2, Strict: true})
	check(t, err)
	t.Cleanup(p.Session.Close)
	return p
}

func (p *panel) expect(t *testing.T, text string) {
	t.Helper()
	if !slices.Contains(p.Texts(), text) {
		t.Fatalf("missing %q in %q (capi: %v)", text, p.Texts(), capi.LastError())
	}
}

func (p *panel) press(t *testing.T, text string) {
	t.Helper()
	p.expect(t, text)
	check(t, p.ClickLabel(text))
	check(t, p.Frame())
	check(t, capi.LastError())
}

// icon presses an icon-only button by its accessible name, which is also its
// tooltip. Its label text paints transparent, so the icon is what is visible.
func (p *panel) icon(t *testing.T, label string) {
	t.Helper()
	check(t, p.ClickLabel(label))
	check(t, p.Frame())
	check(t, capi.LastError())
}

func (p *panel) hasButton(label string) bool {
	_, ok := p.Hit(label)
	return ok
}

func (p *panel) answer(t *testing.T, r requestProbe, data, want string) {
	t.Helper()
	for {
		select {
		case <-p.wake:
		default:
			r.reply <- data
			goto wait
		}
	}
wait:
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-p.wake:
			check(t, p.Frame())
			check(t, capi.LastError())
			if want == "" || slices.Contains(p.Texts(), want) {
				return
			}
		case <-deadline:
			t.Fatalf("waiting for %q: %q", want, p.Texts())
		}
	}
}

func (p *panel) shot(t *testing.T, name string) {
	t.Helper()
	dir := os.Getenv("GITHUB_PANEL_SHOTS")
	check(t, os.MkdirAll(dir, 0755))
	path := filepath.Join(dir, name+".png")
	check(t, p.Rest())
	check(t, p.Screenshot(path))
	f, err := os.Open(path)
	check(t, err)
	defer f.Close()
	img, err := png.Decode(f)
	check(t, err)
	if img.Bounds().Dx() != 720 || img.Bounds().Dy() != 1040 {
		t.Fatal(img.Bounds())
	}
}

// answerRepos replies to the startup repository request and waits for the list request it triggers.
func (p *panel) answerRepos(t *testing.T, data string) requestProbe {
	t.Helper()
	r := receive(t, p.requests)
	if r.name != "github.repos" {
		t.Fatalf("expected github.repos, got %s %s", r.name, r.args)
	}
	p.answer(t, r, data, "")
	list := receive(t, p.requests)
	if list.name != "github.list" {
		t.Fatalf("expected github.list after repos, got %s %s", list.name, list.args)
	}
	return list
}

func TestPanelCancelRetry(t *testing.T) {
	for _, tc := range []struct{ locale, cancel, cancelled, refresh, back, filters, kind, state, show, closeSearch string }{
		{"en-US", "Cancel", "Cancelled. Refresh to retry.", "Refresh", "Back", "Filter issues and pull requests", "Type", "Pull request state", "Show results (2)", "Close search"},
		{"zh-CN", "取消", "已取消。可刷新重试。", "刷新", "返回", "筛选议题和拉取请求", "类型", "拉取请求状态", "查看 2 条", "关闭搜索"},
	} {
		for _, mode := range []string{"light", "dark"} {
			prefix := tc.locale + "-" + mode
			t.Run(prefix, func(t *testing.T) {
				p := openPanel(t, tc.locale, mode == "dark")
				list := p.answerRepos(t, noRepos)
				p.shot(t, prefix+"-pending")
				p.icon(t, tc.cancel)
				receive(t, list.cancelled)
				p.expect(t, tc.cancelled)
				p.icon(t, tc.refresh)
				retry := receive(t, p.requests)
				if list.name != "github.list" || retry.name != list.name || string(retry.args) != string(list.args) {
					t.Fatal("refresh did not retry the cancelled list")
				}
				p.answer(t, retry, pulls, "Add keyboard navigation")
				p.shot(t, prefix+"-list")
				p.icon(t, tc.filters)
				p.expect(t, tc.kind)
				p.expect(t, tc.state)
				p.shot(t, prefix+"-filter")
				p.press(t, tc.show)
				check(t, p.Keys("cmd+f"))
				check(t, p.Frame())
				if !p.hasButton(tc.closeSearch) {
					t.Fatal("Cmd+F did not open the search field")
				}
				check(t, p.Type("keyboard"))
				check(t, p.Frame())
				p.shot(t, prefix+"-search")
				p.icon(t, tc.closeSearch)
				p.expect(t, "修复中文输入法焦点")
				title, err := p.Locate("Add keyboard navigation")
				check(t, err)
				found := false
				for _, text := range p.Snapshot().Texts {
					if strings.HasPrefix(text.Value, "#73") {
						found = true
						if text.Bounds.Y < title.Bounds.Y+title.Bounds.Height || text.Bounds.X+text.Bounds.Width > 360 {
							t.Fatalf("metadata should fit below title: %v, %v", text.Bounds, title.Bounds)
						}
					}
				}
				if !found {
					t.Fatal("missing row metadata")
				}
				p.press(t, "Add keyboard navigation")
				r := receive(t, p.requests)
				if r.name != "github.detail" || !strings.Contains(string(r.args), `"number":73`) {
					t.Fatalf("unexpected detail: %s %s", r.name, r.args)
				}
				p.icon(t, tc.cancel)
				receive(t, r.cancelled)
				p.expect(t, tc.cancelled)
				p.icon(t, tc.refresh)
				p.answer(t, receive(t, p.requests), detail, "Navigate the list with arrow keys.")
				p.shot(t, prefix+"-detail")
				p.press(t, tc.back)
				p.expect(t, "修复中文输入法焦点")
			})
		}
	}
}

func TestRepositoryAndFilter(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), empty, "No matching pull requests or issues.")
	p.icon(t, "Add repositories")
	check(t, p.ClickLabel("Repositories"))
	check(t, p.Type("demo/repo"))
	check(t, p.Frame())
	p.press(t, "Add")
	add := receive(t, p.requests)
	if add.name != "github.repos" {
		t.Fatalf("unexpected add request: %s %s", add.name, add.args)
	}
	if args := decode(t, add); args["action"] != "add" {
		t.Fatalf("unexpected add args: %s", add.args)
	}
	p.answer(t, add, `{"registered":["demo/repo"],"selected":"demo/repo"}`, "")
	list := receive(t, p.requests)
	if !strings.Contains(string(list.args), `"repo":"demo/repo"`) {
		t.Fatal(string(list.args))
	}
	p.answer(t, list, pulls, "Add keyboard navigation")
	row, ok := p.Hit("Add keyboard navigation")
	if !ok {
		t.Fatal("list row title is missing")
	}
	if row.Hint != "" {
		t.Fatalf("list row title has a redundant hover tooltip: %q", row.Hint)
	}
	if p.HasText("Search issues and pull requests") || p.hasButton("Search issues and pull requests") {
		t.Fatal("search box shown before Cmd+F")
	}
	check(t, p.Keys("cmd+f"))
	check(t, p.Frame())
	p.expect(t, "Search issues and pull requests")
	check(t, p.Type("#88"))
	check(t, p.Frame())
	if p.HasText("Add keyboard navigation") {
		t.Fatal("unmatched item still visible")
	}
	p.press(t, "修复中文输入法焦点")
	r := receive(t, p.requests)
	if !strings.Contains(string(r.args), `"number":88`) {
		t.Fatal(string(r.args))
	}
	p.press(t, "Back")
	receive(t, r.cancelled)
	p.expect(t, "修复中文输入法焦点")
	p.expect(t, "#88")
	p.icon(t, "Close search")
	p.expect(t, "Add keyboard navigation")
	if p.HasText("Search issues and pull requests") {
		t.Fatal("search box stayed after closing")
	}
}

func TestKindFilterInPopover(t *testing.T) {
	p := openPanel(t, "en-US", false)
	mixed := `{"repo":"demo/repo","items":[{"number":73,"title":"Add keyboard navigation","state":"open","author":"alex","url":"","pull":true,"updatedAt":"2026-12-19T10:00:00Z"},{"number":12,"title":"Fix issue row","state":"open","author":"lee","url":"","pull":false,"updatedAt":"2026-12-19T09:00:00Z"}],"hasNext":false}`
	p.answer(t, p.answerRepos(t, noRepos), mixed, "Add keyboard navigation")
	p.expect(t, "Fix issue row")
	if p.HasText("All 2") || p.HasText("Issues 1") || p.HasText("PR 1") {
		t.Fatal("kind tabs still consume list space")
	}
	p.icon(t, "Filter issues and pull requests")
	p.expect(t, "Type")
	check(t, p.ClickLabel("Type"))
	check(t, p.Frame())
	check(t, p.ClickLabel("Issues 1"))
	check(t, p.Frame())
	p.expect(t, "Show results (1)")
	if p.HasText("Add keyboard navigation") {
		t.Fatal("kind filter kept a pull request")
	}
	p.press(t, "Show results (1)")
	p.expect(t, "Fix issue row")
	p.icon(t, "Filter issues and pull requests")
	check(t, p.ClickLabel("Type"))
	check(t, p.Frame())
	check(t, p.ClickLabel("PR 1"))
	check(t, p.Frame())
	p.press(t, "Show results (1)")
	if p.HasText("Fix issue row") {
		t.Fatal("kind filter kept an issue")
	}
	p.expect(t, "Add keyboard navigation")
	// Reset restores All and keeps both rows visible.
	p.icon(t, "Filter issues and pull requests")
	p.press(t, "Reset")
	p.expect(t, "All 2")
	check(t, p.Frame())
	p.press(t, "Show results (2)")
	p.expect(t, "Fix issue row")
	p.expect(t, "Add keyboard navigation")
}

func TestToolbarIconButtons(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), empty, "No matching pull requests or issues.")
	var row float32
	for _, label := range []string{"Inbox", "New PR", "Add repositories", "Filter issues and pull requests", "Refresh"} {
		hit, ok := p.Hit(label)
		if !ok {
			t.Fatalf("toolbar icon button %q has no accessible name", label)
		}
		center := hit.Bounds.Y + hit.Bounds.Height/2
		if row == 0 {
			row = center
		} else if center < row-1 || center > row+1 {
			t.Fatalf("toolbar icon button %q sits on another row: %.1f vs %.1f", label, center, row)
		}
	}
}

func TestNavigation(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.icon(t, "Filter issues and pull requests")
	check(t, p.ClickLabel("Pull request state"))
	check(t, p.Frame())
	check(t, p.ClickLabel("Closed"))
	check(t, p.Frame())
	closed := receive(t, p.requests)
	if !strings.Contains(string(closed.args), `"kind":"pulls"`) || !strings.Contains(string(closed.args), `"state":"closed"`) {
		t.Fatal(string(closed.args))
	}
	p.answer(t, closed, pulls, "Next")
	p.press(t, "Next")
	next := receive(t, p.requests)
	if !strings.Contains(string(next.args), `"page":2`) {
		t.Fatal(string(next.args))
	}
	p.answer(t, next, empty, "Previous")
	p.press(t, "Previous")
	p.answer(t, receive(t, p.requests), pulls, "Add keyboard navigation")
	p.press(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), detail, "PR checks")
	p.press(t, "PR checks")
	checks := receive(t, p.requests)
	if !strings.Contains(string(checks.args), `"number":73`) || !strings.Contains(string(checks.args), `"kind":"checks"`) {
		t.Fatal(string(checks.args))
	}
	p.answer(t, checks, empty, "No checks found.")
	p.press(t, "Back")
	list := receive(t, p.requests)
	if !strings.Contains(string(list.args), `"state":"closed"`) {
		t.Fatal(string(list.args))
	}
	p.answer(t, list, pulls, "")
	reopen := receive(t, p.requests)
	if reopen.name != "github.detail" || !strings.Contains(string(reopen.args), `"number":73`) {
		t.Fatalf("did not reopen the PR detail: %s %s", reopen.name, reopen.args)
	}
	check(t, p.native.Close())
	receive(t, reopen.cancelled)
}

const headSHA = "0123456789abcdef0123456789abcdef01234567"
const commented = `{"title":"Add keyboard navigation","body":"Navigate the list with arrow keys.","state":"open","mergeable":"mergeable","headSha":"` + headSHA + `","url":"https://github.com/demo/repo/pull/73","author":"alex","branch":"alex:keys → main","comments":[{"author":"lee","body":"Looks good to me.","created":"2026-12-18T09:00:00Z"}],"moreComments":false}`

// openDetail loads the PR list and opens #73 with one comment.
func openDetail(t *testing.T, p *panel, header string) {
	t.Helper()
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.press(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), commented, "Looks good to me.")
	p.expect(t, "alex:keys → main")
	p.expect(t, header)
}

// shows reports whether text is on screen once transitions settle, so a
// dialog that is fading out no longer counts.
func TestIssueCommentsPaging(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.press(t, "Add keyboard navigation")
	page1 := `{"title":"Add keyboard navigation","body":"Body","state":"open","url":"https://github.com/demo/repo/pull/73","author":"alex","branch":"alex:keys → main","comments":[{"author":"lee","body":"first page","created":"2026-12-18T09:00:00Z"}],"moreComments":true,"threads":[],"threadsFailed":false}`
	p.answer(t, receive(t, p.requests), page1, "Load more comments")
	p.expect(t, "Comments (1+)")
	p.press(t, "Load more comments")
	more := receive(t, p.requests)
	if args := decode(t, more); args["kind"] != "pulls" || args["number"] != float64(73) || args["page"] != float64(2) {
		t.Fatalf("unexpected comment page request: %s", more.args)
	}
	page2 := `{"title":"Add keyboard navigation","body":"Body","state":"open","url":"https://github.com/demo/repo/pull/73","author":"alex","branch":"alex:keys → main","comments":[{"author":"dev","body":"**second page**","created":"2026-12-18T10:00:00Z"}],"moreComments":false,"threads":[],"threadsFailed":false}`
	p.answer(t, more, page2, "second page")
	p.expect(t, "Comments (2)")
	p.expect(t, "first page")
	if p.shows(t, "Load more comments") {
		t.Fatal("load more stayed visible on the last page")
	}
	p.shot(t, "en-US-comment-paging")
}

func TestDetailMarkdown(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.press(t, "Add keyboard navigation")
	const data = `{"title":"Add keyboard navigation","state":"open","url":"file:///tmp/invalid","author":"alex",` +
		`"body":"## Overview\nSee [Guide](HTTPS://docs.example.org/a_(b)?q=1#top)\n[Local](file:///tmp/x) [Empty](https:///bad)\n` +
		`~~~zig\n[Literal](https://example.org)\n~~~",` +
		`"comments":[{"author":"lee","body":"**Confirmed**","created":"2026-12-18"}],` +
		`"threads":[{"id":11,"path":"a.zig","line":4,"author":"maya","body":"> Review note","created":"2026-12-18"},` +
		`{"id":12,"replyTo":11,"path":"a.zig","line":4,"author":"alex","body":"[Reply](http://example.org/reply)","created":"2026-12-18"}]}`
	p.answer(t, receive(t, p.requests), data, "Comments (1)")
	for _, text := range []string{"Overview", "Guide", "Local", "Empty", "[Literal](https://example.org)", "Confirmed", "Review note", "Reply"} {
		p.expect(t, text)
	}
	for _, label := range []string{"Local", "Empty", "Literal", "Open in browser"} {
		if _, err := p.LocateNode("button:" + label); err == nil {
			t.Fatalf("unexpected clickable %q", label)
		}
	}
	p.shot(t, "en-US-detail-markdown")
	p.press(t, "Guide")
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.openUrl" || args["url"] != "https://docs.example.org/a_(b)?q=1#top" {
		t.Fatalf("unexpected Markdown link: %s %s", r.name, r.args)
	}
	r.reply <- `{"ok":true}`
}

func TestIssueMarkdown(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	const list = `{"repo":"demo/repo","items":[{"number":8,"title":"问题详情","state":"open","author":"maya","url":"","pull":false}],"hasNext":false}`
	p.answer(t, p.answerRepos(t, noRepos), list, "问题详情")
	p.press(t, "问题详情")
	d := receive(t, p.requests)
	if args := decode(t, d); args["kind"] != "issues" {
		t.Fatalf("expected issue detail: %s", d.args)
	}
	const data = `{"title":"问题详情","state":"open","url":"","author":"maya","body":"# 说明\n- [x] 已验证","comments":[{"author":"lee","body":"[参考](http://example.org/Doc)","created":"2026-12-19"}]}`
	p.answer(t, d, data, "说明")
	p.expect(t, "已验证")
	p.shot(t, "zh-CN-dark-issue-markdown")
	p.press(t, "参考")
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.openUrl" || args["url"] != "http://example.org/Doc" {
		t.Fatalf("unexpected issue comment link: %s %s", r.name, r.args)
	}
	r.reply <- `{"ok":true}`
}

func TestReviewThreads(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.press(t, "Add keyboard navigation")
	withThreads := `{"title":"Add keyboard navigation","body":"Body","state":"open","url":"https://github.com/demo/repo/pull/73","author":"alex","branch":"alex:keys → main","labels":["parser","native"],"comments":[],"moreComments":false,"threads":[` +
		`{"id":11,"path":"src/a.zig","line":12,"author":"maya","body":"nit here","created":"2026-12-18T00:00:00Z","replyTo":0},` +
		`{"id":12,"path":"src/a.zig","line":12,"author":"dev","body":"fixed now","created":"2026-12-18T01:00:00Z","replyTo":11},` +
		`{"id":13,"path":"src/b.zig","line":0,"author":"lee","body":"old thread","created":"2026-12-17T00:00:00Z","replyTo":0}],"threadsFailed":false}`
	p.answer(t, receive(t, p.requests), withThreads, "Review threads (2)")
	p.expect(t, "parser")
	p.expect(t, "native")
	p.expect(t, "src/a.zig")
	p.expect(t, "src/b.zig")
	p.expect(t, "maya  ·  2026-12-18")
	p.expect(t, "Line 12")
	p.expect(t, "↳ dev  ·  2026-12-18")
	p.expect(t, "fixed now")
	p.expect(t, "lee  ·  2026-12-17  ·  Outdated")
	p.expect(t, "old thread")
	p.press(t, "Open in browser")
	openUrl := receive(t, p.requests)
	if args := decode(t, openUrl); openUrl.name != "github.openUrl" || args["url"] != "https://github.com/demo/repo/pull/73" {
		t.Fatalf("unexpected open_url: %s %s", openUrl.name, openUrl.args)
	}
	p.shot(t, "en-US-review-threads")
}

func (p *panel) shows(t *testing.T, text string) bool {
	t.Helper()
	check(t, p.Rest())
	return slices.Contains(p.Texts(), text)
}

func decode(t *testing.T, r requestProbe) map[string]any {
	t.Helper()
	var args map[string]any
	check(t, json.Unmarshal(r.args, &args))
	return args
}

func TestCommentRefreshesDetail(t *testing.T) {
	p := openPanel(t, "en-US", false)
	openDetail(t, p, "Comments (1)")
	// A blank comment is never sent.
	p.press(t, "Comment")
	check(t, p.ClickLabel("Leave a comment"))
	check(t, p.Type("Ship it"))
	check(t, p.Frame())
	p.press(t, "Comment")
	r := receive(t, p.requests)
	args := decode(t, r)
	if r.name != "github.act" || args["action"] != "comment" || args["body"] != "Ship it" || args["number"] != float64(73) || args["repo"] != "demo/repo" {
		t.Fatalf("unexpected act: %s %s", r.name, r.args)
	}
	p.expect(t, "Submitting…")
	p.answer(t, r, `{"ok":true,"number":73,"url":"https://github.com/demo/repo/pull/73#issuecomment-1","message":""}`, "Comment posted.")
	refresh := receive(t, p.requests)
	if refresh.name != "github.detail" {
		t.Fatalf("comment did not refresh the detail: %s", refresh.name)
	}
	p.answer(t, refresh, commented, "Looks good to me.")
	p.expect(t, "Comment posted.")
	p.shot(t, "en-US-comment")
}

func TestMergeShowsGitHubReason(t *testing.T) {
	p := openPanel(t, "en-US", false)
	openDetail(t, p, "Comments (1)")
	p.press(t, "Merge")
	p.expect(t, "Confirm merge")
	p.expect(t, "alex:keys → main")
	p.expect(t, "Merge #73 into main using Squash and")
	p.expect(t, "merge?")
	p.press(t, "Squash and merge")
	p.shot(t, "en-US-merge")
	p.press(t, "Confirm merge")
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.act" || args["action"] != "merge" || args["method"] != "squash" || args["number"] != float64(73) || args["repo"] != "demo/repo" || args["headSha"] != headSHA {
		t.Fatalf("unexpected merge: %s", r.args)
	}
	p.answer(t, r, `{"ok":false,"number":73,"url":"","message":"Pull Request is not mergeable"}`, "mergeable")
	p.expect(t, "GitHub rejected the request. Pull Request is not")
	if p.shows(t, "Confirm merge") {
		t.Fatal("merge dialog stayed open")
	}
}

func TestMergeKeepsReviewedInboxTarget(t *testing.T) {
	p := openPanel(t, "en-US", false)
	first := p.answerRepos(t, noRepos)
	p.icon(t, "Inbox")
	receive(t, first.cancelled)
	inbox := strings.Replace(pulls, `"number":73`, `"number":73,"repo":"other/tool"`, 1)
	p.answer(t, receive(t, p.requests), inbox, "Add keyboard navigation")
	p.icon(t, "Refresh")
	refresh := receive(t, p.requests)
	// The previous snapshot is still interactive while the inbox refreshes.
	p.press(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), commented, "Merge")
	p.press(t, "Merge")
	p.expect(t, "Confirm merge")
	receive(t, refresh.cancelled)
	p.press(t, "Confirm merge")
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.act" || args["action"] != "merge" || args["repo"] != "other/tool" || args["number"] != float64(73) || args["headSha"] != headSHA {
		t.Fatalf("changed merge target: %s %s", r.name, r.args)
	}
	p.answer(t, r, `{"ok":false,"number":73,"message":"Review again."}`, "Merge")
}

func TestMergeRequiresReviewedHead(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p.press(t, "Add keyboard navigation")
	for _, tc := range []struct{ state, mergeable, sha string }{
		{"open", "", headSHA}, {"open", "unknown", headSHA}, {"open", "conflicting", headSHA},
		{"draft", "mergeable", headSHA}, {"closed", "mergeable", headSHA},
		{"open", "mergeable", ""}, {"open", "mergeable", strings.Repeat("g", 40)},
	} {
		data := strings.NewReplacer(`"open"`, `"`+tc.state+`"`, `:"mergeable"`, `:"`+tc.mergeable+`"`, headSHA, tc.sha).Replace(commented)
		p.answer(t, receive(t, p.requests), data, "Comments (1)")
		if p.shows(t, "Merge") || p.HasText("Ready to merge") {
			t.Fatalf("offered merge for %+v", tc)
		}
		if tc.sha != headSHA && p.HasText("Check out") {
			t.Fatal("offered checkout without a valid head SHA")
		}
		p.icon(t, "Refresh")
	}
	p.answer(t, receive(t, p.requests), commented, "Merge")
}

const previewToken = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
const preview = `{"ok":true,"number":73,"branch":"pr/73-preview-keys","previewToken":"` + previewToken + `"}`

func (p *panel) checkoutRequest(t *testing.T, action, token string) requestProbe {
	t.Helper()
	r := receive(t, p.requests)
	args := decode(t, r)
	if r.name != "github.act" || args["action"] != action || args["number"] != float64(73) || args["repo"] != "demo/repo" || args["headSha"] != headSHA || args["headRef"] != "keys" {
		t.Fatalf("unexpected %s target: %s %s", action, r.name, r.args)
	}
	got, present := args["previewToken"]
	if (token == "" && present) || (token != "" && got != token) {
		t.Fatalf("unexpected token binding for %s", action)
	}
	return r
}

func TestCheckoutCancelIsUnknown(t *testing.T) {
	p := openPanel(t, "zh-CN", false)
	openDetail(t, p, "评论 (1)")
	p.press(t, "检出")
	if p.shows(t, "确认检出") {
		t.Fatal("checkout offered before preview")
	}
	p.answer(t, p.checkoutRequest(t, "checkoutPreview", ""), preview, "确认检出")
	p.expect(t, "pr/73-preview-keys")
	p.shot(t, "zh-CN-light-checkout")
	p.press(t, "确认检出")
	r := p.checkoutRequest(t, "checkout", previewToken)
	p.expect(t, "正在提交…")
	p.press(t, "取消")
	receive(t, r.cancelled)
	p.expect(t, "发送后已取消。请刷新查看是否已生效。")
}

func TestCheckoutPreviewLifecycle(t *testing.T) {
	p := openPanel(t, "en-US", true)
	openDetail(t, p, "Comments (1)")
	start := func() requestProbe {
		t.Helper()
		p.press(t, "Check out")
		return p.checkoutRequest(t, "checkoutPreview", "")
	}
	for _, leave := range []string{"Cancel", "Refresh", "Back"} {
		r := start()
		if leave == "Refresh" {
			p.icon(t, leave)
		} else {
			p.press(t, leave)
		}
		receive(t, r.cancelled)
		if leave == "Back" {
			p.press(t, "Add keyboard navigation")
		}
		if leave != "Cancel" {
			p.answer(t, receive(t, p.requests), commented, "Comments (1)")
		}
		if p.shows(t, "Confirm check out") || strings.Contains(strings.Join(p.Texts(), " "), "Cancelled after sending") {
			t.Fatalf("stale preview after %s: %q", leave, p.Texts())
		}
	}
	for _, invalid := range []string{
		strings.Replace(preview, `"number":73`, `"number":88`, 1),
		strings.Replace(preview, previewToken, "invalid", 1),
		strings.Replace(preview, "pr/73-preview-keys", "", 1),
		`{"ok":false,"number":73,"message":"Local branch conflict."}`,
	} {
		p.answer(t, start(), invalid, "Check out")
		if p.shows(t, "Confirm check out") {
			t.Fatal("invalid preview opened a confirmation")
		}
	}
	p.answer(t, start(), preview, "Confirm check out")
	p.press(t, "Cancel")
	if p.shows(t, "Confirm check out") {
		t.Fatal("dismissed preview still available")
	}
	p.answer(t, start(), preview, "Confirm check out")
	p.shot(t, "en-US-dark-checkout")
	p.press(t, "Confirm check out")
	p.answer(t, p.checkoutRequest(t, "checkout", previewToken), `{"ok":false,"number":73,"message":"Checkout changed. Review a new preview."}`, "Check out")
	if !strings.Contains(strings.Join(p.Texts(), " "), "Checkout changed.") || p.shows(t, "Confirm check out") {
		t.Fatalf("expired checkout: %q", p.Texts())
	}
	fresh := strings.Repeat("b", 64)
	p.answer(t, start(), strings.Replace(preview, previewToken, fresh, 1), "Confirm check out")
	p.press(t, "Confirm check out")
	p.answer(t, p.checkoutRequest(t, "checkout", fresh), `{"ok":true,"number":73}`, "Checked out in the project.")
	toast := receive(t, p.requests)
	if toast.name != "github.notify" || decode(t, toast)["text"] != "Checked out in the project." {
		t.Fatalf("unexpected checkout toast: %s %s", toast.name, toast.args)
	}
	toast.reply <- `{"ok":true}`
}

func TestCreatePullRequest(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "")
	p.icon(t, "New PR")
	br := receive(t, p.requests)
	if br.name != "github.branch" {
		t.Fatalf("expected github.branch on New PR, got %s %s", br.name, br.args)
	}
	p.answer(t, br, `{"branch":"","published":false,"base":""}`, "Create as draft")
	// Title and head are required before Create appears.
	if p.shows(t, "Create") {
		t.Fatal("create offered for an empty form")
	}
	check(t, p.ClickLabel("Title"))
	check(t, p.Type("Add inbox"))
	check(t, p.ClickLabel("Head branch"))
	check(t, p.Type("inbox"))
	check(t, p.Frame())
	p.press(t, "Create as draft")
	p.shot(t, "en-US-create")
	p.press(t, "Create")
	r := receive(t, p.requests)
	args := decode(t, r)
	if args["action"] != "create" || args["title"] != "Add inbox" || args["head"] != "inbox" || args["base"] != "" || args["draft"] != true || args["repo"] != "demo/repo" {
		t.Fatalf("unexpected create: %s", r.args)
	}
	p.answer(t, r, `{"ok":true,"number":99,"url":"https://github.com/demo/repo/pull/99","message":""}`, "Pull request created. #99")
	list := receive(t, p.requests)
	if list.name != "github.list" || !strings.Contains(string(list.args), `"kind":"inbox"`) || !strings.Contains(string(list.args), `"state":"open"`) {
		t.Fatalf("create did not reload pull requests: %s %s", list.name, list.args)
	}
	if p.shows(t, "Create as draft") {
		t.Fatal("form stayed open after create")
	}
}

func TestCreatePullRequestBranchDetectionAndPublish(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "")
	p.icon(t, "New PR")
	br := receive(t, p.requests)
	if br.name != "github.branch" {
		t.Fatalf("expected github.branch, got %s %s", br.name, br.args)
	}
	p.answer(t, br, `{"branch":"feat/split-diff","published":false,"base":"main"}`, "Publish branch")
	if !strings.Contains(strings.Join(p.Texts(), " "), "Local branch feat/split-diff is not pushed to origin.") {
		t.Fatalf("missing unpublished branch warning in %q", p.Texts())
	}
	p.press(t, "Publish branch")
	pub := receive(t, p.requests)
	if args := decode(t, pub); pub.name != "github.act" || args["action"] != "publish" || args["head"] != "feat/split-diff" {
		t.Fatalf("unexpected publish: %s %s", pub.name, pub.args)
	}
	p.answer(t, pub, `{"ok":true,"number":0,"url":"","message":""}`, "Branch pushed to origin.")
	toast := receive(t, p.requests)
	if args := decode(t, toast); toast.name != "github.notify" || args["text"] != "Branch pushed to origin." {
		t.Fatalf("unexpected publish toast: %s %s", toast.name, toast.args)
	}
	toast.reply <- `{"ok":true}`
	if p.shows(t, "Publish branch") {
		t.Fatal("Publish branch still shown after publishing")
	}
	check(t, p.ClickLabel("Title"))
	check(t, p.Type("Support split diff"))
	check(t, p.Frame())
	p.press(t, "Create")
	cr := receive(t, p.requests)
	if args := decode(t, cr); cr.name != "github.act" || args["action"] != "create" || args["head"] != "feat/split-diff" || args["base"] != "main" {
		t.Fatalf("unexpected create after prefill: %s %s", cr.name, cr.args)
	}
}

func TestInboxFilters(t *testing.T) {
	p := openPanel(t, "en-US", false)
	first := p.answerRepos(t, noRepos)
	p.icon(t, "Inbox")
	receive(t, first.cancelled)
	inbox := `{"repo":"other/tool","items":[` +
		`{"number":5,"title":"Review the parser","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T10:00:00Z","reviewStatus":"reviewRequested","labels":["parser"],"assignees":[],"reviewers":["dev"]},` +
		`{"number":6,"title":"Ship the lexer","state":"open","url":"https://github.com/other/tool/pull/6","author":"dev","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T09:00:00Z","reviewStatus":"reviewed","labels":[],"assignees":["dev"],"reviewers":[]}],` +
		`"hasNext":false,"viewer":"dev"}`
	p.answer(t, receive(t, p.requests), inbox, "Review the parser")
	p.expect(t, "Ship the lexer")
	p.icon(t, "Filter issues and pull requests")
	p.expect(t, "Type")
	p.expect(t, "Show results (2)")
	p.shot(t, "en-US-inbox-filters")
	// Review state filter narrows the aggregated list to the requested review.
	check(t, p.ClickLabel("All reviews"))
	check(t, p.Frame())
	check(t, p.ClickLabel("My review requested"))
	check(t, p.Frame())
	p.expect(t, "Show results (1)")
	if p.HasText("Ship the lexer") {
		t.Fatal("review filter kept an unrelated pull request")
	}
	p.press(t, "Show results (1)")
	p.expect(t, "Review the parser")
	if p.HasText("Ship the lexer") {
		t.Fatal("closed filter panel lost the review filter")
	}
	p.expect(t, "Clear")
	// Reset restores every row and the author field starts empty again.
	p.icon(t, "Filter issues and pull requests")
	p.press(t, "Reset")
	p.expect(t, "Show results (2)")
	check(t, p.ClickLabel("@Author"))
	check(t, p.Type("kim"))
	check(t, p.Frame())
	p.expect(t, "Show results (1)")
	if p.HasText("Ship the lexer") {
		t.Fatal("author filter kept another author's pull request")
	}
	p.press(t, "Show results (1)")
	p.expect(t, "@kim")
}

func TestPRListPaging(t *testing.T) {
	for _, tc := range []struct{ label, kind string }{{"PR checks", "checks"}, {"Files", "files"}} {
		t.Run(tc.kind, func(t *testing.T) {
			p := openPanel(t, "en-US", tc.kind == "files")
			list := p.answerRepos(t, noRepos)
			if tc.kind == "files" {
				p.icon(t, "Inbox")
				receive(t, list.cancelled)
				list = receive(t, p.requests)
			}
			p.answer(t, list, strings.Replace(pulls, `"number":73`, `"number":73,"repo":"demo/repo"`, 1), "Add keyboard navigation")
			if p.shows(t, "Next") {
				t.Fatal("inbox query only supports the first page")
			}
			p.icon(t, "Filter issues and pull requests")
			check(t, p.ClickLabel("Type"))
			check(t, p.Frame())
			check(t, p.ClickLabel("PR 2"))
			check(t, p.Frame())
			p.press(t, "Show results (2)")
			p.press(t, "Add keyboard navigation")
			p.answer(t, receive(t, p.requests), detail, tc.label)
			p.press(t, tc.label)
			page := func(n int) requestProbe {
				t.Helper()
				r := receive(t, p.requests)
				args := decode(t, r)
				if r.name != "github.list" || args["kind"] != tc.kind || args["number"] != float64(73) || args["repo"] != "demo/repo" || args["page"] != float64(n) {
					t.Fatalf("unexpected %s page %d: %s %s", tc.kind, n, r.name, r.args)
				}
				return r
			}
			const rows = `{"repo":"demo/repo","items":[{"number":1,"title":"first result","state":"success","author":"dev","url":""}],"hasNext":true}`
			p.answer(t, page(1), rows, "")
			p.shot(t, "en-US-pager-"+tc.kind)
			p.expect(t, "first result")
			p.press(t, "Next")
			p.answer(t, page(2), empty, "Previous")
			if p.shows(t, "Next") {
				t.Fatal("next offered on last page")
			}
			p.press(t, "Previous")
			p.answer(t, page(1), rows, "first result")
		})
	}
}

func TestInboxAndFiles(t *testing.T) {
	p := openPanel(t, "en-US", false)
	first := p.answerRepos(t, noRepos)
	p.icon(t, "Inbox")
	receive(t, first.cancelled)
	inbox := `{"repo":"other/tool","items":[{"number":5,"title":"Review the parser","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T10:00:00Z","reviewStatus":"none"}],"hasNext":false,"viewer":"dev"}`
	p.answer(t, receive(t, p.requests), inbox, "Review the parser")
	p.expect(t, "other/tool")
	p.expect(t, "#5")
	p.expect(t, "@kim")
	p.icon(t, "Mark all as read")
	check(t, p.Rest())
	if p.hasButton("Mark all as read") {
		t.Fatal("mark all as read left unread items")
	}
	p.expect(t, "other/tool")
	p.press(t, "Review the parser")
	r := receive(t, p.requests)
	if args := decode(t, r); args["repo"] != "other/tool" || args["kind"] != "pulls" || args["number"] != float64(5) {
		t.Fatalf("inbox opened the wrong detail: %s", r.args)
	}
	p.answer(t, r, `{"title":"Review the parser","body":"","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","branch":"kim:parser → main","comments":[],"moreComments":false}`, "No comments.")
	p.press(t, "Files")
	files := receive(t, p.requests)
	if args := decode(t, files); args["repo"] != "other/tool" || args["kind"] != "files" || args["number"] != float64(5) {
		t.Fatalf("unexpected files list: %s", files.args)
	}
	p.answer(t, files, `{"repo":"other/tool","items":[{"number":1,"title":"src/parse.zig","state":"modified","url":"https://github.com/other/tool/pull/5/files","author":"+2 −1"}],"hasNext":false}`, "src/parse.zig")
	p.expect(t, "other/tool  ·  PR #5  ·  Files")
	p.press(t, "src/parse.zig")
	patch := receive(t, p.requests)
	if args := decode(t, patch); args["kind"] != "files" || args["pr"] != float64(5) || args["number"] != float64(1) {
		t.Fatalf("unexpected file detail: %s", patch.args)
	}
	p.answer(t, patch, `{"title":"src/parse.zig","body":"@@ -1,2 +1,3 @@\n const a = 1;\n-const b = 2;\n+const b = 3;\n+const c = 4;","state":"modified","url":"https://github.com/other/tool/pull/5/files","author":"+2 −1"}`, "        3  +const c = 4;")
	diffReq := receive(t, p.requests)
	if args := decode(t, diffReq); diffReq.name != "github.showDiff" || args["title"] != "src/parse.zig" || args["originalTitle"] != "PR #5 (base)" {
		t.Fatalf("unexpected auto showDiff: %s %s", diffReq.name, diffReq.args)
	}
	diffReq.reply <- `{"ok":true}`
	p.expect(t, "   2       -const b = 2;")
	p.press(t, "Split Diff")
	diffAgain := receive(t, p.requests)
	if diffAgain.name != "github.showDiff" {
		t.Fatalf("Split Diff button did not invoke github.showDiff: %s", diffAgain.name)
	}
	diffAgain.reply <- `{"ok":true}`
	if p.shows(t, "Comment") || p.shows(t, "Leave a comment") {
		t.Fatal("file diff offered a comment box")
	}
	p.shot(t, "en-US-files")
}

func TestPR3243Regressions(t *testing.T) {
	t.Run("refresh-in-inbox-detail-does-not-panic", func(t *testing.T) {
		p := openPanel(t, "en-US", false)
		first := p.answerRepos(t, noRepos)
		p.icon(t, "Inbox")
		receive(t, first.cancelled)
		inbox := `{"repo":"other/tool","items":[{"number":5,"title":"Review the parser","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T10:00:00Z","reviewStatus":"reviewRequested"}],"hasNext":false,"viewer":"dev"}`
		p.answer(t, receive(t, p.requests), inbox, "Review the parser")
		p.press(t, "Review the parser")
		p.answer(t, receive(t, p.requests), `{"title":"Review the parser","body":"ok","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","branch":"kim:parser → main","comments":[],"moreComments":false}`, "No comments.")
		// Refresh while viewing a detail in Inbox must not panic on null item.
		p.icon(t, "Refresh")
		p.answer(t, receive(t, p.requests), inbox, "Review the parser")
	})

	t.Run("leave-inbox-clears-filters-and-repo-origin-switch", func(t *testing.T) {
		p := openPanel(t, "en-US", false)
		p.answer(t, p.answerRepos(t, `{"registered":["demo/repo"],"selected":"demo/repo"}`), pulls, "Add keyboard navigation")
		// Switch back to Project origin (option 0) must send repo="" instead of localized label.
		check(t, p.ClickLabel("Repository"))
		check(t, p.Frame())
		check(t, p.ClickLabel("Project origin"))
		check(t, p.Frame())
		sel := receive(t, p.requests)
		if args := decode(t, sel); sel.name != "github.repos" || args["action"] != "select" || args["repo"] != "" {
			t.Fatalf("unexpected origin select: %s %s", sel.name, sel.args)
		}
		p.answer(t, sel, `{"registered":["demo/repo"],"selected":""}`, "")
		p.answer(t, receive(t, p.requests), pulls, "Add keyboard navigation")

		// Enter inbox, apply a filter, then Back to repository view: filter must not leak.
		p.icon(t, "Inbox")
		inbox := `{"repo":"other/tool","items":[{"number":5,"title":"Review the parser","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T10:00:00Z","reviewStatus":"reviewRequested"}],"hasNext":false,"viewer":"dev"}`
		// Two targets: registered demo/repo + origin "".
		r1 := receive(t, p.requests)
		r2 := receive(t, p.requests)
		p.answer(t, r1, inbox, "")
		p.answer(t, r2, `{"repo":"","items":[],"hasNext":false,"viewer":"dev"}`, "Review the parser")
		p.icon(t, "Filter issues and pull requests")
		check(t, p.ClickLabel("@Author"))
		check(t, p.Type("@kim"))
		check(t, p.Frame())
		p.press(t, "Show results (1)")
		p.icon(t, "Back")
		p.answer(t, receive(t, p.requests), pulls, "Add keyboard navigation")
	})

	t.Run("closed-pager-preserves-state", func(t *testing.T) {
		p := openPanel(t, "en-US", false)
		p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
		p.icon(t, "Filter issues and pull requests")
		check(t, p.ClickLabel("Pull request state"))
		check(t, p.Frame())
		check(t, p.ClickLabel("Closed"))
		check(t, p.Frame())
		closed := receive(t, p.requests)
		p.answer(t, closed, pulls, "Next")
		p.press(t, "Next")
		page2 := receive(t, p.requests)
		if args := decode(t, page2); args["state"] != "closed" || args["page"] != float64(2) {
			t.Fatalf("pager dropped closed state: %s", page2.args)
		}
	})
}
