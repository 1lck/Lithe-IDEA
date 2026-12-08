package workbench

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

// pullRequestText retains native text layout and selection with its response. The
// line slices are prepared off the window thread; textview paints only visible
// glyphs, even when a single PR description or patch is very large.
type pullRequestText struct {
	lines textview.Strings
	view  textview.View
}

func newPullRequestText(body string) pullRequestText {
	return pullRequestText{lines: strings.Split(body, "\n")}
}

func (a *App) drawPullRequestText(c ui.C, text *pullRequestText, label string, wrap bool) {
	text.view.Declare(c, textview.Spec{
		Label: label, Source: text.lines,
		Font:       gfx.TextStyle{Size: a.theme.Metrics.FontSizeS, Mono: true, Color: a.theme.Foreground},
		LineHeight: a.theme.Metrics.FontSizeS * 1.5,
		Selection:  a.terminalLook().Selection,
		Wrap:       wrap, Ellipsis: !wrap, Revision: 1,
	}).FillWidth()
}
