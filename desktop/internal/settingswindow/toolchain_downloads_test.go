package settingswindow

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// platformAbsolute joins parts under a filesystem root that filepath.IsAbs accepts on the
// running platform: a bare separator is not absolute on Windows without a volume.
func platformAbsolute(parts ...string) string {
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	return filepath.Join(append([]string{root}, parts...)...)
}

// downloadLoader offers three builds in Core's order: release line 3 from two vendors, then
// line 2. The ready snapshot has Beta's build of line 3 installed.
func downloadLoader() *runtimePrepareLoader {
	initial := fixtureSnapshot()
	tool := &initial.Tools[0]
	tool.PluginID = "dev.lithe.test.releases"
	tool.PluginName = "Compiler Tools"
	tool.Effective = tool.Automatic
	for _, offer := range []struct{ id, vendor, release, version string }{
		{"alpha-3", "Alpha", "3", "3.0"}, {"beta-3", "Beta", "3", "3.0.1"}, {"alpha-2", "Alpha", "2", "2.0"},
	} {
		tool.Downloads = append(tool.Downloads, toolchain.Download{PluginID: tool.PluginID, ToolDownload: core.ToolDownload{
			Approval: "review-" + offer.id, Vendor: offer.vendor, Release: offer.release,
			ManagedRuntimeDependency: core.ManagedRuntimeDependency{
				ID: offer.id, Tool: tool.ID, Version: offer.version, Arch: "arm64",
				URL: "https://example.invalid/releases/" + offer.id + ".zip", SHA256: strings.Repeat("a1", 32),
			},
		}})
	}
	ready := fixtureSnapshot()
	ready.Tools[0].PluginID, ready.Tools[0].PluginName = tool.PluginID, tool.PluginName
	ready.Tools[0].Effective = ready.Tools[0].Automatic
	ready.Tools[0].Downloads = append([]toolchain.Download(nil), tool.Downloads...)
	ready.Tools[0].Downloads[1].InstalledHome = "/managed/compiler-3"
	ready.Tools[0].Installations = append(ready.Tools[0].Installations, core.ToolchainInstallation{Home: "/managed/compiler-3", Version: "3.0.1", Provider: "host:system"})
	ready.Tools[0].ManagedRuntimeHomes = []string{"/managed/compiler-3"}
	return &runtimePrepareLoader{fakeToolchainLoader: fakeToolchainLoader{snapshot: initial, saved: make(chan []toolchain.Edit, 1)}, ready: ready}
}

func TestToolDownloadLinesGroupAdjacentReleases(t *testing.T) {
	downloads := downloadLoader().snapshot.Tools[0].Downloads
	downloads = append(downloads, toolchain.Download{PluginID: "other", ToolDownload: core.ToolDownload{ManagedRuntimeDependency: core.ManagedRuntimeDependency{ID: "plain", Version: "2.0"}}})
	var got []string
	for _, line := range toolDownloadLines(downloads) {
		got = append(got, fmt.Sprint(line.label, line.downloads))
	}
	if want := []string{"3[0 1]", "2[2]", "2.0[3]"}; !slices.Equal(got, want) {
		t.Fatalf("lines = %v, want %v", got, want)
	}
	if got := toolDownloadVendorLabel(&downloads[3]); got != "plain  2.0  " {
		t.Fatalf("unlabelled vendor = %q", got)
	}
}

func TestToolchainDownloadSourcesDistinguishSameVersion(t *testing.T) {
	tool := downloadLoader().ready.Tools[0]
	first := &tool.Downloads[0]
	first.ID, first.Version, first.InstalledHome = "alternate-3", "3.0", "/managed/other"
	tool.ManagedRuntimeHomes = append(tool.ManagedRuntimeHomes, first.InstalledHome)
	for _, choice := range tool.Downloads[:2] {
		if got := toolchainInstallationSource(i18n.English, &tool, choice.InstalledHome, "host:system"); got != choice.ID {
			t.Fatalf("source = %q, want %q", got, choice.ID)
		}
	}
}

