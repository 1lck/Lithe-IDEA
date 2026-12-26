package pluginservice

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// A plugin that extends a point of another plugin runs only while that plugin is installed and
// enabled, and works again by itself once it is back.
func TestPluginRunsOnlyWithThePluginItDependsOn(t *testing.T) {
	const charts, themes = "dev.lithe.fixture.charts", "dev.lithe.fixture.chartthemes"
	ctx := context.Background()
	service, err := Open(core.NewClient(), store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	install := func(id, fixture string) {
		t.Helper()
		data, err := os.ReadFile(contractfixture.Path("fixtures/extensions/" + fixture))
		if err != nil {
			t.Fatal(err)
		}
		directory := filepath.Join(service.Root, id, "1.0.0")
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := service.Manager.SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}
	// check compares the windows of the plugins that run and why the theme plugin does not.
	check := func(step string, windows int, code string) {
		t.Helper()
		entries, err := service.Manager.Installed()
		if err != nil {
			t.Fatal(err)
		}
		shown, err := service.ToolWindows(ctx, entries)
		if err != nil || len(shown) != windows {
			t.Fatalf("%s: %d tool windows, %v; want %d", step, len(shown), err, windows)
		}
		current, err := service.CurrentInstalled(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range current {
			if entry.Installed.ID != themes {
				continue
			}
			got := ""
			if len(entry.Unmet) > 0 {
				got = entry.Unmet[0].Code
				if entry.Unmet[0].ProviderName != "Charts" {
					t.Fatalf("%s: the user is told about %q", step, entry.Unmet[0].ProviderName)
				}
			}
			if !entry.Enabled || got != code {
				t.Fatalf("%s: enabled = %v, code = %q; want an enabled plugin with %q", step, entry.Enabled, got, code)
			}
		}
	}
	changes := func(step string, blocked, restored int) {
		t.Helper()
		got, err := service.DependencyChanges(ctx)
		if err != nil || len(got.Blocked) != blocked || len(got.Restored) != restored {
			t.Fatalf("%s: changes = %+v, %v; want %d blocked and %d restored", step, got, err, blocked, restored)
		}
	}

	install(themes, "extension.plugin.json")
	check("without Charts", 0, core.PluginDependencyMissing)
	changes("without Charts", 1, 0)
	changes("asked again", 0, 0)

	install(charts, "extension-point.plugin.json")
	check("with Charts", 2, "")
	changes("with Charts", 0, 1)

	if err := service.Manager.SetEnabled(charts, false); err != nil {
		t.Fatal(err)
	}
	check("Charts switched off", 0, core.PluginDependencyDisabled)
	changes("Charts switched off", 1, 0)
	if _, _, err := service.selectedManifest(ctx, themes, ""); err == nil {
		t.Fatal("a plugin without its dependency was admitted at the process boundary")
	}

	// Switching the plugin itself off and on again asks from the beginning.
	if err := service.Manager.SetEnabled(themes, false); err != nil {
		t.Fatal(err)
	}
	changes("both switched off", 0, 0)
	if err := service.Manager.SetEnabled(themes, true); err != nil {
		t.Fatal(err)
	}
	changes("switched on without Charts", 1, 0)
}
