package settingswindow

import (
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Git configuration and the GitHub account have independent directory rows and breadcrumbs.
func TestVersionControlPageListsGitAndGitHubAndOpensThem(t *testing.T) {
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(i18n.English) }, Language: func() i18n.Language { return i18n.English },
	}), Values{})
	d := openWindow(t, w)
	text := func(id string) string { return i18n.Shared(i18n.English, id) }
	title := titleOf(&w.text.Settings, pageVersionControl)
	d.until("the Version Control row", func() bool { return d.has(title) })
	d.clickHit(d.sidebarRowHit(title))
	d.until("the Version Control page", func() bool {
		return w.sess.page == pageVersionControl && d.wrapped(text("desktop.versionControlSettings.intro"))
	})
	if !w.sess.open[pageVersionControl] {
		t.Fatal("choosing the Version Control row did not expand it")
	}
	if !d.text(text("desktop.versionControlSettings.directoryGit")) {
		t.Fatal("the Version Control page does not say what the Git page holds")
	}
	if !d.text(text("desktop.versionControlSettings.directoryGitHub")) {
		t.Fatal("Version Control does not list GitHub")
	}
	if d.has(text("desktop.git.settings.gutter")) {
		t.Fatal("the Version Control page still shows the Git switches")
	}

	d.clickHit(d.contentHit(titleOf(&w.text.Settings, pageGit)))
	d.until("the Git page", func() bool {
		return w.sess.page == pageGit && d.has(text("desktop.git.settings.gutter")) && d.has(text("desktop.git.settings.blame"))
	})
	if d.text(text("desktop.github.settingsTitle")) {
		t.Fatal("the Git page still contains the GitHub account card")
	}
	crumbs := w.appendCrumbs(nil)
	if len(crumbs) != 2 || crumbs[0].page != pageVersionControl || !crumbs[0].link || crumbs[1].page != pageGit {
		t.Fatalf("breadcrumb above the Git page = %+v, want Version Control as a link, then Git", crumbs)
	}
	d.clickHit(d.contentHit(title))
	d.until("the Version Control page again", func() bool {
		return w.sess.page == pageVersionControl && d.text(text("desktop.versionControlSettings.directoryGit"))
	})
	d.clickHit(d.contentHit(titleOf(&w.text.Settings, pageGitHub)))
	d.until("the GitHub page", func() bool {
		return w.sess.page == pageGitHub && d.text(text("desktop.github.settingsTitle"))
	})
	if d.has(text("desktop.git.settings.gutter")) {
		t.Fatal("the GitHub page contains Git configuration switches")
	}
}

// TestBuildDirectoryListsOnlyItsOwnPages keeps the Build page to the pages under Build,
// Execution, Deployment: Console and Trusted Locations are under Tools now.
func TestBuildDirectoryListsOnlyItsOwnPages(t *testing.T) {
	loader := &fakeLocationsLoader{}
	loader.set(savedFolder)
	w := newWindow(NewController(Options{Toolchains: loader}), Values{})
	openWindow(t, w)
	for _, entry := range w.directoryEntries(i18n.English) {
		if entry.key != "toolchains" && entry.key != "debuggers" {
			t.Errorf("the Build directory lists %q", entry.key)
		}
	}
}

