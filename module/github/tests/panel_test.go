package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/capi"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

const pulls = `{"repo":"demo/repo","items":[{"number":73,"title":"Add keyboard navigation","state":"open","author":"alex","url":"https://github.com/demo/repo/pull/73","pull":true,"headRef":"keys","baseRef":"main","updatedAt":"2026-12-19T10:00:00Z","additions":687,"deletions":65},{"number":88,"title":"修复中文输入法焦点","state":"open","author":"lee","url":"","pull":true,"updatedAt":"2026-12-19T09:00:00Z"}],"hasNext":true}`
const empty = `{"repo":"demo/repo","items":[],"hasNext":false}`
const noRepos = `{"registered":[],"selected":""}`
const noReviews = `{"settings":{"prompt":"","format":"","agent":"","ask":false,"auto":false},"defaults":{"prompt":"Look for defects.","format":"**Conclusion**"},"records":[]}`
const detail = `{"title":"Add keyboard navigation","body":"Navigate the list with arrow keys.","state":"open","author":"alex","url":"https://github.com/demo/repo/pull/73","headRef":"keys","baseRef":"main","checksTotal":3}`

type requestProbe struct {
	name      string
	args      json.RawMessage
	reply     chan string
	cancelled chan bool
}

type panel struct {
	split   ui.SplitterState
	sidebar *panel
	locale  string
	dark    bool
	hidden  bool
	restart bool
	// Logins of the avatars that were asked for. Without a picture to answer with, they stay pending.
	faces   sync.Map
	picture string
	*headless.Session
	native   OpenedView
	requests chan requestProbe
	// What is read before anyone looks at it: the files of a pull request and their first patches.
	ahead chan requestProbe
	wake  chan struct{}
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
	return openSurface(t, locale, dark, "")
}

func (p *panel) editor(t *testing.T, label string) *panel {
	t.Helper()
	p.open(t, label)
	r := receive(t, p.requests)
	args := decode(t, r)
	kind := map[any]string{"pulls": "PR", "issues": "Issue"}[args["kind"]]
	if r.name != "github.openEditor" || kind == "" || args["repo"] == "" {
		t.Fatalf("editor route: %s %s", r.name, r.args)
	}
	p.answer(t, r, `{"ok":true}`, label)
	if !p.lists(label) {
		t.Fatal("sidebar navigated away")
	}
	return openSurface(t, p.locale, p.dark, fmt.Sprintf("%s #%v · %s", kind, args["number"], strings.ToLower(args["repo"].(string))))
}

func newSurface(t *testing.T, locale string, dark bool, title string) *panel {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	p := &panel{requests: make(chan requestProbe, 8), ahead: make(chan requestProbe, 64), wake: make(chan struct{}, 1)}
	o := options(t, locale)
	o.EditorTitle = title
	p.locale, p.dark = locale, dark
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
		if name == "github.avatar" {
			var who struct{ Login string }
			if err := json.Unmarshal(args, &who); err != nil {
				return nil, err
			}
			if _, again := p.faces.LoadOrStore(who.Login, true); again {
				return nil, errors.New("the same avatar twice")
			}
			if p.picture == "" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return json.RawMessage(p.picture), nil
		}
		r := requestProbe{name, args, make(chan string, 1), make(chan bool, 1)}
		to := p.requests
		var read struct{ Cached bool }
		if name == "github.list" && json.Unmarshal(args, &read) == nil && read.Cached {
			to = p.ahead
		}
		select {
		case to <- r:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
			return nil, errors.New("unexpected request burst")
		}
		select {
		case result := <-r.reply:
			if result == "" {
				return nil, errors.New("list request failed")
			}
			return json.RawMessage(result), nil
		case <-ctx.Done():
			r.cancelled <- true
			return json.RawMessage(pulls), nil // A late success must not replace the new destination.
		case <-time.After(15 * time.Second):
			return nil, errors.New("test did not answer request")
		}
	}
	var err error
	if os.Getenv("GITHUB_PANEL_ISOLATED") == "1" {
		o.Execution.Mode = Isolated
		o.Execution.Executable, err = os.Executable()
		check(t, err)
	}
	p.native, err = OpenView(t.Context(), o)
	check(t, err)
	t.Cleanup(func() {
		if err := p.native.Close(); err != nil {
			t.Error(err)
		}
	})
	return p
}

func openSurface(t *testing.T, locale string, dark bool, title string) *panel {
	t.Helper()
	p := newSurface(t, locale, dark, title)
	p.show(t)
	identity := receive(t, p.requests)
	if identity.name != "github.account" || decode(t, identity)["action"] != "status" {
		t.Fatalf("initial account restoration: %s %s", identity.name, identity.args)
	}
	p.signIn(t, identity, "dev", title)
	return p
}

// show opens a window with the surface in it.
func (p *panel) show(t *testing.T) {
	t.Helper()
	var err error
	theme := gfx.LightTheme()
	if p.dark {
		theme = gfx.DarkTheme()
	}
	page := ui.NewPage(ui.PageConfig{Theme: &theme, View: func() {
		if p.hidden {
			ui.Column().Fill().Children(func() {})
			return
		}
		view := func() {
			if err := p.native.View(); err != nil {
				var restarted *RestartedError
				if p.restart && errors.As(err, &restarted) {
					p.restart = false
					return
				}
				t.Error(err, capi.LastError())
			}
		}
		if p.sidebar == nil {
			ui.Column().Fill().Children(view)
			return
		}
		ui.Row().Fill().Children(func() {
			ui.Column().Width(p.split.Pos).Shrink(0).FillHeight().Children(view)
			ui.Splitter(&p.split).Mins(320, 280).Label("Resize editor")
			ui.Column().Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
				if err := p.sidebar.native.View(); err != nil {
					t.Error(err, capi.LastError())
				}
			})
		})
	}})
	p.Session, err = headless.Open(desktop.Configure(page, app.Config{Title: "GitHub", Width: 360, Height: 520}), nil, headless.Options{Scale: 2, Strict: true})
	check(t, err)
	t.Cleanup(p.Session.Close)
}

