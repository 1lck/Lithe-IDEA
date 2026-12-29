package nativeplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	split   ui.SplitterState
	sidebar *panel
	locale  string
	dark    bool
	hidden  bool
	restart bool
	*headless.Session
	native   OpenedView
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
	return openSurface(t, locale, dark, "")
}

func (p *panel) editor(t *testing.T, label string) *panel {
	t.Helper()
	hadBack := p.hasButton("Back")
	p.press(t, label)
	r := receive(t, p.requests)
	args := decode(t, r)
	kind := map[any]string{"pulls": "PR", "issues": "Issue"}[args["kind"]]
	if r.name != "github.openEditor" || kind == "" || args["repo"] == "" {
		t.Fatalf("editor route: %s %s", r.name, r.args)
	}
	p.answer(t, r, `{"ok":true}`, label)
	if p.hasButton("Back") != hadBack {
		t.Fatal("sidebar navigated away")
	}
	return openSurface(t, p.locale, p.dark, fmt.Sprintf("%s #%v · %s", kind, args["number"], strings.ToLower(args["repo"].(string))))
}

func newSurface(t *testing.T, locale string, dark bool, title string) *panel {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	p := &panel{requests: make(chan requestProbe, 8), wake: make(chan struct{}, 1)}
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
	var err error
	theme := gfx.LightTheme()
	if dark {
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
	identity := receive(t, p.requests)
	if identity.name != "github.account" || decode(t, identity)["action"] != "status" {
		t.Fatalf("initial account restoration: %s %s", identity.name, identity.args)
	}
	p.answer(t, identity, `{"login":"dev"}`, "")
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
	if img.Bounds().Dx() != 720 || img.Bounds().Dy() != 2*height {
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
		{"Restore keyboard focus", "", "Open", "打开"},
		{"Fix theme fallback", "reviewRequested", "Needs review", "待我评审"},
		{"Review requested from someone else", "none", "Ready", "就绪"},
		{"Update parser", "reReviewRequested", "Re-review", "待复审"},
		{"Add tests", "waitingForAuthor", "Waiting for author", "等待作者"},
		{"Update docs", "updatedSinceReview", "Updated since review", "评审后有更新"},
		{"Cache icons", "reviewed", "Reviewed", "已评审"},
		{"Partial history", "unknown", "Review status unknown", "评审状态未知"},
	}
	var items []map[string]any
	for i, row := range rows {
		items = append(items, map[string]any{"number": 3300 - i, "title": row.title, "state": "open", "url": "", "author": "alex", "pull": row.status != "", "reviewStatus": row.status})
	}
	data, err := json.Marshal(map[string]any{"repo": "demo/repo", "viewer": "dev", "items": items, "hasNext": false})
	check(t, err)
	for _, locale := range []string{"en-US", "zh-CN"} {
		for _, mode := range []string{"light", "dark"} {
			name := locale + "-" + mode + "-mixed"
			t.Run(name, func(t *testing.T) {
				p := openPanel(t, locale, mode == "dark")
				list := p.answerRepos(t, noRepos)
				if !strings.Contains(string(list.args), `"kind":"inbox"`) {
					t.Fatal(string(list.args))
				}
				p.answer(t, list, string(data), rows[0].title)
				check(t, p.Resize(360, 640))
				p.shotHeight(t, name, 640)
				for _, row := range rows {
					if locale == "zh-CN" {
						p.expect(t, row.zh)
					} else {
						p.expect(t, row.en)
					}
				}
				label := rows[2].en
				if locale == "zh-CN" {
					label = rows[2].zh
				}
				p.press(t, label)
				p.expect(t, rows[2].title)
				if slices.Contains(p.Texts(), rows[3].title) {
					t.Fatal("another user's request matched my review filter")
				}
			})
		}
	}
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
					p.icon(t, "demo/repo ▾")
					if repo == "other/tool" {
						p.shot(t, name)
					}
					if p.hasButton(tc.remove + tc.origin) {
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
				p.expect(t, tc.origin+" ▾")
			})
		}
	}
}

