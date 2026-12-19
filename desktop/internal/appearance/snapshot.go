package appearance

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeterm"
	"github.com/vivaui/viva/gfx"
)

// Snapshot owns all render resources for one slot. A paint retains this
// pointer and the theme it references, never a mutable source document.
type Snapshot struct {
	Slot   core.ThemeSlot
	colors map[string]gfx.Color
	Syntax *syntax.Theme
	ANSI   [16][3]uint8
}

// Color preserves native sub-byte precision for historical defaults (e.g.
// 0.035 opacity), and supports the first frame before disk discovery.
func (s *Snapshot) Color(id string, bootstrap gfx.Color) gfx.Color {
	if s != nil {
		if v, ok := s.colors[id]; ok {
			// The native bootstrap uses fractional opacity before quantization.
			if s.Slot.Origins[id] == "default" && (bootstrap.Alpha != 1 || id == "terminal.cursor" || id == "terminal.selection" || id == "editor.cursor" || id == "editor.selection") {
				return bootstrap
			}
			return v
		}
	}
	return bootstrap
}

func (s *Snapshot) Changed(id string) bool {
	if s == nil {
		return false
	}
	source := s.Slot.Origins[id]
	return source != "" && source != "default"
}

// DisplayColor is the actual value for a settings color swatch.
func (s *Snapshot) DisplayColor(id string) gfx.Color { return s.colors[id] }

// NativeANSI supplies observations to Core. The terminal profile reader
// already caches its result, so neither a paint nor reload opens the profile.
var NativeANSI = sync.OnceValue(func() []*string {
	profile := nativeterm.ANSI()
	if profile == nil {
		return nil
	}
	result := make([]*string, 16)
	for i, rgb := range profile.ANSI {
		if profile.Set[i] {
			value := fmt.Sprintf("#%02X%02X%02X", rgb[0], rgb[1], rgb[2])
			result[i] = &value
		}
	}
	return result
})

func tokenStyles(input map[string]core.ThemeStyle) map[string]syntax.CustomTokenStyle {
	tokens := make(map[string]syntax.CustomTokenStyle, len(input))
	for name, style := range input {
		tokens[name] = syntax.CustomTokenStyle{Foreground: style.Foreground, FontStyle: style.FontStyle, SetsFontStyle: style.SetsFontStyle}
	}
	return tokens
}

// Compile runs on the theme worker. Conversion to native canvas colors and
// both token tries is paid once per publication, shared by all documents.
func Compile(slot core.ThemeSlot) (*Snapshot, error) {
	s := &Snapshot{Slot: slot, colors: make(map[string]gfx.Color)}
	palette := make(syntax.Palette)
	changed, editor := map[string]string{}, map[string]string{}
	for id, text := range slot.Colors {
		if strings.HasPrefix(id, "syntax.") {
			name := id[len("syntax."):]
			palette[name] = syntax.PaletteColor{Light: text, Dark: text}
			if slot.Origins[id] != "default" {
				changed[name] = text
			}
			if slot.Origins[id] == "editor" {
				editor[name] = text
			}
		}
		if len(text) != 7 && len(text) != 9 {
			return nil, fmt.Errorf("unexpected Core color length for %s", id)
		}
		rgba, err := strconv.ParseUint(text[1:], 16, 32)
		if err != nil {
			return nil, err
		}
		if len(text) == 7 {
			rgba = rgba<<8 | 255
		}
		s.colors[id] = gfx.RGBA(uint8(rgba>>24), uint8(rgba>>16), uint8(rgba>>8), float32(rgba&255)/255)
	}
	for i := range s.ANSI {
		key := fmt.Sprintf("terminal.ansi%d", i)
		c, ok := syntax.ParseColor(slot.Colors[key])
		if !ok {
			return nil, fmt.Errorf("missing Core color %s", key)
		}
		s.ANSI[i] = [3]uint8{uint8(c >> 16), uint8(c >> 8), uint8(c)}
	}
	opts := syntax.ThemeOptions{ChangedRoles: changed, EditorRoles: editor, Dark: slot.Dark, Scheme: syntax.SchemeLithe, Foreground: slot.Colors["editor.foreground"]}
	if len(slot.Tokens) > 0 {
		opts.Custom = &syntax.CustomTheme{Dark: slot.Dark, Tokens: tokenStyles(slot.Tokens)}
	}
	if len(slot.Semantic) > 0 {
		opts.Semantic = tokenStyles(slot.Semantic)
	}
	s.Syntax = syntax.BuildTheme(opts, palette)
	return s, nil
}