// signIn answers an identity request. Every surface but an issue then also reads the AI reviews,
// which it asks for together with its own content, so the two arrive in any order.
func (p *panel) signIn(t *testing.T, identity requestProbe, login, title string) {
	t.Helper()
	p.answer(t, identity, fmt.Sprintf(`{"login":%q}`, login), "")
	if strings.HasPrefix(title, "Issue") {
		return
	}
	reviews := p.take(t, "github.review")
	if decode(t, reviews)["action"] != "list" {
		t.Fatalf("initial reviews: %s %s", reviews.name, reviews.args)
	}
	p.answer(t, reviews, noReviews, "")
}

// take is the next request with this name. Requests sent together arrive in any order.
func (p *panel) take(t *testing.T, name string) requestProbe {
	t.Helper()
	var others []requestProbe
	for len(others) < 8 {
		r := receive(t, p.requests)
		if r.name != name {
			others = append(others, r)
			continue
		}
		for _, other := range others {
			p.requests <- other
		}
		return r
	}
	t.Fatalf("no %s request", name)
	return requestProbe{}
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
	hit, ok := p.Hit(label)
	return ok && hit.Label == label
}

// lists reports whether a row has this title. The name of a row goes on with its details.
func (p *panel) lists(title string) bool {
	hit, ok := p.Hit(title + " #")
	return ok && strings.HasPrefix(hit.Label, title+" #")
}

// open presses the row with this title, which may be too long to show in full.
func (p *panel) open(t *testing.T, title string) {
	t.Helper()
	if !p.lists(title) {
		t.Fatalf("no row %q in %q", title, p.Texts())
	}
	p.icon(t, title+" #")
}

// more picks an entry of the menu behind the three dots.
func (p *panel) more(t *testing.T, menu, entry string) {
	t.Helper()
	p.icon(t, menu)
	p.icon(t, entry)
}

// says looks for a sentence. It may wrap, and Texts has one entry a line.
func (p *panel) says(text string) bool {
	return strings.Contains(strings.Join(p.Texts(), " "), text)
}

func (p *panel) answer(t *testing.T, r requestProbe, data, want string) {
	t.Helper()
	for {
		select {
		case <-p.wake:
			// The host wakes again only after a frame took what had arrived.
			check(t, p.Frame())
		default:
			r.reply <- data
			goto wait
		}
	}
wait:
	// A helper can issue the next request without changing its loading page.
	// Drive frames until that request or the expected visible result arrives.
	if os.Getenv("GITHUB_PANEL_ISOLATED") == "1" {
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(3 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-deadline.C:
				t.Fatalf("waiting for %s response -> %q: %q", r.name, want, p.Texts())
			case <-tick.C:
				check(t, p.Frame())
				check(t, capi.LastError())
				if want != "" && slices.Contains(p.Texts(), want) || want == "" && (len(p.requests) > 0 || !slices.Contains(p.Texts(), "Loading…")) {
					return
				}
			}
		}
	}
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
	p.shotHeight(t, name, 520)
}

func (p *panel) shotHeight(t *testing.T, name string, height int) {
	t.Helper()
	p.shotSize(t, name, 360, height)
}

func (p *panel) shotSize(t *testing.T, name string, width, height int) {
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
	if img.Bounds().Dx() != 2*width || img.Bounds().Dy() != 2*height {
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

func TestMixedReviewRows(t *testing.T) {
	rows := []struct{ title, status, en, zh string }{
		{"Refactor navigation", "draft", "Draft", "草稿"},
		{"Restore keyboard focus", "", "", ""},
		{"Fix theme fallback", "reviewRequested", "Needs review", "待我评审"},
		{"Review requested from someone else", "none", "", ""},
		{"Update parser", "reReviewRequested", "Re-review", "待复审"},
		{"Add tests", "waitingForAuthor", "Waiting for author", "等待作者"},
		{"Update docs", "updatedSinceReview", "Updated since review", "评审后有更新"},
		{"Cache icons", "reviewed", "Reviewed", "已评审"},
		{"Partial history", "unknown", "Review status unknown", "评审状态未知"},
	}
	var items []map[string]any
	for i, row := range rows {
		reviewers := []string{}
		if i == 2 {
			reviewers = []string{"dev"}
		} else if i == 3 {
			reviewers = []string{"lee"}
		}
		items = append(items, map[string]any{"number": 3300 - i, "title": row.title, "state": "open", "url": "", "author": "alex", "pull": row.status != "", "reviewStatus": row.status, "reviewers": reviewers})
	}
	data, err := json.Marshal(map[string]any{"repo": "demo/repo", "viewer": "dev", "items": items, "hasNext": false})
	check(t, err)
	for _, tc := range []struct{ locale, view, everything, mine string }{
		{"en-US", "View", "Everything", "Needs my review"}, {"zh-CN", "视图", "全部", "待我评审"},
	} {
		for _, mode := range []string{"light", "dark"} {
			name := tc.locale + "-" + mode + "-mixed"
			t.Run(name, func(t *testing.T) {
				p := openPanel(t, tc.locale, mode == "dark")
				list := p.answerRepos(t, noRepos)
				if !strings.Contains(string(list.args), `"kind":"inbox"`) {
					t.Fatal(string(list.args))
				}
				p.answer(t, list, string(data), rows[0].title)
				if p.lists(rows[1].title) {
					t.Fatal("an issue among the pull requests")
				}
				check(t, p.Resize(360, 720))
				p.icon(t, tc.view)
				p.icon(t, tc.everything)
				p.shotHeight(t, name, 720)
				for _, row := range rows {
					want := row.en
					if tc.locale == "zh-CN" {
						want = row.zh
					}
					if !p.lists(row.title) {
						t.Fatal("missing", row.title)
					}
					if want != "" {
						p.expect(t, want)
					}
				}
				p.icon(t, tc.view)
				p.icon(t, tc.mine)
				if !p.lists(rows[2].title) || p.lists(rows[3].title) || p.lists(rows[4].title) {
					t.Fatal("another user's request matched my review filter", p.Texts())
				}
			})
		}
	}
}

func TestPanelCancelRetry(t *testing.T) {
	for _, tc := range []struct{ locale, cancel, cancelled, refresh, filters, kind, state, show, search string }{
		{"en-US", "Cancel", "Cancelled. Refresh to retry.", "Refresh", "Filter", "Type", "Pull request state", "Show results (2)", "Search issues and pull requests"},
		{"zh-CN", "取消", "已取消。可刷新重试。", "刷新", "筛选条件", "类型", "拉取请求状态", "查看 2 条", "搜索议题和拉取请求"},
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
				check(t, p.Rest())
				// The shortcut puts the caret into the field that is always there.
				check(t, p.Keys("cmd+f"))
				check(t, p.Frame())
				check(t, p.Type("keyboard"))
				check(t, p.Frame())
				p.shot(t, prefix+"-search")
				if p.lists("修复中文输入法焦点") || !p.lists("Add keyboard navigation") {
					t.Fatal("search did not narrow the list", p.Texts())
				}
				check(t, p.Keys("cmd+a"))
				check(t, p.Keys("Backspace"))
				check(t, p.Frame())
				p.expect(t, "修复中文输入法焦点")
				bounds := func(value string) ui.Rect {
					t.Helper()
					for _, text := range p.Snapshot().Texts {
						if text.Value == value {
							return text.Bounds
						}
					}
					t.Fatalf("missing %q in %q", value, p.Texts())
					return ui.Rect{}
				}
				title, author, added := bounds("Add keyboard navigation"), bounds("alex"), bounds("+687")
				if author.Y < title.Y+title.Height-4 || added.X < title.X+title.Width || added.X+added.Width > 360 {
					t.Fatalf("row does not fit: %v, %v, %v", title, author, added)
				}
				sidebar := p
				p = p.editor(t, "Add keyboard navigation")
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
				check(t, p.native.Close())
				sidebar.expect(t, "修复中文输入法焦点")
			})
		}
	}
}

