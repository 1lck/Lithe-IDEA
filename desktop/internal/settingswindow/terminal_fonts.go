package settingswindow

import (
	"slices"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// Terminal settings expose one look, never the host's list of scopes. The UI uses
// numeric 400 for regular and keeps zero spacing distinct from an explicit 1.0.
type terminalSettingsFont struct {
	Family      string  `json:"family"`
	Size        int     `json:"size"`
	Weight      int     `json:"weight"`
	LineSpacing float32 `json:"lineSpacing"`
	Ligatures   bool    `json:"ligatures"`
}

func terminalFontValue(fonts []fontprefs.Font) terminalSettingsFont {
	// Session values are normalized at entry and on every write. Avoid allocating
	// a new font list in the settings view's per-frame comparison.
	for _, f := range fonts {
		if slices.Contains(f.Scopes, fontprefs.Terminal) {
			return terminalSettingsFont{f.Family, int(f.Size), f.Weight.Number(), f.LineSpacing, f.Ligatures}
		}
	}
	return terminalSettingsFont{Size: int(fontprefs.DefaultSize), Weight: fontprefs.DefaultWeight}
}

func (f terminalSettingsFont) valid() bool {
	return strings.TrimSpace(f.Family) == f.Family && strings.IndexFunc(f.Family, unicode.IsControl) < 0 &&
		f.Size >= int(fontprefs.MinSize) && f.Size <= int(fontprefs.MaxSize) &&
		f.Weight >= fontprefs.MinWeight && f.Weight <= fontprefs.MaxWeight &&
		f.LineSpacing == fontprefs.ClampLineSpacing(f.LineSpacing)
}

func (w *window) setTerminalFont(f terminalSettingsFont) {
	fonts := w.sess.values.Fonts
	if f == terminalFontValue(fonts) {
		return
	}
	w.setFonts(fontprefs.Assign(fonts, []fontprefs.Scope{fontprefs.Terminal}, fontprefs.Font{
		Family: f.Family, Size: float32(f.Size), Weight: fontprefs.Weight(f.Weight),
		LineSpacing: f.LineSpacing, Ligatures: f.Ligatures,
	}), false)
}

// Viva choices accept at most 256 options. Leave room for automatic and a
// previously chosen family, including one not present on this machine.
const terminalFontPageSize = 254

type terminalFontSettings struct {
	Font                 terminalSettingsFont `json:"font"`
	FontsLoaded          bool                 `json:"fontsLoaded"`
	FontFamilies         []string             `json:"fontFamilies"`
	FontPage             int                  `json:"fontPage"`
	FontPages            int                  `json:"fontPages"`
	FontAutoLabel        string               `json:"fontAutoLabel"`
	FontMissingLabel     string               `json:"fontMissingLabel"`
	FontSpacingAutoLabel string               `json:"fontSpacingAutoLabel"`
}

func (w *window) terminalFontSettings() terminalFontSettings {
	words := w.fontWords()
	f := terminalFontValue(w.sess.values.Fonts)
	names := w.fonts.families
	pages := max(1, (len(names)+terminalFontPageSize-1)/terminalFontPageSize)
	page := 0
	if h := w.terminalSettings; h != nil {
		page = min(max(0, h.fontPage), pages-1)
	}
	start := page * terminalFontPageSize
	visible := names[start:min(start+terminalFontPageSize, len(names))]
	choices := []string{""}
	if f.Family != "" && !slices.Contains(visible, f.Family) {
		choices = append(choices, f.Family)
	}
	choices = append(choices, visible...)
	missing := ""
	if w.fonts.missing(f.Family) {
		missing = words.notInstalled(f.Family)
	}
	automatic := words.family(w.fonts.automaticTerminal)
	if w.fonts.pending() {
		automatic = i18n.Shared(words.language, "desktop.settings.fontsLoading")
	}
	return terminalFontSettings{
		Font: f, FontsLoaded: !w.fonts.pending(), FontFamilies: choices, FontPage: page, FontPages: pages,
		FontAutoLabel:    i18n.SharedFormat(words.language, "desktop.settings.terminal.fontAuto", map[string]string{"value": automatic}),
		FontMissingLabel: missing, FontSpacingAutoLabel: words.autoSpacing([]fontprefs.Scope{fontprefs.Terminal}),
	}
}
