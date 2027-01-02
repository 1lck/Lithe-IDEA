package agentchat

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Attach has the conversations take part in the input and the paints of a window whose
// configuration is config and whose page declares them. look answers how the next paint looks,
// and done runs after each event and paint: the user action one started ends with it.
func (a *Chat) Attach(config app.Config, look func() Look, done func()) app.Config {
	key, shortcut, text, paint := config.OnKey, config.OnShortcut, config.TextInput, config.Paint
	pointer, scroll, drop := config.OnPointer, config.OnScroll, config.OnFileDrop
	config.OnKey = func(event gfx.KeyEvent) gfx.EventResult {
		defer done()
		if result := a.ComposerKey(event); result.Handled {
			return result
		}
		split, adopt, tracked := a.InspectorSplitter(event.Target)
		if !tracked {
			return key(event)
		}
		before := split.Pos
		result := key(event)
		if split.Pos != before {
			a.host.ChosenSize(InspectorSize, adopt(), false)
		}
		return result
	}
	config.OnShortcut = func(event gfx.KeyEvent) gfx.EventResult {
		defer done()
		if result := a.ComposerKey(event); result.Handled {
			return result
		}
		return shortcut(event)
	}
	config.TextInput = func(context app.TextInputContext) *app.TextInput {
		return a.ComposerInput(context.ID, text(context))
	}
	config.OnPointer = func(event gfx.PointerEvent) gfx.EventResult {
		defer done()
		return pointer(event)
	}
	config.OnScroll = func(event gfx.ScrollEvent) gfx.EventResult {
		defer done()
		if result := a.sidebarTabStripWheel(event); result.Handled {
			return result
		}
		return scroll(event)
	}
	if drop != nil {
		config.OnFileDrop = func(event gfx.FileDropEvent) gfx.EventResult {
			defer done()
			return drop(event)
		}
	}
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		defer done()
		a.SetLook(look())
		paint(canvas, size)
		a.EndFrame()
	}
	return config
}