func TestRemoveRepositoryRow(t *testing.T) {
	for _, tc := range []struct{ locale, remove, origin string }{
		{"en-US", "Remove ", "Project origin"}, {"zh-CN", "移除 ", "项目 origin"},
	} {
		for _, mode := range []string{"light", "dark"} {
			name := tc.locale + "-" + mode + "-repositories"
			t.Run(name, func(t *testing.T) {
				p := openPanel(t, tc.locale, mode == "dark")
				list := p.answerRepos(t, `{"registered":["demo/repo","other/tool"],"selected":"demo/repo"}`)
				p.answer(t, list, pulls, "Add keyboard navigation")
				remove := func(repo, reply string) {
					t.Helper()
					p.icon(t, "repo")
					if repo == "other/tool" {
						p.shot(t, name)
					}
					if !p.hasButton(tc.origin) || p.hasButton(tc.remove+tc.origin) || p.hasButton(tc.remove) {
						t.Fatal("origin must not be removable")
					}
					p.icon(t, tc.remove+repo)
					r := receive(t, p.requests)
					if args := decode(t, r); r.name != "github.repos" || args["action"] != "remove" || args["repo"] != repo {
						t.Fatalf("unexpected request: %s %s", r.name, r.args)
					}
					p.answer(t, r, reply, "")
				}
				remove("other/tool", `{"registered":["demo/repo"],"selected":"demo/repo"}`)
				p.expect(t, "Add keyboard navigation")
				remove("demo/repo", noRepos)
				r := receive(t, p.requests)
				if r.name != "github.list" || decode(t, r)["repo"] != "" {
					t.Fatalf("expected origin refresh: %s %s", r.name, r.args)
				}
				if !p.hasButton(tc.origin) {
					t.Fatal("the source is not named")
				}
			})
		}
	}
}

func TestRemoveFromOriginWithClosedFilter(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			p := openPanel(t, "zh-CN", mode == "dark")
			p.answer(t, p.answerRepos(t, `{"registered":["other/tool"],"selected":""}`), pulls, "Add keyboard navigation")
			p.icon(t, "筛选条件")
			p.icon(t, "拉取请求状态")
			p.icon(t, "已关闭")
			p.answer(t, receive(t, p.requests), "", "")
			p.icon(t, "筛选条件")
			p.expect(t, "关闭")
			p.shot(t, "zh-CN-"+mode+"-closed-error")
			p.press(t, "关闭")
			check(t, p.Rest())
			p.icon(t, "项目 origin")
			p.shot(t, "zh-CN-"+mode+"-origin")
			p.icon(t, "移除 other/tool")
			r := receive(t, p.requests)
			if args := decode(t, r); r.name != "github.repos" || args["action"] != "remove" || args["repo"] != "other/tool" {
				t.Fatal(string(r.args))
			}
			p.answer(t, r, noRepos, "")
			check(t, p.Rest())
			p.icon(t, "筛选条件")
			p.press(t, "重置")
			r = receive(t, p.requests)
			if args := decode(t, r); r.name != "github.list" || args["state"] != "open" || args["repo"] != "" {
				t.Fatal(string(r.args))
			}
		})
	}
}

func TestClosedOriginResults(t *testing.T) {
	for _, failed := range []bool{true, false} {
		t.Run(fmt.Sprint(failed), func(t *testing.T) {
			p := openPanel(t, "en-US", false)
			p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
			p.icon(t, "Filter")
			p.icon(t, "Pull request state")
			p.icon(t, "Closed")
			r := receive(t, p.requests)
			if args := decode(t, r); args["repo"] != "" || args["kind"] != "pulls" || args["state"] != "closed" {
				t.Fatal(string(r.args))
			}
			if failed {
				p.answer(t, r, "", "")
				if !p.says("Could not load GitHub data.") {
					t.Fatal(p.Texts())
				}
			} else {
				p.answer(t, r, empty, "No matching pull requests.")
			}
			p.icon(t, "Filter")
			if failed {
				p.shot(t, "closed-error")
				p.expect(t, "Close")
				if p.hasButton("Show results (0)") {
					t.Fatal("failure reported as zero results")
				}
			} else {
				p.expect(t, "Show results (0)")
			}
		})
	}
}

