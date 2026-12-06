package workbench

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the floating commit preview card shown when hovering a block in the
// editor's Git Blame annotation gutter. It takes no focus and does not intercept clicks on
// the annotation gutter, so the user can hover to inspect and immediately click to jump.

const (
	blameCardWidth  = float32(368)
	blameCardMargin = float32(10)
	blameCardGap    = float32(8)
)

// blameAuthorInitial returns the first uppercase rune of name for the small avatar badge.
func blameAuthorInitial(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "?"
	}
	r, _ := utf8.DecodeRuneInString(name)
	return strings.ToUpper(string(r))
}

// gitBlameHoverOverlay draws the floating commit preview card when the pointer rests over
// an annotation block of the active editor.
func (a *App) gitBlameHoverOverlay(c ui.C, p *project) {
	if p == nil {
		return
	}
	var d *document
	for _, doc := range p.docs.list {
		if doc.annotate.active && doc.annotate.hoverOpen && doc.annotate.hoverBlock >= 0 && doc.annotate.hoverBlock < len(doc.annotate.blocks) {
			d = doc
			break
		}
	}
	if d == nil {
		return
	}
	if p.selectedDocument(d.group) != d || d.gutterMenu != nil {
		a.clearBlameHover(d)
		return
	}
	s := &d.annotate
	blk := s.blocks[s.hoverBlock]
	bounds := c.Bounds()
	width := min(blameCardWidth, max(bounds.Width-2*blameCardMargin, 220))

	// Place the card to the right of the annotation gutter column, aligned near the hovered row.
	x := s.hoverAnchor.Right() + blameCardGap
	if x+width > bounds.Right()-blameCardMargin {
		x = max(bounds.X+blameCardMargin, bounds.Right()-blameCardMargin-width)
	}
	// Estimate card height conservatively so it flips upward near the bottom of the window.
	estHeight := float32(128)
	if !blk.uncommitted {
		if detail, ok := p.blame.details[blk.hash]; ok && strings.TrimSpace(detail.Body) != "" {
			estHeight = 184
		}
	} else {
		estHeight = 96
	}
	y := s.hoverAnchor.Y - 4
	if y+estHeight > bounds.Bottom()-blameCardMargin {
		y = max(bounds.Y+blameCardMargin, bounds.Bottom()-blameCardMargin-estHeight)
	}
	if y < bounds.Y+blameCardMargin {
		y = bounds.Y + blameCardMargin
	}

	lang := a.language()
	sizeS := a.theme.Metrics.FontSizeS
	sizeM := a.theme.Metrics.FontSizeM

	ui.Stack(c.Part("blame-hover-card")).Fill().Children(func() {
		card := ui.Column(c).Absolute().Left(x).Top(y).Width(width).
			Background(a.theme.Popover).Border(1, a.theme.Border).
			Radius(a.theme.Metrics.RadiusPopup()).Shadow(gfx.ShadowMD).
			PadX(12).PadY(10).Gap(8)
		card.Children(func() {
			if blk.uncommitted {
				a.drawUncommittedBlameCard(c, lang, sizeS, sizeM)
				return
			}
			a.drawCommittedBlameCard(c, p, blk, lang, sizeS, sizeM)
		})
	})
}

func (a *App) drawUncommittedBlameCard(c ui.C, lang i18n.Language, sizeS, sizeM float32) {
	green := a.colors.Success
	if green.Alpha == 0 {
		green = gfx.RGB24(0x2EA043)
	}
	ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Row(c).Background(green.WithAlpha(0.14)).Radius(4).PadX(6).PadY(2).Shrink(0).Children(func() {
			ui.Text(c, i18n.Shared(lang, "git.blame.uncommitted")).FontSize(sizeS).Weight(600).Color(green)
		})
		ui.Text(c, i18n.Shared(lang, "desktop.git.blame.uncommitted")).FontSize(sizeM).Weight(600).Color(a.colors.Text).Ellipsis().Grow(1)
	})
	ui.Paragraph(c, i18n.Shared(lang, "desktop.git.blame.uncommittedHint"), 2).FontSize(sizeS).Color(a.colors.Subtle)
}

func (a *App) drawCommittedBlameCard(c ui.C, p *project, blk blameAnnotateBlock, lang i18n.Language, sizeS, sizeM float32) {
	detail, hasDetail := a.blameCommitDetail(p, blk.hash)
	// Header row: short commit hash pill + relative & formatted timestamp.
	ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Row(c).Background(a.colors.Accent.WithAlpha(0.13)).Radius(4).PadX(6).PadY(2).Items(ui.Center).Gap(4).Shrink(0).Children(func() {
			ui.Icon(c, icons.GitCommitHorizontal).Size(12, 12).Color(a.colors.Accent)
			ui.Text(c, shortHash(blk.hash)).Mono().FontSize(sizeS).Weight(600).Color(a.colors.Accent)
		})
		ui.Spacer(c)
		if blk.authorTime > 0 {
			rel := relativeGitTime(lang, time.Now(), time.Unix(blk.authorTime, 0))
			exact := formatBlameDateTime(blk.authorTime)
			ui.Text(c, rel+" · "+exact).FontSize(sizeS).Color(a.colors.Subtle).Shrink(0)
		}
	})

	// Commit subject and optional body.
	if hasDetail {
		subject := strings.TrimSpace(detail.Commit.Subject)
		if subject != "" {
			ui.Paragraph(c, subject, 2).FontSize(sizeM).Weight(600).Color(a.colors.Text)
		}
		if body := strings.TrimSpace(detail.Body); body != "" {
			ui.Paragraph(c, body, 4).FontSize(sizeS).Color(a.colors.Subtle)
		}
	} else {
		ui.Text(c, i18n.Shared(lang, "desktop.git.blame.loadingCommit")).FontSize(sizeS).Color(a.colors.Subtle)
	}

	ui.Divider(c)

	// Footer row: author avatar + name + click-to-view hint.
	ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
		authorName := blk.authorName
		if hasDetail && strings.TrimSpace(detail.Commit.AuthorName) != "" {
			authorName = strings.TrimSpace(detail.Commit.AuthorName)
		}
		ui.Row(c).Size(18, 18).Radius(9).Center().Background(a.colors.Accent.WithAlpha(0.16)).Shrink(0).Children(func() {
			ui.Text(c, blameAuthorInitial(authorName)).FontSize(10).Weight(600).Color(a.colors.Accent)
		})
		ui.Text(c, authorName).FontSize(sizeS).Weight(500).Color(a.colors.Text).Ellipsis().Shrink(1)
		ui.Spacer(c)
		ui.Text(c, i18n.Shared(lang, "desktop.git.blame.clickToView")).FontSize(max(sizeS-1, 10)).Color(a.colors.Subtle).Shrink(0)
	})
}
