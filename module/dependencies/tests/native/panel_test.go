package nativeplugin

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

const sample = `{"rows":[{"name":"example.org/lib","version":"v1.3.5","kind":"direct","source":"go.mod","ecosystem":"Go","provider":"test.lang.go"},{"name":"golang.org/x/text","version":"v0.32.0","kind":"indirect","source":"go.mod","ecosystem":"Go","provider":"test.lang.go"},{"name":"typescript","version":"^5.9.2","kind":"dev","source":"package.json","ecosystem":"npm","provider":"test.lang.ts"}],"issue":"","warnings":[],"limited":false}`
const empty = `{"rows":[],"issue":"","warnings":[],"limited":false}`

type requestProbe struct {
	args      string
	reply     chan string
	cancelled chan bool
}
type panel struct {
	*headless.Session
	native *Session
	calls  chan requestProbe
	wake   chan bool
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func wait[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(4 * time.Second):
		t.Fatal("missing native event")
	}
	panic("unreachable")
}
func openPanel(t *testing.T, locale string, dark bool) *panel {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	root := os.Getenv("PANEL_PACKAGE")
	data, err := os.ReadFile(filepath.Join(root, "plugin.json"))
	check(t, err)
	var m struct {
		ID string
		UI struct {
			ToolWindows []struct {
				ID, Placement string
				View          json.RawMessage
				NativeView    struct {
					Library, SHA256 string
					MaxPending      uint32
				}
			}
		}
	}
	check(t, json.Unmarshal(data, &m))
	w := m.UI.ToolWindows[0]
	if w.Placement != "bottom" || w.View != nil || len(w.NativeView.SHA256) != 64 {
		t.Fatal("invalid native manifest")
	}
	p := &panel{calls: make(chan requestProbe, 8), wake: make(chan bool, 1)}
	o := Options{Package: root, Library: w.NativeView.Library, SHA256: w.NativeView.SHA256, MaxPending: w.NativeView.MaxPending, PluginID: m.ID, Surface: "toolWindow:" + w.ID, Locale: locale, Execution: Execution{Mode: InProcess}}
	o.Wake = func() {
		select {
		case p.wake <- true:
		default:
		}
	}
	o.Invoke = func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		if name != "dependencies.check" && (name != "dependencies.list" || string(args) != "{}") {
			t.Errorf("unexpected invoke %s %s", name, args)
		}
		r := requestProbe{string(args), make(chan string, 1), make(chan bool, 1)}
		p.calls <- r
		select {
		case data := <-r.reply:
			return json.RawMessage(data), nil
		case <-ctx.Done():
			r.cancelled <- true
			if name == "dependencies.check" {
				return json.RawMessage(update), nil
			}
			return json.RawMessage(sample), nil
		}
	}
	p.native, err = Open(t.Context(), o)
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
		ui.Key("plugin-native-view")
		box := ui.Column().Fill().Children(func() {
			if err := p.native.View(); err != nil {
				t.Error(err, capi.LastError())
			}
		})
		if box.Shortcut(keymap.Primary, "f") && !p.native.Find() {
			t.Error("native find refused")
		}
	}})
	p.Session, err = headless.Open(desktop.Configure(page, app.Config{Title: "Dependencies", Width: 960, Height: 360}), nil, headless.Options{Scale: 2, Strict: true})
	check(t, err)
	t.Cleanup(p.Session.Close)
	check(t, p.Frame())
	return p
}
func (p *panel) expect(t *testing.T, want string) {
	t.Helper()
	if !slices.Contains(p.Texts(), want) {
		t.Fatalf("missing %q in %q", want, p.Texts())
	}
}
func (p *panel) answer(t *testing.T, data, want string) {
	t.Helper()
	p.respond(t, wait(t, p.calls), data, want)
}
func (p *panel) respond(t *testing.T, r requestProbe, data, want string) {
	t.Helper()
	select {
	case <-p.wake:
	default:
	}
	r.reply <- data
	wait(t, p.wake)
	check(t, p.Frame())
	check(t, p.Rest())
	check(t, capi.LastError())
	p.expect(t, want)
}
func (p *panel) click(t *testing.T, label string) {
	t.Helper()
	check(t, p.ClickLabel(label))
	check(t, p.Frame())
}
func (p *panel) find(t *testing.T) {
	t.Helper()
	check(t, p.Keys("cmd+f"))
	check(t, p.Frame())
	check(t, p.Rest())
}