func TestRepositoryAndSearch(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), empty, "No matching pull requests or issues.")
	p.icon(t, "repo")
	check(t, p.ClickLabel("Repositories"))
	check(t, p.Type("nonsense"))
	check(t, p.Frame())
	p.press(t, "Add")
	if !p.says("No repositories were added.") || len(p.requests) != 0 {
		t.Fatal("a name without an owner was accepted", p.Texts())
	}
	check(t, p.ClickLabel("Repositories"))
	check(t, p.Keys("cmd+a"))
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
	check(t, p.ClickLabel("Search issues and pull requests"))
	check(t, p.Type("#88"))
	check(t, p.Frame())
	if p.lists("Add keyboard navigation") {
		t.Fatal("unmatched item still visible")
	}
	sidebar := p
	p = p.editor(t, "修复中文输入法焦点")
	r := receive(t, p.requests)
	if !strings.Contains(string(r.args), `"number":88`) {
		t.Fatal(string(r.args))
	}
	check(t, p.native.Close())
	p = sidebar
	receive(t, r.cancelled)
	p.expect(t, "修复中文输入法焦点")
	p.expect(t, "#88")
	if p.lists("Add keyboard navigation") {
		t.Fatal("opening a row dropped the search")
	}
}

func TestKindFilterInPopover(t *testing.T) {
	p := openPanel(t, "en-US", false)
	mixed := `{"repo":"demo/repo","items":[{"number":73,"title":"Add keyboard navigation","state":"open","author":"alex","url":"","pull":true,"updatedAt":"2026-12-19T10:00:00Z"},{"number":12,"title":"Fix issue row","state":"open","author":"lee","url":"","pull":false,"updatedAt":"2026-12-19T09:00:00Z"}],"hasNext":false}`
	p.answer(t, p.answerRepos(t, noRepos), mixed, "Add keyboard navigation")
	if p.lists("Fix issue row") {
		t.Fatal("an issue among the pull requests")
	}
	if p.HasText("All 2") || p.HasText("Issues 1") || p.HasText("PR 1") {
		t.Fatal("kind tabs still consume list space")
	}
	choose := func(kind, show string) {
		t.Helper()
		p.icon(t, "Filter")
		p.expect(t, "Type")
		check(t, p.ClickLabel("Type"))
		check(t, p.Frame())
		check(t, p.ClickLabel(kind))
		check(t, p.Frame())
		p.press(t, show)
		check(t, p.Rest())
	}
	choose("Issues 1", "Show results (1)")
	if p.lists("Add keyboard navigation") || !p.lists("Fix issue row") {
		t.Fatal("kind filter kept a pull request")
	}
	choose("All 2", "Show results (2)")
	if !p.lists("Add keyboard navigation") || !p.lists("Fix issue row") {
		t.Fatal("not every kind is shown")
	}
	// Reset goes back to the pull requests.
	p.icon(t, "Filter")
	p.press(t, "Reset")
	p.press(t, "Show results (1)")
	if p.lists("Fix issue row") || !p.lists("Add keyboard navigation") {
		t.Fatal("reset kept an issue")
	}
}

func TestSortAndViews(t *testing.T) {
	p := openPanel(t, "en-US", false)
	rows := `{"repo":"demo/repo","viewer":"dev","hasNext":false,"items":[
 {"number":5,"title":"Small and recent","state":"open","author":"lee","url":"","pull":true,"additions":1},
 {"number":9,"title":"Newest","state":"draft","draft":true,"author":"lee","url":"","pull":true,"additions":20},
 {"number":2,"title":"Largest","state":"open","author":"lee","url":"","pull":true,"additions":300,"labels":["needs docs"],"labelColors":["0075ca"]},
 {"number":7,"title":"My own","state":"open","author":"dev","url":"","pull":true,"additions":3},
 {"number":4,"title":"A report","state":"open","author":"lee","url":""}]}`
	p.answer(t, p.answerRepos(t, noRepos), rows, "Small and recent")
	order := func(want ...string) {
		t.Helper()
		check(t, p.Rest())
		at := map[string]float32{}
		for _, title := range []string{"Small and recent", "Newest", "Largest", "My own", "A report"} {
			if hit, ok := p.Hit(title + " #"); ok {
				at[title] = hit.Bounds.Y
			}
		}
		if len(at) != len(want) {
			t.Fatalf("want %q, got %v", want, at)
		}
		for i := 1; i < len(want); i++ {
			if at[want[i-1]] >= at[want[i]] {
				t.Fatalf("want %q, got %v", want, at)
			}
		}
	}
	// What the user opened stays on top, whatever the order.
	p.expect(t, "Opened by me  1")
	p.expect(t, "Others  3")
	order("My own", "Small and recent", "Newest", "Largest")
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"Newest", []string{"My own", "Newest", "Small and recent", "Largest"}},
		{"Oldest", []string{"My own", "Largest", "Small and recent", "Newest"}},
		{"Most changes", []string{"My own", "Largest", "Newest", "Small and recent"}},
		{"Recently updated", []string{"My own", "Small and recent", "Newest", "Largest"}},
	} {
		p.icon(t, "Sort")
		p.icon(t, tc.name)
		order(tc.want...)
	}
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"Opened by me", []string{"My own"}},
		{"Drafts", []string{"Newest"}},
		{"Issues", []string{"A report"}},
		{"Everything", []string{"My own", "Small and recent", "Newest", "Largest", "A report"}},
		{"Pull requests", []string{"My own", "Small and recent", "Newest", "Largest"}},
	} {
		p.icon(t, "View")
		p.icon(t, tc.name)
		order(tc.want...)
	}
	check(t, p.ClickLabel("Search issues and pull requests"))
	check(t, p.Type(`label:"needs docs"`))
	check(t, p.Frame())
	order("Largest")
}

