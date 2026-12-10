//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/keymapimport"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

// TestVisualGitIdentityBusyDisabledInputs captures paired idle and busy-saving frames of the
// Version Control -> Git settings page (#1821 Item 1) across dark Chinese and light English.
func TestVisualGitIdentityBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		theme    string
		language i18n.Language
	}{
		{name: "dark", theme: "dark", language: i18n.Chinese},
		{name: "light", theme: "light", language: i18n.English},
	} {
		t.Run(tc.name, func(t *testing.T) {
			language := tc.language
			src := newBlockingGitIdentitySource(t, &fakeGitIdentitySource{
				isRepo:       true,
				globalName:   strPtr("Yao Jingxi"),
				globalEmail:  strPtr("yao@lithe.dev"),
				localFile:    "/Users/dev/Lithe-IDEA/.git/config",
				globalFile:   "/Users/dev/.gitconfig",
				localGpgSign: strPtr("false"),
			})
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(language) },
				Language:       func() i18n.Language { return language },
				SystemLanguage: language,
				SystemDark:     func() bool { return tc.theme == "dark" },
				ProbeGitExecutable: func(_ context.Context, candidate string) (core.GitExecutableInfo, error) {
					return core.GitExecutableInfo{
						Executable: strPtr("/opt/homebrew/bin/git"),
						Version:    strPtr("git version 2.49.0"),
					}, nil
				},
				SetGitExecutable: func(string) {},
				GitIdentity:      src,
			}), Values{Language: language.Code(), Theme: tc.theme})
			w.sess.page = pageGit
			w.sess.open[pageAppearance] = false
			w.sess.open[pageVersionControl] = true
			config := w.config()
			config.Width, config.Height = 1120, 980
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			waitGitIdentity(t, d, func() bool {
				return w.gitIdentity.ready && !w.gitIdentity.busy && w.gitExecutable.ready && !w.gitExecutable.busy
			})
			nameHit := d.hit(i18n.Shared(language, "desktop.git.settings.identityName"))
			d.clickHit(nameHit)
			d.typeText(" Local")
			w.inv.Invalidate()
			d.pump()
			if got := d.driver.Snapshot().Focused; got != nameHit.ID {
				t.Fatalf("git identity idle focused ID = %v, want %v", got, nameHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "git-identity-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			// Trigger the write while the name field holds focus so the busy screenshot shows
			// both dimmed inputs and the focus ring + caret disappearing together.
			src.blockWrites.Store(true)
			w.startGitIdentityWrite(core.GitIdentityName, strPtr(w.gitIdentity.name.Text()), w.gitIdentity.state.ConfiguredName)
			w.inv.Invalidate()
			d.pump()
			src.AwaitWriteStarted(t)
			w.inv.Invalidate()
			d.pump()
			if !w.gitIdentity.busy {
				t.Fatal("git identity state did not enter busy state while saving")
			}
			if err := session.Screenshot(filepath.Join(out, "git-identity-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			src.Release()
			waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
		})
	}
}

