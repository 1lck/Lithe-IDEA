package workbench

import (
	"encoding/json"
	"os"
	"runtime"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
)

// Discovery needs a declaration, not a loadable binary or a trust grant.
func terminalMenuOptions(t *testing.T, theme string) (Options, string) {
	t.Helper()
	data, err := os.ReadFile(contractfixture.Path("fixtures/ui/native-terminal.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	id := manifest["id"].(string)
	provider := manifest["ui"].(map[string]any)["terminalProviders"].([]any)[0].(map[string]any)
	view := provider["nativeView"].(map[string]any)
	view["library"] = "lib/display" + map[string]string{"darwin": ".dylib", "windows": ".dll", "linux": ".so"}[runtime.GOOS]
	data, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return debugPluginOptions(t, id, string(data), false, &testKernel{Client: core.NewClient()}, theme), id
}

func TestTerminalSettingsMenuTracksInstalledProviders(t *testing.T) {
	options, id := terminalMenuOptions(t, "dark")
	h := newHarnessWithOptions(t, options)
	a := h.app
	a.listShells = func() []localshell.Choice {
		return []localshell.Choice{{Name: "fixture-shell", Path: "/bin/fixture-shell"}}
	}
	h.open(t.TempDir())
	if !a.chrome.isOpen(catalogIndex[itemTerminal]) {
		a.reduceChrome(core.SetChromeOpen(itemTerminal, true))
	}
	h.settleUntil("terminal menu button", func() bool { return h.showsControl(a.text.Terminal.ShellMenu) })
	h.clickNamed(a.text.Terminal.ShellMenu)
	settings := a.settingsWindowOptions()
	check := func(stage string, want bool) {
		t.Helper()
		providers, err := settings.TerminalProviders(t.Context())
		if err != nil || (len(providers) != 0) != want || (want && providers[0].PluginID != id) {
			t.Fatalf("%s: settings providers=%v err=%v", stage, providers, err)
		}
		h.settleUntil(stage+" menu", func() bool {
			return h.shows("fixture-shell") && h.shows(a.text.Terminal.Settings) == want
		})
	}
	check("installed", true)
	if err := a.plugins.Disable(t.Context(), id, nil); err != nil {
		t.Fatal(err)
	}
	a.applyPluginLifecycleChange(false)
	check("disabled", false)
	if _, err := a.plugins.Enable(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	a.applyPluginLifecycleChange(false)
	check("re-enabled", true)
	if err := a.plugins.Uninstall(t.Context(), id, nil); err != nil {
		t.Fatal(err)
	}
	a.applyPluginLifecycleChange(false)
	check("uninstalled", false)
}
