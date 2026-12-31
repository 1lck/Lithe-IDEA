package workbench

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	markdownStatsDebounceNormal = 300 * time.Millisecond
	markdownStatsDebounceLarge  = 800 * time.Millisecond
	markdownStatsLargeDocBytes  = 2 << 20
	markdownStatsTimeout        = 10 * time.Second
	markdownStatsPopoverWidth   = 280
)

type markdownStatsChunkKernel interface {
	MarkdownStatsChunks(context.Context, core.EditorTextSource) (core.MarkdownStats, error)
}

type markdownStatsInlineKernel interface {
	MarkdownStats(context.Context, string) (core.MarkdownStats, error)
}

type markdownStatsState struct {
	doc          *document
	revision     int
	ready        bool
	stats        core.MarkdownStats
	generation   uint64
	failed       bool
	scheduled    bool
	open         bool
	methodOpen   bool
	timer        *time.Timer
	cancel       context.CancelFunc
	debounceFunc func(bytes int) time.Duration
}

func (a *App) stopMarkdownStats() {
	s := &a.markdownStats
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.scheduled = false
	s.generation++
}

func (a *App) clearMarkdownStatsFor(d *document) {
	if d == nil {
		return
	}
	s := &a.markdownStats
	if s.doc == d {
		a.stopMarkdownStats()
		s.doc = nil
		s.revision = 0
		s.failed = false
		s.ready = false
		s.stats = core.MarkdownStats{}
		s.open = false
		s.methodOpen = false
	}
}

func (a *App) syncMarkdownStats(d *document) {
	if d == nil || d.view == nil || !isMarkdownDocument(d) {
		return
	}
	s := &a.markdownStats
	rev := d.view.Revision()
	// Repainting must not retry a failed request. A new revision or
	// selecting another document starts a fresh generation.
	if s.doc == d && s.revision == rev && (s.scheduled || s.ready || s.failed) {
		return
	}
	immediate := s.doc != d
	a.stopMarkdownStats()
	generation := s.generation
	s.doc, s.revision = d, rev
	s.failed = false
	if immediate {
		s.ready = false
		s.stats = core.MarkdownStats{}
		s.open, s.methodOpen = false, false
	}

	snap := d.view.TextSnapshot()
	delay := markdownStatsDebounceNormal
	if snap.Len() > markdownStatsLargeDocBytes {
		delay = markdownStatsDebounceLarge
	}
	if immediate {
		delay = 0
	} else if s.debounceFunc != nil {
		delay = s.debounceFunc(snap.Len())
	}

	s.scheduled = true
	launch := func() {
		kernel := a.kernel
		s.cancel = a.background(a.project, markdownStatsTimeout, func(ctx context.Context) func(*App) {
			var (
				res core.MarkdownStats
				err error
			)
			switch k := kernel.(type) {
			case markdownStatsChunkKernel:
				res, err = k.MarkdownStatsChunks(ctx, editorFindSource{snap})
			case markdownStatsInlineKernel:
				res, err = k.MarkdownStats(ctx, snap.String())
			default:
				err = &core.Error{Command: "markdown.stats", Code: core.CodeNotSupported, Details: "missing_markdown_stats_kernel"}
			}
			return func(a *App) {
				st := &a.markdownStats
				if st.generation != generation || !st.scheduled {
					return
				}
				st.scheduled = false
				st.cancel = nil
				if d.view == nil || d.view.Revision() != rev {
					return
				}
				if err != nil {
					// log-exempt: 用户取消：文档切换、关闭或新编辑取代了正在进行的字数统计。
					var ce *core.Error
					st.failed = true
					if errors.Is(err, context.Canceled) || (errors.As(err, &ce) && ce.Code == core.CodeCancelled) {
						return
					}
					a.backgroundFailed("markdown_stats", err)
					return
				}
				st.stats = res
				st.ready = true
			}
		})
	}

	if delay <= 0 {
		launch()
		return
	}
	s.timer = time.AfterFunc(delay, func() {
		a.post(func(a *App) {
			st := &a.markdownStats
			if st.generation != generation || !st.scheduled {
				return
			}
			st.timer = nil
			launch()
		})
	})
}

func (a *App) markdownStatusBarItem() {
	d := a.selectedEditorDocument()
	if d == nil || d.view == nil || !isMarkdownDocument(d) {
		a.clearMarkdownStatsFor(a.markdownStats.doc)
		return
	}
	a.syncMarkdownStats(d)
	s := &a.markdownStats
	if s.failed {
		return
	}
	lang := a.language()
	var label, tooltip string
	if !s.ready {
		label = i18n.Shared(lang, "desktop.markdown.statsCounting")
		tooltip = i18n.Shared(lang, "desktop.markdown.statsMethod")
	} else {
		label = i18n.SharedFormat(lang, "desktop.markdown.statsCompact", map[string]string{
			"cjk": strconv.Itoa(s.stats.CJKChars),
			"en":  strconv.Itoa(s.stats.EnglishWords),
		})
		tooltip = i18n.SharedFormat(lang, "desktop.markdown.statsSummary", map[string]string{
			"cjk":   strconv.Itoa(s.stats.CJKChars),
			"en":    strconv.Itoa(s.stats.EnglishWords),
			"chars": strconv.Itoa(s.stats.Chars),
			"paras": strconv.Itoa(s.stats.Paragraphs),
		})
	}

	title := i18n.Shared(lang, "desktop.markdown.statsTitle")
	ui.Part("markdown-stats")
	btn := ui.ButtonBase(title).Height(chromeStatusItem).Shrink(0).Items(ui.Center).Gap(4).PadX(chromeStatusPad).
		Radius(a.theme.Metrics.RadiusItem()).
		Hover(ui.Look{}.Background(a.colors.Hover)).
		Pressed(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(2, a.colors.Accent)).
		Tooltip(tooltip)
	if s.open && s.ready {
		btn.Background(a.colors.Hover)
	}
	btn.Children(func() {
		ui.Icon(icons.FileText).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(a.colors.Subtle)
		a.chromeStatusLabel(label)
	})
	if btn.Clicked() && s.ready {
		s.open = !s.open
		if !s.open {
			s.methodOpen = false
		}
		a.invalidator.Invalidate()
	}
	if s.open && s.ready {
		a.markdownStatsPopover(btn, lang, s.stats)
	}
}

