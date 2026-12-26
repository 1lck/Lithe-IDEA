package settingswindow

import (
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fontprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestTerminalFontSettingsRoundTrip(t *testing.T) {
	stored := fontprefs.Default()
	stored[0].Family, stored[0].Size, stored[0].Weight = "Unavailable", 15, 530
	var saved [][]fontprefs.Font
	w := terminalTestWindow(Options{
		MonospaceFamilies:       func() []string { return []string{"Example Mono", "Example Mono", ""} },
		AutomaticTerminalFamily: func() string { return "Bundled Mono" },
		SetFonts:                func(f []fontprefs.Font) { saved = append(saved, f) },
	}, Values{Fonts: stored})
	d := openWindow(t, w)
	s := d.terminalSession()
	d.until("terminal receives font choices", func() bool {
		c, ok := s.lastConfig()
		return ok && c.FontsLoaded
	})
	cfg, _ := s.lastConfig()
	if len(saved) != 0 || !slices.Equal(cfg.FontFamilies, []string{"", "Unavailable", "Example Mono"}) ||
		!strings.Contains(cfg.FontAutoLabel, "Bundled Mono") || !strings.Contains(cfg.FontMissingLabel, "Unavailable") ||
		cfg.Font.Family != "Unavailable" || cfg.Font.Size != 15 || cfg.Font.Weight != 530 || cfg.Font.LineSpacing != 0 {
		t.Fatalf("opening changed fonts or lost a value: %+v, writes=%v", cfg, saved)
	}
	for _, bad := range []string{`{"font":{"size":99,"weight":400}}`, `{"font":{"size":14,"weight":99}}`, `{"font":{"size":14,"weight":400,"lineSpacing":0.5}}`, `{"font":{"family":"bad\nname","size":14,"weight":400}}`} {
		if err := s.emit(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if err := s.emit(`{"font":{"family":"Example Mono","size":16,"weight":600,"lineSpacing":1.4,"ligatures":true}}`); err != nil {
		t.Fatal(err)
	}
	d.until("terminal font readback", func() bool { c, _ := s.lastConfig(); return c.Font.Size == 16 })
	if len(saved) != 1 {
		t.Fatalf("font writes: %v", saved)
	}
	want := fontprefs.Font{Family: "Example Mono", Size: 16, Weight: 600, LineSpacing: 1.4, Ligatures: true}
	requireFonts(t, "terminal only", saved[0], fontprefs.Assign(stored, []fontprefs.Scope{fontprefs.Terminal}, want))
	if err := s.emit(`{"font":{"family":"","size":13,"weight":400,"lineSpacing":0,"ligatures":false}}`); err != nil {
		t.Fatal(err)
	}
	d.until("automatic font readback", func() bool { c, _ := s.lastConfig(); return c.Font.Family == "" })
	if len(saved) != 2 || !fontprefs.For(saved[1], fontprefs.Terminal).Auto {
		t.Fatalf("automatic spacing lost: %v", saved)
	}
	d.click(w.text.Settings.RestoreDefaults)
	d.until("restore defaults", func() bool { return len(saved) == 3 })
	requireFonts(t, "global restore", saved[2], fontprefs.Default())
	if err := s.emit(`{"font":{"size":17,"weight":500}}`); err == nil {
		t.Fatal("retired view wrote back after restore")
	}
}

func TestTerminalFontPagingKeepsStoredFamily(t *testing.T) {
	names := make([]string, terminalFontPageSize+1)
	for i := range names {
		names[i] = string(rune(0x4e00 + i))
	}
	stored := fontprefs.Default()
	stored[0].Family = names[len(names)-1]
	var writes int
	w := terminalTestWindow(Options{
		MonospaceFamilies: func() []string { return names },
		SetFonts:          func([]fontprefs.Font) { writes++ },
	}, Values{Fonts: stored})
	d := openWindow(t, w)
	s := d.terminalSession()
	d.until("font list ready", func() bool { c, _ := s.lastConfig(); return c.FontsLoaded })
	c, _ := s.lastConfig()
	if c.FontPages != 2 || len(c.FontFamilies) != 256 || c.FontFamilies[1] != stored[0].Family || c.FontMissingLabel != "" {
		t.Fatalf("first page: %+v", c.terminalFontSettings)
	}
	if err := s.emit(`{"fontPage":1}`); err != nil {
		t.Fatal(err)
	}
	d.until("second page", func() bool { c, _ = s.lastConfig(); return c.FontPage == 1 })
	if !slices.Equal(c.FontFamilies, []string{"", stored[0].Family}) || writes != 0 {
		t.Fatalf("second page %v, writes=%d", c.FontFamilies, writes)
	}
}

func TestTerminalFontSearch(t *testing.T) {
	for _, word := range []string{"terminal font", "weight", "ligatures", "spacing"} {
		if !strings.Contains(strings.ToLower(pageKeywords(i18n.English, pageTerminal)), word) {
			t.Errorf("terminal page not indexed under %q", word)
		}
	}
}
