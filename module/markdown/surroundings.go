package main

import (
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/themeslot"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// palette holds semantic surface and ink colors synchronized from the host theme.
type palette struct {
	Dark      bool
	Editor    gfx.Color
	Panel     gfx.Color
	Line      gfx.Color
	Hover     gfx.Color
	Active    gfx.Color
	Selection gfx.Color
	Text      gfx.Color
	Subtle    gfx.Color
	Accent    gfx.Color
}

func defaultPalette(dark bool) palette {
	if dark {
		return palette{
			Dark:      true,
			Editor:    gfx.RGB(0x1e, 0x1f, 0x22),
			Panel:     gfx.RGB(0x2b, 0x2d, 0x30),
			Line:      gfx.RGB(0x39, 0x3c, 0x42),
			Hover:     gfx.RGBA(0xff, 0xff, 0xff, 0.06),
			Active:    gfx.RGBA(0xff, 0xff, 0xff, 0.12),
			Selection: gfx.RGBA(0x35, 0x74, 0xd4, 0.35),
			Text:      gfx.RGB(0xdf, 0xe1, 0xe5),
			Subtle:    gfx.RGB(0x96, 0x9b, 0xa4),
			Accent:    gfx.RGB(0x73, 0xa5, 0xef),
		}
	}
	return palette{
		Dark:      false,
		Editor:    gfx.RGB(0xff, 0xff, 0xff),
		Panel:     gfx.RGB(0xf7, 0xf8, 0xfa),
		Line:      gfx.RGB(0xdf, 0xe2, 0xe7),
		Hover:     gfx.RGBA(0x00, 0x00, 0x00, 0.05),
		Active:    gfx.RGBA(0x00, 0x00, 0x00, 0.10),
		Selection: gfx.RGBA(0x35, 0x74, 0xd4, 0.22),
		Text:      gfx.RGB(0x25, 0x28, 0x2d),
		Subtle:    gfx.RGB(0x6d, 0x73, 0x7c),
		Accent:    gfx.RGB(0x35, 0x74, 0xd4),
	}
}

type windowLook struct {
	Colors palette
	Theme  gfx.Theme
}

func (look windowLook) editorLook() editorview.Look {
	c := look.Colors
	return editorview.Look{
		Dark: c.Dark, Background: c.Editor, Foreground: c.Text, Subtle: c.Subtle,
		CurrentLine: c.Hover, Selection: c.Selection, Caret: c.Text, Scrollbar: c.Subtle,
		Button: c.Panel, ButtonHover: c.Hover, ButtonBorder: c.Line,
	}
}

// liveEditorLook keeps the Notion-style document canvas calm by omitting the
// full-width IDE current-line stripe while preserving crisp selection and caret.
func (look windowLook) liveEditorLook() editorview.Look {
	l := look.editorLook()
	l.CurrentLine = gfx.Color{}
	return l
}

func lookFromSurroundings(s *surroundings) windowLook {
	dark := s.dark()
	colors := defaultPalette(dark)
	theme := gfx.LightTheme()
	if dark {
		theme = gfx.DarkTheme()
	}
	if s.theme != nil {
		for id, target := range map[string]*gfx.Color{
			"ui.editor":    &colors.Editor,
			"ui.panel":     &colors.Panel,
			"ui.line":      &colors.Line,
			"ui.hover":     &colors.Hover,
			"ui.active":    &colors.Active,
			"ui.selection": &colors.Selection,
			"ui.text":      &colors.Text,
			"ui.subtle":    &colors.Subtle,
			"ui.accent":    &colors.Accent,
		} {
			*target = s.theme.Color(id, *target)
		}
	}
	theme.Background = colors.Editor
	theme.Foreground = colors.Text
	theme.Card = colors.Panel
	theme.CardForeground = colors.Text
	theme.Popover = colors.Panel
	theme.PopoverForeground = colors.Text
	theme.MutedForeground = colors.Subtle
	theme.Hover = colors.Hover
	theme.Border = colors.Line
	theme.Accent = colors.Selection
	theme.Selection = colors.Selection
	return windowLook{Colors: colors, Theme: theme}
}

// surroundings tracks host theme, editor font, and visibility messages sent over the processView
// connection. It belongs to the Viva window thread.
type surroundings struct {
	theme    *themeslot.Snapshot
	mono     gfx.MonoFace
	fontSize float32
	hidden   bool
}

type sharedTheme struct {
	message  string
	theme    *themeslot.Snapshot
	mono     gfx.MonoFace
	fontSize float32
}

func (s *surroundings) bodyFontSize() float32 {
	if s.fontSize > 0 {
		return min(max(s.fontSize+1, 12), 26)
	}
	return liveFontSize
}

func (s *surroundings) codeFontSize() float32 {
	if s.fontSize > 0 {
		return min(max(s.fontSize, 11), 24)
	}
	return flowCodeSize
}

func (s *surroundings) dark() bool {
	if s.theme != nil {
		return s.theme.Slot.Dark
	}
	return app.SystemAppearance() == app.AppearanceDark
}

func parseHostFindMessage(data []byte) (string, bool, bool) {
	var msg struct {
		Type    string
		Replace bool
	}
	if err := json.Unmarshal(data, &msg); err != nil || msg.Type != "find" {
		return "", false, false
	}
	return msg.Type, msg.Replace, true
}

func (m *module) hearMessage(data []byte, s *surroundings) {
	var msg struct {
		Type       string
		Visible    bool
		Theme      coreapi.ThemeSlot
		EditorFont struct {
			Family string
			Size   float32
		}
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		return
	}
	switch msg.Type {
	case "visibility":
		s.hidden = !msg.Visible
	case "theme":
		if m.theme.message != string(data) {
			compiled, err := themeslot.Compile(msg.Theme)
			if err != nil {
				return
			}
			m.theme.message = string(data)
			m.theme.theme = compiled
			m.theme.mono = gfx.MonoSystem
			if msg.EditorFont.Family != "" {
				m.theme.mono = gfx.MonoFamily(msg.EditorFont.Family)
			}
			m.theme.fontSize = msg.EditorFont.Size
		}
		s.theme, s.mono, s.fontSize = m.theme.theme, m.theme.mono, m.theme.fontSize
	}
}
