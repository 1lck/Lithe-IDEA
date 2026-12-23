//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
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
