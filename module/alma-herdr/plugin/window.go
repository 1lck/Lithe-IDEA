package plugin

import (
	"encoding/json"
	"os"
	"slices"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"

	"alma-herdr/theme"
)

// window is a window of Lithe for as long as it is connected.
type window struct {
	of      *workspace
	shown   *remote.Window
	visible bool
	title   string
}

// config adds to a window of the views what is Lithe's.
func (c *window) config(config app.Config, chat bool) app.Config {
	w := c.of
	c.title = config.Title
	paint, closed := config.Paint, config.OnClosed
	if chat {
		// The tab goes by the conversation in it.
		config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
			paint(canvas, size)
			if title := w.view.ChatTitle(); w.chat == c && title != c.title {
				c.title = title
				_ = c.shown.SetTitle(title) // with the next frame
			}
		}
	}
	config.OnClosed = func() {
		closed()
		// Another window may have taken its place meanwhile.
		if w.history == c {
			w.history = nil
		}
		if w.chat == c {
			w.chat = nil
			w.view.ChatInSight(false)
		}
		w.settle()
	}
	return config
}

// hear takes what Lithe tells the window. A kind this version does not know is
// one of a later Lithe.
func (c *window) hear(data []byte) {
	w := c.of
	var message struct {
		Type    string
		Visible bool
		look
	}
	if err := json.Unmarshal(data, &message); err != nil {
		w.p.failed("message", err)
		return
	}
	switch message.Type {
	case "visibility":
		c.visible = message.Visible
		if w.chat == c {
			w.view.ChatInSight(c.visible)
		}
		w.settle()
	case "theme":
		w.p.dress(message.look, string(data))
		w.view.SetPalette(w.p.look.palette())
	}
}

// look is how Lithe looks, as its message has it.
type look struct {
	Theme struct {
		Name   string
		Dark   bool
		Colors map[string]string
	}
	EditorFont struct {
		Family string
		Size   float32
	}
	InterfaceFont interfaceFont

	message string // it came in, "" before the first
}

// interfaceFont is what Lithe writes its interface in. It draws the text of this
// process too, which has to measure it in the same font.
type interfaceFont struct {
	Family             string // "" for the system's
	Files              []string
	Weight, BoldWeight int // 0 for the font's own
}

// dress takes over the look Lithe told in message. Every window is told the same.
func (p *plugin) dress(l look, message string) {
	if message == p.look.message {
		return
	}
	before, now := p.look.InterfaceFont, l.InterfaceFont
	l.message = message
	p.look = l
	if now.Family == before.Family && now.Weight == before.Weight && now.BoldWeight == before.BoldWeight && slices.Equal(now.Files, before.Files) {
		return
	}
	for _, path := range now.Files {
		if slices.Contains(before.Files, path) {
			continue
		}
		data, err := os.ReadFile(path)
		if err == nil {
			_, _, err = app.RegisterFont(data)
		}
		p.failed("font", err)
	}
	app.SetInterfaceFont(now.Family, now.Weight, now.BoldWeight)
}

// palette is the look for the views; before Lithe told its own, one like the
// system's.
func (l *look) palette() theme.Palette {
	if l.message == "" {
		return theme.FromHost(theme.Host{Dark: app.SystemAppearance() == app.AppearanceDark})
	}
	return theme.FromHost(theme.Host{
		Name: l.Theme.Name, Dark: l.Theme.Dark, Colors: l.Theme.Colors,
		CodeFont: theme.Font{Family: l.EditorFont.Family, Size: l.EditorFont.Size},
	})
}
