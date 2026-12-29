package settingswindow

import (
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// The code folding card shows the values Core resolved, writes only the choice the user
// changed, and Restore Defaults brings back imports on and the rest off.
func TestEditorFoldingCardSavesOnlyTheChangedChoice(t *testing.T) {
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		t.Run(language.Code(), func(t *testing.T) {
			var stored core.EditorStoredPreferences
			var resolved core.EditorPreferences
			w := newWindow(NewController(Options{
				Text:     func() *i18n.Messages { return i18n.For(language) },
				Language: func() i18n.Language { return language },
				SetEditorPreferences: func(s core.EditorStoredPreferences, r core.EditorPreferences) {
					stored, resolved = s, r
				},
			}), Values{Language: language.Code(), Window: WindowState{Width: windowMinWidth, Height: 1400}})
			w.sess.page = pageEditor
			d := openWindow(t, w)
			d.pump()
			d.selectTab(i18n.Shared(language, "desktop.settings.tabs.code"))
			imports := i18n.Shared(language, "desktop.editorPrefs.folding.imports")
			methods := i18n.Shared(language, "desktop.editorPrefs.folding.methods")
			nested := i18n.Shared(language, "desktop.editorPrefs.folding.nestedTypes")
			inFunctions := i18n.Shared(language, "desktop.editorPrefs.folding.typesInFunctions")
			for label, on := range map[string]bool{imports: true, methods: false, nested: false, inFunctions: false} {
				if hit := d.hit(label); hit.Role != gfx.RoleSwitch || hit.Checked != on {
					t.Fatalf("%q switch: role %v checked %v, want a switch checked %v", label, hit.Role, hit.Checked, on)
				}
			}
			d.click(methods)
			d.until("the methods switch on", func() bool { return d.hit(methods).Checked })
			if stored.FoldMethodsByDefault == nil || !*stored.FoldMethodsByDefault || !resolved.FoldMethodsByDefault {
				t.Fatalf("turning methods on saved %+v, resolved %+v", stored, resolved)
			}
			if want := (core.EditorStoredPreferences{FoldMethodsByDefault: stored.FoldMethodsByDefault}); !reflect.DeepEqual(stored, want) {
				t.Fatalf("preferences the user did not change were written: %+v", stored)
			}
			if !resolved.FoldImportsByDefault || resolved.FoldNestedTypesByDefault || resolved.FoldTypesInFunctionsByDefault {
				t.Fatalf("other choices lost their defaults: %+v", resolved)
			}
			w.resetEditorPresentation()
			d.until("the methods switch off again", func() bool { return !d.hit(methods).Checked })
			if stored.FoldMethodsByDefault != nil || !resolved.FoldImportsByDefault || resolved.FoldMethodsByDefault {
				t.Fatalf("restore defaults left %+v, resolved %+v", stored, resolved)
			}
		})
	}
}

// The sidebar search finds the editor page, where the card is, by words about folding, and
// choosing the result opens the Code tab the card is on.
func TestSettingsSearchFindsTheFoldingCard(t *testing.T) {
	queries := map[i18n.Language][]string{
		i18n.Chinese: {"折叠", "fold", "import"},
		i18n.English: {"fold", "import"},
	}
	for language, words := range queries {
		t.Run(language.Code(), func(t *testing.T) {
			w := newWindow(NewController(Options{
				Text:               func() *i18n.Messages { return i18n.For(language) },
				Language:           func() i18n.Language { return language },
				SettingsNavigation: core.NewClient().SettingsNavigation,
			}), Values{Language: language.Code()})
			d := openWindow(t, w)
			d.pump()
			listed := func() bool {
				for _, r := range w.rows {
					if r.dynamic == "" && r.page == pageEditor {
						return true
					}
				}
				return false
			}
			rowLabel := func() string {
				for _, r := range w.rows {
					if r.dynamic == "" && r.page == pageEditor {
						return w.rowLabel(r)
					}
				}
				return ""
			}
			imports := i18n.Shared(language, "desktop.editorPrefs.folding.imports")
			for _, word := range words {
				w.searchField.SetText("no such words")
				d.until("a search nothing matches", func() bool { return w.query == foldQuery("no such words") && !listed() })
				w.searchField.SetText(word)
				d.until("the editor page found by "+word, listed)
				d.clickHit(d.sidebarHit(rowLabel()))
				d.until("the folding card on the Code tab", func() bool {
					return w.sess.page == pageEditor && w.editorTab == editorTabCode && d.has(imports)
				})
				// The next search starts from another page, as a fresh window does.
				w.selectSettingsPage(pageGeneral, "")
				w.editorTab = editorTabDisplay
			}
		})
	}
}
