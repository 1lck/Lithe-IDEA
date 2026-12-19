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

const pulls = `{"repo":"demo/repo","items":[{"number":73,"title":"Add keyboard navigation","state":"open","author":"alex","url":"https://github.com/demo/repo/pull/73"},{"number":88,"title":"修复中文输入法焦点","state":"draft","author":"lee","url":""}],"hasNext":true}`
const empty = `{"repo":"demo/repo","items":[],"hasNext":false}`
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

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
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

func options(t *testing.T, locale string) Options {
	t.Helper()
	root := os.Getenv("GITHUB_PANEL_PACKAGE")
	data, err := os.ReadFile(filepath.Join(root, "plugin.json"))
	check(t, err)
	var manifest struct {
		ID string
		UI struct {
			ToolWindows []struct {
				ID         string
				NativeView struct {
					Library, SHA256 string
					MaxPending      uint32
				}
			}
		}
	}
	check(t, json.Unmarshal(data, &manifest))
	w := manifest.UI.ToolWindows[0]
	return Options{Package: root, Library: w.NativeView.Library, SHA256: w.NativeView.SHA256,
		MaxPending: w.NativeView.MaxPending, PluginID: manifest.ID, Surface: "toolWindow:" + w.ID, Locale: locale}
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

func (p *panel) answer(t *testing.T, r requestProbe, data, want string) {
	t.Helper()
	r.reply <- data
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-p.wake:
			check(t, p.Frame())
			check(t, capi.LastError())
			if slices.Contains(p.Texts(), want) {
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

func TestPanelCancelRetry(t *testing.T) {
	for _, tc := range []struct{ locale, cancel, cancelled, refresh, back string }{
		{"en-US", "Cancel", "Cancelled. Refresh to retry.", "Refresh", "Back"},
		{"zh-CN", "取消", "已取消。可刷新重试。", "刷新", "返回"},
	} {
		for _, mode := range []string{"light", "dark"} {
			prefix := tc.locale + "-" + mode
			t.Run(prefix, func(t *testing.T) {
				p := openPanel(t, tc.locale, mode == "dark")
				list := receive(t, p.requests)
				p.shot(t, prefix+"-pending")
				p.press(t, tc.cancel)
				receive(t, list.cancelled)
				p.expect(t, tc.cancelled)
				p.press(t, tc.refresh)
				retry := receive(t, p.requests)
				if list.name != "github.list" || retry.name != list.name || string(retry.args) != string(list.args) {
					t.Fatal("refresh did not retry the cancelled list")
				}
				p.answer(t, retry, pulls, "Add keyboard navigation")
				p.shot(t, prefix+"-list")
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
				p.press(t, tc.cancel)
				receive(t, r.cancelled)
				p.expect(t, tc.cancelled)
				p.press(t, tc.refresh)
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
	initial := receive(t, p.requests)
	check(t, p.ClickLabel("Repository"))
	check(t, p.Type("demo/repo"))
	check(t, p.Frame())
	p.press(t, "Go")
	receive(t, initial.cancelled)
	list := receive(t, p.requests)
	if !strings.Contains(string(list.args), `"repo":"demo/repo"`) {
		t.Fatal(string(list.args))
	}
	p.answer(t, list, pulls, "Add keyboard navigation")
	p.press(t, "Filter page by title, author, state or #")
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
}

func TestNavigation(t *testing.T) {
	p := openPanel(t, "en-US", false)
	first := receive(t, p.requests)
	p.press(t, "Issues")
	receive(t, first.cancelled)
	p.answer(t, receive(t, p.requests), empty, "No open issues.")
	p.press(t, "Notifications")
	p.answer(t, receive(t, p.requests), `{}`, "Unexpected GitHub response. Refresh to retry.")
	p.press(t, "Checks")
	p.answer(t, receive(t, p.requests), empty, "No checks found.")
	p.press(t, "PRs")
	p.answer(t, receive(t, p.requests), pulls, "Next")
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
	check(t, p.native.Close())
	receive(t, checks.cancelled)
}