func TestToolbarIconButtons(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), empty, "No matching pull requests or issues.")
	rows := [][]string{{"AI review", "More actions"}, {"Sort", "Filter", "View", "repo", "Refresh"}}
	for _, width := range []int{360, 280, 760} {
		p.resizeEditor(t, width, 520)
		for _, labels := range rows {
			var row, end float32
			for _, label := range labels {
				hit, ok := p.Hit(label)
				if !ok || hit.Label != label {
					t.Fatalf("toolbar icon button %q has no accessible name", label)
				}
				center := hit.Bounds.Y + hit.Bounds.Height/2
				if row == 0 {
					row = center
				} else if center < row-1 || center > row+1 {
					t.Fatalf("toolbar icon button %q sits on another row: %.1f vs %.1f", label, center, row)
				}
				if hit.Bounds.X < end || hit.Bounds.X+hit.Bounds.Width > float32(width) {
					t.Fatalf("width %d: %q does not fit: %v", width, label, hit.Bounds)
				}
				end = hit.Bounds.X + hit.Bounds.Width
			}
		}
	}
}

// Each face is asked for once, no more than four at a time, and never again once it failed.
func TestAvatars(t *testing.T) {
	for _, picture := range []string{`{"ok":true,"data":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="}`, `{"ok":false}`, `{"ok":true,"data":"bm90IGFuIGltYWdl"}`} {
		p := newSurface(t, "en-US", false, "")
		p.picture = picture
		p.show(t)
		p.signIn(t, receive(t, p.requests), "dev", "")
		var rows []map[string]any
		for n := 1; n <= 6; n++ {
			rows = append(rows, map[string]any{"number": n, "title": fmt.Sprintf("Change %d", n), "author": fmt.Sprintf("user-%d", n%5), "state": "open", "url": "", "pull": true})
		}
		data, err := json.Marshal(map[string]any{"repo": "demo/repo", "items": rows, "hasNext": false})
		check(t, err)
		p.answer(t, p.answerRepos(t, noRepos), string(data), "Change 1")
		for deadline := time.Now().Add(5 * time.Second); ; {
			count := 0
			p.faces.Range(func(any, any) bool { count++; return true })
			if count == 5 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d of 5 avatars", count)
			}
			select {
			case <-p.wake:
			case <-time.After(5 * time.Millisecond):
			}
			check(t, p.Frame())
		}
		check(t, p.Rest())
		check(t, capi.LastError())
		p.expect(t, "user-1")
	}
}

// A separate page per panel misses page-wide shortcut conflicts. Mount the
// editor only after the sidebar has painted and retained its list shortcut.
func TestEditorFirstFrameBesideSidebar(t *testing.T) {
	for _, tc := range []struct{ label, kind string }{{"Issue", "issues"}, {"PR", "pulls"}} {
		t.Run(tc.label, func(t *testing.T) {
			side := newSurface(t, "en-US", false, "")
			var editor *panel
			page := ui.NewPage(ui.PageConfig{View: func() {
				ui.Row().Fill().Children(func() {
					ui.Column().Grow(1).Children(func() {
						if editor != nil {
							if err := editor.native.View(); err != nil {
								t.Errorf("editor: %v (Viva: %v)", err, capi.LastError())
							}
						}
					})
					ui.Column().Width(360).FillHeight().Children(func() {
						if err := side.native.View(); err != nil {
							t.Errorf("sidebar: %v (Viva: %v)", err, capi.LastError())
						}
					})
				})
			}})
			h, err := headless.Open(desktop.Configure(page, app.Config{Width: 1120, Height: 640}), nil, headless.Options{Strict: true})
			check(t, err)
			t.Cleanup(h.Close)
			side.Session = h
			side.signIn(t, receive(t, side.requests), "dev", "")
			side.answer(t, side.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
			editor = newSurface(t, "en-US", false, tc.label+" #73 · demo/repo")
			editor.Session = h
			check(t, h.Frame())
			check(t, capi.LastError())
			editor.signIn(t, receive(t, editor.requests), "dev", tc.label)
			r := receive(t, editor.requests)
			args := decode(t, r)
			if r.name != "github.detail" || args["kind"] != tc.kind || args["number"] != float64(73) || args["repo"] != "demo/repo" {
				t.Fatalf("unexpected editor request: %s %s", r.name, r.args)
			}
			editor.answer(t, r, detail, "Navigate the list with arrow keys.")
			check(t, h.Keys("cmd+f"))
			check(t, h.Frame())
			check(t, h.Type("keyboard"))
			check(t, h.Frame())
			if side.lists("修复中文输入法焦点") || !side.lists("Add keyboard navigation") {
				t.Fatal("the shortcut does not reach the search field")
			}
		})
	}
}

func TestListKeyboardAndScroll(t *testing.T) {
	p := openPanel(t, "en-US", false)
	var rows []map[string]any
	for n := 1; n <= 40; n++ {
		rows = append(rows, map[string]any{"number": n, "title": fmt.Sprintf("Change %02d", n), "author": "lee", "state": "open", "url": "", "pull": true})
	}
	data, err := json.Marshal(map[string]any{"repo": "demo/repo", "items": rows, "hasNext": false})
	check(t, err)
	p.answer(t, p.answerRepos(t, noRepos), string(data), "Change 01")
	for range 3 { // The height of rows that were never shown is an estimate.
		check(t, p.Scroll(gfx.ScrollEvent{X: 120, Y: 260, DeltaY: 10000, Precise: true}))
		check(t, p.Rest())
	}
	p.open(t, "Change 38")
	first := receive(t, p.requests)
	if first.name != "github.openEditor" || decode(t, first)["number"] != float64(38) {
		t.Fatal(string(first.args))
	}
	p.answer(t, first, `{"ok":true}`, "Change 38")
	check(t, p.Keys("Enter"))
	check(t, p.Frame())
	second := receive(t, p.requests)
	if second.name != first.name || string(second.args) != string(first.args) {
		t.Fatal("Enter did not reopen the focused row")
	}
	p.answer(t, second, "", "Change 38")
	if p.HasText("Change 01") || !p.says("Could not open the editor tab.") {
		t.Fatal(p.Texts())
	}
}

func (p *panel) resizeEditor(t *testing.T, width, height int) {
	t.Helper()
	check(t, p.Resize(width, height))
	// Rest advances animations but doesn't deliver the plugin's paint invalidation.
	select {
	case <-p.wake:
		check(t, p.Frame())
	default:
	}
	check(t, p.Rest())
	check(t, capi.LastError())
}

func TestNavigation(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	if p.shows(t, "Next") {
		t.Fatal("the inbox query only has a first page")
	}
	p.icon(t, "Filter")
	check(t, p.ClickLabel("Pull request state"))
	check(t, p.Frame())
	check(t, p.ClickLabel("Closed"))
	check(t, p.Frame())
	page := func(n float64) requestProbe {
		t.Helper()
		r := receive(t, p.requests)
		if args := decode(t, r); r.name != "github.list" || args["kind"] != "pulls" || args["state"] != "closed" || args["page"] != n {
			t.Fatalf("unexpected page %v: %s", n, r.args)
		}
		return r
	}
	p.answer(t, page(1), pulls, "Next")
	p.press(t, "Next")
	p.answer(t, page(2), empty, "Previous")
	if p.shows(t, "Next") {
		t.Fatal("next offered on last page")
	}
	p.press(t, "Previous")
	p.answer(t, page(1), pulls, "Add keyboard navigation")
	p = p.editor(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), detail, "3 checks passed")
	p.press(t, "3 checks passed")
	checks := receive(t, p.requests)
	if !strings.Contains(string(checks.args), `"number":73`) || !strings.Contains(string(checks.args), `"kind":"checks"`) {
		t.Fatal(string(checks.args))
	}
	p.answer(t, checks, empty, "No checks found.")
	// The same button leads back to the description, which is still there.
	p.press(t, "3 checks passed")
	p.expect(t, "Navigate the list with arrow keys.")
	p.quiet(t)
	p.more(t, "More actions", "Refresh")
	again := p.take(t, "github.detail")
	if decode(t, again)["number"] != 73.0 {
		t.Fatalf("did not reload the detail: %s", again.args)
	}
	check(t, p.native.Close())
	receive(t, again.cancelled)
}

