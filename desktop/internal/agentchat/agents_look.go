package agentchat

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// agentTones are the colors the Agent conversation draws with beyond the workbench palette: the
// two raised surfaces of its cards and pills, the faint rules and fills that lie over them, the
// muted text of times and counts, the accent's text and tint, and the color of a destructive
// action. Text, Subtle, Accent and Success stay the palette's, so the conversation reads as part
// of the workbench.
type agentTones struct {
	// surface1 fills a card: a prompt sent, a command run, a code block, the plan, a permission
	// request. surface2 is a block raised inside one, a pill, a code block's head or a count.
	surface1, surface2 gfx.Color
	// hover and active fill a quiet button under the pointer and pressed. They are translucent,
	// so they read the same on the panel and on a card.
	hover, active gfx.Color
	// line rules a card; lineStrong outlines the prompt card, a permission request and a menu.
	line, lineStrong gfx.Color
	// muted is the quietest text: a time, a counter, a turn's dot.
	muted gfx.Color
	// accentText is text and icons in the accent color; accentSoft the tint behind them, and
	// accentHover that tint under the pointer.
	accentText, accentSoft, accentHover gfx.Color
	// danger is a destructive action, such as ending a session or denying a request; dangerSoft
	// the tint behind it under the pointer.
	danger, dangerSoft gfx.Color
}

// agentTones resolves the conversation's colors for the look shown.
func (a *Chat) agentTones() agentTones {
	if a.colors.Dark {
		return agentTones{
			surface1: gfx.RGB24(0x1E2026), surface2: gfx.RGB24(0x262932),
			hover: gfx.RGBA(255, 255, 255, 0.055), active: gfx.RGBA(255, 255, 255, 0.10),
			line: gfx.RGBA(255, 255, 255, 0.075), lineStrong: gfx.RGBA(255, 255, 255, 0.13),
			muted:      gfx.RGB24(0x5F6472),
			accentText: gfx.RGB24(0x6BA0FF), accentSoft: gfx.RGBA(76, 135, 247, 0.16), accentHover: gfx.RGBA(76, 135, 247, 0.26),
			danger: gfx.RGB24(0xEB6A6A), dangerSoft: gfx.RGBA(235, 106, 106, 0.14),
		}
	}
	return agentTones{
		surface1: gfx.RGB24(0xF7F8FB), surface2: gfx.RGB24(0xEFF1F6),
		hover: gfx.RGBA(15, 23, 42, 0.045), active: gfx.RGBA(15, 23, 42, 0.08),
		line: gfx.RGBA(15, 23, 42, 0.075), lineStrong: gfx.RGBA(15, 23, 42, 0.13),
		muted:      gfx.RGB24(0x9AA0AE),
		accentText: gfx.RGB24(0x2563EB), accentSoft: gfx.RGBA(53, 116, 240, 0.10), accentHover: gfx.RGBA(53, 116, 240, 0.20),
		danger: gfx.RGB24(0xD93025), dangerSoft: gfx.RGBA(217, 48, 37, 0.09),
	}
}

// agentFileBadge is the short tag and the colors of the badge before a file's name, by its
// extension: "Go" on cyan for Go, "MD" on orange for Markdown, the extension itself on the
// raised surface otherwise. An extension of more than four letters, or none, shows no badge.
func (a *Chat) agentFileBadge(name string) (tag string, fill, ink gfx.Color, ok bool) {
	ext := ""
	for i := len(name) - 1; i >= 0 && name[i] != '/' && name[i] != '\\'; i-- {
		if name[i] == '.' {
			ext = name[i+1:]
			break
		}
	}
	dark := a.colors.Dark
	switch ext {
	case "go":
		return "Go", gfx.RGBA(0, 173, 216, 0.16), pick(dark, 0x38C6EC, 0x008DB0), true
	case "md", "markdown":
		return "MD", gfx.RGBA(234, 138, 43, 0.16), pick(dark, 0xF0A35A, 0xC26812), true
	case "":
		return "", gfx.Color{}, gfx.Color{}, false
	}
	if len(ext) > 4 {
		return "", gfx.Color{}, gfx.Color{}, false
	}
	tones := a.agentTones()
	return ext, tones.surface2, a.colors.Subtle, true
}

// agentFileBadgeBox draws the shared .file-badge (prototype CSS 473–477).
func (a *Chat) agentFileBadgeBox(name string) {
	tag, fill, ink, ok := a.agentFileBadge(name)
	if !ok {
		return
	}
	ui.Row().Size(15, 15).Radius(3).Background(fill).Items(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Text(tag).FontSize(9.5).Weight(gfx.WeightBold).Mono().Color(ink).Shrink(0)
	})
}

// pick is the color of the dark or the light look, each written as 0xRRGGBB.
func pick(dark bool, darkRGB, lightRGB uint32) gfx.Color {
	if dark {
		return gfx.RGB24(darkRGB)
	}
	return gfx.RGB24(lightRGB)
}
