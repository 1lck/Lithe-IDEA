package settingswindow

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/app"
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

func TestToolchainDownloadBrowseDirectory(t *testing.T) {
	type reportedSetting struct {
		operation string
		err       error
	}
	openDownloadModal := func(t *testing.T, opts Options) (*runtimePrepareLoader, *window, *windowDriver) {
		t.Helper()
		loader := downloadLoader()
		opts.Toolchains = loader
		w := newWindow(NewController(opts), Values{})
		w.sess.page = pageToolchains
		d := openWindow(t, w)
		d.until("the toolchains to load", func() bool { return w.toolchains.current().loaded && w.toolchains.view.ready })
		d.pump()
		open := i18n.SharedFormat(i18n.English, "desktop.toolDownloads.open", map[string]string{"tool": toolchainName(&loader.snapshot.Tools[0])})
		d.click(open)
		d.until("download modal open", func() bool {
			return w.toolchains.review != nil && d.has(en("desktop.toolDownloads.download")) && d.has(en("desktop.pluginSettings.browse"))
		})
		return loader, w, d
	}

	t.Run("success sets parent and suggested folder without reporting error", func(t *testing.T) {
		var mu sync.Mutex
		var settingsErrs []reportedSetting
		var marketErrs []error
		loader, w, d := openDownloadModal(t, Options{
			SettingsError: func(operation string, err error) {
				mu.Lock()
				settingsErrs = append(settingsErrs, reportedSetting{operation: operation, err: err})
				mu.Unlock()
			},
			MarketplaceError: func(err error) {
				mu.Lock()
				marketErrs = append(marketErrs, err)
				mu.Unlock()
			},
		})
		parent := t.TempDir()
		if err := d.driver.QueueOpenDirectory(parent, nil); err != nil {
			t.Fatal(err)
		}
		d.click(en("desktop.pluginSettings.browse"))
		wantLocation := filepath.Join(parent, toolDownloadFolder(&loader.snapshot.Tools[0].Downloads[0]))
		d.until("browsed location applied", func() bool {
			return w.toolchains.review != nil && w.toolchains.review.location == wantLocation
		})
		if w.toolchains.review.parent != parent || w.toolchains.review.managed {
			t.Fatalf("review = %+v, want parent %q and managed=false", w.toolchains.review, parent)
		}
		mu.Lock()
		defer mu.Unlock()
		if w.toolchains.failed != nil || len(settingsErrs) != 0 || len(marketErrs) != 0 {
			t.Fatalf("unexpected error: failed=%v settings=%v market=%v", w.toolchains.failed, settingsErrs, marketErrs)
		}
	})

	t.Run("cancel leaves location unchanged and reports no failure", func(t *testing.T) {
		var mu sync.Mutex
		var settingsErrs []reportedSetting
		var marketErrs []error
		_, w, d := openDownloadModal(t, Options{
			SettingsError: func(operation string, err error) {
				mu.Lock()
				settingsErrs = append(settingsErrs, reportedSetting{operation: operation, err: err})
				mu.Unlock()
			},
			MarketplaceError: func(err error) {
				mu.Lock()
				marketErrs = append(marketErrs, err)
				mu.Unlock()
			},
		})
		if err := d.driver.QueueOpenDirectory("", app.ErrCanceled); err != nil {
			t.Fatal(err)
		}
		d.click(en("desktop.pluginSettings.browse"))
		d.until("directory picker invoked", func() bool {
			_, ok := d.driver.LastOpenDirectoryRequest()
			return ok
		})
		d.pump()
		if w.toolchains.review.parent != "" || w.toolchains.review.location != "" {
			t.Fatalf("cancel modified review: %+v", w.toolchains.review)
		}
		mu.Lock()
		defer mu.Unlock()
		if w.toolchains.failed != nil || len(settingsErrs) != 0 || len(marketErrs) != 0 {
			t.Fatalf("cancel recorded failure: failed=%v settings=%v market=%v", w.toolchains.failed, settingsErrs, marketErrs)
		}
	})

	t.Run("non-cancel error records failure and reports via SettingsError", func(t *testing.T) {
		var mu sync.Mutex
		var settingsErrs []reportedSetting
		var marketErrs []error
		_, w, d := openDownloadModal(t, Options{
			SettingsError: func(operation string, err error) {
				mu.Lock()
				settingsErrs = append(settingsErrs, reportedSetting{operation: operation, err: err})
				mu.Unlock()
			},
			MarketplaceError: func(err error) {
				mu.Lock()
				marketErrs = append(marketErrs, err)
				mu.Unlock()
			},
		})
		pickerErr := errors.New("picker unavailable")
		if err := d.driver.QueueOpenDirectory("", pickerErr); err != nil {
			t.Fatal(err)
		}
		d.click(en("desktop.pluginSettings.browse"))
		d.until("directory picker failure recorded", func() bool {
			return w.toolchains.failed != nil
		})
		if !errors.Is(w.toolchains.failed, pickerErr) {
			t.Fatalf("toolchains.failed = %v, want %v", w.toolchains.failed, pickerErr)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(settingsErrs) != 1 || settingsErrs[0].operation != "toolchain_download_directory_pick" || !errors.Is(settingsErrs[0].err, pickerErr) {
			t.Fatalf("SettingsError calls = %+v, want 1 toolchain_download_directory_pick with %v", settingsErrs, pickerErr)
		}
		if len(marketErrs) != 0 {
			t.Fatalf("unexpected MarketplaceError fallback calls = %v", marketErrs)
		}
	})

	t.Run("non-cancel error falls back to MarketplaceError when SettingsError is nil", func(t *testing.T) {
		var mu sync.Mutex
		var marketErrs []error
		_, w, d := openDownloadModal(t, Options{
			MarketplaceError: func(err error) {
				mu.Lock()
				marketErrs = append(marketErrs, err)
				mu.Unlock()
			},
		})
		pickerErr := errors.New("picker unavailable")
		if err := d.driver.QueueOpenDirectory("", pickerErr); err != nil {
			t.Fatal(err)
		}
		d.click(en("desktop.pluginSettings.browse"))
		d.until("directory picker failure recorded", func() bool {
			return w.toolchains.failed != nil
		})
		mu.Lock()
		defer mu.Unlock()
		if len(marketErrs) != 1 || !errors.Is(marketErrs[0], pickerErr) {
			t.Fatalf("MarketplaceError calls = %v, want 1 with %v", marketErrs, pickerErr)
		}
	})
}