func TestRemoveFromOriginWithClosedFilter(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			p := openPanel(t, "zh-CN", mode == "dark")
			p.answer(t, p.answerRepos(t, `{"registered":["other/tool"],"selected":""}`), pulls, "Add keyboard navigation")
			p.icon(t, "筛选议题和拉取请求")
			p.icon(t, "拉取请求状态")
			p.icon(t, "已关闭")
			p.answer(t, receive(t, p.requests), "", "")
			p.icon(t, "筛选议题和拉取请求")
			p.expect(t, "关闭")
			p.shot(t, "zh-CN-"+mode+"-closed-error")
			p.press(t, "关闭")
			p.icon(t, "项目 origin ▾")
			p.shot(t, "zh-CN-"+mode+"-origin")
			p.icon(t, "移除 other/tool")
			r := receive(t, p.requests)
			if args := decode(t, r); r.name != "github.repos" || args["action"] != "remove" || args["repo"] != "other/tool" {
				t.Fatal(string(r.args))
			}
			p.answer(t, r, noRepos, "清除筛选")
			p.icon(t, "清除筛选")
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
			p.icon(t, "Filter issues and pull requests")
			p.icon(t, "Pull request state")
			p.icon(t, "Closed")
			r := receive(t, p.requests)
			if args := decode(t, r); args["repo"] != "" || args["kind"] != "pulls" || args["state"] != "closed" {
				t.Fatal(string(r.args))
			}
			if failed {
				p.answer(t, r, "", "")
				if !strings.Contains(strings.Join(p.Texts(), " "), "Could not load GitHub data.") {
					t.Fatal(p.Texts())
				}
			} else {
				p.answer(t, r, empty, "No matching pull requests.")
			}
			p.icon(t, "Filter issues and pull requests")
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
			side.answer(t, receive(t, side.requests), `{"login":"dev"}`, "")
			side.answer(t, side.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
			editor = newSurface(t, "en-US", false, tc.label+" #73 · demo/repo")
			editor.Session = h
			check(t, h.Frame())
			check(t, capi.LastError())
			editor.answer(t, receive(t, editor.requests), `{"login":"dev"}`, "")
			r := receive(t, editor.requests)
			args := decode(t, r)
			if r.name != "github.detail" || args["kind"] != tc.kind || args["number"] != float64(73) || args["repo"] != "demo/repo" {
				t.Fatalf("unexpected editor request: %s %s", r.name, r.args)
			}
			editor.answer(t, r, detail, "Navigate the list with arrow keys.")
			check(t, h.Keys("cmd+f"))
			check(t, h.Frame())
			side.expect(t, "Search issues and pull requests")
		})
	}
}

