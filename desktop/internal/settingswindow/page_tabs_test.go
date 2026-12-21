package settingswindow

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// tabLabel is the words of a page tab in English, the language these tests open the window in.
func tabLabel(key string) string { return i18n.Shared(i18n.English, key) }

// generalTabsTestWindow opens the General page in English with the two cards the page offers
// only when the owner hands it their sources: the CLI card and the local history card.
func generalTabsTestWindow(t *testing.T) (*window, *windowDriver) {
	t.Helper()
	// The card reads the shell configuration and writes nothing, as in its visual scene.
	manager := cli.New()
	manager.Directory = filepath.Join(t.TempDir(), "bin")
	source := &fakeLocalHistory{usage: core.HistoryUsage{UsedBytes: 7 << 19, LimitBytes: 100 << 20}, open: true}
	w := newWindow(NewController(Options{
		Text:               func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:           func() i18n.Language { return i18n.English },
		SystemLanguage:     i18n.English,
		CLI:                manager,
		LocalHistory:       source,
		SetLocalHistory:    func(LocalHistorySettings) {},
		SettingsNavigation: core.NewClient().SettingsNavigation,
	}), Values{Language: "en"})
	w.sess.page = pageGeneral
	return w, openWindow(t, w, func(c *app.Config) { c.Height = 1400 })
}

// TestGeneralPageGroupsItsCardsUnderTabs: the General page opens on its first tab, and each
// tab shows its own cards alone.
func TestGeneralPageGroupsItsCardsUnderTabs(t *testing.T) {
	w, d := generalTabsTestWindow(t)
	settings := w.text.Settings
	markdown := i18n.Shared(i18n.English, "settings.editor.markdownNativePreview")
	limit := i18n.Shared(i18n.English, "native.localHistoryLimitPerProject")

	// The first tab holds the language list and the appearance card.
	if w.generalTab != generalTabAppearance {
		t.Fatalf("the General page opened on tab %q, want its first tab", w.generalTab)
	}
	if !d.has(settings.Language) || d.has(settings.AppearanceMode) || d.has(i18n.Shared(i18n.English, "desktop.theme.highContrast")) {
		t.Fatal("the first tab does not show the language card without the old appearance controls")
	}
	for _, hidden := range []string{settings.ResetLayout, markdown, limit} {
		if d.has(hidden) {
			t.Fatalf("the first tab shows the control %q of another tab", hidden)
		}
	}

	d.selectTab(tabLabel("desktop.settings.tabs.workbench"))
	if !d.has(settings.ResetLayout) || !d.has(i18n.Shared(i18n.English, "settings.mac.autoSave")) {
		t.Fatal("the Workbench tab does not show the workbench and auto save cards")
	}
	for _, hidden := range []string{settings.Language, markdown, limit} {
		if d.has(hidden) {
			t.Fatalf("the Workbench tab shows the control %q of another tab", hidden)
		}
	}

	d.selectTab(tabLabel("desktop.settings.tabs.markdown"))
	if !d.has(markdown) {
		t.Fatal("the Markdown tab does not show the Markdown rendering card")
	}
	for _, hidden := range []string{settings.Language, settings.ResetLayout, limit} {
		if d.has(hidden) {
			t.Fatalf("the Markdown tab shows the control %q of another tab", hidden)
		}
	}

	d.selectTab(tabLabel("desktop.settings.tabs.localHistory"))
	if !d.has(limit) {
		t.Fatal("the Local History tab does not show the local history card")
	}
	for _, hidden := range []string{settings.Language, settings.ResetLayout, markdown} {
		if d.has(hidden) {
			t.Fatalf("the Local History tab shows the control %q of another tab", hidden)
		}
	}

	d.selectTab(tabLabel("desktop.settings.tabs.cliAndFiles"))
	if !d.text(i18n.Shared(i18n.English, "desktop.cli.title")) {
		t.Fatal("the CLI and file associations tab does not show the CLI card")
	}
	for _, hidden := range []string{settings.Language, settings.ResetLayout, markdown, limit} {
		if d.has(hidden) {
			t.Fatalf("the CLI and file associations tab shows the control %q of another tab", hidden)
		}
	}
}