func TestGitWorkspaceSwitchesToggleAndRestoreDefaults(t *testing.T) {
	gutterTitle := i18n.Shared(i18n.English, "desktop.git.settings.gutter")
	blameTitle := i18n.Shared(i18n.English, "desktop.git.settings.blame")
	changeListsTitle := i18n.Shared(i18n.English, "desktop.git.settings.changeLists")
	parentsTitle := i18n.Shared(i18n.English, "desktop.git.settings.parentReferences")

	type recorder struct {
		gutter           []bool
		blame            []bool
		changeLists      []bool
		parentReferences []bool
	}
	assertSwitchDefaults := func(t *testing.T, d *windowDriver, when string) {
		t.Helper()
		for _, tc := range []struct {
			title   string
			checked bool
		}{
			{title: gutterTitle, checked: true},
			{title: blameTitle, checked: false},
			{title: changeListsTitle, checked: true},
			{title: parentsTitle, checked: true},
		} {
			hit := d.hit(tc.title)
			if hit.Role != gfx.RoleSwitch || hit.Checked != tc.checked {
				t.Fatalf("%s: switch %q = %+v, want RoleSwitch checked=%v", when, tc.title, hit, tc.checked)
			}
		}
	}

	t.Run("toggle-and-restore-on-git-page", func(t *testing.T) {
		var rec recorder
		w := newWindow(NewController(Options{
			Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
			Language:       func() i18n.Language { return i18n.English },
			SystemLanguage: i18n.English,
			SetHideGitGutter: func(value bool) {
				rec.gutter = append(rec.gutter, value)
			},
			SetInlineGitBlame: func(value bool) {
				rec.blame = append(rec.blame, value)
			},
			SetHideChangeLists: func(value bool) {
				rec.changeLists = append(rec.changeLists, value)
			},
			SetHideParentReferences: func(value bool) {
				rec.parentReferences = append(rec.parentReferences, value)
			},
		}), Values{Language: "en"})
		w.sess.page = pageGit
		d := openWindow(t, w, func(config *app.Config) { config.Height = 1400 })

		if len(rec.gutter) != 0 || len(rec.blame) != 0 || len(rec.changeLists) != 0 || len(rec.parentReferences) != 0 {
			t.Fatalf("opening Git settings emitted unexpected calls: %+v", rec)
		}
		assertSwitchDefaults(t, d, "initial")

		d.click(gutterTitle)
		d.click(blameTitle)
		d.click(changeListsTitle)
		d.click(parentsTitle)
		d.pump()

		for name, got := range map[string][]bool{
			"gutter":           rec.gutter,
			"blame":            rec.blame,
			"changeLists":      rec.changeLists,
			"parentReferences": rec.parentReferences,
		} {
			if !slices.Equal(got, []bool{true}) {
				t.Fatalf("after clicking %s: calls = %v, want [true]", name, got)
			}
		}
		if !w.sess.values.HideGitGutter || !w.sess.values.InlineGitBlame || !w.sess.values.HideChangeLists || !w.sess.values.HideParentReferences {
			t.Fatalf("stored values after toggles = (%v, %v, %v, %v), want all true",
				w.sess.values.HideGitGutter, w.sess.values.InlineGitBlame, w.sess.values.HideChangeLists, w.sess.values.HideParentReferences)
		}
		for _, tc := range []struct {
			title   string
			checked bool
		}{
			{title: gutterTitle, checked: false},
			{title: blameTitle, checked: true},
			{title: changeListsTitle, checked: false},
			{title: parentsTitle, checked: false},
		} {
			if hit := d.hit(tc.title); hit.Role != gfx.RoleSwitch || hit.Checked != tc.checked {
				t.Fatalf("after toggles: switch %q = %+v, want checked=%v", tc.title, hit, tc.checked)
			}
		}

		d.click(w.text.Settings.RestoreDefaults)
		d.pump()

		for name, got := range map[string][]bool{
			"gutter":           rec.gutter,
			"blame":            rec.blame,
			"changeLists":      rec.changeLists,
			"parentReferences": rec.parentReferences,
		} {
			if !slices.Equal(got, []bool{true, false}) {
				t.Fatalf("after RestoreDefaults %s: calls = %v, want [true false]", name, got)
			}
		}
		if w.sess.values.HideGitGutter || w.sess.values.InlineGitBlame || w.sess.values.HideChangeLists || w.sess.values.HideParentReferences {
			t.Fatalf("stored values after RestoreDefaults = (%v, %v, %v, %v), want all false",
				w.sess.values.HideGitGutter, w.sess.values.InlineGitBlame, w.sess.values.HideChangeLists, w.sess.values.HideParentReferences)
		}
		assertSwitchDefaults(t, d, "after RestoreDefaults")

		d.pump()
		d.click(w.text.Settings.Cancel)
		w.setHideGitGutter(true, false)
		w.setInlineGitBlame(true, false)
		w.setHideChangeLists(true, false)
		w.setHideParentReferences(true, false)
		if len(rec.gutter) != 2 || len(rec.blame) != 2 || len(rec.changeLists) != 2 || len(rec.parentReferences) != 2 {
			t.Fatalf("closed window emitted extra calls: %+v", rec)
		}
	})

	t.Run("restore-from-another-page-non-default", func(t *testing.T) {
		var rec recorder
		w := newWindow(NewController(Options{
			Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
			Language:       func() i18n.Language { return i18n.English },
			SystemLanguage: i18n.English,
			SetHideGitGutter: func(value bool) {
				rec.gutter = append(rec.gutter, value)
			},
			SetInlineGitBlame: func(value bool) {
				rec.blame = append(rec.blame, value)
			},
			SetHideChangeLists: func(value bool) {
				rec.changeLists = append(rec.changeLists, value)
			},
			SetHideParentReferences: func(value bool) {
				rec.parentReferences = append(rec.parentReferences, value)
			},
		}), Values{
			Language:             "en",
			HideGitGutter:        true,
			InlineGitBlame:       true,
			HideChangeLists:      true,
			HideParentReferences: true,
		})
		w.sess.page = pageAppearance
		d := openWindow(t, w, func(config *app.Config) { config.Height = 1400 })

		if len(rec.gutter) != 0 || len(rec.blame) != 0 || len(rec.changeLists) != 0 || len(rec.parentReferences) != 0 {
			t.Fatalf("opening settings emitted unexpected calls: %+v", rec)
		}

		d.click(w.text.Settings.RestoreDefaults)
		d.pump()

		for name, got := range map[string][]bool{
			"gutter":           rec.gutter,
			"blame":            rec.blame,
			"changeLists":      rec.changeLists,
			"parentReferences": rec.parentReferences,
		} {
			if !slices.Equal(got, []bool{false}) {
				t.Fatalf("RestoreDefaults %s calls = %v, want [false]", name, got)
			}
		}
		if w.sess.values.HideGitGutter || w.sess.values.InlineGitBlame || w.sess.values.HideChangeLists || w.sess.values.HideParentReferences {
			t.Fatalf("stored values after RestoreDefaults = (%v, %v, %v, %v), want all false",
				w.sess.values.HideGitGutter, w.sess.values.InlineGitBlame, w.sess.values.HideChangeLists, w.sess.values.HideParentReferences)
		}

		w.requestPage(pageGit)
		d.pump()
		assertSwitchDefaults(t, d, "after switching to Git page")
	})

	t.Run("restore-forces-owner-notification-when-snapshot-is-default", func(t *testing.T) {
		var rec recorder
		w := newWindow(NewController(Options{
			Text:           func() *i18n.Messages { return i18n.For(i18n.English) },
			Language:       func() i18n.Language { return i18n.English },
			SystemLanguage: i18n.English,
			SetHideGitGutter: func(value bool) {
				rec.gutter = append(rec.gutter, value)
			},
			SetInlineGitBlame: func(value bool) {
				rec.blame = append(rec.blame, value)
			},
			SetHideChangeLists: func(value bool) {
				rec.changeLists = append(rec.changeLists, value)
			},
			SetHideParentReferences: func(value bool) {
				rec.parentReferences = append(rec.parentReferences, value)
			},
		}), Values{Language: "en"})
		w.sess.page = pageAppearance
		d := openWindow(t, w)

		d.click(w.text.Settings.RestoreDefaults)
		d.pump()

		for name, got := range map[string][]bool{
			"gutter":           rec.gutter,
			"blame":            rec.blame,
			"changeLists":      rec.changeLists,
			"parentReferences": rec.parentReferences,
		} {
			if !slices.Equal(got, []bool{false}) {
				t.Fatalf("RestoreDefaults %s calls with default snapshot = %v, want [false]", name, got)
			}
		}
	})
}