func TestEditorKeyboardAndScroll(t *testing.T) {
	p := openPanel(t, "en-US", false)
	var rows []map[string]any
	for n := 1; n <= 40; n++ {
		rows = append(rows, map[string]any{"number": n, "title": fmt.Sprintf("Issue %02d", n), "author": "lee", "state": "open", "url": ""})
	}
	data, err := json.Marshal(map[string]any{"repo": "demo/repo", "items": rows, "hasNext": false})
	check(t, err)
	p.answer(t, p.answerRepos(t, noRepos), string(data), "Issue 01")
	check(t, p.Scroll(gfx.ScrollEvent{X: 120, Y: 260, DeltaY: 10000, Precise: true}))
	check(t, p.Rest())
	p.press(t, "Issue 24")
	first := receive(t, p.requests)
	if first.name != "github.openEditor" || decode(t, first)["number"] != float64(24) {
		t.Fatal(string(first.args))
	}
	p.answer(t, first, `{"ok":true}`, "Issue 24")
	check(t, p.Keys("Enter"))
	check(t, p.Frame())
	second := receive(t, p.requests)
	if second.name != first.name || string(second.args) != string(first.args) {
		t.Fatal("Enter did not reopen the focused row")
	}
	p.answer(t, second, "", "Issue 24")
	if p.HasText("Issue 01") || !strings.Contains(strings.Join(p.Texts(), " "), "Could not open the editor tab.") {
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

func TestReviewResize(t *testing.T) {
	for _, tc := range []struct {
		locale, details, hide, commits, conversation string
		dark                                         bool
	}{{"en-US", "Show details", "Hide details", "Commits", "Conversation", false}, {"zh-CN", "展开详情", "收起详情", "提交", "对话", true}} {
		t.Run(tc.locale, func(t *testing.T) {
			p := openSurface(t, tc.locale, tc.dark, "PR #73 · demo/repo")
			data := strings.TrimSuffix(detail, "}") + `,"reviewers":["reviewer-one"],"assignees":["alex"],"milestone":"Release 2","linkedIssues":["#42 Keyboard focus"],"branch":"alex:keys → main","labels":["accessibility","ui"],"commits":[{"oid":"c3","sha":"35aa310","message":"Improve focus handling","parents":["c2","c1"]},{"oid":"c2","sha":"2f1c9aa","message":"Add keyboard navigation","parents":["c1"]},{"oid":"c1","sha":"9b7d011","message":"Initial import","parents":[]}],"comments":[{"author":"lee","created":"2026-12-20","body":"Focus stays on the selected row after the list is refreshed. Please check the last row as well."}]}`
			p.answer(t, receive(t, p.requests), data, "Add keyboard navigation")
			for i, width := range []int{1024, 850, 760, 680, 460, 620, 710, 800, 1024} {
				p.resizeEditor(t, width, 720)
				wide := width >= 760
				if i == 0 || i == 4 || i == 8 {
					check(t, p.Screenshot(filepath.Join(os.Getenv("GITHUB_PANEL_SHOTS"), fmt.Sprintf("%s-review-%d.png", tc.locale, i))))
				}
				if p.hasButton(tc.details) == wide || p.shows(t, "reviewer-one") != wide {
					t.Fatalf("width %d: %q", width, p.Texts())
				}
				if i == 4 {
					p.press(t, tc.details)
					p.expect(t, "reviewer-one")
					p.expect(t, "Release 2")
					p.expect(t, "#42 Keyboard focus")
					p.press(t, tc.hide)
					p.press(t, tc.commits)
					p.expect(t, "35aa310")
					p.expect(t, "Improve focus handling")
					p.expect(t, "2f1c9aa")
					p.expect(t, "Add keyboard navigation")
					p.expect(t, "9b7d011")
					p.expect(t, "Initial import")
					check(t, p.Screenshot(filepath.Join(os.Getenv("GITHUB_PANEL_SHOTS"), tc.locale+"-commits.png")))
					p.press(t, tc.conversation)
				}
			}
		})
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
	p = p.editor(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), detail, "PR checks")
	p.press(t, "PR checks")
	checks := receive(t, p.requests)
	if !strings.Contains(string(checks.args), `"number":73`) || !strings.Contains(string(checks.args), `"kind":"checks"`) {
		t.Fatal(string(checks.args))
	}
	p.answer(t, checks, empty, "No checks found.")
	p.press(t, "Back")
	reopen := receive(t, p.requests)
	if reopen.name != "github.detail" || !strings.Contains(string(reopen.args), `"number":73`) {
		t.Fatalf("did not reopen the PR detail: %s %s", reopen.name, reopen.args)
	}
	check(t, p.native.Close())
	receive(t, reopen.cancelled)
}

const headSHA = "0123456789abcdef0123456789abcdef01234567"
const commented = `{"title":"Add keyboard navigation","body":"Navigate the list with arrow keys.","state":"open","mergeable":"mergeable","headRef":"keys","headSha":"` + headSHA + `","url":"https://github.com/demo/repo/pull/73","author":"alex","branch":"alex:keys → main","comments":[{"author":"lee","body":"Looks good to me.","created":"2026-12-18T09:00:00Z"}],"moreComments":false}`

func TestReviewLayout(t *testing.T) {
	for _, tc := range []struct{ locale, show, hide string }{{"en-US", "Show details", "Hide details"}, {"zh-CN", "展开详情", "收起详情"}} {
		for _, dark := range []bool{false, true} {
			prefix := fmt.Sprintf("review-%s-dark%t-", tc.locale, dark)
			sidebar := openPanel(t, tc.locale, dark)
			sidebar.answer(t, sidebar.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
			p := sidebar.editor(t, "Add keyboard navigation")
			data := strings.Replace(commented, `"comments":`, `"linkedIssues":["#42 Keyboard focus"],"commits":[{"oid":"a1","sha":"35aa310","message":"Improve focus handling","parents":[]}],"labels":["accessibility","desktop"],"reviewers":["jordan"],"assignees":["sam"],"milestone":"Keyboard support","comments":`, 1)
			p.answer(t, receive(t, p.requests), data, "Add keyboard navigation")
			p.sidebar = sidebar
			p.split.Pos = 1040
			p.resizeEditor(t, 1378, 820)
			capture := func(width int, name string) {
				t.Helper()
				if start := p.split.Pos; start != float32(width) {
					divider, err := p.Locate("Resize editor")
					check(t, err)
					x := divider.Bounds.X + divider.Bounds.Width/2
					check(t, p.Press(x, 400))
					delta := float32(width) - start
					for step := 1; step <= 6; step++ {
						check(t, p.Move(x+delta*float32(step)/6, 400))
					}
					check(t, p.Release(x+delta, 400))
					check(t, p.Frame())
					check(t, capi.LastError())
					if p.split.Pos != float32(width) {
						t.Fatalf("dragged to %v, want %d", p.split.Pos, width)
					}
				}
				p.expect(t, "修复中文输入法焦点")
				if name == "wide" || name == "narrow" || name == "restored" || (tc.locale == "zh-CN" && !dark && name == "expanded") {
					check(t, p.Screenshot(filepath.Join(os.Getenv("GITHUB_PANEL_SHOTS"), prefix+name+".png")))
				}
			}
			capture(1040, "wide")
			p.expect(t, "jordan")
			bounds := func(value string) ui.Rect {
				t.Helper()
				for _, text := range p.Snapshot().Texts {
					if text.Value == value {
						return text.Bounds
					}
				}
				t.Fatalf("missing %q", value)
				return ui.Rect{}
			}
			meta := bounds("jordan")
			if meta.X < 760 || meta.X >= 1040 || p.hasButton(tc.show) {
				t.Fatal(meta)
			}
			capture(458, "narrow")
			// The Markdown run bounds measure glyphs, not the available layout width.
			document, ok := p.Hit("Markdown")
			if !ok {
				t.Fatal("missing Markdown document")
			}
			body := document.Bounds
			t.Logf("narrow body: %v, wide reviewer: %v", body, meta)
			if body.Width < 390 || body.X+body.Width > 458 {
				t.Fatalf("narrow body did not fill editor: %v", body)
			}
			if p.shows(t, "jordan") {
				t.Fatal("metadata still visible")
			}
			p.press(t, tc.show)
			capture(458, "expanded")
			p.expect(t, "Keyboard support")
			p.press(t, tc.hide)
			p.press(t, tc.show)
			capture(1040, "restored")
			p.expect(t, "jordan")
			if p.hasButton(tc.hide) {
				t.Fatal("still expanded inline")
			}
			capture(458, "collapsed")
			p.expect(t, tc.show)
		}
	}
}

// openDetail loads the PR list and opens #73 with one comment.
func openDetail(t *testing.T, p *panel, header string) *panel {
	t.Helper()
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p = p.editor(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), commented, "Looks good to me.")
	p.expect(t, "alex:keys → main")
	p.expect(t, header)
	return p
}

// shows reports whether text is on screen once transitions settle, so a
// dialog that is fading out no longer counts.
func TestIssueCommentsPaging(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p = p.editor(t, "Add keyboard navigation")
	page1 := `{"title":"Add keyboard navigation","body":"Body","state":"open","url":"https://github.com/demo/repo/pull/73","author":"alex","branch":"alex:keys → main","comments":[{"author":"lee","body":"first page","created":"2026-12-18T09:00:00Z"}],"moreComments":true,"threads":[],"threadsFailed":false}`
	p.answer(t, receive(t, p.requests), page1, "Load more comments")
	p.expect(t, "Comments (1+)")
	p.resizeEditor(t, 360, 780)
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
	p.shotHeight(t, "en-US-comment-paging", 780)
}

func (p *panel) clickRun(t *testing.T, text string) {
	t.Helper()
	for _, run := range p.Snapshot().Texts {
		if run.Value == text {
			b := run.Bounds
			check(t, p.Click(b.X+b.Width/2, b.Y+b.Height/2))
			check(t, p.Frame())
			return
		}
	}
	t.Fatalf("missing link %s in %v", text, p.Texts())
}

func TestDetailMarkdown(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p = p.editor(t, "Add keyboard navigation")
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
	p.clickRun(t, "Guide")
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.openUrl" || args["url"] != "https://docs.example.org/a_(b)?q=1#top" {
		t.Fatalf("unexpected Markdown link: %s %s", r.name, r.args)
	}
	r.reply <- `{"ok":true}`
}

func TestLongMarkdownSelection(t *testing.T) {
	p := openSurface(t, "en-US", false, "PR #73 · demo/repo")
	body := "Start of discussion\n\n" + strings.Repeat("wrapped text ", 400) + "tail-marker"
	encoded, err := json.Marshal(body)
	check(t, err)
	p.answer(t, receive(t, p.requests), strings.Replace(detail, `"Navigate the list with arrow keys."`, string(encoded), 1), "Start of discussion")
	p.clickRun(t, "Start of discussion")
	check(t, p.Driver().Chord(ui.Primary, "a"))
	check(t, p.Driver().Chord(ui.Primary, "c"))
	if got := p.Driver().Clipboard(); !strings.Contains(got, "Start of discussion") || !strings.HasSuffix(strings.TrimSpace(got), "tail-marker") {
		t.Fatalf("Markdown selection truncated after %d bytes", len(got))
	}
	p.shot(t, "en-US-long-markdown-selection")
}

func TestDiscussionPages(t *testing.T) {
	p := openSurface(t, "en-US", true, "PR #73 · demo/repo")
	p.resizeEditor(t, 600, 1100)
	first := strings.TrimSuffix(detail, "}") + `,"moreComments":true,"moreThreads":true}`
	p.answer(t, receive(t, p.requests), first, "Load more comments")
	p.press(t, "Next")
	req := receive(t, p.requests)
	if a := decode(t, req); a["section"] != "threads" || a["page"] != float64(2) {
		t.Fatal(string(req.args))
	}
	p.answer(t, req, `{"title":"","author":"","state":"","body":"","url":"","threads":[{"id":23,"path":"src/app.go","replyTo":9,"line":4,"body":"Reply from next page","author":"lee","created":"2026-12-19"}]}`, "Reply from next page")
	for i := 2; i <= 10; i++ {
		p.press(t, "Load more comments")
		r := receive(t, p.requests)
		if a := decode(t, r); a["page"] != float64(i) || a["section"] != nil {
			t.Fatal(string(r.args))
		}
		text := fmt.Sprintf("Discussion page %d", i)
		p.answer(t, r, fmt.Sprintf(`{"title":"","author":"","state":"","body":"","url":"","comments":[{"author":"lee","created":"2026-12-19","body":"%s"}],"moreComments":true}`, text), text)
	}
	p.expect(t, "Reply from next page")
	p.press(t, "Previous comments")
	if a := decode(t, receive(t, p.requests)); a["page"] != float64(9) {
		t.Fatal(a)
	}
}

func TestIssueMarkdown(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	const list = `{"repo":"demo/repo","items":[{"number":8,"title":"问题详情","state":"open","author":"maya","url":"","pull":false}],"hasNext":false}`
	p.answer(t, p.answerRepos(t, noRepos), list, "问题详情")
	p = p.editor(t, "问题详情")
	d := receive(t, p.requests)
	if args := decode(t, d); args["kind"] != "issues" {
		t.Fatalf("expected issue detail: %s", d.args)
	}
	const data = `{"title":"问题详情","state":"open","url":"","author":"maya","body":"# 说明\n- [x] 已验证","comments":[{"author":"lee","body":"[参考](http://example.org/Doc)","created":"2026-12-19"}]}`
	p.answer(t, d, data, "说明")
	p.expect(t, "[x] 已验证")
	p.shot(t, "zh-CN-dark-issue-markdown")
	p.clickRun(t, "参考")
	r := receive(t, p.requests)
	if args := decode(t, r); r.name != "github.openUrl" || args["url"] != "http://example.org/Doc" {
		t.Fatalf("unexpected issue comment link: %s %s", r.name, r.args)
	}
	r.reply <- `{"ok":true}`
}

func TestReviewThreads(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, p.answerRepos(t, noRepos), pulls, "Add keyboard navigation")
	p = p.editor(t, "Add keyboard navigation")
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
	p = openDetail(t, p, "Comments (1)")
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
	p = openDetail(t, p, "Comments (1)")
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
	sidebar := p
	refresh := receive(t, p.requests)
	// The previous snapshot is still interactive while the inbox refreshes.
	p = p.editor(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), commented, "Merge")
	p.press(t, "Merge")
	p.expect(t, "Confirm merge")
	sidebar.answer(t, refresh, pulls, "Add keyboard navigation")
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
	p = p.editor(t, "Add keyboard navigation")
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
	p = openDetail(t, p, "评论 (1)")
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
	p = openDetail(t, p, "Comments (1)")
	start := func() requestProbe {
		t.Helper()
		p.press(t, "Check out")
		return p.checkoutRequest(t, "checkoutPreview", "")
	}
	for _, leave := range []string{"Cancel", "Refresh"} {
		r := start()
		if leave == "Refresh" {
			p.icon(t, leave)
		} else {
			p.press(t, leave)
		}
		receive(t, r.cancelled)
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
	preview := receive(t, p.requests)
	if args := decode(t, preview); preview.name != "github.act" || args["action"] != "publishPreview" || args["head"] != "feat/split-diff" {
		t.Fatalf("unexpected publish preview: %s %s", preview.name, preview.args)
	}
	p.answer(t, preview, `{"ok":true,"branch":"feat/split-diff","headSha":"`+headSHA+`","previewToken":"`+previewToken+`"}`, "Confirm push")
	p.shot(t, "en-US-publish-preview")
	p.press(t, "Confirm push")
	pub := receive(t, p.requests)
	if args := decode(t, pub); pub.name != "github.act" || args["action"] != "publish" || args["previewToken"] != previewToken || args["head"] != "feat/split-diff" {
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
	p.expect(t, "Clear filters")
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
	p := openPanel(t, "en-US", false)
	list := p.answerRepos(t, noRepos)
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
	p = p.editor(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), detail, "PR checks")
	p.press(t, "PR checks")
	page := func(n int) requestProbe {
		t.Helper()
		r := receive(t, p.requests)
		args := decode(t, r)
		if r.name != "github.list" || args["kind"] != "checks" || args["number"] != float64(73) || args["repo"] != "demo/repo" || args["page"] != float64(n) {
			t.Fatalf("unexpected checks page %d: %s %s", n, r.name, r.args)
		}
		return r
	}
	const rows = `{"repo":"demo/repo","items":[{"number":1,"title":"first result","state":"success","author":"dev","url":""}],"hasNext":true}`
	p.answer(t, page(1), rows, "")
	p.shot(t, "en-US-pager-checks")
	p.expect(t, "first result")
	p.press(t, "Next")
	p.answer(t, page(2), empty, "Previous")
	if p.shows(t, "Next") {
		t.Fatal("next offered on last page")
	}
	p.press(t, "Previous")
	p.answer(t, page(1), rows, "first result")
}

