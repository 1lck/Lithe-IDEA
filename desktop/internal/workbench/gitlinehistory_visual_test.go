//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// TestVisualLineHistoryPopover captures the line history in the text: an uncommitted edit
// with its commits closed and one opened, a selection of several lines, and a line that could not
// be matched.
func TestVisualLineHistoryPopover(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, language := range []string{"zh-Hans", "en"} {
			t.Run(theme+"-"+language, func(t *testing.T) {
				h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, theme, language, "line-history")
				content := strings.Replace(lineHistorySource, "= 30;", "= 31;", 1)
				content = strings.Replace(content, "client.open(timeout);", "while (pending) {}", 1)
				p, d := lineHistoryProject(t, h, content)
				traceLine(h, p, d, 5)
				shot("edited")
				newest := p.lineHistory.history.Commits[0]
				h.clickNamed(i18n.SharedFormat(h.app.language(), "desktop.lineHistory.expand", map[string]string{"commit": shortHash(newest.Hash)}))
				h.await("the lines around the change", func() bool {
					detail := p.lineHistory.details[newest.Hash]
					return detail != nil && detail.loaded
				})
				h.redraw()
				shot("expanded")
				traceLine(h, p, d, 6)
				shot("unmatched")
				d.view.SelectAll()
				h.app.startLineHistory(p, d, surfaceContextMenu)
				h.await("the line history", func() bool { return !p.lineHistory.busy })
				h.redraw()
				shot("selection")
			})
		}
	}
}

// TestVisualLineHistoryBlock captures a line of a block whose lines were rewritten by the same
// commits: every row shows the traced line, and text that was only added shows without an arrow.
func TestVisualLineHistoryBlock(t *testing.T) {
	h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, "light", "zh-Hans", "line-history-block")
	dir := newTestRepository(t)
	file := filepath.Join(dir, "Limits.java")
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	block := func(value string) string {
		return "open(alpha, " + value + ");\nopen(bravo, " + value + ");\nopen(charlie, " + value + ");\n"
	}
	for _, value := range []string{"1", "2"} {
		write(block(value))
		gitRun(t, dir, "add", "Limits.java")
		gitRun(t, dir, "commit", "-m", "Set limits to "+value)
	}
	write(strings.Replace(block("2"), "open(bravo, 2)", "open(bravo, 2, retry)", 1))
	p := h.openCommit(dir)
	h.app.openFile(p, file)
	h.settleChain()
	d := p.docs.byPath(file)
	h.app.focusDocument(d.id)
	h.redraw()
	traceLine(h, p, d, 2)
	shot("traced")
}

// TestVisualLineHistoryLongLine captures lines and subjects longer than the editor is wide, in a
// whole editor and beside a Markdown preview: the popover takes the width of the text or more, and
// a line starts shortly before what changed in it.
func TestVisualLineHistoryLongLine(t *testing.T) {
	for _, name := range []string{"notes.txt", "README.md"} {
		t.Run(name, func(t *testing.T) {
			h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, "light", "zh-Hans", "line-history-long-"+name)
			dir := newTestRepository(t)
			file := filepath.Join(dir, name)
			const start = "- **跨平台原生体验**：桌面端基于 `nsh` 构建原生界面（支持托盘、Dock/快捷键唤起与 Web 预览），移动端使用原生控件，"
			for _, step := range [][2]string{
				{"- **跨平台原生体验**：桌面端构建原生界面。", "Build the desktop client"},
				{start + "两端共用同一份规则配置。", "docs: update READMEs for the current architecture and features"},
				{start + "两端共用同一份规则配置与计划编译。", "docs: mention plan compilation"},
				{start + "三端共用同一份规则配置与计划编译流程。", "docs: count the web client"},
			} {
				if err := os.WriteFile(file, []byte("# Client\n\n"+step[0]+"\n\nText.\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				gitRun(t, dir, "add", name)
				gitRun(t, dir, "commit", "-m", step[1])
			}
			p := h.openCommit(dir)
			h.app.openFile(p, file)
			h.settleChain()
			d := p.docs.byPath(file)
			h.app.focusDocument(d.id)
			h.redraw()
			traceLine(h, p, d, 3)
			shot("traced")
			resize := &h.app.lineHistoryResize
			border := gfx.Point{X: resize.left + resize.width, Y: d.view.LineTop(3) + 20}
			h.drag(border, gfx.Point{X: border.X - 160, Y: border.Y})
			h.settle()
			shot("dragged")
			commit := p.lineHistory.history.Commits[1]
			h.clickNamed(i18n.SharedFormat(h.app.language(), "desktop.lineHistory.expand", map[string]string{"commit": shortHash(commit.Hash)}))
			h.await("the lines around the change", func() bool {
				detail := p.lineHistory.details[commit.Hash]
				return detail != nil && detail.loaded
			})
			h.redraw()
			shot("expanded")
		})
	}
}
