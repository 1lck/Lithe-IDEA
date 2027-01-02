package pluginservice

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type testBundle struct {
	index []byte
	dir   string
	data  []byte
}

func bundleFixture(t *testing.T, id, version string) testBundle {
	t.Helper()
	dir := t.TempDir()
	public := contractfixture.SignedPlugin(t, dir, id, version)
	tree, err := plugininstall.InspectInstalled(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	pin := hashHex([]byte(packageLines(tree.Files, "")))
	catalog := nativeCatalog{keys: map[string]string{"test-v1": hex.EncodeToString(public)}, releases: []nativeRelease{{id, version, "test-v1", pin}}}
	if err := catalog.verify(NativeSource{PluginID: id, Package: dir}, version, pin, tree); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	if err := writer.AddFS(os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	b := bundleFiles(t, id, version, archive.Bytes())
	return b.pinned(t, catalog)
}

func (b testBundle) pinned(t *testing.T, catalog nativeCatalog) testBundle {
	t.Helper()
	var entries []plugininstall.Bundle
	if err := json.Unmarshal(b.index, &entries); err != nil {
		t.Fatal(err)
	}
	for _, release := range catalog.releases {
		pin := plugininstall.Bundle{ID: release.id, Version: release.version, KeyID: release.keyID, PublicKey: catalog.keys[release.keyID], TreeSHA256: release.treeSHA256}
		if release.version == entries[0].Version {
			pin.SHA256, pin.Archive = entries[0].SHA256, entries[0].Archive
			entries[0] = pin
		} else {
			pin.UpdateOnly = true
			entries = append(entries, pin)
		}
	}
	var err error
	b.index, err = json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func bundleFiles(t *testing.T, id, version string, data []byte) testBundle {
	t.Helper()
	index, err := json.Marshal([]plugininstall.Bundle{{ID: id, Version: version, SHA256: hashHex(data), Archive: "0.zip"}})
	if err != nil {
		t.Fatal(err)
	}
	b := testBundle{index: index, dir: t.TempDir(), data: data}
	b.write(t, data)
	return b
}

func (b testBundle) write(t *testing.T, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(b.dir, "0.zip"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (b testBundle) install(ctx context.Context, s *Service) error {
	d, err := readDistribution(b.index, os.DirFS(b.dir))
	if err != nil {
		return err
	}
	s.distribution = d
	return s.InstallBundled(ctx)
}

func openBundleService(t *testing.T, root string) *Service {
	t.Helper()
	service, err := Open(core.NewClient(), store.At(filepath.Join(root, ".prefs")), root)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestBundledPluginsLeaveInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	root, err := pluginpkg.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, root)
	const id = "dev.lithe.test.bundled"
	files := bundleFixture(t, id, "1.0.0")
	defer installedpackagetest.Record(t, files.dir).Unchanged(t)
	s := openBundleService(t, root)
	if err := files.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	entries, err := s.CurrentInstalled(ctx)
	if err != nil || len(entries) != 1 || !entries[0].Enabled || entries[0].Installed.ID != id {
		t.Fatalf("initial inventory: %+v, %v", entries, err)
	}
	record, ok, err := s.Manager.Approval(id, "1.0.0")
	if err != nil || !ok || record.Source != plugintrust.Bundled || record.ArchiveSHA256 != hashHex(files.data) || record.ContentDigest == "" {
		t.Fatalf("distribution receipt: %+v, %v", record, err)
	}
	if plugintrust.Decide(record, true, plugintrust.Request{Source: plugintrust.Marketplace, ArchiveSHA256: record.ArchiveSHA256, ContentDigest: record.ContentDigest}).Reuse {
		t.Fatal("bundled receipt approved a marketplace install")
	}
	if err := s.Disable(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	next := bundleFixture(t, id, "2.0.0")
	s = openBundleService(t, root)
	if err := next.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	entries, err = s.CurrentInstalled(ctx)
	if err != nil || len(entries) != 1 || entries[0].Enabled || entries[0].Installed.Version != "2.0.0" {
		t.Fatalf("host upgrade must update a disabled plugin and keep it off: %+v, %v", entries, err)
	}
	if err := s.Uninstall(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	s = openBundleService(t, root)
	if err := next.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	if entries, err := s.Manager.Installed(); err != nil || len(entries) != 0 {
		t.Fatalf("uninstall did not persist: %+v, %v", entries, err)
	}
	if _, found, err := s.Manager.Approval(id, "1.0.0"); err != nil || found {
		t.Fatalf("uninstalled receipt: found=%v err=%v", found, err)
	}
	// A deliberate reinstall remains possible.
	plan, err := s.Installer.Prepare(ctx, plugininstall.Request{Root: root, ArchivePath: filepath.Join(next.dir, "0.zip"), Source: plugintrust.Disk})
	if err != nil {
		t.Fatal(err)
	}
	if out := s.CommitInstall(ctx, nil, plan, nil); !out.Installed || !out.Enabled {
		t.Fatalf("manual reinstall: %+v", out)
	}
}

func TestBundledExistingAndManuallyDeleted(t *testing.T) {
	const id = "dev.lithe.test.existing"
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, existing := range []bool{false, true} {
		root := t.TempDir()
		s := openBundleService(t, root)
		if existing {
			dir := filepath.Join(root, id, "1.0.0")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			contractfixture.SignedPlugin(t, dir, id, "1.0.0")
		}
		files := bundleFixture(t, id, "2.0.0")
		if err := files.install(ctx, s); err != nil {
			t.Fatal(err)
		}
		entries, err := pluginpkg.List(root)
		if err != nil || len(entries) != 1 || (existing && entries[0].Version != "1.0.0") {
			t.Fatalf("existing=%v: %+v %v", existing, entries, err)
		}
		if err := os.RemoveAll(filepath.Join(root, id)); err != nil {
			t.Fatal(err)
		}
		if err := bundleFixture(t, id, "3.0.0").install(ctx, openBundleService(t, root)); err != nil {
			t.Fatal(err)
		}
		if entries, err := pluginpkg.List(root); err != nil || len(entries) != 0 {
			t.Fatalf("manual deletion reversed: %+v %v", entries, err)
		}
	}
}

func TestBundledMarketplaceRestore(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const id = "dev.lithe.test.restore"
	files := bundleFixture(t, id, "1.0.0")
	s := openBundleService(t, t.TempDir())
	if err := files.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := s.Uninstall(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	s = openBundleService(t, s.Root)
	if err := files.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	catalog := s.BundledCatalog()
	if len(catalog) != 1 || !catalog[0].Bundled || catalog[0].ID != id || catalog[0].Availability.DownloadURL != "" || catalog[0].Availability.Version != "1.0.0" {
		t.Fatal("missing offline listing", catalog)
	}
	if entries, err := s.CurrentInstalled(ctx); err != nil || len(entries) != 0 {
		t.Fatal("listing revived plugin", entries, err)
	}
	release, err := pluginpkg.ProtectStaging(ctx, s.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := s.PrepareBundledRestore(ctx, id, "2.0.0"); !errors.Is(err, plugininstall.ErrRequest) {
		t.Fatal("unlisted version", err)
	}
	files.write(t, []byte("changed"))
	if _, err := s.PrepareBundledRestore(ctx, id, "1.0.0"); !errors.Is(err, plugininstall.ErrArchiveDigest) {
		t.Fatal("changed archive", err)
	}
	files.write(t, files.data)
	key := s.distribution.catalog.keys["test-v1"]
	s.distribution.catalog.keys["test-v1"] = hex.EncodeToString(make([]byte, 32))
	if _, err := s.PrepareBundledRestore(ctx, id, "1.0.0"); err == nil {
		t.Fatal("accepted untrusted signature")
	}
	s.distribution.catalog.keys["test-v1"] = key
	plan, err := s.PrepareBundledRestore(ctx, id, "1.0.0")
	if err != nil || !plan.NeedsApproval() || plan.Source != plugintrust.Disk {
		t.Fatal("expected local review", err)
	}
	if !s.MatchesBundledArchive(id, "1.0.0", plan.ArchiveSHA256) || s.MatchesBundledArchive(id, "1.0.0", "") || s.MatchesBundledArchive(id, "2.0.0", plan.ArchiveSHA256) || s.MatchesBundledArchive(id, "1.0.0", hashHex([]byte("other"))) {
		t.Fatal("offline origin must match the pinned archive and version")
	}
	stale, err := s.PrepareBundledRestore(ctx, id, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Installer.Discard(stale); err != nil {
			t.Error(err)
		}
	}()
	if out := s.CommitInstall(ctx, nil, plan, nil); !out.Installed || !out.Enabled || out.ApprovalErr != nil {
		t.Fatal(out)
	}
	if out := s.CommitInstall(ctx, nil, stale, nil); out.Installed || !errors.Is(out.CommitErr, pluginpkg.ErrPackageExists) {
		t.Fatal("stale restore replaced an installation", out)
	}
	if err := s.Uninstall(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.InstallBundled(ctx); err != nil {
		t.Fatal(err)
	}
	if entries, err := s.CurrentInstalled(ctx); err != nil || len(entries) != 0 {
		t.Fatal("second uninstall lost", entries, err)
	}
}

func TestBundledFailureIsRetryable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const id = "dev.lithe.test.retry"
	s := openBundleService(t, t.TempDir())
	files := bundleFixture(t, id, "1.0.0")
	good := files.data
	if err := os.Remove(filepath.Join(files.dir, "0.zip")); err != nil {
		t.Fatal(err)
	}
	if err := files.install(ctx, s); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing archive: %v", err)
	}
	files.write(t, []byte("changed"))
	if err := files.install(ctx, s); !errors.Is(err, plugininstall.ErrArchiveDigest) {
		t.Fatalf("digest mismatch: %v", err)
	}
	if err := bundleFiles(t, "dev.lithe.test.other", "1.0.0", good).install(ctx, s); err == nil {
		t.Fatal("accepted mismatched id")
	}
	if err := bundleFiles(t, id, "2.0.0", good).install(ctx, s); err == nil {
		t.Fatal("accepted mismatched version")
	}
	if entries, err := pluginpkg.List(s.Root); err != nil || len(entries) != 0 {
		t.Fatalf("invalid input published: %+v, %v", entries, err)
	}
	files.write(t, good)
	if err := files.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	if entries, err := pluginpkg.List(s.Root); err != nil || len(entries) != 1 {
		t.Fatalf("retry: %+v, %v", entries, err)
	}
}

func nativeArchive(t *testing.T, f nativeFixture) testBundle {
	t.Helper()
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	if err := writer.AddFS(os.DirFS(f.source.Package)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return bundleFiles(t, f.source.PluginID, f.source.Version, archive.Bytes()).pinned(t, f.catalog)
}

func nativeEntries(t *testing.T, ctx context.Context, s *Service) []NativeSource {
	t.Helper()
	entries, err := s.CurrentInstalled(ctx)
	if err != nil {
		t.Fatal(err)
	}
	windows, err := s.ToolWindows(ctx, entries)
	if err != nil || len(windows) != 1 {
		t.Fatalf("native contribution: %v, %v", windows, err)
	}
	editor, err := s.LoadSettingsEditor(ctx, windows[0].PluginID, "", "")
	if err != nil || editor.Snapshot.State.Region == nil || editor.Snapshot.State.Region.NativeView == nil {
		t.Fatalf("native region: %v, %v", editor.Snapshot.State.Region, err)
	}
	return []NativeSource{windows[0].NativeSource(""), editor.NativeSource(editor.Snapshot.State.Region)}
}

func (b testBundle) prepare(t *testing.T, ctx context.Context, s *Service, source plugintrust.Source) plugininstall.Plan {
	t.Helper()
	request := plugininstall.Request{Root: s.Root, ArchivePath: filepath.Join(b.dir, "0.zip"), Source: source, ArchiveSHA256: hashHex(b.data)}
	if source == plugintrust.Marketplace {
		request.MarketplaceIndexURL = "https://example.test/index.json"
	}
	plan, err := s.Installer.Prepare(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Installer.Discard(plan); err != nil {
			t.Error(err)
		}
	})
	return plan
}

func TestBundledMarketplaceNativeConsent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	f := newNativeFixture(t, true)
	b := nativeArchive(t, f).pinned(t, nativeVersion(t, true, "2.0.0").catalog)
	s := openBundleService(t, t.TempDir())
	if err := b.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	if plugins := s.BundledCatalog(); len(plugins) != 1 || plugins[0].LatestVersion != f.source.Version {
		t.Fatal("update-only pin listed", plugins)
	}
	if err := s.Uninstall(ctx, f.source.PluginID, nil); err != nil {
		t.Fatal(err)
	}
	release, err := pluginpkg.ProtectStaging(ctx, s.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	plan, err := s.PrepareBundledRestore(ctx, f.source.PluginID, f.source.Version)
	if err != nil {
		t.Fatal(err)
	}
	if out := s.CommitInstall(ctx, nil, plan, nil); !out.Installed || !out.Enabled || out.ApprovalErr != nil {
		t.Fatal(out)
	}
	sources := nativeEntries(t, ctx, s)
	if len(sources) != 2 {
		t.Fatalf("restored native surfaces: %d", len(sources))
	}
	for _, source := range sources {
		if _, err := s.ResolveNative(ctx, source, NativeCheck); !errors.Is(err, ErrNativeConsent) {
			t.Fatal("restored preinstall privilege", err)
		}
		grant, err := s.ResolveNative(ctx, source, NativeSession)
		// This fixture has no backend. Remember, not Invoke, carries consent.
		if err != nil || grant.Remember == nil {
			t.Fatal("explicit native consent unavailable", source.Surface, err)
		}
		grant.Remember()
		if _, err := s.ResolveNative(ctx, source, NativeCheck); err != nil {
			t.Fatal("native session not retained", source.Surface, err)
		}
	}
}

func TestBundledNativeInstallationLifetime(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	f := newNativeFixture(t, true)
	b := nativeArchive(t, f)
	id := f.source.PluginID
	for _, removal := range []string{"uninstall", "delete", "delete version"} {
		t.Run(removal, func(t *testing.T) {
			root := t.TempDir()
			restart := func() *Service {
				s := openBundleService(t, root)
				if err := b.install(ctx, s); err != nil {
					t.Fatal(err)
				}
				return s
			}
			s := restart()
			check := func() {
				t.Helper()
				for _, source := range nativeEntries(t, ctx, s) {
					if !s.NativeCandidate(source) {
						t.Fatal("missing automatic check", source.Surface)
					}
					if _, err := s.ResolveNative(ctx, source, NativeCheck); err != nil {
						t.Fatalf("%s: %v", source.Surface, err)
					}
				}
			}
			check()
			s = restart()
			check()
			sources := nativeEntries(t, ctx, s)
			if err := s.Disable(ctx, id, nil); err != nil {
				t.Fatal(err)
			}
			s = restart()
			for _, source := range sources {
				for _, mode := range []NativeConsent{NativeCheck, NativeOnce, NativeSession} {
					if _, err := s.ResolveNative(ctx, source, mode); err == nil {
						t.Fatal("disabled load", mode)
					}
				}
			}
			if _, err := s.Enable(ctx, id); err != nil {
				t.Fatal(err)
			}
			check()
			switch removal {
			case "uninstall":
				if err := s.Uninstall(ctx, id, nil); err != nil {
					t.Fatal(err)
				}
			case "delete":
				if err := os.RemoveAll(filepath.Join(root, id)); err != nil {
					t.Fatal(err)
				}
			case "delete version":
				if err := os.RemoveAll(sources[0].Package); err != nil {
					t.Fatal(err)
				}
			}
			s = restart()
			if _, err := os.Stat(filepath.Join(root, ".bundled", id)); err != nil {
				t.Fatal(err)
			}
			if entries, err := s.CurrentInstalled(ctx); err != nil || len(entries) != 0 {
				t.Fatal("revived", entries, err)
			}
			if _, ok, err := s.Manager.Approval(id, f.source.Version); ok || err != nil {
				t.Fatal("stale receipt", err)
			}
			plan := b.prepare(t, ctx, s, plugintrust.Disk)
			if !plan.NeedsApproval() {
				t.Fatal("skipped install approval")
			}
			if out := s.CommitInstall(ctx, nil, plan, nil); !out.Installed || !out.Enabled {
				t.Fatal(out)
			}
			s = restart()
			sources = nativeEntries(t, ctx, s)
			for _, source := range sources {
				if _, err := s.ResolveNative(ctx, source, NativeCheck); !errors.Is(err, ErrNativeConsent) {
					t.Fatal("reinstalled pin bypass", err)
				}
			}
			grant, err := s.ResolveNative(ctx, sources[0], NativeSession)
			if err != nil || grant.Remember == nil {
				t.Fatal("session unavailable", err)
			}
			grant.Remember()
			if _, err := s.ResolveNative(ctx, sources[0], NativeCheck); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ResolveNative(ctx, sources[1], NativeCheck); !errors.Is(err, ErrNativeConsent) {
				t.Fatal("session crossed surfaces", err)
			}
			if err := s.Uninstall(ctx, id, nil); err != nil {
				t.Fatal(err)
			}
			if out := s.CommitInstall(ctx, nil, b.prepare(t, ctx, s, plugintrust.Marketplace), nil); !out.Installed {
				t.Fatal(out)
			}
			grant.Remember()
			if _, err := s.ResolveNative(ctx, sources[0], NativeCheck); !errors.Is(err, ErrNativeConsent) {
				t.Fatal("late callback", err)
			}
		})
	}
}

func TestOptionalBundleListedWithoutAutoInstall(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const id = "dev.lithe.test.optional"
	files := bundleFixture(t, id, "1.0.0")
	var entries []plugininstall.Bundle
	if err := json.Unmarshal(files.index, &entries); err != nil {
		t.Fatal(err)
	}
	entries[0].Optional = true
	var err error
	files.index, err = json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	s := openBundleService(t, root)
	if err := files.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	// Optional modules must never be pre-installed on startup.
	if installed, err := s.CurrentInstalled(ctx); err != nil || len(installed) != 0 {
		t.Fatalf("optional bundle auto-installed: %+v, %v", installed, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".bundled", id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("optional bundle created bundled marker before install: %v", err)
	}
	// Yet they appear in the offline official catalog as installable optional modules.
	catalog := s.BundledCatalog()
	if len(catalog) != 1 || catalog[0].ID != id || !catalog[0].Bundled || !catalog[0].Optional || catalog[0].Availability.Version != "1.0.0" {
		t.Fatalf("optional catalog = %+v", catalog)
	}
	// User-initiated install via PrepareBundledRestore succeeds cleanly, and uninstall + reinstall recovers.
	plan, err := s.PrepareBundledRestore(ctx, id, "1.0.0")
	if err != nil {
		t.Fatalf("PrepareBundledRestore: %v", err)
	}
	if out := s.CommitInstall(ctx, nil, plan, nil); !out.Installed || !out.Enabled {
		t.Fatalf("CommitInstall optional: %+v", out)
	}
	if err := s.Uninstall(ctx, id, nil); err != nil {
		t.Fatalf("Uninstall optional: %v", err)
	}
	reinstall, err := s.PrepareBundledRestore(ctx, id, "1.0.0")
	if err != nil {
		t.Fatalf("PrepareBundledRestore after uninstall: %v", err)
	}
	if out := s.CommitInstall(ctx, nil, reinstall, nil); !out.Installed || !out.Enabled {
		t.Fatalf("reinstall optional: %+v", out)
	}
}