func TestFilesScrollWithoutPager(t *testing.T) {
	p := openPanel(t, "en-US", false)
	list := p.answerRepos(t, noRepos)
	p.icon(t, "Inbox")
	receive(t, list.cancelled)
	list = receive(t, p.requests)
	p.answer(t, list, strings.Replace(pulls, `"number":73`, `"number":73,"repo":"demo/repo"`, 1), "Add keyboard navigation")
	p = p.editor(t, "Add keyboard navigation")
	p.answer(t, receive(t, p.requests), detail, "Files")
	p.press(t, "Files")
	files := receive(t, p.requests)
	args := decode(t, files)
	if files.name != "github.list" || args["kind"] != "files" || args["number"] != float64(73) || args["page"] != float64(1) {
		t.Fatalf("unexpected files list: %s %s", files.name, files.args)
	}
	rows := `{"repo":"demo/repo","items":[
		{"number":1,"title":"desktop/internal/settingswindow/ai_generation.go","state":"modified","url":"","author":"+2 −1"},
		{"number":2,"title":"desktop/internal/settingswindow/settings.go","state":"modified","url":"","author":"+4 −2"},
		{"number":3,"title":"README.md","state":"added","url":"","author":"+1 −0"}],"hasNext":false}`
	p.answer(t, files, rows, "desktop/internal/settingswindow")
	if p.shows(t, "Next") || p.shows(t, "Previous") {
		t.Fatal("files list offered a pager")
	}
	p.expect(t, "ai_generation.go")
	p.expect(t, "settings.go")
	p.expect(t, "README.md")
	p.press(t, "desktop/internal/settingswindow")
	if p.shows(t, "ai_generation.go") {
		t.Fatal("folder chain did not fold")
	}
	p.press(t, "desktop/internal/settingswindow")
	p.expect(t, "ai_generation.go")
	p.expect(t, "settings.go")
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
	p = p.editor(t, "Review the parser")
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
	p.answer(t, files, `{"repo":"other/tool","items":[{"number":1,"title":"src/parse.zig","state":"modified","url":"https://github.com/other/tool/pull/5/files","author":"+2 −1"},{"number":2,"title":"src/options.zig","state":"added","url":"","author":"+1 −0"}],"hasNext":false}`, "parse.zig")
	p.expect(t, "other/tool  ·  PR #5  ·  Files")
	p.expect(t, "src")
	p.press(t, "parse.zig")
	patch := receive(t, p.requests)
	if args := decode(t, patch); args["kind"] != "files" || args["pr"] != float64(5) || args["number"] != float64(1) {
		t.Fatalf("unexpected file detail: %s", patch.args)
	}
	p.answer(t, patch, `{"title":"src/parse.zig","body":"@@ -1,2 +1,3 @@\n const a = 1;\n-const b = 2;\n+const b = 3;\n+const c = 4;","state":"modified","url":"https://github.com/other/tool/pull/5/files","author":"+2 −1"}`, "   2       -const b = 2;")
	// Opening a file shows its patch inline; only the button opens a diff tab.
	if len(p.requests) != 0 {
		t.Fatalf("selecting a file opened another tab: %v", p.requests)
	}
	p.press(t, "Split Diff")
	diffReq := receive(t, p.requests)
	if args := decode(t, diffReq); diffReq.name != "github.showDiff" || args["title"] != "src/parse.zig" || args["originalTitle"] != "PR #5 (base)" {
		t.Fatalf("unexpected Split Diff request: %s %s", diffReq.name, diffReq.args)
	}
	diffReq.reply <- `{"ok":true}`
	if p.shows(t, "Comment") || p.shows(t, "Leave a comment") {
		t.Fatal("file diff offered a comment box")
	}
	p.shot(t, "en-US-files")
	p.resizeEditor(t, 1040, 720)
	p.expect(t, "options.zig")
	p.expect(t, "        3  +const c = 4;")
	check(t, p.Screenshot(filepath.Join(os.Getenv("GITHUB_PANEL_SHOTS"), "en-US-files-wide.png")))
	check(t, p.ClickLabel("Filter files"))
	check(t, p.Type("options"))
	check(t, p.Frame())
	if p.hasButton("parse.zig") || !p.hasButton("options.zig") {
		t.Fatal("file filter did not narrow the navigator", p.Texts())
	}
	p.expect(t, "        3  +const c = 4;")
	p.press(t, "options.zig")
	second := receive(t, p.requests)
	if args := decode(t, second); args["number"] != float64(2) || args["pr"] != float64(5) || args["kind"] != "files" {
		t.Fatal(string(second.args))
	}
	p.answer(t, second, `{"title":"src/options.zig","body":"","state":"added","url":"","author":"+1 −0"}`, "options.zig")
	if p.shows(t, "        3  +const c = 4;") {
		t.Fatal("previous patch remained after switching files")
	}
}

