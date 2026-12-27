package main

import (
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/themeslot"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// themedLook is the look of theme, for a window outside the workbench that was told Lithe's.
func themedLook(theme *themeslot.Snapshot) agentchat.Look {
	look := agentchat.OwnLook(theme.Slot.Dark)
	p, t := &look.Colors, &look.Theme
	for id, color := range map[string]*gfx.Color{
		"ui.panel": &p.Panel, "ui.editor": &p.Editor, "ui.line": &p.Line, "ui.hover": &p.Hover, "ui.active": &p.Active,
		"ui.selection": &p.Selection, "ui.text": &p.Text, "ui.subtle": &p.Subtle, "ui.accent": &p.Accent,
		"ui.success": &p.Success, "ui.warning": &p.Warning,
		"ui.popover": &t.Popover, "ui.border": &t.Border, "ui.input": &t.Input, "ui.primary": &t.Primary,
		"ui.primaryForeground": &t.PrimaryForeground, "ui.ring": &t.Ring, "ui.danger": &t.Danger,
	} {
		*color = theme.Color(id, *color)
	}
	t.Background, t.Foreground = p.Editor, p.Text
	t.Card, t.CardForeground, t.PopoverForeground = p.Panel, p.Text, p.Text
	t.MutedForeground, t.Hover, t.Success = p.Subtle, p.Hover, p.Success
	t.Selection, t.Accent = p.Selection, p.Selection
	look.Syntax = theme.Syntax
	return look
}

// surroundings is what Lithe told a window of the module beside its input: the messages of
// "Process views" in the plugin contract. It belongs to the windows' thread.
type surroundings struct {
	// theme is what Lithe draws with, nil until it told, and mono the font of its code editor.
	theme *themeslot.Snapshot
	mono  gfx.MonoFace
	// hidden says that the window is out of sight, such as behind another editor tab.
	hidden bool
}

// theme is a theme Lithe told, as the message had it: every window is told the same one.
type theme struct {
	message string
	surroundings
}

// dark reports whether Lithe draws on a dark ground.
func (s *surroundings) dark() bool {
	if s.theme != nil {
		return s.theme.Slot.Dark
	}
	return app.SystemAppearance() == app.AppearanceDark
}

// hear takes over a message of Lithe's, one of a kind this version does not know included.
func (m *module) hear(data []byte, s *surroundings) {
	var message struct {
		Type       string
		Visible    bool
		Theme      coreapi.ThemeSlot
		EditorFont struct{ Family string }
	}
	if err := json.Unmarshal(data, &message); err != nil {
		m.failed("window_message", err)
		return
	}
	switch message.Type {
	case "visibility":
		s.hidden = !message.Visible
	case "theme":
		if m.theme.message != string(data) {
			compiled, err := themeslot.Compile(message.Theme)
			if err != nil {
				m.failed("window_theme", err)
				return
			}
			m.theme.message, m.theme.theme, m.theme.mono = string(data), compiled, gfx.MonoSystem
			if message.EditorFont.Family != "" {
				m.theme.mono = gfx.MonoFamily(message.EditorFont.Family)
			}
		}
		s.theme, s.mono = m.theme.theme, m.theme.mono
	}
}
