package workbench

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// extensionArchive packs the contract fixture as the plugin id.
func extensionArchive(t *testing.T, id, fixture string) string {
	t.Helper()
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/extensions/" + fixture))
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), id+"-1.0.0.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	entry, err := writer.Create(id + "/plugin.json")
	if err == nil {
		_, err = entry.Write(manifest)
	}
	if err := errors.Join(err, writer.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	return archive
}

// A plugin whose dependency is missing keeps its choice, says which plugin it needs and starts
// nothing; it is admitted again without a restart once that plugin works.
func TestAPluginWaitsForThePluginItDependsOn(t *testing.T) {
	const charts, themes = "dev.lithe.fixture.charts", "dev.lithe.fixture.chartthemes"
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	service, err := pluginservice.Open(core.NewClient(), h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	unmet := func() string {
		facts := h.app.pluginFacts.Load()
		if facts == nil {
			return ""
		}
		for _, fact := range *facts {
			if fact.ID == themes && len(fact.Unmet) > 0 {
				return fact.Unmet[0].Code
			}
		}
		return ""
	}
	suppressed := func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		_, stopped := h.app.pluginServerSuppressed[themes]
		return stopped
	}
	notice := func(key string) string {
		language := h.app.language()
		reason := i18n.SharedFormat(language, "desktop.plugins.dependency.missing", map[string]string{"name": "Charts"})
		if key == core.PluginDependencyDisabled {
			reason = i18n.SharedFormat(language, "desktop.plugins.dependency.disabled", map[string]string{"name": "Charts"})
		}
		return i18n.SharedFormat(language, "desktop.plugins.dependency.cannotRun", map[string]string{"plugin": "Chart Themes", "reason": reason})
	}
	stopped := func(code string) {
		t.Helper()
		awaitStateWithin(t, h, 30*time.Second, "Chart Themes stopped", func() bool {
			return unmet() == code && suppressed() && h.app.notice == notice(code)
		})
	}

	h.app.installPluginFromFile(extensionArchive(t, themes, "extension.plugin.json"), approvingPluginInstall(t))
	stopped(core.PluginDependencyMissing)

	h.app.installPluginFromFile(extensionArchive(t, charts, "extension-point.plugin.json"), approvingPluginInstall(t))
	awaitStateWithin(t, h, 30*time.Second, "Chart Themes admitted", func() bool {
		states := h.app.pluginState.Load()
		return states != nil && (*states)[charts].Enabled && unmet() == "" && !suppressed()
	})

	for _, fact := range *h.app.pluginFacts.Load() {
		var want []core.PluginDependency
		if fact.ID == themes {
			want = []core.PluginDependency{{ID: charts, Name: "Charts"}}
		}
		if !slices.Equal(fact.Dependencies, want) {
			t.Fatalf("%s depends on %v, want %v", fact.ID, fact.Dependencies, want)
		}
	}

	h.app.setPluginEnabled(charts, false)
	stopped(core.PluginDependencyDisabled)
	if states := h.app.pluginState.Load(); states == nil || !(*states)[themes].Enabled {
		t.Fatal("a plugin that waits for another one was switched off")
	}
}
