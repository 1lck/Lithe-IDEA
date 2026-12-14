package settingswindow

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

func downloadLoader() *runtimePrepareLoader {
	initial := fixtureSnapshot()
	tool := &initial.Tools[0]
	tool.PluginID = "dev.lithe.test.releases"
	tool.PluginName = "Compiler Tools"
	tool.Effective = tool.Automatic
	for _, version := range []string{"2.0", "3.0"} {
		tool.Downloads = append(tool.Downloads, toolchain.Download{PluginID: tool.PluginID, ToolDownload: core.ToolDownload{Approval: "review-" + version, ManagedRuntimeDependency: core.ManagedRuntimeDependency{
			ID: "compiler-" + version[:1], Tool: tool.ID, Version: version, URL: "https://example.invalid/releases/compiler-" + version + ".zip", SHA256: strings.Repeat("a1", 32),
		}}})
	}
	ready := fixtureSnapshot()
	ready.Tools[0].PluginID, ready.Tools[0].PluginName = tool.PluginID, tool.PluginName
	ready.Tools[0].Effective = ready.Tools[0].Automatic
	ready.Tools[0].Downloads = append([]toolchain.Download(nil), tool.Downloads...)
	ready.Tools[0].Downloads[1].InstalledHome = "/managed/compiler-3"
	ready.Tools[0].Installations = append(ready.Tools[0].Installations, core.ToolchainInstallation{Home: "/managed/compiler-3", Version: "3.0", Provider: "host:system"})
	ready.Tools[0].ManagedRuntimeHomes = []string{"/managed/compiler-3"}
	return &runtimePrepareLoader{fakeToolchainLoader: fakeToolchainLoader{snapshot: initial, saved: make(chan []toolchain.Edit, 1)}, ready: ready}
}

func TestToolchainDownloadSourcesDistinguishSameVersion(t *testing.T) {
	tool := downloadLoader().ready.Tools[0]
	first := &tool.Downloads[0]
	first.ID, first.Version, first.InstalledHome = "alternate-3", "3.0", "/managed/other"
	tool.ManagedRuntimeHomes = append(tool.ManagedRuntimeHomes, first.InstalledHome)
	for _, choice := range tool.Downloads {
		if got := toolchainInstallationSource(i18n.English, &tool, choice.InstalledHome, "host:system"); got != choice.ID {
			t.Fatalf("source = %q, want %q", got, choice.ID)
		}
	}
}

func TestToolchainDownloadReviewAndExplicitSelection(t *testing.T) {
	loader := downloadLoader()
	w, d := toolchainWindow(t, loader)
	button := en("desktop.toolDownloads.download")
	install := en("desktop.marketplace.install")
	d.clickHit(d.first(button))
	d.until("review of the first release", func() bool { return d.has(install) && d.wrapped(loader.snapshot.Tools[0].Downloads[0].URL) })
	d.click(en("ui.cancel"))
	d.until("review dismissed", func() bool { return w.toolchains.review == nil && !d.has(install) })
	if loader.prepared.Load() || w.toolchains.preparingRuntime {
		t.Fatal("cancelling started an installation")
	}
	d.chooseToolchain("/fixture/compiler")
	d.click(button)
	d.until("second release and checksum", func() bool {
		return d.has(install) && d.wrapped(loader.snapshot.Tools[0].Downloads[1].URL) && d.wrapped(strings.Repeat("a1", 32))
	})
	d.click(install)
	d.until("installed version listed", func() bool { return !w.toolchains.preparingRuntime && d.has("/managed/compiler-3") })
	if choice := loader.choice.Load(); choice == nil || choice.Approval != "review-3.0" || w.toolchains.current().wanted(fixtureTool) != "/fixture/compiler" {
		t.Fatalf("download did not preserve the current selection: %+v", choice)
	}
	d.chooseToolchain("/managed/compiler-3")
	if len(loader.saved) != 0 {
		t.Fatal("download or selection wrote without Apply")
	}
	d.applyBuild()
	select {
	case edits := <-loader.saved:
		if len(edits) != 1 || edits[0].Pin == nil || edits[0].Pin.Version != "3.0" || edits[0].Pin.Home != "/managed/compiler-3" {
			t.Fatalf("saved %+v", edits)
		}
	default:
		t.Fatal("no applied pin")
	}
}