// shows reports whether text is on screen once transitions settle, so a
// dialog that is fading out no longer counts.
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

// everything shows the pull requests of all repositories instead of the list that loads.
func (p *panel) everything(t *testing.T, first requestProbe) requestProbe {
	t.Helper()
	p.icon(t, "Project origin")
	p.icon(t, "All")
	receive(t, first.cancelled)
	check(t, p.Rest())
	return receive(t, p.requests)
}

func TestInboxFilters(t *testing.T) {
	p := openPanel(t, "en-US", false)
	inbox := `{"repo":"other/tool","items":[` +
		`{"number":5,"title":"Review the parser","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T10:00:00Z","reviewStatus":"reviewRequested","labels":["parser"],"assignees":[],"reviewers":["dev"]},` +
		`{"number":6,"title":"Ship the lexer","state":"open","url":"https://github.com/other/tool/pull/6","author":"dev","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T09:00:00Z","reviewStatus":"reviewed","labels":[],"assignees":["dev"],"reviewers":[]}],` +
		`"hasNext":false,"viewer":"dev"}`
	p.answer(t, p.everything(t, p.answerRepos(t, noRepos)), inbox, "Review the parser")
	p.expect(t, "Ship the lexer")
	p.expect(t, "kim")
	p.icon(t, "Filter")
	p.expect(t, "Type")
	p.expect(t, "Show results (2)")
	p.shot(t, "en-US-inbox-filters")
	// Review state filter narrows the aggregated list to the requested review.
	check(t, p.ClickLabel("All reviews"))
	check(t, p.Frame())
	check(t, p.ClickLabel("My review requested"))
	check(t, p.Frame())
	p.press(t, "Show results (1)")
	check(t, p.Rest())
	if !p.lists("Review the parser") || p.lists("Ship the lexer") {
		t.Fatal("closed filter panel lost the review filter")
	}
	// Reset restores every row and the author field starts empty again.
	p.icon(t, "Filter")
	p.press(t, "Reset")
	p.expect(t, "Show results (2)")
	check(t, p.ClickLabel("@Author"))
	check(t, p.Type("kim"))
	check(t, p.Frame())
	p.press(t, "Show results (1)")
	check(t, p.Rest())
	if !p.lists("Review the parser") || p.lists("Ship the lexer") {
		t.Fatal("author filter kept another author's pull request")
	}
	p = p.editor(t, "Review the parser")
	r := receive(t, p.requests)
	if args := decode(t, r); args["repo"] != "other/tool" || args["kind"] != "pulls" || args["number"] != float64(5) {
		t.Fatalf("inbox opened the wrong detail: %s", r.args)
	}
	p.answer(t, r, `{"title":"Review the parser","body":"","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim"}`, "No description.")
	// Refreshing something the sidebar listed for another repository.
	p.more(t, "More actions", "Refresh")
	refresh := receive(t, p.requests)
	if refresh.name != "github.detail" || decode(t, refresh)["repo"] != "other/tool" {
		t.Fatal(string(refresh.args))
	}
	p.answer(t, refresh, detail, "Navigate the list with arrow keys.")
}

func TestSourceSwitch(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, `{"registered":["demo/repo"],"selected":"demo/repo"}`), pulls, "Add keyboard navigation")
	// The project origin must send repo="" instead of its localized name.
	p.icon(t, "repo")
	p.icon(t, "Project origin")
	sel := receive(t, p.requests)
	if args := decode(t, sel); sel.name != "github.repos" || args["action"] != "select" || args["repo"] != "" {
		t.Fatalf("unexpected origin select: %s %s", sel.name, sel.args)
	}
	p.answer(t, sel, `{"registered":["demo/repo"],"selected":""}`, "")
	p.answer(t, receive(t, p.requests), pulls, "Add keyboard navigation")
	check(t, p.Rest())

	// Two sources: the registered demo/repo and the origin.
	p.icon(t, "repo")
	p.icon(t, "All")
	inbox := `{"repo":"other/tool","items":[{"number":5,"title":"Review the parser","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T10:00:00Z","reviewStatus":"reviewRequested"}],"hasNext":false,"viewer":"dev"}`
	r1, r2 := receive(t, p.requests), receive(t, p.requests)
	p.answer(t, r1, inbox, "")
	p.answer(t, r2, `{"repo":"","items":[],"hasNext":false,"viewer":"dev"}`, "Review the parser")
	p.icon(t, "Filter")
	check(t, p.ClickLabel("@Author"))
	check(t, p.Type("@kim"))
	check(t, p.Frame())
	p.press(t, "Show results (1)")
	check(t, p.Rest())
	// Back to one repository: the filter must not leak.
	p.icon(t, "All")
	p.icon(t, "Project origin")
	p.answer(t, receive(t, p.requests), pulls, "Add keyboard navigation")
}

