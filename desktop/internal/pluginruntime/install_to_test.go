package pluginruntime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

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
