package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app/singleinstance"
	"github.com/vivaui/viva/gfx"
)

// A tab with an old in-memory settings snapshot may save an unrelated
// preference after another client has selected a theme, including its mode.
func TestThemeSelectionSurvivesUnrelatedWindowsAndModeChanges(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.settle()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	external := store.At(h.store.Dir())
	next := settings{Theme: themeDark, ThemeConfig: core.ThemeConfig{LightTheme: "mist", DarkTheme: "midnight"}}
	if err := external.Save(settingsFile, next); err != nil {
		t.Fatal(err)
	}
	h.app.settings.HideProjectColors = true
	if err := h.app.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	var actual settings
	if _, err := external.Load(settingsFile, &actual); err != nil {
		t.Fatal(err)
	}
	if actual.Theme != themeDark || actual.ThemeConfig != next.ThemeConfig || !actual.HideProjectColors {
		t.Fatalf("lost preference on unrelated save: %s %+v", actual.Theme, actual.ThemeConfig)
	}
	h.await("published external dark theme", func() bool {
		s := h.app.themes.rendered
		return s != nil && s.Slot.ID == "midnight" && h.app.colors.Editor == gfx.RGB24(0x101725)
	})
	h.app.setTheme(themeLight)
	h.await("light theme from the same publication", func() bool { return h.app.themes.rendered != nil && h.app.themes.rendered.Slot.ID == "mist" })
	if err := h.app.queueSettingsSave().wait(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := external.Load(settingsFile, &actual); err != nil {
		t.Fatal(err)
	}
	if actual.Theme != themeLight || actual.ThemeConfig != next.ThemeConfig {
		t.Fatal("appearance mode overwrote slot preferences")
	}
}

func TestThemeDefaultPreservesWorkbenchAndSameModeRecolorsAllConsumers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := core.NewClient()
	catalog, err := client.ResolveTheme(ctx, core.ThemeInput{})
	if err != nil {
		t.Fatal(err)
	}
	for _, slot := range []core.ThemeSlot{catalog.Light, catalog.Dark} {
		snapshot, err := appearance.Compile(slot)
		if err != nil {
			t.Fatal(err)
		}
		before, p := look(themeChoice(map[bool]string{true: "dark", false: "light"}[slot.Dark]))
		after, actual := applyThemeSnapshot(before, p, snapshot)
		if !reflect.DeepEqual(before, after) || actual != p {
			t.Fatalf("default workbench changed, dark=%v", slot.Dark)
		}
	}
	h := newHarness(t, &testKernel{Client: client})
	h.app.setTheme(themeDark)
	h.await("dark palette", func() bool { return h.app.themes.rendered != nil && h.app.colors.Dark })
	before := h.app.editorLook()
	previousHover := h.app.hoverPalette().Theme
	const initial = `{"syntax.keyword":"#aaff33","terminal.ansi1":"#12dd33","terminal.cursor":"#ff11bb","ui.primary":"#6cf"}`
	if err := h.store.WriteFile("theme.overrides.json", []byte(initial)); err != nil {
		t.Fatal(err)
	}
	h.await("new keyword without a change of foreground", func() bool {
		look := h.app.editorLook()
		return look.Syntax != nil && look.Syntax.Match("keyword").Foreground == 0xaaff33
	})
	after := h.app.editorLook()
	if before.Foreground != after.Foreground || before.Syntax == after.Syntax || before.Caret != after.Caret {
		t.Fatalf("unexpected editor theme propagation")
	}
	if h.app.hoverPalette().Theme == previousHover || h.app.hoverPalette().Theme.Match("keyword").Foreground != 0xaaff33 {
		t.Fatal("stale hover colors")
	}
	if h.app.terminalLook().Cursor != gfx.RGB24(0xff11bb) || h.app.outputInk().ansi[1] != [3]uint8{0x12, 0xdd, 0x33} {
		t.Fatal("stale terminal or console")
	}
	if h.app.pluginPageTheme().Variables["--lithe-accent"] != "rgba(102, 204, 255, 1)" {
		t.Fatalf("stale page variables: %+v", h.app.pluginPageTheme().Variables)
	}
}

