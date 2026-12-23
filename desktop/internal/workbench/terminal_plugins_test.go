//go:build cgo

package workbench

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

const (
	firstTerminal  = "org.example.first"
	secondTerminal = "org.example.second"
)

// terminalPluginIconPath is the icon installTerminalPlugin packs.
const terminalPluginIconPath = "icons/terminal.svg"

func terminalPreference(id string) core.TerminalProviderPreference {
	return core.TerminalProviderPreference{PluginID: id, ProviderID: id + ".main"}
}

// installTerminalPlugin installs a loadable terminal plugin the way a user's own archive is,
// which leaves loading it to the user's consent.
func installTerminalPlugin(t *testing.T, a *App, id, title string) {
	t.Helper()
	ext := map[string]string{"darwin": ".dylib", "linux": ".so", "windows": ".dll"}[runtime.GOOS]
	dir := t.TempDir()
	image, err := os.ReadFile(filepath.Join(dir, contractfixture.TerminalLibrary(t, dir, id, ext)))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(contractfixture.Path("fixtures/ui/native-terminal.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var named struct {
		ID string `json:"id"`
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &named); err != nil || named.ID == "" {
		t.Fatalf("fixture id: %v", err)
	}
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(data), named.ID, id)), &manifest); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(image)
	provider := manifest["ui"].(map[string]any)["terminalProviders"].([]any)[0].(map[string]any)
	provider["title"] = title
	provider["icon"] = map[string]any{"path": terminalPluginIconPath, "mode": "original"}
	provider["nativeView"] = map[string]any{"library": "lib/display" + ext, "sha256": hex.EncodeToString(digest[:])}
	manifest["vendor"].(map[string]any)["signatureRequirement"] = "none"
	declaration, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "plugin.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	for name, content := range map[string][]byte{
		"plugin.json": declaration, "lib/display" + ext: image,
		terminalPluginIconPath: []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path fill="#3551f3" d="M2 2h12v12H2z"/></svg>`),
	} {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	packed, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	digest = sha256.Sum256(packed)
	plan, err := a.plugins.Installer.Prepare(t.Context(), plugininstall.Request{
		Root: a.plugins.Root, ArchivePath: archive, Source: plugintrust.Disk, ArchiveSHA256: hex.EncodeToString(digest[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out := a.plugins.CommitInstall(t.Context(), nil, plan, nil); !out.Installed || out.ApprovalErr != nil || out.EnableErr != nil {
		t.Fatalf("install %s: %+v", id, out)
	}
}

// twoTerminalPlugins is a project with two terminal plugins installed, neither trusted yet,
// and terminals opened in the plugins themselves instead of the tests' stand-in. The fixture
// library refuses any size but its own, so a terminal ends right after it is mounted: enough
// to see which plugin was picked, not to run a shell.
func twoTerminalPlugins(t *testing.T) *harness {
	t.Helper()
	preferences := store.At(t.TempDir())
	// The system's theme would be asked for on the main thread, which a test does not run.
	if err := preferences.Save(settingsFile, map[string]string{"theme": "dark"}); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, PluginKernel: core.NewClient(),
		PluginRoot: t.TempDir(), Store: preferences, Languages: []string{"zh-Hans"},
	})
	a := h.app
	a.openTerminal = nil
	a.listShells = func() []localshell.Choice { return []localshell.Choice{{Name: "fixture-shell", Path: "/bin/sh"}} }
	installTerminalPlugin(t, a, firstTerminal, "First")
	installTerminalPlugin(t, a, secondTerminal, "Second")
	a.applyPluginLifecycleChange(false)
	h.settleUntil("both plugins", func() bool { return len(a.terminalPlugins.list) == 2 })
	for _, info := range a.terminalPlugins.list {
		if _, ok := a.pluginIcons.Lookup(info.PluginID, info.Icon); !ok || info.Icon.Path != terminalPluginIconPath {
			t.Fatalf("no icon for %+v", info)
		}
	}
	return h
}

// answerNext answers the first question shown once it satisfies want.
func answerNext(h *harness, stage string, want func(*pluginPrompt) bool, choice int) {
	h.t.Helper()
	h.settleUntil(stage, func() bool { return len(h.app.prompts.queue) > 0 && want(h.app.prompts.queue[0]) })
	h.app.answerPrompt(&choice)
	h.app.invalidator.Invalidate()
}

const trustSession = 2 // terminalConsent's "trust for this session"

func TestTerminalPluginChosenFromMenu(t *testing.T) {
	// A native terminal belongs to the thread it was mounted on, the window's in the app.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := twoTerminalPlugins(t)
	a := h.app
	h.open(t.TempDir())
	if !a.chrome.isOpen(catalogIndex[itemTerminal]) {
		a.reduceChrome(core.SetChromeOpen(itemTerminal, true))
	}
	set := &a.project.terms

	// With no default the first terminal asks, by name.
	answerNext(h, "provider question", func(p *pluginPrompt) bool { return slices.Equal(p.choices, []string{"First", "Second"}) }, 0)
	answerNext(h, "consent for the first", func(p *pluginPrompt) bool { return strings.Contains(p.text, firstTerminal) }, trustSession)
	h.settleUntil("first terminal", func() bool { return set.list[0].using != nil })
	if got := a.settings.TerminalProvider; got == nil || got.PluginID != firstTerminal {
		t.Fatalf("default = %+v", got)
	}
	if got, want := a.terminalTabTitle(set.list[0]), a.text.Terminal.Tab(1)+" · First"; got != want {
		t.Fatalf("tab = %q, want %q", got, want)
	}
	h.settleUntil("tab names its plugin", func() bool { return h.shows(a.text.Terminal.Tab(1) + " · First") })

	// The menu offers the other one. Refusing to load it keeps the default.
	choose := func(stage string, tabs int) *terminal {
		h.clickNamed(a.text.Terminal.ShellMenu)
		h.settleUntil(stage+" menu", func() bool { return h.shows("fixture-shell") && h.shows("Second") })
		h.clickNamed("Second")
		h.settleUntil(stage+" tab", func() bool { return len(set.list) == tabs })
		return set.list[tabs-1]
	}
	refused := choose("refused", 2)
	answerNext(h, "refused consent", func(p *pluginPrompt) bool { return strings.Contains(p.text, secondTerminal) }, 0)
	h.settleUntil("refusal", func() bool { return refused.view.Ended() || refused.using == nil && len(a.prompts.queue) == 0 })
	if refused.using != nil || a.settings.TerminalProvider.PluginID != firstTerminal {
		t.Fatalf("a refused plugin became the default: %+v", a.settings.TerminalProvider)
	}
	second := choose("accepted", 3)
	answerNext(h, "consent for the second", func(p *pluginPrompt) bool { return strings.Contains(p.text, secondTerminal) }, trustSession)
	h.settleUntil("second terminal", func() bool { return second.using != nil })
	if second.provider != secondTerminal || a.settings.TerminalProvider.PluginID != secondTerminal || set.list[0].provider != firstTerminal {
		t.Fatalf("providers = %q, %q, default %+v", set.list[0].provider, second.provider, a.settings.TerminalProvider)
	}

	// A new terminal follows the default without asking.
	h.clickNamed(a.text.Terminal.NewTab)
	h.settleUntil("another tab", func() bool { return len(set.list) == 4 })
	follower := set.list[3]
	h.settleUntil("terminal in the default", func() bool { return follower.using != nil })
	if follower.provider != secondTerminal || len(a.prompts.queue) != 0 {
		t.Fatalf("provider = %q, prompts = %d", follower.provider, len(a.prompts.queue))
	}
	// Restarting the first terminal keeps its plugin, whatever the default is now.
	first := set.list[0]
	h.settleUntil("the first terminal ended", first.view.Ended)
	first.provider = ""
	a.focusTerminal(first.id)
	first.view.Restart()
	a.invalidator.Invalidate()
	h.settleUntil("restart", func() bool { return first.provider != "" })
	if first.provider != firstTerminal || len(a.prompts.queue) != 0 {
		t.Fatalf("restarted in %q, prompts = %d", first.provider, len(a.prompts.queue))
	}
	// The choice outlives the window.
	h.settleUntil("saved default", func() bool {
		var saved settings
		found, err := h.store.Load(settingsFile, &saved)
		return err == nil && found && saved.TerminalProvider != nil && *saved.TerminalProvider == terminalPreference(secondTerminal)
	})

	// With one plugin left the tabs say nothing about it, and the default falls back to it.
	if err := a.plugins.Disable(t.Context(), secondTerminal, nil); err != nil {
		t.Fatal(err)
	}
	a.applyPluginLifecycleChange(false)
	h.settleUntil("one plugin", func() bool { return len(a.terminalPlugins.list) == 1 })
	if got := a.terminalTabTitle(set.list[0]); got != a.text.Terminal.Tab(1) {
		t.Fatalf("tab = %q", got)
	}
	h.clickNamed(a.text.Terminal.NewTab)
	h.settleUntil("a tab after disabling", func() bool { return len(set.list) == 5 })
	fallback := set.list[4]
	h.settleUntil("fallback", func() bool { return fallback.using != nil })
	if fallback.provider != firstTerminal {
		t.Fatalf("fallback provider = %q", fallback.provider)
	}
}

func TestTerminalPluginLabels(t *testing.T) {
	list := []pluginservice.TerminalProviderInfo{
		{PluginID: "a", ProviderID: "a.main", Title: "Same"},
		{PluginID: "b", ProviderID: "b.main", Title: "Same"},
		{PluginID: "c", ProviderID: "c.main", Title: "Other"},
	}
	if got, want := terminalProviderLabels(list), []string{"Same · a · a.main", "Same · b · b.main", "Other"}; !slices.Equal(got, want) {
		t.Errorf("labels = %q, want %q", got, want)
	}
	rows := []core.TerminalProviderCandidate{
		{PluginID: "c", ProviderID: "c.main", VariantID: "A"}, {PluginID: "c", ProviderID: "c.main", VariantID: "B"},
		{PluginID: "d", ProviderID: "d.main", VariantID: "A"},
	}
	if got, want := terminalChoiceLabels(rows, list), []string{"Other · A", "Other · B", "d · d.main"}; !slices.Equal(got, want) {
		t.Errorf("choices = %q, want %q", got, want)
	}
}

func TestTerminalPluginWithoutAnIconShowsTheTerminal(t *testing.T) {
	a := new(App)
	terminal := icons.SquareTerminal
	for name, info := range map[string]pluginservice.TerminalProviderInfo{
		"none":       {PluginID: "a"},
		"unreadable": {PluginID: "a", Icon: pluginicons.Declaration{Path: "missing.svg"}},
	} {
		if got := a.terminalPluginIcon(info); !reflect.DeepEqual(got, terminal) {
			t.Errorf("%s: icon = %+v", name, got)
		}
	}
	a.terminalPlugins.shipped = map[string]gfx.Icon{"a": icons.Settings}
	if got := a.terminalPluginIcon(pluginservice.TerminalProviderInfo{PluginID: "a"}); !reflect.DeepEqual(got, icons.Settings) {
		t.Error("the shipped icon was ignored")
	}
	if got := a.terminalPluginIcon(pluginservice.TerminalProviderInfo{IconHost: "database"}); reflect.DeepEqual(got, terminal) {
		t.Error("a host icon was ignored")
	}
}

// A slow read that began first must not bring back a plugin a later one no longer found.
func TestTerminalPluginsKeepTheLatestRead(t *testing.T) {
	var s terminalPlugins
	early, late := s.ticket(), s.ticket()
	s.set(late, nil, nil)
	s.set(early, []pluginservice.TerminalProviderInfo{{PluginID: "gone"}}, nil)
	if len(s.list) != 0 {
		t.Fatalf("list = %v", s.list)
	}
}
