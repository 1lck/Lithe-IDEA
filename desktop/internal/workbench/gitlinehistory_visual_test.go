//go:build vivahead && lithevisual

package workbench

import (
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