// TestEditorPageGroupsItsCardsUnderTabs: the Editor page opens on its first tab, and each tab
// shows its own cards alone.
func TestEditorPageGroupsItsCardsUnderTabs(t *testing.T) {
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
	}), Values{Language: "en"})
	w.sess.page = pageEditor
	d := openWindow(t, w)
	settings := w.text.Settings
	lineNumbers := i18n.Shared(i18n.English, "desktop.editorPrefs.lineNumbers")
	rainbow := i18n.Shared(i18n.English, "desktop.editorPrefs.rainbowBrackets")
	semantic := settings.SemanticHighlight
	vim := i18n.Shared(i18n.English, "desktop.editor.vimMode")
	folding := i18n.Shared(i18n.English, "desktop.editorPrefs.folding.imports")
	layout := settings.TabsShowIn
	limit := i18n.Shared(i18n.English, "desktop.settings.editor.tabLimitCount")

	if w.editorTab != editorTabDisplay {
		t.Fatalf("the Editor page opened on tab %q, want its first tab", w.editorTab)
	}
	if !d.has(lineNumbers) || !d.has(rainbow) {
		t.Fatal("the first tab does not show the editor presentation and rainbow cards")
	}
	for _, hidden := range []string{semantic, vim, folding, layout, limit} {
		if d.has(hidden) {
			t.Fatalf("the first tab shows the control %q of another tab", hidden)
		}
	}

	d.selectTab(tabLabel("desktop.settings.tabs.code"))
	if !d.has(semantic) || !d.has(vim) || !d.has(folding) {
		t.Fatal("the Code tab does not show the semantic, folding and Vim cards")
	}
	for _, hidden := range []string{lineNumbers, rainbow, layout, limit} {
		if d.has(hidden) {
			t.Fatalf("the Code tab shows the control %q of another tab", hidden)
		}
	}

	d.selectTab(tabLabel("desktop.settings.tabs.tabs"))
	if !d.has(layout) || !d.has(limit) {
		t.Fatal("the Tabs tab does not show the editor tabs layout and tab limit cards")
	}
	for _, hidden := range []string{lineNumbers, rainbow, semantic, vim, folding} {
		if d.has(hidden) {
			t.Fatalf("the Tabs tab shows the control %q of another tab", hidden)
		}
	}
}

// TestGeneralAndEditorPagesKeepTheirOwnTab: the two pages remember the tab each was left on,
// and coming back to a page shows it again.
func TestGeneralAndEditorPagesKeepTheirOwnTab(t *testing.T) {
	w, d := generalTabsTestWindow(t)
	settings := w.text.Settings
	markdown := i18n.Shared(i18n.English, "settings.editor.markdownNativePreview")
	limit := i18n.Shared(i18n.English, "native.localHistoryLimitPerProject")
	tabsLayout := settings.TabsShowIn
	lineNumbers := i18n.Shared(i18n.English, "desktop.editorPrefs.lineNumbers")

	d.selectTab(tabLabel("desktop.settings.tabs.markdown"))
	if !d.has(markdown) {
		t.Fatal("the Markdown tab did not open")
	}

	// The sidebar rows are projected in the background, so wait for the row before clicking it.
	openRow := func(title string) {
		t.Helper()
		d.until("the sidebar row "+title, func() bool { return d.has(title) })
		d.click(title)
		d.pump()
	}
	openRow(settings.Editor)
	d.selectTab(tabLabel("desktop.settings.tabs.tabs"))
	if !d.has(tabsLayout) {
		t.Fatal("the Tabs tab of the Editor page did not open")
	}

	openRow(settings.General)
	if w.generalTab != generalTabMarkdown || !d.has(markdown) || d.has(limit) {
		t.Fatalf("the General page came back on tab %q, want the Markdown tab", w.generalTab)
	}

	openRow(settings.Editor)
	if w.editorTab != editorTabTabs || !d.has(tabsLayout) || d.has(lineNumbers) {
		t.Fatalf("the Editor page came back on tab %q, want the Tabs tab", w.editorTab)
	}
}

// TestAppearanceCardOnTheGeneralPageAppliesThemeAndBackgroundStrength: the appearance card
// moved from the Theme page to the General page's first tab, where choosing the mode and how
// much of the background image shows still reaches the settings owner.
func TestAppearanceCardOnTheGeneralPageAppliesBackgroundStrength(t *testing.T) {
	var themes, strengths []string
	state := WorkbenchBackground{
		Set: true, Name: "sunset.png", Width: 4, Height: 2, Status: "sunset.png, 4×2",
		Image: gfx.Bitmap{Pix: slices.Repeat([]byte{0x30, 0x60, 0x90, 0xFF}, 4*2), Width: 4, Height: 2, Stride: 16, ID: 1 << 62},
	}
	w := newWindow(NewController(Options{
		Text:                           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:                       func() i18n.Language { return i18n.English },
		SystemLanguage:                 i18n.English,
		SetTheme:                       func(value string) { themes = append(themes, value) },
		WorkbenchBackground:            func(i18n.Language) WorkbenchBackground { return state },
		SetWorkbenchBackgroundStrength: func(value string) { strengths = append(strengths, value) },
	}), Values{Language: "en"})
	d := openWindow(t, w)

	if len(themes) != 0 {
		t.Fatalf("opening the Appearance card handed over themes %q", themes)
	}
	d.click("Strong")
	if !slices.Equal(strengths, []string{"strong"}) {
		t.Fatalf("the background strength handed over %q, want strong once", strengths)
	}
}