const headSHA = "0123456789abcdef0123456789abcdef01234567"
const previewToken = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

const (
	topicBranch = `{"branch":"topic","published":true,"base":"main","branches":["topic","main","fix/focus"]}`
	choices     = `{"base":"main","assign":true,"labels":["bug","docs"],"labelColors":["d73a4a","0075ca"],"users":["maya","dev","lee"],"milestones":[{"number":4,"title":"1.0"}],"templates":[{"name":"pull_request_template.md","body":"## Why\r\n\r\n## How"}]}`
	noChoices   = `{"base":"main","assign":false,"labels":[],"labelColors":[],"users":[],"milestones":[],"templates":[]}`
	twoCommits  = `{"ahead":2,"behind":1,"commits":[{"title":"Move focus","body":""},{"title":"Test it","body":""}]}`
)

// newPull opens the form of a new pull request and answers what it asks for.
// The commits are asked for once both branches are known and on GitHub.
func (p *panel) newPull(t *testing.T, menu, entry, branch, options, commits string) {
	t.Helper()
	p.more(t, menu, entry)
	p.answer(t, p.take(t, "github.branch"), branch, "")
	p.answer(t, p.take(t, "github.options"), options, "")
	if commits != "" {
		p.answer(t, p.take(t, "github.commits"), commits, "")
	}
	check(t, p.Frame())
	check(t, p.Frame())
}

// write replaces the text of a field.
func (p *panel) replace(t *testing.T, label, text string) {
	t.Helper()
	check(t, p.ClickLabel(label))
	check(t, p.Keys("cmd+a"))
	check(t, p.Type(text))
	check(t, p.Frame())
}

func TestCreatePullRequest(t *testing.T) {
	p := openPanel(t, "en-US", false)
	check(t, p.Resize(720, 640))
	p.answer(t, p.answerRepos(t, noRepos), pulls, "")
	// On the branch to merge into there is nothing to suggest yet.
	p.newPull(t, "More actions", "New PR", `{"branch":"main","published":true,"base":"main","branches":["fix/focus","main","topic"]}`, choices, "")
	p.expect(t, "Choose the branch to merge.")
	if p.shows(t, "Create") {
		t.Fatal("create offered without a branch")
	}
	p.icon(t, "Head branch")
	p.expect(t, "fix/focus")
	check(t, p.Type("TOP"))
	check(t, p.Frame())
	check(t, p.Frame())
	if p.shows(t, "fix/focus") {
		t.Fatal("the search left every branch")
	}
	p.press(t, "topic")
	commits := receive(t, p.requests)
	if args := decode(t, commits); commits.name != "github.commits" || args["repo"] != "demo/repo" || args["head"] != "topic" || args["base"] != "main" {
		t.Fatalf("unexpected commits request: %s %s", commits.name, commits.args)
	}
	p.answer(t, commits, twoCommits, "2 commits, 1 behind")
	// Title and description are there without typing.
	check(t, p.Frame())
	p.expect(t, "Move focus")
	p.expect(t, "## Why")
	p.icon(t, "Use a commit title")
	p.press(t, "Test it")
	p.icon(t, "Reviewers")
	if p.shows(t, "dev") {
		t.Fatal("the author offered as a reviewer")
	}
	p.press(t, "maya")
	p.press(t, "lee")
	check(t, p.Keys("escape"))
	check(t, p.Frame())
	p.icon(t, "Labels")
	p.press(t, "bug")
	check(t, p.Keys("escape"))
	check(t, p.Frame())
	p.icon(t, "Milestone")
	p.press(t, "1.0")
	p.icon(t, "Assignees")
	p.press(t, "dev")
	check(t, p.Keys("escape"))
	check(t, p.Frame())
	p.press(t, "Create as draft")
	p.shotSize(t, "en-US-create", 720, 640)
	p.press(t, "Create")
	r := receive(t, p.requests)
	want := map[string]any{"repo": "demo/repo", "action": "create", "title": "Test it", "head": "topic", "base": "main", "body": "## Why\n\n## How", "draft": true,
		"reviewers": []any{"maya", "lee"}, "assignees": []any{"dev"}, "labels": []any{"bug"}, "milestone": 4.0}
	if got := decode(t, r); !reflect.DeepEqual(got, want) {
		t.Fatalf("create:\n%v\nwant\n%v", got, want)
	}
	// It was created, but a reviewer was refused: that has to be told.
	p.answer(t, r, `{"ok":true,"number":99,"url":"https://github.com/demo/repo/pull/99","message":"Created, but not set: reviewers"}`, "")
	note := p.take(t, "github.notify")
	if args := decode(t, note); args["level"] != "warning" || args["text"] != "Created, but not set: reviewers" {
		t.Fatalf("unexpected notice: %s", note.args)
	}
	note.reply <- `{"ok":true}`
	list := p.take(t, "github.list")
	if !strings.Contains(string(list.args), `"kind":"inbox"`) || !strings.Contains(string(list.args), `"state":"open"`) {
		t.Fatalf("create did not reload pull requests: %s", list.args)
	}
	if p.shows(t, "Create as draft") {
		t.Fatal("form stayed open after create")
	}
}

