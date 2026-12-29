package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestRefreshBackendsUsesCurrentVersionAndPreservesReplacementOnStaleRefresh(t *testing.T) {
	service, err := Open(core.NewClient(), store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	stateDir := pluginpkg.DataRoot(service.Root, toolchainFixturePlugin)
	install := func(version string) {
		t.Helper()
		packageDir := filepath.Join(service.Root, toolchainFixturePlugin, version)
		for _, path := range []string{packageDir, stateDir} {
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		program := filepath.Join(packageDir, "provider.exe")
		if err := os.Link(binary, program); err != nil {
			image, readErr := os.ReadFile(binary)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if err := os.WriteFile(program, image, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		config, err := json.Marshal(toolchainProviderFixtureConfig{Home: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		manifest := strings.Replace(toolchainProviderFixtureManifest, `"version": "1.0.0"`, `"version": "`+version+`"`, 1)
		for path, contents := range map[string][]byte{
			filepath.Join(packageDir, pluginpkg.ManifestFile): []byte(manifest),
			filepath.Join(stateDir, "toolchain-fixture.json"): config,
		} {
			if err := os.WriteFile(path, contents, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	snapshot := func() InstalledSnapshot {
		t.Helper()
		entries, err := service.Manager.Installed()
		if err != nil {
			t.Fatal(err)
		}
		view, err := service.ReadInstalled(ctx, entries)
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	install("1.0.0")
	if _, err := service.Manager.Enable(toolchainFixturePlugin); err != nil {
		t.Fatal(err)
	}
	oldSnapshot := snapshot()
	if err := service.RefreshBackends(ctx, oldSnapshot); err != nil || service.Host.Running(toolchainFixturePlugin) != nil {
		t.Fatalf("refresh started an unused backend: %v", err)
	}
	if _, err := service.Host.Functions(ctx, toolchainFixturePlugin); err != nil {
		t.Fatal(err)
	}
	old := service.Host.Running(toolchainFixturePlugin)
	marker := filepath.Join(stateDir, "persisted-across-update.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	install("1.1.0")
	currentSnapshot := snapshot()
	if err := service.RefreshBackends(ctx, currentSnapshot); err != nil {
		t.Fatal(err)
	}
	current := service.Host.Running(toolchainFixturePlugin)
	if current == nil || current == old || current.Version != "1.1.0" {
		t.Fatal("refresh retained the old backend instead of starting the installed version")
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "keep" {
		t.Fatalf("plugin state did not survive version update: data=%q err=%v", data, err)
	}
	select {
	case <-old.done:
		if !old.disposed {
			t.Fatal("refresh published a replacement before the old native process was disposed")
		}
	default:
		t.Fatal("refresh published a replacement before the old serve loop finished")
	}
	if _, err := service.Host.Functions(ctx, toolchainFixturePlugin); err != nil {
		t.Fatal(err)
	}
	if err := service.RefreshBackends(ctx, currentSnapshot); err != nil || service.Host.Running(toolchainFixturePlugin) != current {
		t.Fatalf("unchanged snapshot replaced the current backend: %v", err)
	}
	if err := service.RefreshBackends(ctx, oldSnapshot); !errors.Is(err, ErrBackendUnavailable) || service.Host.Running(toolchainFixturePlugin) != current {
		t.Fatalf("late snapshot displaced the current backend: %v", err)
	}
	install("1.2.0")
	nextSnapshot := snapshot()
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if err := service.RefreshBackends(cancelled, nextSnapshot); !errors.Is(err, context.Canceled) || service.Host.Running(toolchainFixturePlugin) != current {
		t.Fatalf("cancelled refresh displaced the current backend: %v", err)
	}
}