func TestThemePreviewCancelAndConflictingOverride(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.setTheme(themeLight)
	h.await("initial catalog", func() bool { p := h.app.themes.published.Load(); return p != nil && p.Catalog.Mode == "light" })
	original := h.app.themes.published.Load()
	h.app.editTheme(appearance.Edit{Command: core.ThemeCommand{Operation: "preview", Slot: "light", ID: "mist"}, Before: original}, "")
	h.await("transient selection", func() bool { return h.app.themes.rendered != nil && h.app.themes.rendered.Slot.ID == "mist" })
	h.app.editTheme(appearance.Edit{Command: core.ThemeCommand{Operation: "cancel"}}, "")
	h.await("previous selection", func() bool { return h.app.themes.rendered != nil && h.app.themes.rendered.Slot.ID == "default-light" })
	// Previewing the inactive slot changes the rendering, not the saved mode.
	h.app.editTheme(appearance.Edit{Command: core.ThemeCommand{Operation: "preview", Slot: "dark", ID: "midnight"}, Before: original}, "")
	h.await("preview of the other slot", func() bool {
		return h.app.colors.Dark && h.app.themes.rendered != nil && h.app.themes.rendered.Slot.ID == "midnight" && h.app.settings.Theme == themeLight
	})
	h.app.editTheme(appearance.Edit{Command: core.ThemeCommand{Operation: "cancel"}}, "")
	h.await("return to the actual slot", func() bool { return !h.app.colors.Dark && h.app.themes.rendered.Slot.ID == "default-light" })
	var saved settings
	if _, err := h.store.Load(settingsFile, &saved); err != nil || saved.ThemeConfig != original.Saved {
		t.Fatalf("preview leaked to disk: %+v, %v", saved.ThemeConfig, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if err := h.store.WriteFile("theme.overrides.json", []byte(`{"ui.text":"#123"}`)); err != nil {
		t.Fatal(err)
	}
	_, err := commitTheme(ctx, h.store.Dir(), nil, false, appearance.Edit{Before: original, Command: core.ThemeCommand{Operation: "override", Key: "ui.primary", Value: "#fff"}})
	if !errors.Is(err, configfile.ErrConflict) {
		t.Fatalf("lost external edit: %v", err)
	}
}

func TestThemeCLIWaitsForCommittedSelection(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.await("theme listener ready", func() bool { return h.app.themes.published.Load() != nil })
	id := cli.InstanceID(h.store.Dir(), "theme-integration")
	claim, primary, err := singleinstance.SingleInstance(id, nil, func(l singleinstance.Launch) {
		h.app.post(func(a *App) { a.receiveLaunch(l.Args) })
	})
	if err != nil || !primary {
		t.Fatalf("claim: %t %v", primary, err)
	}
	defer claim.Close()
	type receipt struct {
		response core.ThemeEdit
		err      error
	}
	for _, name := range []string{"midnight", "custom:missing"} {
		result := make(chan receipt, 1)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		t.Cleanup(cancel)
		go func() {
			response, err := cli.SetTheme(ctx, id, core.ThemeCommand{Operation: "set", Slot: "dark", ID: name})
			result <- receipt{response, err}
			h.app.invalidator.Invalidate()
		}()
		var got receipt
		h.await("receipt from the owning workbench", func() bool {
			select {
			case got = <-result:
				return true
			default:
				return false
			}
		})
		cancel()
		if got.err != nil || got.response.OK != (name == "midnight") {
			t.Fatalf("%s: %+v %v", name, got.response, got.err)
		}
		var saved settings
		if _, err := store.At(h.store.Dir()).Load(settingsFile, &saved); err != nil || saved.ThemeConfig.DarkTheme != "midnight" {
			t.Fatalf("acknowledged before save: %+v %v", saved.ThemeConfig, err)
		}
	}
}

func TestThemeEditorPreferenceSavePreservesOtherSettingsAndResetRevealsOverride(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	disk := store.At(dir)
	base := settings{Theme: themeDark, ThemeConfig: core.ThemeConfig{DarkTheme: "midnight"}, Language: "zh-Hans"}
	base.EditorPreferences.SyntaxColors = map[string]string{"keyword": "#ffaaaa"}
	if err := disk.Save(settingsFile, base); err != nil {
		t.Fatal(err)
	}
	const overrides = `{"syntax.keyword":"#456"}`
	if err := disk.WriteFile("theme.overrides.json", []byte(overrides)); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []string{"override", "reset"} {
		result, err := commitTheme(ctx, dir, nil, true, appearance.Edit{Command: core.ThemeCommand{Operation: operation, ID: "midnight", Key: "syntax.keyword", Value: "#123"}})
		if err != nil || !result.OK {
			t.Fatalf("%s: %v %v", operation, err, result.Diagnostics)
		}
		var now settings
		if _, err := disk.Load(settingsFile, &now); err != nil {
			t.Fatal(err)
		}
		if now.ThemeConfig != base.ThemeConfig || now.Language != base.Language || now.Theme != base.Theme {
			t.Fatal("syntax edit changed unrelated settings")
		}
		if operation == "override" {
			if got := now.EditorPreferences.SyntaxColors["keyword"]; got != "#112233" {
				t.Errorf("preference = %q", got)
			}
		} else if len(now.EditorPreferences.SyntaxColors) != 0 || result.Theme.Colors["syntax.keyword"] != "#445566" {
			t.Fatal("reset did not restore the effective override")
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "theme.overrides.json"))
	if err != nil || string(data) != overrides {
		t.Fatalf("changed lower-priority source: %s %v", data, err)
	}
}

// TestThemeCreateWritesCompleteDocumentAndOpensIt checks the + card flow end to end:
// the new theme file holds the slot's full resolved palette and opens in an editor tab.
func TestThemeCreateWritesCompleteDocumentAndOpensIt(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.await("initial catalog", func() bool { return h.app.themes.published.Load() != nil })
	pub := h.app.themes.published.Load()
	done := make(chan bool, 1)
	h.app.editTheme(appearance.Edit{
		Command: core.ThemeCommand{Operation: "create", Slot: "dark", ID: "theme-1", Name: "New theme 1"},
		Before:  pub,
		Done:    func(ok bool) { done <- ok },
	}, "")
	var ok bool
	h.await("theme create done", func() bool {
		select {
		case ok = <-done:
			return true
		default:
			return false
		}
	})
	if !ok {
		t.Fatal("theme create was rejected")
	}
	path := filepath.Join(h.store.Dir(), "themes", "theme-1.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		ID, Type, Name string
		Colors, Syntax map[string]string
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ID != "theme-1" || doc.Type != "dark" || doc.Name != "New theme 1" {
		t.Fatalf("created document header = %+v", doc)
	}
	if len(doc.Colors) < 100 || doc.Colors["ui.background"] == "" || doc.Syntax["keyword"] == "" {
		t.Fatalf("created document is not a complete palette: %d colors, %d syntax", len(doc.Colors), len(doc.Syntax))
	}
	h.await("created theme document opened", func() bool {
		for _, session := range h.app.sessions.list {
			if session.project != nil && session.project.docs.byPath(path) != nil {
				return true
			}
		}
		return false
	})
}

// A wallpaper only takes the place of the implicit editor surface. Choosing
// a background, including via the settings picker, is an explicit instruction.
func TestThemeEditorBackgroundOverWallpaper(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const primary = `{"version":1,"id":"sky","type":"light","name":"Sky","colors":{"editor.background":"#123456"}}`
	const child = `{"version":1,"id":"day","type":"light","name":"Day","extends":"custom:sky"}`
	for _, tc := range []struct {
		name, selection, overrides string
		explicit                   bool
	}{
		{"default", "default-light", "", false},
		{"derived", "default-light", `{"ui.editor":"#123456"}`, false},
		{"direct", "custom:sky", "", true},
		{"inherited", "custom:day", "", true},
		{"global", "default-light", `{"editor.background":"#123456"}`, true},
		{"picker", "default-light", `{"[default-light]":{"editor.background":"#123456"}}`, true},
		{"reset", "default-light", `{"editor.background":"#123456","[default-light]":{"editor.background":"default"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := core.ThemeInput{Config: core.ThemeConfig{LightTheme: tc.selection}, Files: map[string]string{"sky": primary, "day": child}}
			if tc.overrides != "" {
				input.Overrides = &tc.overrides
			}
			catalog, err := core.NewClient().ResolveTheme(ctx, input)
			if err != nil || !catalog.Light.Valid {
				t.Fatalf("resolve: %v %v", err, catalog.Light.Diagnostics)
			}
			snap, err := appearance.Compile(catalog.Light)
			if err != nil {
				t.Fatal(err)
			}
			a := &App{project: &project{}, backdrop: &workbenchBackground{set: true, pix: []byte{0, 0, 0, 255}}}
			a.themes.rendered = snap
			var want gfx.Color
			if tc.explicit {
				want = gfx.RGB24(0x123456)
			}
			if got := a.editorLook().Background; got != want {
				t.Fatalf("origin %s: background %v, want %v", catalog.Light.Origins["editor.background"], got, want)
			}
		})
	}
}

func TestThemeSingleFileReadsStaticPluginThemes(t *testing.T) {
	const owner = "dev.lithe.test.themes"
	const selector = "plugin:" + owner + ":dusk"
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/manifest/themes.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, owner, "1.0.0"), map[string]string{pluginpkg.ManifestFile: string(manifest)})
	for _, tc := range []struct {
		name, selection string
		enabled         bool
	}{
		{"selected", selector, true},
		{"inherited", "custom:night", true},
		{"disabled", selector, false},
		{"system-file", selector, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			prefs := store.At(dir)
			if err := prefs.Save(settingsFile, settings{Theme: themeDark, ThemeConfig: core.ThemeConfig{DarkTheme: tc.selection}}); err != nil {
				t.Fatal(err)
			}
			if err := pluginstate.New(prefs).SetEnabled(owner, tc.enabled); err != nil {
				t.Fatal(err)
			}
			writeFixture(t, filepath.Join(dir, "themes"), map[string]string{"night.json": `{"version":1,"id":"night","name":"Night","type":"dark","extends":"` + selector + `"}`})
			path := filepath.Join(t.TempDir(), "sample.txt")
			if err := os.WriteFile(path, []byte("sample"), 0600); err != nil {
				t.Fatal(err)
			}
			k := &testKernel{Client: core.NewClient()}
			options := Options{Kernel: k, PluginKernel: k, PluginRoot: root, Store: prefs}
			if tc.name != "system-file" {
				options.OpenFile = path
			}
			h := newHarnessWithOptions(t, options)
			if options.OpenFile == "" {
				t.Cleanup(h.disposeTabs)
				h.app.reloadPluginLanguages()
				h.open(t.TempDir())
				h.await("project plugin theme", func() bool {
					p := h.app.themes.published.Load()
					return h.app.project != nil && p != nil && p.Catalog.Dark.ID == selector
				})
				h.app.openSystemDocument(path)
			} else {
				h.app.startPluginInventory()
			}
			h.await("document and theme publication", func() bool {
				file := h.app.sessions.active
				p := file.themes.published.Load()
				return file.documentOnly && p != nil && file.project != nil && file.project.docs.byPath(path) != nil && (p.Catalog.Dark.Variables[owner] != nil) == tc.enabled
			})
			file := h.app.sessions.active
			if options.OpenFile == "" && (file == h.app || file.settingsPublication != h.app.settingsPublication) {
				t.Fatal("system document did not share the project's theme runtime")
			}
			slot := file.themes.published.Load().Catalog.Dark
			if slot.Valid != tc.enabled || slot.Requested != tc.selection || file.plugins != nil {
				t.Fatalf("selection %q, valid %t, plugin services %t", slot.Requested, slot.Valid, file.plugins != nil)
			}
			if tc.enabled && (slot.ID != tc.selection || slot.Tokens["function"].Foreground != "#FFB955") {
				t.Fatalf("missing plugin palette for %s", tc.selection)
			}
			if tc.enabled {
				// A project process owns its own Store and does not share
				// the single-file window's in-memory inventory.
				external := pluginstate.New(store.At(dir))
				for _, enabled := range []bool{false, true} {
					if enabled && file != h.app {
						h.app.closeProject()
						h.await("file outlives the project", func() bool {
							return len(file.sessions.list) == 1 && file.sessions.active == file
						})
					}
					if err := external.SetEnabled(owner, enabled); err != nil {
						t.Fatal(err)
					}
					h.await("external plugin state change", func() bool {
						p := file.themes.published.Load()
						return p != nil && p.Dark != nil && p.Catalog.Dark.Valid == enabled &&
							(p.Dark.Slot.Variables[owner] != nil) == enabled && (p.Dark.Slot.ID == tc.selection) == enabled
					})
				}
			}
		})
	}
}
