package settingswindow

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestVimCardTogglesSettingAndIgnoresPostCloseChanges(t *testing.T) {
	var calls []bool
	w := newWindow(NewController(Options{
		Language: func() i18n.Language { return i18n.English },
		SetVimMode: func(value bool) {
			calls = append(calls, value)
		},
	}), Values{
		Language: "en",
		VimMode:  false,
	})
	w.sess.page = pageEditor
	d := openWindow(t, w)
	d.selectTab(i18n.Shared(i18n.English, "desktop.settings.tabs.code"))

	title := i18n.Shared(i18n.English, "desktop.editor.vimMode")
	scrollToEditorControl(t, d, title)

	if len(calls) != 0 {
		t.Fatalf("opening Editor settings emitted SetVimMode calls: %v", calls)
	}
	if hit := d.hit(title); hit.Role != gfx.RoleSwitch || hit.Checked {
		t.Fatalf("initial Vim switch = %+v, want unchecked switch", hit)
	}

	d.click(title)
	if !slices.Equal(calls, []bool{true}) {
		t.Fatalf("enabling Vim emitted %v, want [true]", calls)
	}
	if !w.sess.values.VimMode || !d.hit(title).Checked {
		t.Fatalf("after enabling: stored=%v checked=%v", w.sess.values.VimMode, d.hit(title).Checked)
	}

	d.click(title)
	if !slices.Equal(calls, []bool{true, false}) {
		t.Fatalf("disabling Vim emitted %v, want [true false]", calls)
	}
	if w.sess.values.VimMode || d.hit(title).Checked {
		t.Fatalf("after disabling: stored=%v checked=%v", w.sess.values.VimMode, d.hit(title).Checked)
	}

	d.click(w.text.Settings.Cancel)
	w.setVimMode(true, false)
	if len(calls) != 2 {
		t.Fatalf("closed window emitted late SetVimMode call: %v", calls)
	}
}

func TestVimCardRestoreDefaultsResetsVimMode(t *testing.T) {
	title := i18n.Shared(i18n.English, "desktop.editor.vimMode")

	for _, tc := range []struct {
		name            string
		page            pageID
		checkAfterClose bool
	}{
		{name: "from-editor-page", page: pageEditor, checkAfterClose: true},
		{name: "from-another-page", page: pageAppearance},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []bool
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
				Language:       func() i18n.Language { return i18n.English },
				SystemLanguage: i18n.English,
				SetVimMode: func(value bool) {
					calls = append(calls, value)
				},
			}), Values{
				Language: "en",
				VimMode:  true,
			})
			w.sess.page = tc.page
			d := openWindow(t, w)

			if tc.page == pageEditor {
				d.selectTab(i18n.Shared(i18n.English, "desktop.settings.tabs.code"))
				scrollToEditorControl(t, d, title)
				if hit := d.hit(title); hit.Role != gfx.RoleSwitch || !hit.Checked {
					t.Fatalf("initial Vim switch = %+v, want checked switch", hit)
				}
			}
			if len(calls) != 0 {
				t.Fatalf("opening settings emitted SetVimMode calls: %v", calls)
			}

			d.click(w.text.Settings.RestoreDefaults)
			d.pump()

			if !slices.Equal(calls, []bool{false}) {
				t.Fatalf("RestoreDefaults calls = %v, want [false]", calls)
			}
			if w.sess.values.VimMode {
				t.Fatal("VimMode stayed true after RestoreDefaults")
			}

			if tc.page != pageEditor {
				w.sess.page = pageEditor
				w.inv.Invalidate()
				d.pump()
				d.selectTab(i18n.Shared(i18n.English, "desktop.settings.tabs.code"))
			}
			scrollToEditorControl(t, d, title)
			if hit := d.hit(title); hit.Role != gfx.RoleSwitch || hit.Checked {
				t.Fatalf("restored Vim switch = %+v, want unchecked switch", hit)
			}

			if tc.checkAfterClose {
				d.click(w.text.Settings.Cancel)
				w.setVimMode(true, false)
				if len(calls) != 1 {
					t.Fatalf("closed window emitted late SetVimMode call: %v", calls)
				}
			}
		})
	}
}
