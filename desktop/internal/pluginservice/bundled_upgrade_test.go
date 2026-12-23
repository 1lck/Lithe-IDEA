package pluginservice

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// upgradeHost restarts over root as a client that ships only b.
func upgradeHost(t *testing.T, ctx context.Context, root string, b testBundle) *Service {
	t.Helper()
	s := openBundleService(t, root)
	if err := b.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	return s
}

func checkBundledNative(t *testing.T, ctx context.Context, s *Service, version string, want error) {
	t.Helper()
	for _, source := range nativeEntries(t, ctx, s) {
		if _, err := s.ResolveNative(ctx, source, NativeCheck); source.Version != version || !errors.Is(err, want) {
			t.Fatalf("%s@%s: %v, want %s: %v", source.Surface, source.Version, err, version, want)
		}
	}
}

// The new client pins neither the old version nor the key that signed it.
func TestBundledUpgradeFollowsHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	root := t.TempDir()
	first := nativeArchive(t, nativeVersion(t, true, "1.0.0"))
	second := nativeArchive(t, nativeVersion(t, true, "2.0.0"))
	upgradeHost(t, ctx, root, first)
	s := upgradeHost(t, ctx, root, second)
	checkBundledNative(t, ctx, s, "2.0.0", nil)
	// The next upgrade needs the continuity the previous one carried over.
	s = upgradeHost(t, ctx, root, nativeArchive(t, nativeVersion(t, true, "3.0.0")))
	checkBundledNative(t, ctx, s, "3.0.0", nil)
	// An older client never downgrades what is installed.
	s = upgradeHost(t, ctx, root, second)
	if entries, err := s.CurrentInstalled(ctx); err != nil || len(entries) != 1 || entries[0].Installed.Version != "3.0.0" {
		t.Fatalf("downgraded: %+v, %v", entries, err)
	}
}

// A rebuilt module often keeps its version while its key and bytes change.
func TestBundledUpgradeReplacesRebuiltVersion(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	root := t.TempDir()
	upgradeHost(t, ctx, root, nativeArchive(t, newNativeFixture(t, true)))
	rebuilt := nativeArchive(t, newNativeFixture(t, true))
	s := upgradeHost(t, ctx, root, rebuilt)
	checkBundledNative(t, ctx, s, "1.0.0", nil)
	record, ok, err := s.Manager.Approval("dev.lithe.test.panel", "1.0.0")
	if err != nil || !ok || record.ArchiveSHA256 != hashHex(rebuilt.data) || record.Source != plugintrust.Bundled {
		t.Fatalf("receipt: %+v, %v, %v", record, ok, err)
	}
	if left, err := os.ReadDir(filepath.Join(root, ".trash")); err != nil || len(left) != 0 {
		t.Fatalf("replaced package left behind: %v, %v", left, err)
	}
}

