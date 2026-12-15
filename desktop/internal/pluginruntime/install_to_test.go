package pluginruntime

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
)

func TestInsideDirUsesDirectoryIdentity(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "Project")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	alternate := filepath.Join(base, "project")
	_, err := os.Stat(alternate)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if got := InsideDir(root, filepath.Join(alternate, "missing", "tool")); got != (err == nil) {
		t.Fatalf("alternate spelling: inside=%v, stat error=%v", got, err)
	}
}

func TestInstallToChosenDirectoryReusesArchiveAndRefusesNonEmpty(t *testing.T) {
	body := tarArchive(t, member{name: "distribution/bin/worker", body: "version one", mode: 0o755})
	artifact := selected(body, "tar.gz", "1")
	manager, calls := testManager(t, map[string][]byte{artifact.URL: body})
	ctx := testContext(t)
	chosen := filepath.Join(t.TempDir(), "my tools", "worker-1")
	installed, err := manager.InstallTo(ctx, artifact, chosen, validateBody("version one"), nil)
	if err != nil || installed.Directory != chosen {
		t.Fatalf("install = %+v, %v", installed, err)
	}
	if _, err := os.Stat(installed.Executable); err != nil {
		t.Fatal(err)
	}
	siblings, err := os.ReadDir(filepath.Dir(chosen))
	if err != nil || len(siblings) != 1 {
		t.Fatalf("staging left beside the target: %v, %v", siblings, err)
	}
	if _, err := manager.InstallTo(ctx, artifact, chosen, validateBody("version one"), nil); !errors.Is(err, ErrTarget) {
		t.Fatalf("installed over a non-empty directory: %v", err)
	}
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.InstallTo(ctx, artifact, empty, validateBody("version one"), nil); err != nil || calls.Load() != 1 {
		t.Fatalf("empty target = %v, downloads %d", err, calls.Load())
	}
	rejected := filepath.Join(t.TempDir(), "rejected")
	if _, err := manager.InstallTo(ctx, artifact, rejected, validateBody("another version"), nil); err == nil {
		t.Fatal("validation failure installed")
	}
	if _, err := os.Stat(rejected); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected install left %v", err)
	}
	if _, err := manager.InstallTo(ctx, artifact, "relative/path", validateBody("version one"), nil); !errors.Is(err, ErrTarget) {
		t.Fatalf("relative target = %v", err)
	}
}

// The installed package is the release baseline, so a chosen directory inside it is refused
// before the archive is downloaded and before any directory is created there: the package
// would otherwise carry files the next update's patch was not built against (Devin review on
// #3089). A link into the package must not get past the boundary either.
func TestInstallToRefusesTargetInsideInstalledPackage(t *testing.T) {
	packageRoot, err := installedpackage.Root()
	if err != nil {
		t.Fatal(err)
	}
	body := tarArchive(t, member{name: "distribution/bin/worker", body: "version one", mode: 0o755})
	artifact := selected(body, "tar.gz", "1")
	manager, calls := testManager(t, map[string][]byte{artifact.URL: body})
	ctx := testContext(t)
	alias := filepath.Join(t.TempDir(), "package-alias")
	if err := os.Symlink(packageRoot, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	fresh := filepath.Join("SDKs", "worker-1")
	for _, target := range []string{filepath.Join(packageRoot, fresh), filepath.Join(alias, fresh)} {
		if _, err := manager.InstallTo(ctx, artifact, target, validateBody("version one"), nil); !errors.Is(err, ErrTargetPackage) {
			t.Fatalf("install into the installed package at %s = %v, want ErrTargetPackage", target, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("a refused destination downloaded the archive %d times", calls.Load())
	}
	if _, err := os.Stat(filepath.Join(packageRoot, "SDKs")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused destination created %s inside the installed package: %v", filepath.Join(packageRoot, "SDKs"), err)
	}
}