func (a *App) markdownStatsPopover(anchor ui.Box, lang i18n.Language, stats core.MarkdownStats) {
	s := &a.markdownStats
	spec := ui.PopoverSpec{
		Side:                components.PopoverTop,
		Align:               ui.End,
		Offset:              chromeMenuOffset,
		Width:               markdownStatsPopoverWidth,
		ConsumeOutsidePress: true,
	}
	ui.Key("markdownStatsDetails")
	ui.Popover(anchor, &s.open, spec, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Row().FillWidth().Height(22).Items(ui.Center).Gap(6).Children(func() {
				ui.Text(i18n.Shared(lang, "desktop.markdown.statsTitle")).
					FontSize(a.theme.Metrics.FontSizeM).Weight(gfx.WeightSemibold).Color(a.colors.Text).Grow(1).Shrink(1).Ellipsis()
				if stats.ReadMinutes > 0 {
					readLabel := i18n.SharedFormat(lang, "desktop.markdown.statsReadMinutes", map[string]string{"minutes": strconv.Itoa(stats.ReadMinutes)})
					readTitle := i18n.Shared(lang, "desktop.markdown.statsReadTime")
					ui.Part("markdown-stats-readtime")
					ui.Row().Height(20).Shrink(0).Items(ui.Center).Gap(4).PadX(6).Radius(4).
						Background(a.colors.Hover).
						Hit(ui.ID(), readTitle).Tooltip(readTitle).Children(func() {
						ui.Icon(icons.Clock).Size(11, 11).Shrink(0).Color(a.colors.Subtle)
						ui.Text(readLabel).FontSize(11).Color(a.colors.Subtle).Shrink(0)
					})
				}
				infoColor := a.colors.Subtle
				if s.methodOpen {
					infoColor = a.colors.Accent
				}
				ui.Part("markdown-stats-info")
				infoBtn := ui.ButtonBase(i18n.Shared(lang, "desktop.markdown.statsMethodTitle")).
					Size(20, 20).Shrink(0).Center().Radius(a.theme.Metrics.RadiusItem()).
					Hover(ui.Look{}.Background(a.colors.Hover)).
					Pressed(ui.Look{}.Background(a.colors.Active)).
					Focus(ui.Look{}.Ring(2, a.colors.Accent)).
					Tooltip(i18n.Shared(lang, "desktop.markdown.statsMethod"))
				infoBtn.Children(func() {
					ui.Icon(icons.Info).Size(13, 13).Color(infoColor)
				})
				if infoBtn.Clicked() {
					s.methodOpen = !s.methodOpen
					a.invalidator.Invalidate()
				}
			})
			heroCard := func(label, value string) {
				ui.Column().Grow(1).MinWidth(0).PadX(10).PadY(7).Gap(2).Radius(6).
					Background(a.colors.Hover).Border(1, a.colors.Line).Children(func() {
					ui.Text(value).FontSize(17).Weight(gfx.WeightSemibold).Color(a.colors.Text).Ellipsis()
					ui.Text(label).FontSize(11).Color(a.colors.Subtle).Ellipsis()
				})
			}
			ui.Row().FillWidth().Gap(6).Children(func() {
				heroCard(i18n.Shared(lang, "desktop.markdown.statsCjk"), strconv.Itoa(stats.CJKChars))
				heroCard(i18n.Shared(lang, "desktop.markdown.statsEnglish"), strconv.Itoa(stats.EnglishWords))
			})
			ui.Column().FillWidth().Gap(5).Children(func() {
				metricRow := func(label, value string) {
					ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
						ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Grow(1).Shrink(1).Ellipsis()
						ui.Text(value).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(a.colors.Text).Shrink(0)
					})
				}
				metricRow(i18n.Shared(lang, "desktop.markdown.statsChars"), strconv.Itoa(stats.Chars))
				metricRow(i18n.Shared(lang, "desktop.markdown.statsCharsWithSpaces"), strconv.Itoa(stats.CharsWithSpaces))
				metricRow(i18n.Shared(lang, "desktop.markdown.statsParagraphs"), strconv.Itoa(stats.Paragraphs))
				metricRow(i18n.Shared(lang, "desktop.markdown.statsLines"), strconv.Itoa(stats.Lines))
				metricRow(i18n.Shared(lang, "desktop.markdown.statsCodeLines"), strconv.Itoa(stats.CodeLines))
			})
			if s.methodOpen {
				ui.Row().FillWidth().PadX(8).PadY(6).Radius(5).Background(a.colors.Hover).Children(func() {
					ui.Wrap(i18n.Shared(lang, "desktop.markdown.statsMethod")).
						FontSize(11).LineHeight(15).Color(a.colors.Subtle).FillWidth()
				})
			}
		})
	})
}