func TestPR3243Regressions(t *testing.T) {
	t.Run("refresh-in-inbox-detail-does-not-panic", func(t *testing.T) {
		p := openPanel(t, "en-US", false)
		first := p.answerRepos(t, noRepos)
		p.icon(t, "Inbox")
		receive(t, first.cancelled)
		inbox := `{"repo":"other/tool","items":[{"number":5,"title":"Review the parser","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","repo":"other/tool","pull":true,"updatedAt":"2026-12-19T10:00:00Z","reviewStatus":"reviewRequested"}],"hasNext":false,"viewer":"dev"}`
		p.answer(t, receive(t, p.requests), inbox, "Review the parser")
		p = p.editor(t, "Review the parser")
		p.answer(t, receive(t, p.requests), `{"title":"Review the parser","body":"ok","state":"open","url":"https://github.com/other/tool/pull/5","author":"kim","branch":"kim:parser → main","comments":[],"moreComments":false}`, "No comments.")
		// Refresh while viewing a detail in Inbox must not panic on null item.
		p.icon(t, "Refresh")
		refresh := receive(t, p.requests)
		if refresh.name != "github.detail" || decode(t, refresh)["repo"] != "other/tool" {
			t.Fatal(string(refresh.args))
		}
		p.answer(t, refresh, detail, "Navigate the list with arrow keys.")
	})

	t.Run("leave-inbox-clears-filters-and-repo-origin-switch", func(t *testing.T) {
		p := openPanel(t, "en-US", false)
		p.answer(t, p.answerRepos(t, `{"registered":["demo/repo"],"selected":"demo/repo"}`), pulls, "Add keyboard navigation")
		// Switch back to Project origin (option 0) must send repo="" instead of localized label.
		check(t, p.ClickLabel("demo/repo ▾"))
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
