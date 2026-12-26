package nativeplugin

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

const richUpdate = `{"latest":"2.0.0","suggested":"","status":"major","strategy":"review","advice":"Review imports",
"candidates":[{"version":"2.0.0","kind":"latest","url":"https://example.org/tags"},{"version":"1.2.4","kind":"sameMinor","url":"https://example.org/tags"}],
"compatibility":{"version":"2.0.0","minimumRuntime":"Go 1.24.0","url":"https://example.org/runtime"},
"release":{"version":"2.0.0","summary":"New interface","url":"https://example.org/notes"},
"changes":[{"version":"2.0.0","kind":"breaking","summary":"New interface","url":"https://example.org/notes"},{"version":"2.0.0","kind":"fix","summary":"Fixed parsing","url":"https://example.org/notes"}],
"advisories":[{"version":"2.0.0","title":"Published notice","url":"https://example.org/advisories/1"}]}`

func TestNarrowMetadata(t *testing.T) {
	p := openPanel(t, "en-US", false)
	p.answer(t, desktopSample, "Check for updates")
	check(t, p.Resize(340, 300))
	check(t, p.Frame())
	check(t, p.Rest())
	p.click(t, "example.org/lib")
	check(t, p.Rest())
	p.click(t, "Check for updates")
	p.click(t, "Confirm query")
	p.answer(t, richUpdate, "Same minor candidate · 1.2.4")
	p.absent(t, "New interface", "Published notice", "Latest · 2.0.0", "Recommended")
	p.expect(t, "Minimum runtime: Go 1.24.0")
	p.snapshot(t, "metadata-narrow")
	check(t, p.Scroll(gfx.ScrollEvent{X: 100, Y: 180, DeltaY: 3000, Precise: true}))
	check(t, p.Frame())
	check(t, p.Rest())
	p.expect(t, "Language plugin advice")
	p.click(t, "Show sources")
	p.expect(t, "Source  https://example.org/runtime")
	p.click(t, "History")
	p.expect(t, "Fixed parsing")
	p.click(t, "Security")
	p.expect(t, "Official advisories · links only, not a scan")
	p.snapshot(t, "metadata-narrow-bottom")
	p.click(t, "Check for updates")
	check(t, p.Rest())
	p.click(t, "Confirm query")
	p.answer(t, `{"latest":"2","suggested":"","status":"current","strategy":"none"}`, "Up to date")
	text := strings.Join(p.Texts(), " ")
	p.click(t, "History")
	p.expect(t, "No official release notes provided")
	text += strings.Join(p.Texts(), " ")
	p.click(t, "Security")
	p.expect(t, "No advisories provided")
	text += strings.Join(p.Texts(), " ")
	for _, stale := range []string{"Same minor candidate", "Published notice", "Official advisories", "https://example.org/advisories", "Maintainer recommendation", "Review imports", "Go 1.24.0"} {
		if strings.Contains(text, stale) {
			t.Fatal(text)
		}
	}
}

func TestMetadataScroll(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	p.answer(t, desktopSample, "检查更新")
	p.respond(t, p.query(t, goLookup), richUpdate, "同小版本候选 · 1.2.4")
	for _, label := range []string{"2.0.0", "最低运行时： Go 1.24.0", "语言插件建议", "Review imports"} {
		p.expect(t, label)
	}
	p.absent(t, "最新 · 2.0.0", "兼容性 · 2.0.0", "推荐版本", "Published notice", "New interface", "https://")
	p.snapshot(t, "metadata-top")
	check(t, p.Scroll(gfx.ScrollEvent{X: 720, Y: 250, DeltaY: 3000, Precise: true}))
	check(t, p.Frame())
	check(t, p.Rest())
	p.click(t, "查看来源")
	p.expect(t, "来源  https://example.org/tags")
	p.expect(t, "来源  https://example.org/runtime")
	p.click(t, "更新记录")
	for _, label := range []string{"分类变更 · 维护者原文", "破坏性变更 · 2.0.0", "修复 · 2.0.0", "Fixed parsing"} {
		p.expect(t, label)
	}
	text := strings.Join(p.Texts(), "\n")
	if strings.Contains(text, "维护者建议") || strings.Count(text, "New interface") != 1 || strings.Count(text, "https://example.org/notes") != 1 {
		t.Fatal(text)
	}
	p.click(t, "安全公告")
	for _, label := range []string{"官方公告 · 仅展示链接，未扫描", "2.0.0 · Published notice", "来源  https://example.org/advisories/1"} {
		p.expect(t, label)
	}
	p.snapshot(t, "metadata-bottom")
	p.click(t, "检查更新")
	p.expect(t, "确认查询")
	p.click(t, "概览")
	p.expect(t, "确认查询")
	p.expect(t, "test.lang.go")
	p.click(t, "取消")
	p.expect(t, "Review imports")
}