func TestToolchainDownloadDialogChoosesReleaseAndVendor(t *testing.T) {
	loader := downloadLoader()
	w, d := toolchainWindow(t, loader)
	offers := loader.snapshot.Tools[0].Downloads
	open := i18n.SharedFormat(i18n.English, "desktop.toolDownloads.open", map[string]string{"tool": toolchainName(&loader.snapshot.Tools[0])})
	download := en("desktop.toolDownloads.download")
	d.click(open)
	d.until("the newest release from the first vendor", func() bool {
		return d.has(download) && d.wrapped(offers[0].URL) && d.text(toolDownloadVendorLabel(&offers[0]))
	})
	d.click(en("desktop.toolDownloads.version"))
	d.click("2")
	d.until("the older release", func() bool { return d.wrapped(offers[2].URL) })
	d.click(en("ui.cancel"))
	d.until("dialog dismissed", func() bool { return w.toolchains.review == nil && !d.has(download) })
	if loader.prepared.Load() || w.toolchains.preparingRuntime {
		t.Fatal("cancelling started an installation")
	}
	d.chooseToolchain("/fixture/compiler")
	d.click(open)
	d.until("dialog reopened on the newest release", func() bool { return d.has(download) && d.wrapped(offers[0].URL) })
	d.click(en("desktop.toolDownloads.vendor"))
	d.click(toolDownloadVendorLabel(&offers[1]))
	d.until("the second vendor's archive and checksum", func() bool {
		return d.wrapped(offers[1].URL) && d.wrapped(strings.Repeat("a1", 32))
	})
	// The location is required: nothing downloads until one is chosen.
	d.click(download)
	d.pump()
	if loader.prepared.Load() || w.toolchains.preparingRuntime {
		t.Fatal("downloaded without a location")
	}
	d.click(en("desktop.toolDownloads.locationOptions"))
	d.click(en("desktop.toolDownloads.locationManaged"))
	d.until("managed location chosen", func() bool { return w.toolchains.review != nil && w.toolchains.review.managed })
	d.click(download)
	d.until("installed version listed", func() bool { return !w.toolchains.preparingRuntime && d.has("/managed/compiler-3") })
	if choice := loader.choice.Load(); choice == nil || choice.Approval != "review-beta-3" || choice.Target != "" || w.toolchains.current().wanted(fixtureTool) != "/fixture/compiler" {
		t.Fatalf("download did not preserve the current selection: %+v", choice)
	}
	d.chooseToolchain("/managed/compiler-3")
	if len(loader.saved) != 0 {
		t.Fatal("download or selection wrote without Apply")
	}
	d.applyBuild()
	select {
	case edits := <-loader.saved:
		if len(edits) != 1 || edits[0].Pin == nil || edits[0].Pin.Version != "3.0.1" || edits[0].Pin.Home != "/managed/compiler-3" {
			t.Fatalf("saved %+v", edits)
		}
	default:
		t.Fatal("no applied pin")
	}
}

func TestToolchainDownloadIntoChosenFolderAddsAndChoosesIt(t *testing.T) {
	loader := downloadLoader()
	w, d := toolchainWindow(t, loader)
	open := i18n.SharedFormat(i18n.English, "desktop.toolDownloads.open", map[string]string{"tool": toolchainName(&loader.snapshot.Tools[0])})
	download := en("desktop.toolDownloads.download")
	d.click(open)
	d.until("dialog", func() bool { return d.has(download) })
	d.click(en("desktop.toolDownloads.location"))
	d.typeText("relative/folder")
	d.until("relative folder refused", func() bool { return d.wrapped(en("desktop.toolDownloads.locationInvalid")) })
	d.click(download)
	d.pump()
	if loader.prepared.Load() {
		t.Fatal("downloaded into a relative folder")
	}
	w.toolchains.review.location = ""
	d.pump()
	d.click(en("desktop.toolDownloads.location"))
	alpha := platformAbsolute("opt", "tools", "alpha")
	d.typeText(alpha)
	d.until("absolute folder accepted", func() bool {
		return w.toolchains.review.location == alpha && !d.wrapped(en("desktop.toolDownloads.locationInvalid"))
	})
	d.pump()
	d.click(download)
	d.pump()
	d.until("the folder is checked and chosen", func() bool {
		return !w.toolchains.busy() && w.toolchains.current().wanted(fixtureTool) == alpha
	})
	if choice := loader.choice.Load(); choice == nil || choice.Target != alpha || choice.Approval != "review-alpha-3" {
		t.Fatalf("choice = %+v", choice)
	}
}

func TestToolDownloadTargetAndFolder(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	jdk := platformAbsolute("opt", "jdk")
	for input, want := range map[string]string{"": "", "relative": "", " " + jdk + string(filepath.Separator) + " ": jdk, "~/jdks/a": filepath.Join(home, "jdks", "a")} {
		got, ok := toolDownloadTarget(input)
		if got != want || ok != (want != "") {
			t.Errorf("target(%q) = %q, %v", input, got, ok)
		}
	}
	choice := toolchain.Download{ToolDownload: core.ToolDownload{Vendor: "Microsoft Build of OpenJDK", ManagedRuntimeDependency: core.ManagedRuntimeDependency{Version: "21.0.13.1"}}}
	if got := toolDownloadFolder(&choice); got != "microsoft-build-of-openjdk-21.0.13.1" {
		t.Errorf("folder = %q", got)
	}
}