// TestSearchOpensTheTabOfTheCardsItFinds: choosing a page row a search found opens the tab
// whose cards the search's words name, so the cards found are on screen when the search
// ends; a search for the page itself keeps the tab the page was left on.
func TestSearchOpensTheTabOfTheCardsItFinds(t *testing.T) {
	w, d := generalTabsTestWindow(t)
	d.pump()
	settings := w.text.Settings
	cli := i18n.Shared(i18n.English, "desktop.cli.title")
	refresh := i18n.Shared(i18n.English, "desktop.cli.refresh")
	treeNames := i18n.Shared(i18n.English, "desktop.settings.treeNameLimit")
	choose := func() {
		t.Helper()
		for _, r := range w.rows {
			if r.dynamic == "" && r.page == pageGeneral {
				d.clickHit(d.sidebarHit(w.rowLabel(r)))
				return
			}
		}
		t.Fatal("the search lists no row for the General page")
	}
	search := func(words string) {
		t.Helper()
		w.searchField.SetText(words)
		d.until("the General page found by "+words, func() bool {
			for _, r := range w.rows {
				if r.dynamic == "" && r.page == pageGeneral {
					// A search row carries the path to its page; the tree's rows do not.
					return w.query == foldQuery(words) && r.path != ""
				}
			}
			return false
		})
	}

	search(cli)
	choose()
	d.until("the CLI and file associations tab", func() bool {
		return w.generalTab == generalTabCLI && d.has(refresh)
	})

	search(treeNames)
	choose()
	d.until("the Workbench tab", func() bool {
		return w.generalTab == generalTabWorkbench && d.has(settings.ResetLayout)
	})

	// A search for the page itself keeps the tab the page was left on.
	search(settings.General)
	choose()
	d.pump()
	if w.generalTab != generalTabWorkbench || !d.has(settings.ResetLayout) {
		t.Fatalf("a search for the page itself opened tab %q, want the Workbench tab it was left on", w.generalTab)
	}
}

// TestGeneralAppearanceTabShowsTheThemeCards: the theme card row belongs to the General
// page's Appearance & Theme tab, next to the language and appearance cards, and the other
// tabs do not show it.
func TestGeneralAppearanceTabShowsTheThemeCards(t *testing.T) {
	pub := themeTestPublication(t, core.ThemeInput{Mode: "light"})
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
		Language:       func() i18n.Language { return i18n.English },
		SystemLanguage: i18n.English,
		Themes:         func() *appearance.Publication { return pub },
		EditTheme:      func(appearance.Edit) {},
	}), Values{Language: "en", Theme: "light"})
	w.sess.page = pageGeneral
	d := openWindow(t, w, func(c *app.Config) { c.Height = 1100 })
	for _, id := range []string{"mist", "motty-dark"} {
		if label := w.themeEditor.names[id]; !d.has(label) {
			t.Fatalf("the Appearance & Theme tab does not show the theme card %q", label)
		}
	}
	d.selectTab(tabLabel("desktop.settings.tabs.workbench"))
	if label := w.themeEditor.names["mist"]; d.has(label) {
		t.Fatalf("the Workbench tab shows the theme card %q", label)
	}
}

// TestThemeKeywordsOpenGeneralAppearanceTab keeps a search for the theme cards opening the
// General page on its Appearance & Theme tab now that the separate Theme page is gone.
func TestThemeKeywordsOpenGeneralAppearanceTab(t *testing.T) {
	for _, tc := range []struct {
		lang  i18n.Language
		query string
	}{{i18n.English, "theme"}, {i18n.Chinese, "主题"}} {
		tab, ok := searchTab(tc.lang, pageGeneral, tc.query)
		if !ok || tab != generalTabAppearance {
			t.Fatalf("%s: search %q chose tab %q (%v), want the Appearance & Theme tab", tc.lang.Code(), tc.query, tab, ok)
		}
	}
}