func TestBundledUpgradeLeavesOtherInstallations(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	first := nativeArchive(t, newNativeFixture(t, true))
	next := nativeArchive(t, nativeVersion(t, true, "2.0.0"))
	const id = "dev.lithe.test.panel"
	version := func(s *Service) string {
		t.Helper()
		entries, err := s.CurrentInstalled(ctx)
		if err != nil || len(entries) != 1 {
			t.Fatalf("inventory: %+v, %v", entries, err)
		}
		return entries[0].Installed.Version
	}

	// The user removed the bundled copy and installed one by hand.
	s := upgradeHost(t, ctx, t.TempDir(), first)
	if err := s.Uninstall(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if out := s.CommitInstall(ctx, nil, first.prepare(t, ctx, s, plugintrust.Disk), nil); !out.Installed {
		t.Fatal(out)
	}
	if got := version(upgradeHost(t, ctx, s.Root, next)); got != "1.0.0" {
		t.Fatalf("manual installation replaced by %s", got)
	}

	// Local changes are reported, not overwritten.
	s = upgradeHost(t, ctx, t.TempDir(), first)
	extra := filepath.Join(s.Root, id, "1.0.0", "extra")
	if err := os.WriteFile(extra, []byte("local"), 0o600); err != nil {
		t.Fatal(err)
	}
	s = openBundleService(t, s.Root)
	if err := next.install(ctx, s); !errors.Is(err, ErrPackageRead) {
		t.Fatalf("changed package: %v", err)
	}
	if got := version(s); got != "1.0.0" {
		t.Fatalf("changed package replaced by %s", got)
	}
}

func TestBundledUpgradeFailureKeepsInstalledPackage(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	root := t.TempDir()
	first := nativeArchive(t, newNativeFixture(t, true))
	next := nativeArchive(t, newNativeFixture(t, true))
	upgradeHost(t, ctx, root, first)
	next.write(t, []byte("damaged"))
	s := openBundleService(t, root)
	if err := next.install(ctx, s); !errors.Is(err, plugininstall.ErrArchiveDigest) {
		t.Fatalf("damaged archive: %v", err)
	}
	checkBundledNative(t, ctx, upgradeHost(t, ctx, root, first), "1.0.0", nil)
	next.write(t, next.data)
	checkBundledNative(t, ctx, upgradeHost(t, ctx, root, next), "1.0.0", nil)
}

// A process killed while replacing a version leaves the intent behind. The
// missing package is then not a deletion by the user.
func TestBundledUpgradeResumesAfterInterruption(t *testing.T) {
	const id = "dev.lithe.test.panel"
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	next := nativeArchive(t, newNativeFixture(t, true))
	for _, published := range []bool{false, true} {
		s := upgradeHost(t, ctx, t.TempDir(), nativeArchive(t, newNativeFixture(t, true)))
		if err := s.Disable(ctx, id, nil); err != nil {
			t.Fatal(err)
		}
		if err := s.beginBundleUpgrade(id); err != nil {
			t.Fatal(err)
		}
		if _, err := pluginpkg.SetAside(s.Root, id, "1.0.0"); err != nil {
			t.Fatal(err)
		}
		if published { // Killed between the rename and the approval.
			plan := next.prepare(t, ctx, s, plugintrust.Marketplace)
			if _, err := pluginpkg.Install(s.Root, id, "1.0.0", plan.Staging); err != nil {
				t.Fatal(err)
			}
		}
		s = upgradeHost(t, ctx, s.Root, next)
		entries, err := s.CurrentInstalled(ctx)
		if err != nil || len(entries) != 1 || entries[0].Enabled {
			t.Fatalf("published=%v: %+v, %v", published, entries, err)
		}
		if _, err := s.Enable(ctx, id); err != nil {
			t.Fatal(err)
		}
		checkBundledNative(t, ctx, s, "1.0.0", nil)
		// The intent is spent: a later uninstall stays an uninstall.
		if err := s.Uninstall(ctx, id, nil); err != nil {
			t.Fatal(err)
		}
		s = upgradeHost(t, ctx, s.Root, next)
		if entries, err := s.CurrentInstalled(ctx); err != nil || len(entries) != 0 {
			t.Fatalf("uninstall reversed: %+v, %v", entries, err)
		}
	}
}

// An unchanged lock ships the same archive in the next client, which then neither
// opens it nor touches what is installed.
func TestBundledUpgradeSkipsUnchangedArchive(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	root := t.TempDir()
	bundle := nativeArchive(t, newNativeFixture(t, true))
	upgradeHost(t, ctx, root, bundle)
	installed := filepath.Join(root, "dev.lithe.test.panel", "1.0.0")
	before, err := os.Stat(installed)
	if err != nil {
		t.Fatal(err)
	}
	bundle.dir = t.TempDir() // Reading the archive would now fail.
	s := upgradeHost(t, ctx, root, bundle)
	after, err := os.Stat(installed)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("unchanged package replaced: %v", err)
	}
	checkBundledNative(t, ctx, s, "1.0.0", nil)
}
