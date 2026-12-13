package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/textview"
)

type gitMergePreview struct {
	block       *gitMergeBlock
	left, right textview.View
}

type gitMergeLines struct {
	text         rope.Rope
	first, count int
}

func (s gitMergeLines) First() int        { return 0 }
func (s gitMergeLines) Count() int        { return s.count }
func (s gitMergeLines) Line(n int) string { return strings.TrimSuffix(s.text.Line(s.first+n), "\r") }

func (a *App) gitMergeView(p *project, d *document, s *gitConflictSelection) {
	b := d.currentGitMerge()
	if s.preview.block != b {
		s.preview = gitMergePreview{block: b}
	}
	lang := a.language()
	// Keep the editor at the same widget path during rescans and fallback.
	ui.Row().Fill().Gap(1).Background(a.colors.Line).Children(func() {
		if b != nil {
			a.gitMergeSide(p, d, s, b, true)
		}
		ui.Part("result")
		ui.Column().FillHeight().Grow(2).MinWidth(0).Background(a.colors.Editor).Children(func() {
			if b != nil {
				ui.Row().FillWidth().Height(36).Shrink(0).PadX(8).Gap(6).Items(ui.Center).Background(a.colors.Panel).Children(func() {
					ui.Text(i18n.Shared(lang, "desktop.gitMerge.result")).Ellipsis().MinWidth(0)
					ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).Tooltip(i18n.Shared(lang, "desktop.gitMerge.help"))
				})
			}
			a.documentView(d.group, d)
		})
		if b != nil {
			a.gitMergeSide(p, d, s, b, false)
		}
	})
}

func (a *App) gitMergeSide(p *project, d *document, s *gitConflictSelection, b *gitMergeBlock, ours bool) {
	lang := a.language()
	label, accept := i18n.Shared(lang, "desktop.gitMerge.theirs"), i18n.Shared(lang, "desktop.gitMerge.acceptTheirs")
	view, side := &s.preview.right, b.theirs
	if ours {
		label, accept = i18n.Shared(lang, "desktop.gitMerge.ours"), i18n.Shared(lang, "desktop.gitMerge.acceptOurs")
		view, side = &s.preview.left, b.ours
	}
	ui.Key(label)
	ui.Column().Grow(1).MinWidth(0).FillHeight().Background(a.colors.Editor).Children(func() {
		ui.Row().FillWidth().Height(36).Shrink(0).PadX(6).Gap(4).Items(ui.Center).Background(a.colors.Panel).Children(func() {
			ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Grow(1).MinWidth(0).Ellipsis()
			if ui.Button(accept).Small().Outline().Shrink(0).Disabled(s.applying || d.saving || d.conflicted || d.view.ReadOnly() || d.view.IsComposing()).Clicked() {
				ui.After(func() { a.acceptGitMerge(p, d, s, b, ours) })
			}
		})
		if side.Start == side.End {
			a.gitEmpty(i18n.Shared(lang, "desktop.gitMerge.empty"))
			return
		}
		text := d.view.TextSnapshot()
		first := text.LineOf(side.Start)
		font := a.outputFont()
		style := font.textStyle()
		style.Color = a.theme.Foreground
		view.Declare(textview.Spec{
			Label: label, Source: gitMergeLines{text, first, text.LineOf(side.End) - first},
			Font: style, LineHeight: font.lineHeight(ui.Canvas()), PadX: 8,
			Selection: a.terminalLook().Selection, Scroll: true, Wrap: true,
		}).Grow(1).FillWidth()
	})
}
