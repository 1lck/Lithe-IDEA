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
	markdownStatsPopoverWidth   = 296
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
	schedDoc     *document
	schedRev     int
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
	s.schedDoc = nil
}

func (a *App) clearMarkdownStatsFor(d *document) {
	if d == nil {
		return
	}
	s := &a.markdownStats
	if s.doc == d || s.schedDoc == d {
		a.stopMarkdownStats()
		s.doc = nil
		s.revision = 0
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
	if s.ready && s.doc == d && s.revision == rev {
		return
	}
	if s.scheduled && s.schedDoc == d && s.schedRev == rev {
		return
	}
	immediate := s.doc != d || !s.ready
	if s.doc != d {
		s.ready = false
		s.open = false
		s.methodOpen = false
	}
	a.stopMarkdownStats()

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
	s.schedDoc = d
	s.schedRev = rev

	launch := func() {
		ctx, cancel := context.WithTimeout(context.Background(), markdownStatsTimeout)
		s.cancel = cancel
		kernel := a.kernel
		go func() {
			defer cancel()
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
			a.post(func(a *App) {
				st := &a.markdownStats
				if !st.scheduled || st.schedDoc != d || st.schedRev != rev {
					return
				}
				st.scheduled = false
				st.cancel = nil
				if err != nil {
					// log-exempt: 用户取消：文档切换、关闭或新编辑取代了正在进行的字数统计。
					var ce *core.Error
					if errors.Is(err, context.Canceled) || (errors.As(err, &ce) && ce.Code == core.CodeCancelled) {
						return
					}
					a.backgroundFailed("markdown_stats", err)
					return
				}
				if d.view == nil || d.view.Revision() != rev {
					return
				}
				st.doc = d
				st.revision = rev
				st.stats = res
				st.ready = true
				a.invalidator.Invalidate()
			})
		}()
	}

	if delay <= 0 {
		launch()
		return
	}
	s.timer = time.AfterFunc(delay, func() {
		a.post(func(a *App) {
			st := &a.markdownStats
			if !st.scheduled || st.schedDoc != d || st.schedRev != rev {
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
		if a.markdownStats.doc != nil || a.markdownStats.scheduled {
			a.stopMarkdownStats()
			a.markdownStats.doc = nil
			a.markdownStats.ready = false
			a.markdownStats.open = false
			a.markdownStats.methodOpen = false
		}
		return
	}
	a.syncMarkdownStats(d)

	lang := a.language()
	s := &a.markdownStats
	var label string
	if !s.ready {
		label = i18n.Shared(lang, "desktop.markdown.statsCounting")
	} else if pageW := ui.PageBounds().Width; pageW > 0 && pageW < 820 {
		label = i18n.SharedFormat(lang, "desktop.markdown.statsCompact", map[string]string{
			"cjk": strconv.Itoa(s.stats.CJKChars),
			"en":  strconv.Itoa(s.stats.EnglishWords),
		})
	} else {
		label = i18n.SharedFormat(lang, "desktop.markdown.statsSummary", map[string]string{
			"cjk":   strconv.Itoa(s.stats.CJKChars),
			"en":    strconv.Itoa(s.stats.EnglishWords),
			"chars": strconv.Itoa(s.stats.Chars),
			"paras": strconv.Itoa(s.stats.Paragraphs),
		})
	}

	title := i18n.Shared(lang, "desktop.markdown.statsTitle")
	ui.Part("markdown-stats")
	btn := ui.ButtonBase(title).Height(chromeStatusItem).Shrink(0).Items(ui.Center).PadX(chromeStatusPad).
		Radius(a.theme.Metrics.RadiusItem()).
		Hover(ui.Look{}.Background(a.colors.Hover)).
		Pressed(ui.Look{}.Background(a.colors.Active)).
		Focus(ui.Look{}.Ring(2, a.colors.Accent)).
		Tooltip(i18n.Shared(lang, "desktop.markdown.statsMethod"))
	btn.Children(func() {
		a.chromeStatusLabel(label)
	})
	if btn.Clicked() {
		s.open = !s.open
		if !s.open {
			s.methodOpen = false
		}
		a.invalidator.Invalidate()
	}
	if s.open {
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
		ui.Column().FillWidth().Pad(10).Gap(6).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.Text(i18n.Shared(lang, "desktop.markdown.statsTitle")).
					FontSize(a.theme.Metrics.FontSizeM).Weight(gfx.WeightMedium).Color(a.colors.Text).Grow(1).Shrink(1)
				ui.Part("markdown-stats-info")
				infoBtn := ui.ButtonBase(i18n.Shared(lang, "desktop.markdown.statsMethodTitle")).
					Size(20, 20).Center().Radius(a.theme.Metrics.RadiusItem()).
					Hover(ui.Look{}.Background(a.colors.Hover)).
					Pressed(ui.Look{}.Background(a.colors.Active)).
					Focus(ui.Look{}.Ring(2, a.colors.Accent)).
					Tooltip(i18n.Shared(lang, "desktop.markdown.statsMethod"))
				infoBtn.Children(func() {
					ui.Icon(icons.Info).Size(13, 13).Color(a.colors.Subtle)
				})
				if infoBtn.Clicked() {
					s.methodOpen = !s.methodOpen
					a.invalidator.Invalidate()
				}
			})
			ui.Divider()
			metricRow := func(label, value string) {
				ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Grow(1).Shrink(1)
					ui.Text(value).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(a.colors.Text).Shrink(0)
				})
			}
			metricRow(i18n.Shared(lang, "desktop.markdown.statsCjk"), strconv.Itoa(stats.CJKChars))
			metricRow(i18n.Shared(lang, "desktop.markdown.statsEnglish"), strconv.Itoa(stats.EnglishWords))
			metricRow(i18n.Shared(lang, "desktop.markdown.statsChars"), strconv.Itoa(stats.Chars))
			metricRow(i18n.Shared(lang, "desktop.markdown.statsCharsWithSpaces"), strconv.Itoa(stats.CharsWithSpaces))
			metricRow(i18n.Shared(lang, "desktop.markdown.statsParagraphs"), strconv.Itoa(stats.Paragraphs))
			metricRow(i18n.Shared(lang, "desktop.markdown.statsLines"), strconv.Itoa(stats.Lines))
			metricRow(i18n.Shared(lang, "desktop.markdown.statsCodeLines"), strconv.Itoa(stats.CodeLines))
			if stats.ReadMinutes > 0 {
				metricRow(
					i18n.Shared(lang, "desktop.markdown.statsReadTime"),
					i18n.SharedFormat(lang, "desktop.markdown.statsReadMinutes", map[string]string{"minutes": strconv.Itoa(stats.ReadMinutes)}),
				)
			}
			if s.methodOpen {
				ui.Divider()
				ui.Wrap(i18n.Shared(lang, "desktop.markdown.statsMethod")).
					FontSize(a.theme.Metrics.FontSizeS).LineHeight(16).Color(a.colors.Subtle).FillWidth()
			}
		})
	})
}