// What the user wrote is never replaced by what is filled in.
func TestCreateKeepsWhatWasWritten(t *testing.T) {
	p := openPanel(t, "en-US", false)
	check(t, p.Resize(720, 640))
	p.answer(t, p.answerRepos(t, noRepos), pulls, "")
	p.newPull(t, "More actions", "New PR", topicBranch, noChoices, twoCommits)
	p.expect(t, "- Move focus")
	if p.hasButton("Reviewers") {
		t.Fatal("reviewers offered to someone who may not set them")
	}
	base := func(name, commits, want string) {
		t.Helper()
		p.icon(t, "Head branch")
		p.press(t, name)
		p.answer(t, p.take(t, "github.commits"), commits, want)
		check(t, p.Frame())
	}
	// Nothing was written yet, so another branch brings its own text.
	base("fix/focus", `{"ahead":1,"behind":0,"commits":[{"title":"Keep focus","body":"It was lost."}]}`, "1 commit")
	p.expect(t, "Keep focus")
	p.expect(t, "It was lost.")
	p.replace(t, "Title", "My title")
	p.replace(t, "Description", "My text")
	base("topic", twoCommits, "2 commits, 1 behind")
	p.expect(t, "My title")
	p.expect(t, "My text")
	p.press(t, "Template")
	p.press(t, "List of commits")
	check(t, p.Frame())
	p.expect(t, "My text")
	p.expect(t, "- Test it")
	// A branch without new commits cannot be merged, and a failure can be retried.
	base("fix/focus", `{"ahead":0,"behind":0,"commits":[]}`, "There are no new commits to merge.")
	if p.shows(t, "Create") {
		t.Fatal("create offered without commits")
	}
	base("topic", "", "Could not read the commits.")
	p.press(t, "Retry")
	p.answer(t, p.take(t, "github.commits"), twoCommits, "2 commits, 1 behind")
	p.press(t, "Create")
	if args := decode(t, p.take(t, "github.act")); args["title"] != "My title" || args["body"] != "My text\n\n- Move focus\n- Test it" || args["milestone"] != 0.0 {
		t.Fatalf("draft changed: %v", args)
	}
}

func TestCreateOptionsCanBeRetried(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "")
	p.newPull(t, "More actions", "New PR", topicBranch, "", twoCommits)
	// The text gives way in a low window; what is below it stays in reach.
	p.shot(t, "en-US-create-small")
	p.press(t, "Retry")
	p.answer(t, p.take(t, "github.options"), choices, "Reviewers")
	if p.shows(t, "Retry") {
		t.Fatal("the failure stayed")
	}
}

func TestCreateFormLooks(t *testing.T) {
	for _, tc := range []struct{ locale, theme, more, newPR, head, reviewers, labels string }{
		{"en-US", "light", "More actions", "New PR", "Head branch", "Reviewers", "Labels"},
		{"zh-CN", "dark", "更多操作", "新建 PR", "源分支", "评审人", "标签"},
	} {
		prefix := tc.locale + "-" + tc.theme
		t.Run(prefix, func(t *testing.T) {
			p := openPanel(t, tc.locale, tc.theme == "dark")
			check(t, p.Resize(720, 640))
			p.answer(t, p.answerRepos(t, noRepos), pulls, "")
			p.newPull(t, tc.more, tc.newPR, topicBranch, choices, twoCommits)
			p.shotSize(t, prefix+"-create-wide", 720, 640)
			p.icon(t, tc.head)
			p.shotSize(t, prefix+"-create-branches", 720, 640)
			check(t, p.Keys("escape"))
			p.icon(t, tc.reviewers)
			p.press(t, "maya")
			p.press(t, "lee")
			p.shotSize(t, prefix+"-create-reviewers", 720, 640)
			check(t, p.Keys("escape"))
			p.icon(t, tc.labels)
			p.press(t, "bug")
			p.shotSize(t, prefix+"-create-labels", 720, 640)
			check(t, p.Keys("escape"))
			check(t, p.Resize(360, 640))
			p.shotSize(t, prefix+"-create-narrow", 360, 640)
		})
	}
}

func TestCreatePullRequestBranchDetectionAndPublish(t *testing.T) {
	p := openPanel(t, "en-US", false)
	check(t, p.Resize(720, 640))
	p.answer(t, p.answerRepos(t, noRepos), pulls, "")
	p.newPull(t, "More actions", "New PR", `{"branch":"feat/split-diff","published":false,"base":"main","branches":["main"]}`, noChoices, "")
	if !p.says("Local branch feat/split-diff is not pushed to origin.") {
		t.Fatalf("missing unpublished branch warning in %q", p.Texts())
	}
	p.shotSize(t, "en-US-create-unpublished", 720, 640)
	p.replace(t, "Title", "Support split diff")
	if p.shows(t, "Create") {
		t.Fatal("create offered for a branch GitHub does not know")
	}
	p.press(t, "Publish branch")
	preview := receive(t, p.requests)
	if args := decode(t, preview); preview.name != "github.act" || args["action"] != "publishPreview" || args["head"] != "feat/split-diff" {
		t.Fatalf("unexpected publish preview: %s %s", preview.name, preview.args)
	}
	p.answer(t, preview, `{"ok":true,"branch":"feat/split-diff","headSha":"`+headSHA+`","previewToken":"`+previewToken+`"}`, "Confirm push")
	p.shotSize(t, "en-US-publish-preview", 720, 640)
	p.press(t, "Confirm push")
	pub := receive(t, p.requests)
	if args := decode(t, pub); pub.name != "github.act" || args["action"] != "publish" || args["previewToken"] != previewToken || args["head"] != "feat/split-diff" {
		t.Fatalf("unexpected publish: %s %s", pub.name, pub.args)
	}
	p.answer(t, pub, `{"ok":true,"number":0,"url":"","message":""}`, "Branch pushed to origin.")
	toast := p.take(t, "github.notify")
	if args := decode(t, toast); args["text"] != "Branch pushed to origin." {
		t.Fatalf("unexpected publish toast: %s", toast.args)
	}
	toast.reply <- `{"ok":true}`
	// Now GitHub knows the branch, so its commits can be read.
	p.answer(t, p.take(t, "github.commits"), twoCommits, "2 commits, 1 behind")
	if p.shows(t, "Publish branch") {
		t.Fatal("Publish branch still shown after publishing")
	}
	p.expect(t, "Support split diff")
	p.press(t, "Create")
	cr := receive(t, p.requests)
	if args := decode(t, cr); cr.name != "github.act" || args["action"] != "create" || args["title"] != "Support split diff" || args["head"] != "feat/split-diff" || args["base"] != "main" {
		t.Fatalf("unexpected create after publishing: %s %s", cr.name, cr.args)
	}
}