func (p *panel) absent(t *testing.T, values ...string) {
	t.Helper()
	for _, value := range values {
		if p.HasText(value) {
			t.Fatalf("unexpected %q in %q", value, p.Texts())
		}
	}
}

func (p *panel) painted(t *testing.T, label string) gfx.Text {
	t.Helper()
	for _, text := range p.Snapshot().Texts {
		if text.Value == label {
			return text
		}
	}
	t.Fatalf("%q not painted in %q", label, p.Texts())
	return gfx.Text{}
}

func TestTabSelectionAndIsolation(t *testing.T) {
	p := openPanel(t, "zh-CN", false)
	p.answer(t, desktopSample, "尚未查询")
	selected := p.painted(t, "概览").Style.Color
	verify := func(active string) {
		t.Helper()
		check(t, p.Rest())
		for _, name := range []string{"概览", "更新记录", "安全公告"} {
			if _, ok := p.Hit(name); !ok || (p.painted(t, name).Style.Color == selected) != (active == name) {
				t.Fatalf("wrong selection or unreachable tab %s, want %s", name, active)
			}
		}
	}
	verify("概览")
	p.click(t, "安全公告")
	verify("安全公告")
	p.expect(t, "尚未查询")
	p.absent(t, "未提供安全公告")
	p.click(t, "更新记录")
	verify("更新记录")
	p.expect(t, "尚未查询")
	r := p.query(t, goLookup)
	p.click(t, "安全公告")
	p.expect(t, "正在查询…")
	data := strings.Replace(richUpdate, `"kind":"fix"`, `"kind":"security"`, 1)
	p.respond(t, r, data, "安全变更 · 2.0.0")
	verify("安全公告")
	p.expect(t, "Fixed parsing")
	p.expect(t, "2.0.0 · Published notice")
	p.absent(t, "New interface", "Review imports")
	p.click(t, "typescript")
	verify("概览")
	p.expect(t, "尚未查询")
	p.absent(t, "Published notice", "Fixed parsing")
	p.click(t, "安全公告")
	p.expect(t, "尚未查询")
	p.click(t, "example.org/lib")
	verify("概览")
	p.expect(t, "Review imports")
	p.click(t, "安全公告")
	p.expect(t, "Fixed parsing")
	if len(p.calls) != 0 {
		t.Fatal("tab navigation invoked backend")
	}
}

func TestAdviceAndMissingSecurity(t *testing.T) {
	const zh = "先检查引入该模块的直接依赖。"
	const en = "Review the direct dependency that pulls in this module."
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			p := openPanel(t, locale, false)
			button, confirm, security, missing, want, other := "检查更新", "确认查询", "安全公告", "未提供安全公告", zh, en
			if locale == "en-US" {
				button, confirm, security, missing, want, other = "Check for updates", "Confirm query", "Security", "No advisories provided", en, zh
			}
			p.answer(t, desktopSample, button)
			for _, extra := range []string{"", " Extra provider text."} {
				p.click(t, button)
				p.click(t, confirm)
				advice := zh + en + extra
				expected := want
				if extra != "" {
					expected = advice
				}
				p.answer(t, `{"latest":"2.0.0","suggested":"","status":"major","strategy":"review","advice":"`+advice+`","changes":[{"version":"2.0.0","kind":"fix","summary":"Fixed parsing","url":"https://example.org/notes"}]}`, button)
				if !strings.Contains(strings.Join(p.Texts(), " "), expected) {
					t.Fatalf("missing advice %q in %q", expected, p.Texts())
				}
				if extra == "" {
					p.absent(t, other)
				}
				p.click(t, security)
				p.expect(t, missing)
				p.absent(t, "Fixed parsing", "New interface")
			}
		})
	}
}

func TestNarrowVersionAndTitleDeduplication(t *testing.T) {
	p := openPanel(t, "zh-CN", true)
	p.answer(t, desktopSample, "检查更新")
	check(t, p.Resize(340, 320))
	check(t, p.Frame())
	check(t, p.Rest())
	p.click(t, "example.org/lib")
	check(t, p.Rest())
	data := strings.Replace(update, "示例发布说明", "5.8.3", 1)
	p.respond(t, p.query(t, goLookup), data, "最新版本")
	p.absent(t, "推荐版本", "同小版本候选", "改进类型推断。")
	if strings.Count(strings.Join(p.Texts(), " "), "5.8.3") != 1 {
		t.Fatal(p.Texts())
	}
	p.click(t, "更新记录")
	p.expect(t, "发布说明 · 5.8.3")
	p.expect(t, "改进类型推断。")
	for _, text := range p.Texts() {
		if text == "5.8.3" {
			t.Fatal("duplicate release title", p.Texts())
		}
	}
	p.click(t, "安全公告")
	p.expect(t, "未提供安全公告")
	p.expect(t, "未进行安全扫描，仍可能存在风险。")
	p.click(t, "概览")
	p.expect(t, "最新版本")
}
