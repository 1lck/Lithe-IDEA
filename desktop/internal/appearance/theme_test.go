package appearance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestThemeSharedFixtureAndPluginDiscovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	data, err := os.ReadFile(contractfixture.CoreFixture("application/theme-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Request  core.ThemeInput
		Expected map[string]string
	}
	if err = json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	client := core.NewClient()
	catalog, err := client.ResolveTheme(ctx, f.Request)
	if err != nil {
		t.Fatal(err)
	}
	if !catalog.Dark.Valid || catalog.Active != "dark" || len(catalog.ColorIDs) == 0 || len(catalog.SyntaxIDs) == 0 {
		t.Fatalf("catalog: %v", catalog.Dark.Diagnostics)
	}
	for key, want := range f.Expected {
		if got := catalog.Dark.Colors[key]; got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
	slot, err := Compile(catalog.Dark)
	if err != nil {
		t.Fatal(err)
	}
	if got := slot.Syntax.Style(syntax.Intern("keyword")).Foreground; got != 0xff8800 {
		t.Fatalf("keyword = %x", got)
	}
	if got := slot.ANSI[1]; got != [3]uint8{219, 108, 108} {
		t.Fatalf("ANSI red = %v", got)
	}
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/manifest/themes.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	const owner = "dev.lithe.test.themes"
	installed, err := client.InstalledContributionsOf(ctx, []core.InstalledPluginManifest{{PluginID: owner, Manifest: manifest}})
	if err != nil || len(installed.Plugins) != 1 || len(installed.Rejected) != 0 || len(installed.Plugins[0].Contributes) == 0 {
		t.Fatalf("contributions %v %v", installed, err)
	}
	input := core.ThemeInput{Config: core.ThemeConfig{DarkTheme: "plugin:" + owner + ":dusk"}, Plugins: []core.ThemePlugin{{PluginID: owner, Contributes: installed.Plugins[0].Contributes}}}
	result, err := client.ResolveTheme(ctx, input)
	if err != nil || !result.Dark.Valid || result.Dark.Variables[owner]["--lithe-plugin-badge"] != "#FFCC00" {
		t.Fatalf("unexpected plugin color: %v %v", result.Dark.Variables, err)
	}
}

func TestThemeConditionalWriteAndPathContainment(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	root := filepath.Join(t.TempDir(), "preferences")
	s, err := Read(ctx, root, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read created directory: %v", err)
	}
	command := core.ThemeCommand{Operation: "create", ID: "dawn", Slot: "light"}
	plan, err := core.NewClient().PlanThemeEdit(ctx, s.Input, command, nil)
	if err != nil || !plan.OK {
		t.Fatalf("create: %v %v", plan.Diagnostics, err)
	}
	if err = s.Write(ctx, plan, nil); err != nil {
		t.Fatal(err)
	}
	if err = s.Write(ctx, plan, nil); !errors.Is(err, configfile.ErrConflict) {
		t.Fatalf("create overwrote a newer file: %v", err)
	}
	s, err = Read(ctx, root, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	edit, err := core.NewClient().PlanThemeEdit(ctx, s.Input, core.ThemeCommand{Operation: "override", Key: "ui.primary", Value: "#F80"}, nil)
	if err != nil || !edit.OK {
		t.Fatalf("override: %v %v", edit.Diagnostics, err)
	}
	if err = os.WriteFile(filepath.Join(root, "theme.overrides.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.Write(ctx, edit, nil); !errors.Is(err, configfile.ErrConflict) {
		t.Fatalf("no conflict: %v", err)
	}
	plan.Target = "../escape.json"
	if err = s.Write(ctx, plan, nil); !errors.Is(err, configfile.ErrTarget) {
		t.Fatalf("unsafe target: %v", err)
	}
}

func TestThemeCreateRechecksDirectoryBudgetBeforeWriting(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	root := t.TempDir()
	s, err := Read(ctx, root, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := core.NewClient().PlanThemeEdit(ctx, s.Input, core.ThemeCommand{Operation: "create", ID: "dawn"}, nil)
	if err != nil || !plan.OK {
		t.Fatalf("create plan: %v %v", plan.Diagnostics, err)
	}
	// Non-theme files can fill the directory between planning and saving.
	dir := filepath.Join(root, s.Plan.Directory)
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := range s.Plan.MaxEntries {
		if err = os.WriteFile(filepath.Join(dir, strconv.Itoa(i)+".tmp"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Write(ctx, plan, nil); err == nil {
		t.Fatal("created a theme that makes the next directory scan fail")
	}
	if _, err = os.Stat(filepath.Join(root, plan.Target)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected publication: %v", err)
	}
	if _, err = Read(ctx, root, nil, nil, false); err != nil {
		t.Fatalf("previous catalog must remain readable: %v", err)
	}
}

func TestThemeWatchKeepsLastGoodOnMalformedAtomicReplaceAndRecovers(t *testing.T) {
	root := t.TempDir()
	prefs := store.At(root)
	if err := prefs.Save("settings.json", Preferences{Mode: "dark", Config: core.ThemeConfig{DarkTheme: "custom:one"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "themes"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := prefs.WriteFile("themes/one.json", []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	const first = `{"version":1,"id":"one","name":"One","type":"dark","syntax":{"keyword":"#123456"}}`
	const next = `{"version":1,"id":"one","name":"One","type":"dark","syntax":{"keyword":"#AABBCC"}}`
	write(first)
	changed := make(chan struct{}, 1)
	runtime := Start(root, func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, nil)
	defer func() {
		runtime.Close()
		select {
		case <-runtime.Done():
		case <-time.After(3 * time.Second):
			t.Error("theme worker did not exit")
		}
	}()
	wait := func(valid bool, color syntax.Color) *Publication {
		t.Helper()
		deadline := time.NewTimer(6 * time.Second)
		defer deadline.Stop()
		for {
			p := runtime.Load()
			if p != nil && p.Failure != nil {
				t.Fatal(p.Failure)
			}
			if p != nil && p.Dark != nil && p.Catalog.Dark.Valid == valid && p.Dark.Syntax.Match("keyword").Foreground == color {
				return p
			}
			select {
			case <-changed:
			case <-deadline.C:
				t.Fatalf("theme notification timed out, want %v %x", valid, color)
			}
		}
	}
	original := wait(true, 0x123456)
	write("{")
	broken := wait(false, 0x123456)
	if broken.Dark != original.Dark || len(broken.Catalog.Dark.Diagnostics) == 0 {
		t.Fatal("invalid file replaced the last valid palette")
	}
	// Previewing the fallback (or moving through several cards) must
	// not discard the last good colors of the saved, now broken file.
	for _, id := range []string{"default-dark", "midnight"} {
		s := core.ThemeConfig{DarkTheme: id}
		runtime.Preview(&s, "dark")
		deadline := time.NewTimer(5 * time.Second)
		for runtime.Load().Dark.Slot.ID != id {
			select {
			case <-changed:
			case <-deadline.C:
				t.Fatalf("preview for %s did not arrive", id)
			}
		}
		deadline.Stop()
	}
	runtime.Preview(nil, "")
	restored := wait(false, 0x123456)
	if restored.Dark != original.Dark || restored.Catalog.Dark.Requested != "custom:one" {
		t.Fatal("cancelling a preview lost the last good theme")
	}
	write(next)
	final := wait(true, 0xaabbcc)
	if final.Dark == original.Dark || final.Revision <= broken.Revision || final.Light != original.Light {
		t.Fatal("expected just the changed slot to receive a new palette")
	}
}

func TestThemeWritesLeaveInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	prefs, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, cmd := range []core.ThemeCommand{{Operation: "create", ID: "customtest"}, {Operation: "override", Key: "ui.primary", Value: "#FB9"}, {Operation: "delete", ID: "customtest"}} {
		sources, err := Read(ctx, prefs.Dir(), nil, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		edit, err := core.NewClient().PlanThemeEdit(ctx, sources.Input, cmd, nil)
		if err != nil || !edit.OK {
			t.Fatalf("%v: %v %v", cmd, edit.Diagnostics, err)
		}
		installedpackagetest.Outside(t, filepath.Join(prefs.Dir(), edit.Target))
		if err = sources.Write(ctx, edit, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestThemeWatchFiltersTemporaryNamesAndDiscardsRevokedPluginPalettes(t *testing.T) {
	if themeFileChanged([]string{"state.json.tmp", ".test.json", "~output.json", "theme.swp"}) || !themeFileChanged([]string{"backup", "studio.json"}) {
		t.Fatal("temporary files or final rename classified incorrectly")
	}
	old := &Publication{plugins: []core.ThemePlugin{{PluginID: "com.example.palette"}}, Dark: &Snapshot{Slot: core.ThemeSlot{Dark: true, Valid: true, Requested: "custom:night"}}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	catalog, err := core.NewClient().ResolveTheme(ctx, core.ThemeInput{Config: core.ThemeConfig{DarkTheme: "custom:night"}})
	if err != nil {
		t.Fatal(err)
	}
	current := &Publication{Catalog: catalog}
	if err := compile(current, old); err != nil {
		t.Fatal(err)
	}
	if current.Dark == old.Dark || current.Dark.Slot.Valid || current.Dark.Slot.ID != "default-dark" {
		t.Fatal("palette from a removed provider survived a broken dependent")
	}
}

// A window sharing the directory can disable a plugin while the single-file
// startup reader is waiting for the filesystem.
func TestThemeLiveInventorySupersedesInitialRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	changed := make(chan struct{}, 1)
	runtime := Start(t.TempDir(), func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}, func(ctx context.Context) []core.ThemePlugin {
		close(started)
		select {
		case <-ctx.Done():
			return nil
		case <-release:
			return []core.ThemePlugin{{PluginID: "dev.lithe.test.stale"}}
		}
	})
	defer func() {
		runtime.Close()
		select {
		case <-runtime.Done():
		case <-time.After(3 * time.Second):
			t.Error("theme worker did not exit")
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	runtime.SetPlugins(nil)
	close(release)
	select {
	case <-changed:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if p := runtime.Load(); p == nil || p.Failure != nil || len(p.plugins) != 0 || len(runtime.Plugins()) != 0 {
		t.Fatal("startup scan replaced the newer empty inventory")
	}
}

func TestRegisteredThemesFollowTheDeclaredOnesUntilWithdrawn(t *testing.T) {
	runtime := Start(t.TempDir(), func() {}, nil)
	defer runtime.Close()
	runtime.SetPlugins([]core.ThemePlugin{{PluginID: "dev.lithe.test.declared"}})
	first := runtime.Register(core.ThemePlugin{PluginID: "dev.lithe.test.first"})
	second := runtime.Register(core.ThemePlugin{PluginID: "dev.lithe.test.second"})
	owners := func() []string {
		var ids []string
		for _, plugin := range runtime.Plugins() {
			ids = append(ids, plugin.PluginID)
		}
		return ids
	}
	if got := owners(); !slices.Equal(got, []string{"dev.lithe.test.declared", "dev.lithe.test.first", "dev.lithe.test.second"}) {
		t.Fatalf("themes come from %v", got)
	}
	first()
	first()
	runtime.SetPlugins(nil)
	if got := owners(); !slices.Equal(got, []string{"dev.lithe.test.second"}) {
		t.Fatalf("after a withdrawal and a reload the themes come from %v", got)
	}
	second()
	if got := owners(); len(got) != 0 {
		t.Fatalf("withdrawn themes of %v are still offered", got)
	}
}
