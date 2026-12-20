package pluginservice

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

func TestThemeProjectionRevokesDisabledPackageWithoutStartingBackend(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const id = "dev.lithe.test.themes"
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/manifest/themes.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	good := snapshotEntry(t, id, "1.0.0", string(manifest))
	bad := snapshotEntry(t, "com.example.broken", "1.0.0", "{")
	client := core.NewClient()
	service := &Service{kernel: client}
	for _, enabled := range []bool{true, false} {
		good.Enabled = enabled
		snapshot, err := service.ReadInstalled(ctx, []pluginmanager.Entry{bad, good})
		if err == nil && snapshot.catalogErr == nil {
			t.Fatal("missing error for other package")
		}
		themes := snapshot.Themes()
		if !enabled {
			if len(themes) != 0 {
				t.Fatal("inactive contribution still visible")
			}
			continue
		}
		if len(themes) != 1 || themes[0].PluginID != id {
			t.Fatalf("missing valid owner: %v", themes)
		}
		result, err := client.ResolveTheme(ctx, core.ThemeInput{Plugins: themes, Config: core.ThemeConfig{DarkTheme: "plugin:" + id + ":dusk"}})
		if err != nil || !result.Dark.Valid || result.Dark.Tokens["function"].Foreground != "#FFB955" || result.Dark.Semantic["method.declaration"].FontStyle != "bold" {
			t.Fatalf("manifest did not reach the active palette: %v %v", result.Dark.Diagnostics, err)
		}
	}
}