const npmLookup = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const goLookup = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// Synthetic provider response, not actual release information.
const update = `{"latest":"5.8.3","suggested":"5.8.3","status":"patch","strategy":"lock","release":{"version":"5.8.3","title":"示例发布说明","summary":"改进类型推断。","recommendation":"升级前请运行类型检查。","url":"https://example.org/releases/5.8.3"}}`
const desktopSample = `{"rows":[{"name":"example.org/lib","version":"v1.3.5","kind":"direct","source":"go.mod","ecosystem":"Go","provider":"test.lang.go","lookup":"` + goLookup + `"},{"name":"date-fns","version":"^4.1.0","kind":"direct","source":"package.json","ecosystem":"npm","provider":"test.lang.ts"},{"name":"example-ui","version":"^2.0.0","kind":"dev","source":"package.json","ecosystem":"npm","provider":"test.lang.ts"},{"name":"example.org/tools","version":"v0.8.1","kind":"indirect","source":"go.mod","ecosystem":"Go","provider":"test.lang.go"},{"name":"lucide-react","version":"^0.510.0","kind":"direct","source":"package.json","ecosystem":"npm","provider":"test.lang.ts"},{"name":"typescript","version":"~5.8.2","kind":"dev","source":"package.json","ecosystem":"npm","provider":"test.lang.ts","locked":"5.8.2","lookup":"` + npmLookup + `"}],"issue":"","warnings":[],"limited":false}`

func TestNavigator(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	p.expect(t, "正在加载依赖…")
	p.answer(t, desktopSample, "example.org/lib")
	if path := os.Getenv("PANEL_PREVIEW"); path != "" {
		check(t, p.Screenshot(path))
	}
	for _, want := range []string{"go.mod", "package.json", "example.org/tools", "example-ui", "date-fns", "lucide-react", "typescript", "v1.3.5", "^2.0.0", "声明版本", "直接", "Go"} {
		p.expect(t, want)
	}
	for _, label := range []string{"example.org/lib", "example.org/tools", "date-fns", "example-ui", "lucide-react", "typescript"} {
		hit, ok := p.Hit(label)
		if !ok {
			t.Fatalf("unreachable %s", label)
		}
		b := hit.Bounds
		if b.Width < 400 || b.Y+b.Height > 360 || b.Height > 34 {
			t.Errorf("%s bounds: %+v", label, b)
		}
	}
	p.absent(t, "搜索依赖")
	p.click(t, "typescript")
	check(t, p.Rest())
	p.expect(t, "开发")
	p.expect(t, "~5.8.2")
	p.expect(t, "npm")
	p.find(t)
	p.expect(t, "6 项依赖")
	p.snapshot(t, "search")
	check(t, p.Type("TOOLS"))
	check(t, p.Frame())
	check(t, p.Rest())
	p.expect(t, "间接")
	if slices.Contains(p.Texts(), "example-ui") {
		t.Fatal(p.Texts())
	}
	check(t, p.Type("x"))
	check(t, p.Frame())
	p.expect(t, "没有匹配的依赖")
}

func (p *panel) snapshot(t *testing.T, name string) {
	if dir := os.Getenv("PANEL_TEST_PREVIEWS"); dir != "" {
		check(t, p.Screenshot(filepath.Join(dir, name+".png")))
	}
}

func (p *panel) query(t *testing.T, lookup string) requestProbe {
	t.Helper()
	p.click(t, "检查更新")
	p.click(t, "确认查询")
	r := wait(t, p.calls)
	if r.args != `{"lookup":"`+lookup+`","confirmed":true}` {
		t.Fatal(r.args)
	}
	p.expect(t, "正在查询…")
	return r
}

