package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

const (
	webPanelPlugin = "dev.lithe.fixture.web-panel"
	webPanelWindow = pluginItemPrefix + webPanelPlugin + ".window"
	webPanelNotes  = pluginItemPrefix + webPanelPlugin + ".notes"
)

func TestPluginToolWindowUsesPackageIconAcrossThemes(t *testing.T) {
	directory := t.TempDir()
	for name, color := range map[string]string{"light.svg": "#FF0000", "dark.svg": "#0000FF"} {
		data := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M1 1H15V15H1Z" fill="` + color + `"/></svg>`
		if err := os.WriteFile(filepath.Join(directory, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []string{pluginicons.ModeOriginal, pluginicons.ModeTemplate} {
		t.Run(mode, func(t *testing.T) {
			tool := pluginservice.ToolWindow{
				PluginID: "dev.lithe.test.tool-icon", ID: "dev.lithe.test.tool-icon.window", Package: directory,
				Icon: pluginicons.Declaration{Path: "light.svg", DarkPath: "dark.svg", Mode: mode},
			}
			app := App{chrome: newChromeState()}
			app.chrome.setItems(pluginItems([]pluginservice.ToolWindow{tool}, nil))
			if err := app.pluginIcons.Read(tool.PluginID, directory, tool.Icon); err != nil {
				t.Fatal(err)
			}
			index := app.chrome.index[pluginItemPrefix+tool.ID]
			for _, dark := range []bool{false, true} {
				app.colors.Dark = dark
				icon := app.chromeItemIcon(index)
				if icon == nil {
					t.Fatal("declared package icon is missing")
				}
				if mode == pluginicons.ModeTemplate {
					if len(icon.Commands) == 0 || len(icon.Layers) != 0 || icon.Stroke != 0 {
						t.Fatalf("template icon does not use the control tint: %+v", icon)
					}
				} else if len(icon.Layers) != 1 || (!dark && icon.Layers[0].Fill.Red != 1) || (dark && icon.Layers[0].Fill.Blue != 1) {
					t.Fatalf("dark=%v: package theme variant = %+v", dark, icon)
				}
			}
		})
	}
}

// webPanelHarness installs the shared web-panel fixture, which declares a web window
// on the right and a text window at the bottom, and opens a project.
func webPanelHarness(t *testing.T) (*harness, *store.Store) {
	t.Helper()
	return webPanelHarnessWithDriver(t, "dark", "zh-Hans", nil)
}

// webPanelHarnessWithDriver lets visual tests use the same fixture and cleanup.
func webPanelHarnessWithDriver(t *testing.T, theme, language string, open func(app.Config) (*app.Driver, func(), error)) (*harness, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"`+theme+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(dir)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, webPanelPlugin, "1.0.0")
	if err := os.MkdirAll(filepath.Join(installed, "ui"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/ui/web-panel.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"plugin.json": manifest, "ui/index.html": []byte("<!doctype html><title>Panel</title>")} {
		if err := os.WriteFile(filepath.Join(installed, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := pluginstate.New(preferences).SetEnabled(webPanelPlugin, true); err != nil {
		t.Fatal(err)
	}
	options := Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{language},
	}
	var h *harness
	if open == nil {
		h = newHarnessWithOptions(t, options)
	} else {
		h = newHarnessWithDriver(t, options, open)
	}
	h.open(t.TempDir())
	h.app.reloadPluginLanguages()
	h.settle()
	return h, preferences
}

func TestPluginToolWindowsDockAndShowTheirContent(t *testing.T) {
	h, _ := webPanelHarness(t)
	if got := h.zoneItems(zoneRightTop); !slices.Contains(got, webPanelWindow) {
		t.Fatalf("right zone = %v, want the web window", got)
	}
	if got := h.zoneItems(zoneBottomLeft); !slices.Contains(got, webPanelNotes) {
		t.Fatalf("bottom zone = %v, want the text window", got)
	}
	h.button(webPanelNotes)

	h.chromeAction(core.SetChromeOpen(webPanelNotes, true))
	if !h.shows("A plugin may mix text and web windows.") {
		t.Fatal("the text window does not show its text")
	}

	// Before the window's web host is ready the page waits; the headless driver has no
	// web engine, so once it is "ready" the page registers with Core and then reports
	// that it cannot be shown.
	h.chromeAction(core.SetChromeOpen(webPanelWindow, true))
	if !h.showsWrapped("正在打开…") {
		t.Fatal("the web window does not say it is opening")
	}
	h.config.Web.OnReady()
	h.settle()
	if page := h.app.pluginPages[webPanelWindow]; page == nil || page.failure == "" || page.page != nil {
		t.Fatalf("page = %+v, want a failure without an open page", page)
	}
	if !h.showsWrapped("无法显示此窗口") {
		t.Fatal("the web window does not say why it cannot be shown")
	}

	// Hiding the window ends its page.
	h.chromeAction(core.SetChromeOpen(webPanelWindow, false))
	if len(h.app.pluginPages) != 0 {
		t.Fatalf("pages = %v after the window was hidden", h.app.pluginPages)
	}
}

// A disabled plugin's windows leave the stripes, and come back where the user had moved
// them, even after the layout was saved while they were gone.
func TestPluginToolWindowsKeepTheirPlacesWhileDisabled(t *testing.T) {
	h, preferences := webPanelHarness(t)
	h.chromeAction(core.MoveChrome(webPanelNotes, zoneNames[zoneBottomRight], ""))
	if got := h.app.chrome.zoneOf(h.app.chrome.index[webPanelNotes]); got != zoneBottomRight {
		t.Fatalf("moved text window is in zone %d", got)
	}

	if err := pluginstate.New(preferences).SetEnabled(webPanelPlugin, false); err != nil {
		t.Fatal(err)
	}
	h.app.reloadPluginLanguages()
	h.settle()
	if _, known := h.app.chrome.index[webPanelNotes]; known {
		t.Fatal("a disabled plugin's window stayed in the catalog")
	}
	for z := range zoneCount {
		if slices.Contains(h.zoneItems(z), webPanelNotes) {
			t.Fatalf("zone %d still shows the disabled plugin's window", z)
		}
	}
	// A change saved while the plugin is disabled keeps its window's place.
	h.chromeAction(core.MoveChrome(itemCommit, zoneNames[zoneBottomLeft], ""))
	var saved core.ChromeLayout
	if found, err := h.store.Load(layoutFile, &saved); err != nil || !found {
		t.Fatalf("saved layout found = %v, err = %v", found, err)
	}
	kept := false
	for _, placement := range saved.Placements {
		kept = kept || placement.ID == webPanelNotes && placement.Zone == zoneNames[zoneBottomRight]
	}
	if !kept {
		t.Fatalf("the saved layout lost the disabled window's place: %+v", saved.Placements)
	}

	if err := pluginstate.New(preferences).SetEnabled(webPanelPlugin, true); err != nil {
		t.Fatal(err)
	}
	h.app.reloadPluginLanguages()
	h.settle()
	if got := h.app.chrome.zoneOf(h.app.chrome.index[webPanelNotes]); got != zoneBottomRight {
		t.Fatalf("the returning window is in zone %d, want where it was moved", got)
	}
	if got := h.app.chrome.zoneOf(catalogIndex[itemCommit]); got != zoneBottomLeft {
		t.Fatalf("the commit button moved back to zone %d", got)
	}
}

// A plugin command bound to its plugin's tool window toggles the window, so both the command
// palette and a bound keyboard shortcut can open and close it.
func TestPluginToolWindowCommandTogglesWindow(t *testing.T) {
	t.Cleanup(func() { shortcuts.SetPluginActions(nil) })

	const pluginID = "dev.lithe.fixture.hello"
	preferences := themedTestStore(t, "dark")
	pluginRoot := t.TempDir()
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/manifest/hello-lithe.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(pluginRoot, pluginID, "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"en"},
	})
	h.open(t.TempDir())
	h.app.reloadPluginLanguages()
	h.settle()

	windowID := pluginItemPrefix + pluginID + ".window"
	index, ok := h.app.chrome.index[windowID]
	if !ok {
		t.Fatal("the plugin tool window is not in the workbench catalog")
	}
	if len(h.app.pluginCommands) != 1 {
		t.Fatalf("plugin commands = %+v, want one command", h.app.pluginCommands)
	}
	commandID := pluginCommandID(h.app.pluginCommands[0])
	find := func() command {
		t.Helper()
		for _, c := range h.app.commands() {
			if c.id == commandID {
				return c
			}
		}
		t.Fatalf("%s is missing from the command catalog", commandID)
		return command{}
	}
	if h.app.chrome.isOpen(index) {
		t.Fatal("the plugin tool window started open unexpectedly")
	}

	// Command palette path opens and closes the window while staying runnable.
	cmd := find()
	if !cmd.runnable() {
		t.Fatal("the plugin tool window command is disabled while its window is closed")
	}
	h.app.runCommand(cmd, surfacePalette)
	h.settle()
	if !h.app.chrome.isOpen(index) {
		t.Fatal("running the plugin tool window command did not open the window")
	}
	cmd = find()
	if !cmd.runnable() {
		t.Fatal("the plugin tool window command is disabled while its window is open")
	}
	h.app.runCommand(cmd, surfacePalette)
	h.settle()
	if h.app.chrome.isOpen(index) {
		t.Fatal("running the plugin tool window command again did not close the window")
	}

	// Bound keyboard shortcut path dispatches through Viva shortcuts and toggles open/closed,
	// including when the tool window button is hidden from the stripe.
	mods := keymap.Primary | gfx.ModifierAlt | gfx.ModifierShift
	chord := keymap.Chord{Modifiers: mods, Char: 'y'}
	h.app.settings.Keymap = h.app.settings.Keymap.With(commandID, []keymap.Chord{chord})
	h.app.invalidator.Invalidate()
	h.settle()

	pressShortcut := func() {
		t.Helper()
		handled, err := h.driver.ShortcutChord(mods, 'y')
		if err != nil {
			t.Fatalf("ShortcutChord failed: %v", err)
		}
		if !handled {
			t.Fatal("bound plugin tool window shortcut was not handled")
		}
		h.settle()
	}

	pressShortcut()
	if !h.app.chrome.isOpen(index) {
		t.Fatal("pressing the bound shortcut did not open the plugin tool window")
	}
	pressShortcut()
	if h.app.chrome.isOpen(index) {
		t.Fatal("pressing the bound shortcut again did not close the plugin tool window")
	}

	h.chromeAction(core.SetChromeHidden(windowID, true))
	pressShortcut()
	if !h.app.chrome.isOpen(index) {
		t.Fatal("pressing the bound shortcut did not open a hidden plugin tool window")
	}
	pressShortcut()
	if h.app.chrome.isOpen(index) {
		t.Fatal("pressing the bound shortcut again did not close a hidden plugin tool window")
	}
}

// chromeAction applies a layout action and paints its result.
func (h *harness) chromeAction(action core.ChromeAction) {
	h.t.Helper()
	h.app.reduceChrome(action)
	h.app.invalidator.Invalidate()
	h.settle()
}

// A window initializes its WebHost once; project tabs keep their own page objects and bridge
// state. The headless engine cannot open a WebView, so each page reports that failure itself.
func TestPluginToolWindowsKeepWebPagesPerProjectTab(t *testing.T) {
	const windowID = webPanelPlugin + ".window"
	for _, readyBeforeTab := range []bool{true, false} {
		name := "ready-after-tab"
		if readyBeforeTab {
			name = "ready-before-tab"
		}
		t.Run(name, func(t *testing.T) {
			h, _ := webPanelHarness(t)
			t.Cleanup(h.disposeTabs)
			h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
			if readyBeforeTab {
				h.config.Web.OnReady()
			}
			h.chromeAction(core.SetChromeOpen(webPanelWindow, true))
			firstPage := h.app.pluginPages[webPanelWindow]
			if readyBeforeTab && (firstPage == nil || firstPage.failure == "") {
				t.Fatal("the first project's page did not leave the loading state")
			}
			firstProject := h.app.project
			firstHost := &pluginPageHost{plugins: h.app.plugins, project: firstProject, workspace: firstProject.pluginContext, stateLimit: 128}
			if err := firstHost.SetState(t.Context(), webPanelPlugin, windowID, []byte(`{"tab":"alpha"}`)); err != nil {
				t.Fatal(err)
			}

			h.app.openProject(t.TempDir())
			h.settleTabs()
			second := h.app.sessions.active
			if second == h.app {
				t.Fatal("the second project did not open in a new tab")
			}
			second.reduceChrome(core.SetChromeOpen(webPanelWindow, true))
			second.invalidator.Invalidate()
			h.settleTabs()
			if !readyBeforeTab {
				if !h.showsWrapped("正在打开…") || second.pluginPages[webPanelWindow] != nil {
					t.Fatal("the page did not wait for the window's web host")
				}
				h.config.Web.OnReady()
				h.settleTabs()
			}
			secondPage := second.pluginPages[webPanelWindow]
			if h.showsWrapped("正在打开…") || secondPage == nil || secondPage.failure == "" || secondPage.page != nil {
				t.Fatalf("second project's page = %+v, want the headless engine's unsupported failure", secondPage)
			}
			if (firstPage != nil && firstPage == secondPage) || secondPage.project != second.project || h.app.pluginPages[webPanelWindow] != firstPage {
				t.Fatal("the second project reused or reassigned the first project's page")
			}
			if !h.showsWrapped("无法显示此窗口") {
				t.Fatal("the web window did not report the headless engine's failure")
			}
			secondHost := &pluginPageHost{plugins: second.plugins, project: second.project, workspace: secondPage.context, stateLimit: 128}
			if state, err := secondHost.State(t.Context(), webPanelPlugin, windowID); err != nil || len(state) != 0 {
				t.Fatalf("the second project inherited another project's page state: %s, %v", state, err)
			}
			if err := secondHost.SetState(t.Context(), webPanelPlugin, windowID, []byte(`{"tab":"beta"}`)); err != nil {
				t.Fatal(err)
			}
			// A handle from a different generation must neither read the current
			// page nor overwrite its state. Both live tabs stay readable below.
			expired := *secondHost
			expired.workspace.Generation++
			if _, err := expired.State(t.Context(), webPanelPlugin, windowID); !errors.Is(err, pluginservice.ErrContextExpired) {
				t.Fatalf("read through a mismatched page context: %v", err)
			}
			if err := expired.SetState(t.Context(), webPanelPlugin, windowID, []byte(`{"tab":"stale"}`)); !errors.Is(err, pluginservice.ErrContextExpired) {
				t.Fatalf("write through a mismatched page context: %v", err)
			}
			for _, projectState := range []struct {
				host *pluginPageHost
				want string
			}{{firstHost, `{"tab":"alpha"}`}, {secondHost, `{"tab":"beta"}`}} {
				if state, err := projectState.host.State(t.Context(), webPanelPlugin, windowID); err != nil || string(state) != projectState.want {
					t.Fatalf("project page state = %s, %v; want %s", state, err, projectState.want)
				}
			}

			h.app.sessions.activate(h.app)
			h.settleTabs()
			if page := h.app.pluginPages[webPanelWindow]; page == nil || page == secondPage || page.project != firstProject || (firstPage != nil && page != firstPage) {
				t.Fatal("switching projects changed the first project's page")
			}
			second.reduceChrome(core.SetChromeOpen(webPanelWindow, false))
			h.app.sessions.activate(second)
			h.settleTabs()
			if len(second.pluginPages) != 0 || h.app.pluginPages[webPanelWindow] == nil {
				t.Fatal("hiding one project's web page changed another project's page")
			}
		})
	}
}

func TestGearMenuListsAndRunsPluginMenuCommands(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())

	const (
		pluginID    = "dev.lithe.test.menu"
		toolID      = pluginID + ".panel"
		appWindowID = pluginID + ".manager"
	)
	h.app.setPluginTools([]pluginservice.ToolWindow{{
		PluginID: pluginID, ID: toolID, Title: "Sample Panel", Placement: "right", Text: "panel",
	}}, nil)
	h.app.setPluginWindows([]pluginservice.ApplicationWindow{{
		PluginID: pluginID, ID: appWindowID, Title: "Sample Manager",
	}})
	var opened []pluginservice.ApplicationWindow
	h.app.pluginWindowOpen = func(declared pluginservice.ApplicationWindow) error {
		opened = append(opened, declared)
		return nil
	}
	h.app.pluginCommands = []pluginservice.ToolCommand{
		{PluginID: pluginID, ID: "palette-only", Title: "Palette Only", WindowID: appWindowID, Placements: []string{"commandPalette"}},
		{PluginID: pluginID, ID: "open-manager", Title: "Open Sample Manager", WindowID: appWindowID, Placements: []string{"commandPalette", "menu"}},
		{PluginID: pluginID, ID: "toggle-panel", Title: "Toggle Sample Panel", ToolWindowID: toolID, Placements: []string{"menu"}},
		{PluginID: pluginID, ID: "missing-window", Title: "Missing Target", WindowID: pluginID + ".gone", Placements: []string{"menu"}},
	}
	h.settle()

	h.openGearMenu()
	title := h.app.text.Title
	wantHostOnly := []string{
		title.Preferences, h.app.text.Commands.ProjectStructure, title.Plugins,
		h.app.text.Settings.Build, h.app.text.Settings.Toolchains, h.app.text.Settings.Debuggers, h.app.text.Settings.Languages,
		title.LogsAndDiagnostics, title.ThemeMenu, title.Keymap,
	}
	want := append(slices.Clone(wantHostOnly), "Open Sample Manager", "Toggle Sample Panel")
	if got := h.topMenuItems(); !slices.Equal(got, want) {
		t.Fatalf("settings menu = %q, want %q", got, want)
	}

	// Clicking a menu command targeting ui.windows opens the declared window and closes the menu.
	managerItem := center(h.hitLabeled("Open Sample Manager"))
	if err := h.driver.Click(managerItem.X, managerItem.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.title.gearOpen {
		t.Fatal("the gear menu stayed open after choosing a plugin window command")
	}
	if len(opened) != 1 || opened[0].ID != appWindowID {
		t.Fatalf("opened windows = %+v, want [%s]", opened, appWindowID)
	}

	// Clicking a menu command targeting ui.toolWindows toggles that tool window open and closed.
	toolItemID := pluginItemPrefix + toolID
	toolIndex := h.app.chrome.index[toolItemID]
	if h.app.chrome.isOpen(toolIndex) {
		t.Fatal("sample panel started open before choosing its menu command")
	}
	h.openGearMenu()
	panelItem := center(h.hitLabeled("Toggle Sample Panel"))
	if err := h.driver.Click(panelItem.X, panelItem.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.app.chrome.isOpen(toolIndex) {
		t.Fatal("choosing the menu command did not open the plugin tool window")
	}

	// Removing plugin commands restores the host-only settings menu items.
	h.app.pluginCommands = nil
	h.settle()
	h.openGearMenu()
	if got := h.topMenuItems(); !slices.Equal(got, wantHostOnly) {
		t.Fatalf("settings menu after removing plugin = %q, want %q", got, wantHostOnly)
	}
}

func TestPluginUILocalizationUpdatesGearMenuAndToolWindowAcrossLanguages(t *testing.T) {
	const (
		pluginID    = "dev.lithe.test.uil10n"
		toolID      = pluginID + ".panel"
		appWindowID = pluginID + ".manager"
		openCmdID   = pluginID + ".open"
	)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, pluginID, "1.0.0")
	if err := os.MkdirAll(filepath.Join(installed, "l10n"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schemaVersion": 0,
  "id": "` + pluginID + `",
  "displayName": "Sample Plugin",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": { "ui": 0, "backend": 0 },
  "vendor": { "id": "dev.lithe", "displayName": "Lithe", "signatureRequirement": "publisherPackage" },
  "permissions": ["ui.contribute", "backend.launch"],
  "activationEvents": ["onView:` + toolID + `", "onView:` + appWindowID + `", "onCommand:` + openCmdID + `"],
  "ui": {
    "toolWindows": [{ "id": "` + toolID + `", "title": "Sample Agents", "placement": "right", "text": "hello" }],
    "windows": [{ "id": "` + appWindowID + `", "title": "AI Management", "processView": { "function": "window.open", "protocol": 1 } }],
    "commands": [{ "id": "` + openCmdID + `", "title": "AI Management (Sample Plugin)", "windowID": "` + appWindowID + `", "placements": ["commandPalette", "menu"] }]
  },
  "backend": { "launch": { "kind": "packaged", "path": "bin/backend" } }
}`
	zhL10n := `{
  "ui": {
    "toolWindows": { "` + toolID + `": { "title": "Agents（示例插件）" } },
    "windows": { "` + appWindowID + `": { "title": "AI 管理" } },
    "commands": { "` + openCmdID + `": { "title": "AI 管理（示例插件）" } }
  }
}`
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "l10n", "zh-Hans.json"), []byte(zhL10n), 0o600); err != nil {
		t.Fatal(err)
	}
	prefDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(prefDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(prefDir)
	if err := pluginstate.New(preferences).SetEnabled(pluginID, true); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"zh-Hans"},
	})
	h.open(t.TempDir())
	h.app.reloadPluginLanguages()
	h.settle()

	h.openGearMenu()
	if got := h.topMenuItems(); !slices.Contains(got, "AI 管理（示例插件）") {
		t.Fatalf("zh-Hans gear menu = %q, want localized plugin command", got)
	}
	toolItem := h.app.chrome.catalog[h.app.chrome.index[pluginItemPrefix+toolID]]
	if got := toolItem.label(h.app.text); got != "Agents（示例插件）" {
		t.Fatalf("zh-Hans tool window title = %q, want Agents（示例插件）", got)
	}
	if win := h.app.pluginWindow(pluginID, appWindowID); win == nil || win.Title != "AI 管理" {
		t.Fatalf("zh-Hans application window = %+v, want title AI 管理", win)
	}

	// Switching UI language to English reloads plugin UI titles back to the manifest text.
	h.app.title.gearOpen = false
	h.app.setLanguage("en")
	h.settle()
	h.openGearMenu()
	if got := h.topMenuItems(); !slices.Contains(got, "AI Management (Sample Plugin)") {
		t.Fatalf("en gear menu = %q, want manifest English plugin command", got)
	}
	toolItem = h.app.chrome.catalog[h.app.chrome.index[pluginItemPrefix+toolID]]
	if got := toolItem.label(h.app.text); got != "Sample Agents" {
		t.Fatalf("en tool window title = %q, want Sample Agents", got)
	}
}