// TestVisualRemainingSettingsBusyDisabledInputs captures paired idle and busy frames for
// Search, Updates feed, Keymap Import, and Directory Marks (#1821 Item 1 Batch 2) across
// dark Chinese and light English.
func TestVisualRemainingSettingsBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	looks := []struct {
		name     string
		theme    string
		language i18n.Language
	}{
		{name: "dark", theme: "dark", language: i18n.Chinese},
		{name: "light", theme: "light", language: i18n.English},
	}

	for _, tc := range looks {
		language := tc.language
		theme := tc.theme

		t.Run("search-"+tc.name, func(t *testing.T) {
			src := newBlockingSearchPreferencesSource()
			w := newWindow(NewController(Options{
				Text:              func() *i18n.Messages { return i18n.For(language) },
				Language:          func() i18n.Language { return language },
				SystemLanguage:    language,
				SystemDark:        func() bool { return theme == "dark" },
				SearchPreferences: src,
			}), Values{Language: language.Code(), Theme: theme})
			w.sess.page = pageSearch
			config := w.config()
			config.Width, config.Height = 1120, 820
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			t.Cleanup(src.Release)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			waitSettingsEffect(t, d, "search settings load", func() bool {
				return w.searchDraft.ready && !w.searchDraft.busy
			})

			searchHit := d.hit(i18n.Shared(language, "desktop.search.settings.search"))
			d.clickHit(searchHit)
			d.typeText("4")
			w.inv.Invalidate()
			d.pump()
			if got := d.driver.Snapshot().Focused; got != searchHit.ID {
				t.Fatalf("search idle focused ID = %v, want %v", got, searchHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "search-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			src.blockSaves.Store(true)
			w.applySearchPreferences(false)
			w.inv.Invalidate()
			d.pump()
			src.AwaitSaveStarted(t)
			w.inv.Invalidate()
			d.pump()
			if !w.searchDraft.busy {
				t.Fatal("search settings did not enter busy state while saving")
			}
			if err := session.Screenshot(filepath.Join(out, "search-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			src.Release()
			waitSettingsEffect(t, d, "search settings save", func() bool { return !w.searchDraft.busy })
		})

		t.Run("updates-source-"+tc.name, func(t *testing.T) {
			status := UpdateStatus{
				Configured: true,
				Installed:  buildinfo.ChannelStable,
				Channel:    buildinfo.ChannelStable,
				UpToDate:   true,
			}
			for _, channel := range buildinfo.Channels {
				status.Sources = append(status.Sources, UpdateSource{
					Channel: channel,
					URL:     buildinfo.FeedURLForSource(channel, status.effectiveDownloadSource()),
				})
			}
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(language) },
				Language:       func() i18n.Language { return language },
				SystemLanguage: language,
				SystemDark:     func() bool { return theme == "dark" },
				Version:        "0.7.0",
				UpdateStatus:   func() UpdateStatus { return status },
			}), Values{Language: language.Code(), Theme: theme})
			w.sess.page = pageAbout
			config := w.config()
			config.Width, config.Height = 1120, 820
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.pump()

			sourceLabel := i18n.SharedFormat(language, "desktop.settings.updates.source", map[string]string{
				"channel": ChannelName(language, buildinfo.ChannelStable),
			})
			sourceHit := d.hit(sourceLabel)
			d.clickHit(sourceHit)
			if err := d.driver.SelectText(0, len([]rune(w.updates.source.Text()))); err != nil {
				t.Fatal(err)
			}
			d.typeText("https://updates.example.com/custom.json")
			w.inv.Invalidate()
			d.pump()
			if got := d.driver.Snapshot().Focused; got != sourceHit.ID {
				t.Fatalf("updates source idle focused ID = %v, want %v", got, sourceHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "updates-source-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			status.Downloading = true
			w.inv.Invalidate()
			d.pump()
			if err := session.Screenshot(filepath.Join(out, "updates-source-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("keymap-import-"+tc.name, func(t *testing.T) {
			w, _ := importWindow(t)
			w.ctrl.opts.Text = func() *i18n.Messages { return i18n.For(language) }
			w.ctrl.opts.Language = func() i18n.Language { return language }
			w.ctrl.opts.SystemLanguage = language
			w.ctrl.opts.SystemDark = func() bool { return theme == "dark" }
			w.sess.values.Theme = theme
			w.sess.values.Language = language.Code()
			preview := importPreview(t, w, shortcutImportFile(t))
			w.keyImport.name.SetText("Imported keys")

			started := make(chan struct{})
			release := make(chan struct{})
			var startOnce, relOnce sync.Once
			stop := func() { relOnce.Do(func() { close(release) }) }
			w.keyImport.effect = ui.NewEffectKeyed[keymapImportResult, *keymapImportWork](func(ctx context.Context, work *keymapImportWork) (keymapImportResult, error) {
				if work.Apply {
					startOnce.Do(func() { close(started) })
					select {
					case <-release:
					case <-ctx.Done():
						return keymapImportResult{}, ctx.Err()
					}
					return keymapImportResult{}, keymapimport.ErrChanged
				}
				return runKeymapImport(ctx, work)
			})

			config := w.config()
			config.Width, config.Height = 1120, 860
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			t.Cleanup(stop)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.pump()
			for step := 0; step < 40 && d.driver.Transitioning(); step++ {
				if err := d.driver.Advance(50 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
			}

			nameHit := d.hit(i18n.Shared(language, "desktop.keymapImport.name"))
			d.clickHit(nameHit)
			d.typeText(" Team")
			w.inv.Invalidate()
			d.pump()
			if got := d.driver.Snapshot().Focused; got != nameHit.ID {
				t.Fatalf("keymap import idle focused ID = %v, want %v", got, nameHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "keymap-import-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			previous := w.keyImport.request
			w.startKeymapImport(&keymapImportWork{
				Format:   w.keyImport.format,
				Name:     w.keyImport.name.Text(),
				Snapshot: preview.Snapshot,
				State:    previous.State,
				Current:  previous.Current,
				Apply:    true,
			})
			w.inv.Invalidate()
			d.pump()
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-started:
			case <-timer.C:
				t.Fatal("timed out waiting for keymap import apply to start")
			}
			w.inv.Invalidate()
			d.pump()
			if !w.keyImport.busy {
				t.Fatal("keymap import dialog did not enter busy state")
			}
			if err := session.Screenshot(filepath.Join(out, "keymap-import-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			stop()
			waitSettingsEffect(t, d, "keymap import recovery", func() bool { return !w.keyImport.busy })
		})

		t.Run("directory-marks-"+tc.name, func(t *testing.T) {
			src := newBlockingDirectoryMarksSource(&fixedDirectoryMarks{
				snap: DirectoryMarksSnapshot{
					HasWorkspace:        true,
					LocalConfigPath:     "/repo/.lithe/local-directories.json",
					SharedConfigEnabled: true,
					SharedConfigPath:    ".lithe/directories.json",
					CustomTypes: []core.CustomDirectoryType{{
						ID:        "custom.gen",
						Name:      "Generated",
						Tag:       "gen",
						Icon:      "folder",
						Color:     "#4e8df5",
						MatchGlob: "**/gen",
					}},
				},
			})
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(language) },
				Language:       func() i18n.Language { return language },
				SystemLanguage: language,
				SystemDark:     func() bool { return theme == "dark" },
				DirectoryMarks: src,
			}), Values{Language: language.Code(), Theme: theme})
			w.sess.page = pageDirectoryMarks
			config := w.config()
			config.Width, config.Height = 1120, 1280
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			t.Cleanup(src.Release)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			waitSettingsEffect(t, d, "directory marks load", func() bool {
				return w.dirMarksDraft.ready && !w.dirMarksDraft.busy
			})

			sharedHit := d.hit(".lithe/directories.json")
			d.clickHit(sharedHit)
			d.typeText(".local")
			w.inv.Invalidate()
			d.pump()
			if got := d.driver.Snapshot().Focused; got != sharedHit.ID {
				t.Fatalf("directory marks idle focused ID = %v, want %v", got, sharedHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "directory-marks-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			src.blockSaves.Store(true)
			w.dirMarksDraft.pullTypeFields()
			next := cloneDirectoryMarksSnapshot(w.dirMarksDraft.working)
			w.startDirectoryMarks(&directoryMarksWork{save: &next})
			w.inv.Invalidate()
			d.pump()
			src.AwaitSaveStarted(t)
			w.inv.Invalidate()
			d.pump()
			if !w.dirMarksDraft.busy {
				t.Fatal("directory marks did not enter busy state")
			}
			if err := session.Screenshot(filepath.Join(out, "directory-marks-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			src.Release()
			waitSettingsEffect(t, d, "directory marks save", func() bool { return !w.dirMarksDraft.busy })
		})
	}
}