func TestManualCheck(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	p.answer(t, desktopSample, "声明版本")
	if slices.Contains(p.Texts(), "锁定版本") {
		t.Fatal(p.Texts())
	}
	p.click(t, "typescript")
	check(t, p.Rest())
	for _, label := range []string{"开发", "npm", "~5.8.2", "锁定版本", "5.8.2", "最新版本", "尚未查询"} {
		p.expect(t, label)
	}
	p.snapshot(t, "npm")
	p.click(t, "检查更新")
	p.expect(t, "以下语言插件将处理查询，可能联网：")
	p.expect(t, "test.lang.ts")
	p.snapshot(t, "confirm")
	p.click(t, "取消")
	p.expect(t, "尚未查询")
	if len(p.calls) != 0 {
		t.Fatal("query without confirmation")
	}
	r := p.query(t, npmLookup)
	p.respond(t, r, update, "补丁更新")
	p.absent(t, "推荐版本", "示例发布说明", "升级前请运行类型检查。")
	p.expect(t, "5.8.3")
	p.click(t, "更新记录")
	p.expect(t, "发布说明 · 5.8.3")
	for _, label := range []string{"示例发布说明", "改进类型推断。", "维护者建议", "升级前请运行类型检查。", "来源  https://example.org/releases/5.8.3", "提供者： test.lang.ts · 插件转述，未经独立验证"} {
		p.expect(t, label)
	}
	p.snapshot(t, "update")
	p.click(t, "example.org/lib")
	p.expect(t, "尚未查询")
	p.click(t, "检查更新")
	p.expect(t, "以下语言插件将处理查询，可能联网：")
	p.click(t, "typescript")
	p.expect(t, "5.8.3")
	p.expect(t, "检查更新")
	p.click(t, "刷新")
	p.answer(t, desktopSample, "example.org/lib")
	p.click(t, "typescript")
	p.expect(t, "尚未查询")
}

func TestCheckLifecycle(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	p.answer(t, desktopSample, "检查更新")
	old := p.query(t, goLookup)
	p.click(t, "typescript")
	wait(t, old.cancelled)
	p.expect(t, "尚未查询")
	r := p.query(t, npmLookup)
	p.click(t, "取消")
	wait(t, r.cancelled)
	check(t, p.Rest())
	p.expect(t, "尚未查询")
	p.respond(t, p.query(t, npmLookup), `{}`, "查询失败")
	p.respond(t, p.query(t, npmLookup), `{"latest":"","suggested":"","status":"offline","strategy":"none"}`, "网络不可用")
	p.respond(t, p.query(t, npmLookup), update, "补丁更新")
	p.click(t, "example.org/lib")
	p.expect(t, "尚未查询")
	r = p.query(t, goLookup)
	p.click(t, "刷新")
	wait(t, r.cancelled)
	p.answer(t, desktopSample, "尚未查询")
	r = p.query(t, goLookup)
	check(t, p.native.Close())
	wait(t, r.cancelled)
}

func TestCheckEligibility(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	private := strings.Replace(desktopSample, `"name":"example-ui"`, `"name":"example-ui","reason":"private"`, 1)
	p.answer(t, private, "检查更新")
	p.click(t, "example-ui")
	p.expect(t, "出于隐私保护，已禁用在线查询。")
	if _, ok := p.Hit("检查更新"); ok {
		t.Fatal("private check enabled")
	}
	p.click(t, "example.org/lib")
	p.respond(t, p.query(t, goLookup), `{"latest":"v1.4.0","suggested":"v1.4.0","status":"minor","strategy":"manifest"}`, "小版本更新")
	p.click(t, "更新记录")
	p.expect(t, "未提供官方发布说明")
	p.click(t, "typescript")
	p.respond(t, p.query(t, npmLookup), `{"latest":"6.0.0","suggested":"","status":"major","strategy":"review"}`, "大版本更新")
	p.expect(t, "5.8.2 → 6.0.0")
	r := p.query(t, npmLookup)
	p.click(t, "typescript")
	p.find(t)
	check(t, p.Type("nomatch"))
	check(t, p.Frame())
	wait(t, r.cancelled)
	p.expect(t, "没有匹配的依赖")
}

func TestProviderGroups(t *testing.T) {
	p := openPanel(t, "zh-CN", false)
	p.answer(t, strings.Replace(empty, `"issue":""`, `"issue":"noProvider"`, 1), "未接入依赖提供者")
	p.click(t, "刷新")
	const row = `{"name":"alpha","version":"1","kind":"custom","source":"Project.spec","ecosystem":"Orbit","provider":"test.one"}`
	rows := []string{row, strings.NewReplacer("alpha", "beta", "test.one", "test.two").Replace(row), strings.NewReplacer("alpha", "gamma", "Orbit", "Nova").Replace(row), strings.Replace(row, "alpha", "delta", 1)}
	p.answer(t, strings.Replace(empty, "[]", "["+strings.Join(rows, ",")+"]", 1), "此依赖暂不支持更新查询。")
	for _, text := range []string{"Orbit", "Nova", "test.one", "test.two", "Project.spec", "2"} {
		p.expect(t, text)
	}
	if _, ok := p.Hit("检查更新"); ok {
		t.Fatal("inventory-only provider can query")
	}
	a, okA := p.Hit("alpha")
	d, okD := p.Hit("delta")
	b, okB := p.Hit("beta")
	g, okG := p.Hit("gamma")
	if !okA || !okD || !okB || !okG || d.Bounds.Y-a.Bounds.Y != 32 || b.Bounds.Y-d.Bounds.Y != 64 || g.Bounds.Y-b.Bounds.Y != 64 {
		t.Fatal("expected three groups with nonadjacent matching rows together", p.Texts())
	}
	p.click(t, "alpha")
	p.find(t)
	check(t, p.Type("TEST.TWO"))
	check(t, p.Frame())
	p.expect(t, "1 / 4")
	p.expect(t, "beta")
}

