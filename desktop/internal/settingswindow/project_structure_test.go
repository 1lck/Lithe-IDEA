package settingswindow

import (
	"errors"
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func structureFixture(t testing.TB, adjust ...func(*core.SourceSettingsSnapshot)) (*window, *windowDriver, *nativeFormFixture, *scopedToolchainLoader) {
	t.Helper()
	source := moduleFormSource(t, adjust...)
	c := nativeFormWindow(t, source, i18n.English, "dark").ctrl
	snapshot := fixtureSnapshot()
	snapshot.Tools[0].Category = "runtime"
	snapshot.Tools = append(snapshot.Tools, toolchain.Tool{ID: "private", DisplayName: "Provider runtime", Audience: "plugin", Category: "runtime"})
	loader := &scopedToolchainLoader{fakeToolchainLoader{snapshot: snapshot, saved: make(chan []toolchain.Edit, 2)}}
	c.opts.Toolchains = loader
	w := newStructureWindow(c, Values{Theme: "dark"})
	d := openWindow(t, w, func(cfg *app.Config) { cfg.Width, cfg.Height = 1080, 740 })
	d.until("project structure and project SDK list", func() bool {
		return d.has("Compiler settings") && w.toolchains.current().loaded && !w.toolchains.busy()
	})
	return w, d, source, loader
}

func TestProjectStructureStartsOnTheProjectAndReadsOnlyTheChosenForm(t *testing.T) {
	w, d, source, _ := structureFixture(t)
	if w.toolchains.scope != scopeProject || !d.text("Project Structure") || !d.text("fixture") || !d.text("Compiler") || d.text("Provider runtime") || source.reads.Load() != 0 {
		t.Fatalf("wrong project details or premature provider invocation, scope %q, reads %d", w.toolchains.scope, source.reads.Load())
	}
	d.click("SDKs")
	d.until("platform SDKs", func() bool { return w.toolchains.scope == scopeGlobal })
	d.click("Compiler settings")
	d.until("module tree", func() bool { return d.has("app") })
	d.click("app")
	d.pump()
	d.click("Dependencies")
	d.pump()
	d.click("Export one.zip")
	d.pump()
	p := w.pluginSettings.sources
	if len(p.pending) != 1 {
		t.Fatalf("editing the module made %d drafts", len(p.pending))
	}
	d.click("Project")
	d.pump()
	d.click("Compiler settings")
	d.pump()
	if !d.has("one.zip") || len(p.pending) != 1 || source.reads.Load() != 1 || len(source.saves) > 0 {
		t.Fatal("navigation reissued a provider action, discarded the selection or published a draft")
	}
	d.click(i18n.Shared(i18n.English, "desktop.buildSettings.apply"))
	d.until("publication and readback", func() bool { return p.saved && len(p.pending) == 0 })
	if len(source.saves) != 1 || w.sess.finished.Load() {
		t.Fatal("Apply should save exactly once and leave Project Structure open")
	}
}

func TestProjectStructureSDKAndNativeDraftConflictStayOpen(t *testing.T) {
	w, d, source, loader := structureFixture(t)
	w.toolchains.current().choose(fixtureTool, "/fixture/compiler")
	d.click("Compiler settings")
	d.until("module tree", func() bool { return d.has("app") })
	d.click("app")
	d.pump()
	d.click("Dependencies")
	d.pump()
	d.click("Export one.zip")
	d.pump()
	p := w.pluginSettings.sources
	source.failure = configfile.ErrConflict
	d.click(w.text.Settings.OK)
	d.until("conflict", func() bool { return errors.Is(p.failed, configfile.ErrConflict) })
	if w.sess.finished.Load() || len(p.pending) != 1 || !p.stale || len(loader.saved) != 0 || w.toolchains.drafts(scopeProject) != 1 {
		t.Fatal("failed native publication closed the window, advanced to the SDK or dropped a draft")
	}
}

func TestProjectStructureSDKOnlyWritesChosenProject(t *testing.T) {
	w, d, source, loader := structureFixture(t)
	w.toolchains.current().choose(fixtureTool, "/fixture/compiler")
	d.pump()
	d.click(i18n.Shared(i18n.English, "desktop.buildSettings.apply"))
	d.until("SDK pin to finish", func() bool { return len(loader.saved) == 1 && !w.apply.active() })
	if source.reads.Load() != 0 || len(source.saves) != 0 || w.sess.finished.Load() {
		t.Fatal("SDK change ran an unrelated editor or closed the dialog")
	}
	if edits := <-loader.saved; len(edits) != 1 || edits[0].Tool != fixtureTool {
		t.Fatalf("wrong SDK edits %#v", edits)
	}
}

func TestProjectStructureKeepsBuildFilesWithTheirOwnTools(t *testing.T) {
	compiler := &core.PluginSettingPage{CompilerID: "fictional"}
	action := core.PluginSettingAction{Page: compiler, SourceEditor: &core.PluginSourceEditorDeclaration{BuildSystemID: "builder"}}
	if structureAction(action) {
		t.Fatal("a build provider's compiler action leaked into Project Structure")
	}
	action.SourceEditor = &core.PluginSourceEditorDeclaration{LanguageID: "fictional"}
	if !structureAction(action) {
		t.Fatal("missing language compiler page")
	}
	action.SourceEditor = nil
	if structureAction(action) {
		t.Fatal("a plain setting action is not a source editor")
	}
}

func openLargeModuleTree(t testing.TB) (*window, *windowDriver) {
	t.Helper()
	w, d, _, _ := structureFixture(t, func(s *core.SourceSettingsSnapshot) {
		var module core.SettingsSource
		count := 0
		for _, source := range s.Sources {
			if source.Group == "modules" {
				count++
			}
			if source.ID == "core" {
				module = source
			}
		}
		if module.ID == "" {
			t.Fatal("missing module fixture")
		}
		for i := count; i < 1000; i++ {
			module.ID = fmt.Sprintf("module%04d", i)
			module.Title = module.ID
			module.Path = module.ID + ".build"
			module.Revision = "missing"
			s.Sources = append(s.Sources, module)
		}
	})
	d.click("Compiler settings")
	d.until("module tree", func() bool { return d.has("core") })
	d.click("core")
	d.pump()
	if !d.text("library-1.0.zip") {
		t.Fatal("empty dependency list")
	}
	return w, d
}

func TestProjectStructureVirtualizesAndScrollsModules(t *testing.T) {
	w, d := openLargeModuleTree(t)
	r := d.hit("module0010").Bounds
	if len(w.pluginSettings.sources.nav) < 1000 {
		t.Fatal("missing modules")
	}
	if hit, ok := d.find("module0999"); ok {
		t.Fatalf("last module allocated outside viewport at %v, %d hits", hit.Bounds, len(d.driver.Snapshot().Hits))
	}
	if err := d.driver.Scroll(gfx.ScrollEvent{X: r.X + r.Width/2, Y: r.Y + r.Height/2, DeltaY: 240, Precise: true}); err != nil {
		t.Fatal(err)
	}
	d.pump()
	if next := d.hit("module0010").Bounds; next.Y >= r.Y {
		t.Fatalf("no scrolling, before %v after %v", r, next)
	}
	if !d.text("library-1.0.zip") {
		t.Fatal("scroll lost the selected module")
	}
}