func TestUnavailableLookup(t *testing.T) {
	p := openPanel(t, "zh-CN", false)
	for i, lookup := range []string{"", goLookup[:63], goLookup + "a", strings.Repeat("z", 64)} {
		if i != 0 {
			p.click(t, "刷新")
		}
		p.answer(t, strings.Replace(desktopSample, goLookup, lookup, 1), "此依赖暂不支持更新查询。")
		if _, ok := p.Hit("检查更新"); ok {
			t.Fatal("query enabled for invalid lookup", lookup)
		}
	}
}

func TestMaxGroups(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	rows := make([]string, 256)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"name":"dep-%d","version":"1","kind":"custom","source":"file-%d","ecosystem":"Orbit","provider":"test.one"}`, i, i)
	}
	p.answer(t, strings.Replace(empty, "[]", "["+strings.Join(rows, ",")+"]", 1), "file-0")
	p.click(t, "dep-0")
	p.find(t)
	p.expect(t, "256 项依赖")
	check(t, p.Keys("esc"))
	check(t, p.Frame())
	check(t, p.Rest())
	p.absent(t, "搜索依赖")
	check(t, p.Scroll(gfx.ScrollEvent{X: 100, Y: 120, DeltaY: 20000, Precise: true}))
	check(t, p.Frame())
	check(t, p.Rest())
	p.expect(t, "file-255")
	p.click(t, "dep-255")
	p.expect(t, "dep-255")
}

func TestReleaseAttribution(t *testing.T) {
	p := openPanel(t, "zh-CN", false)
	p.answer(t, desktopSample, "检查更新")
	const base = `{"latest":"2","suggested":"1.1","status":"major","strategy":"review","advice":"插件原文"`
	for _, release := range []string{"null", `{}`, `{"version":"2","summary":"无来源"}`, `{"version":"2","url":"http://example.org","summary":"无来源"}`, `{"version":"2","url":"https:///notes","summary":"无来源"}`, `{"version":"3","url":"https://example.org","recommendation":"版本不符"}`} {
		p.respond(t, p.query(t, goLookup), base+`,"release":`+release+`}`, "推荐版本 · 1.1")
		p.expect(t, "语言插件建议")
		p.expect(t, "插件原文")
		p.click(t, "更新记录")
		p.expect(t, "未提供官方发布说明")
		for _, forbidden := range []string{"维护者建议", "无来源", "版本不符", "迁移指南", "发布说明 ·"} {
			if strings.Contains(strings.Join(p.Texts(), " "), forbidden) {
				t.Fatal(p.Texts())
			}
		}
	}
	p.respond(t, p.query(t, goLookup), base+`,"release":{"version":"1.1","url":"https://example.org/1.1","summary":"<b>摘要</b>"}}`, "推荐版本 · 1.1")
	p.click(t, "更新记录")
	p.expect(t, "发布说明 · 1.1")
	p.expect(t, "<b>摘要</b>")
	if slices.Contains(p.Texts(), "维护者建议") {
		t.Fatal(p.Texts())
	}
	p.respond(t, p.query(t, goLookup), `{"latest":"","suggested":"","status":"unavailable","strategy":"none"}`, "暂不支持查询")
}

func TestLongRelease(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	p.answer(t, desktopSample, "检查更新")
	p.click(t, "typescript")
	long := strings.Replace(update, "改进类型推断。", strings.Repeat("较长的发布说明。", 120), 1)
	p.respond(t, p.query(t, npmLookup), long, "补丁更新")
	p.click(t, "更新记录")
	p.expect(t, "发布说明 · 5.8.3")
	if hit, ok := p.Hit("检查更新"); !ok || hit.Bounds.Y >= 360 {
		t.Fatal("expected pinned action", hit.Bounds)
	}
	top := p.painted(t, "发布说明 · 5.8.3").Bounds.Y
	tab := p.painted(t, "更新记录").Bounds.Y
	check(t, p.Scroll(gfx.ScrollEvent{X: 720, Y: 250, DeltaY: 5000, Precise: true}))
	check(t, p.Frame())
	check(t, p.Rest())
	p.expect(t, "升级前请运行类型检查。")
	p.snapshot(t, "scrolled")
	if p.painted(t, "更新记录").Bounds.Y != tab || p.painted(t, "升级前请运行类型检查。").Bounds.Y >= 320 {
		t.Fatal("history did not scroll under fixed tabs")
	}
	p.click(t, "安全公告")
	p.expect(t, "未提供安全公告")
	p.click(t, "更新记录")
	check(t, p.Rest())
	if y := p.painted(t, "发布说明 · 5.8.3").Bounds.Y; y != top {
		t.Fatalf("history offset not reset: %v vs %v", y, top)
	}
	p.click(t, "检查更新")
	p.expect(t, "确认查询")
}

func TestLimited(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	p.answer(t, sample, "example.org/lib")
	p.click(t, "刷新")
	const extra = `{"name":"dep","version":"1","kind":"optional","source":"package.json","ecosystem":"npm","provider":"test.lang.ts"},`
	partial := strings.Replace(sample, `"issue":""`, `"issue":"manifestUnavailable"`, 1)
	partial = strings.Replace(partial, `[],"limited":false`, `["package.json"],"limited":true`, 1)
	partial = strings.Replace(partial, `{"name":"typescript"`, strings.Repeat(extra, 253)+`{"name":"typescript"`, 1)
	p.answer(t, partial, "仅显示前 256 项依赖")
	p.expect(t, "清单警告 (1): package.json")
	p.expect(t, "example.org/lib")
}

func TestNarrow(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, desktopSample, "Declared version")
	check(t, p.Resize(340, 180))
	check(t, p.Frame())
	check(t, p.Frame())
	check(t, p.Rest())
	if slices.Contains(p.Texts(), "Declared version") {
		t.Fatal(p.Texts())
	}
	check(t, p.Scroll(gfx.ScrollEvent{X: 100, Y: 120, DeltaY: 500, Precise: true}))
	check(t, p.Frame())
	check(t, p.Rest())
	p.click(t, "typescript")
	check(t, p.Frame())
	check(t, p.Rest())
	p.expect(t, "npm")
	p.expect(t, "dev")
	scrollDown := func() {
		check(t, p.Scroll(gfx.ScrollEvent{X: 100, Y: 120, DeltaY: 500, Precise: true}))
		check(t, p.Frame())
		check(t, p.Rest())
	}
	scrollDown()
	p.click(t, "Check for updates")
	scrollDown()
	p.snapshot(t, "narrow")
	if !strings.Contains(strings.Join(p.Texts(), " "), "Plugin may access network: test.lang.ts") {
		t.Fatal(p.Texts())
	}
	p.expect(t, "Cancel")
	p.click(t, "Confirm query")
	p.answer(t, update, "Patch update")
	p.click(t, "History")
	p.expect(t, "Release notes · 5.8.3")
	p.click(t, "Hide details")
	check(t, p.Rest())
	p.expect(t, "typescript")
}

func TestIsolation(t *testing.T) {
	a := openPanel(t, "en-US", false)
	b := openPanel(t, "zh-CN", true)
	b.answer(t, empty, "未发现依赖")
	a.answer(t, sample, "Declared version")
	check(t, a.native.Close())
	b.click(t, "刷新")
	b.answer(t, sample, "声明版本")
}

func TestLifecycle(t *testing.T) {
	p := openPanel(t, "en-US", false)
	old := wait(t, p.calls)
	p.click(t, "Refresh")
	wait(t, old.cancelled)
	p.answer(t, empty, "No dependencies found")
	p.click(t, "Refresh")
	p.answer(t, `{}`, "Could not load dependencies. Try refreshing.")
	p.click(t, "Refresh")
	p.answer(t, strings.Replace(empty, `"issue":""`, `"issue":"noProject"`, 1), "Open a project to view dependencies.")
	p.click(t, "Refresh")
	last := wait(t, p.calls)
	check(t, p.native.Close())
	wait(t, last.cancelled)
}
