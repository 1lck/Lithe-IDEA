package settingswindow

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// interfaceFacts are plugins that draw their interface in each of the ways, in several at once
// and in none.
func interfaceFacts() []PluginFacts {
	return []PluginFacts{
		{ID: "dev.lithe.test.library", Name: "Library Panel", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceNative},
			Capabilities: []PluginCapability{{Kind: CapabilityToolWindow, ID: "library", Title: "Library"}}},
		{ID: "dev.lithe.test.mixed", Name: "Mixed Panels", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceNative, PluginInterfaceWeb, PluginInterfaceView},
			Capabilities: []PluginCapability{{Kind: CapabilityToolWindow, ID: "mixed", Title: "Mixed"}}},
		{ID: "dev.lithe.test.own", Name: "Own Process", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceProcess},
			Capabilities: []PluginCapability{{Kind: CapabilityWindow, ID: "manager", Title: "Manager"}}},
		{ID: "dev.lithe.test.page", Name: "Page Panel", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceWeb},
			Capabilities: []PluginCapability{{Kind: CapabilityToolWindow, ID: "page", Title: "Page"}}},
		{ID: "dev.lithe.test.server", Name: "Plain Server", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Capabilities: []PluginCapability{{Kind: CapabilityLanguageServer, ID: "plain", Title: "plain-ls"}}},
		{ID: "dev.lithe.test.settings", Name: "Settings Page", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces: []string{PluginInterfaceView}, Settings: 1},
		{ID: "dev.lithe.test.terminal", Name: "Terminal Provider", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Interfaces:   []string{PluginInterfaceNative},
			Capabilities: []PluginCapability{{Kind: CapabilityTerminal, ID: "terminal", Title: "Test Terminal"}}},
		{ID: "dev.lithe.test.text", Name: "Text Notes", Vendor: "Test", Version: "1.0.0", Source: PluginSourceDisk,
			Capabilities: []PluginCapability{{Kind: CapabilityToolWindow, ID: "text", Title: "Notes"}}},
	}
}

func interfaceFilterWindow(language i18n.Language, theme string) *window {
	w := newWindow(NewController(Options{
		Text: func() *i18n.Messages { return i18n.For(language) }, Language: func() i18n.Language { return language },
		SystemLanguage: language, SystemDark: func() bool { return theme == "dark" },
		Marketplace:      func(context.Context) (marketplace.Snapshot, error) { return marketplace.Snapshot{}, nil },
		InstalledPlugins: interfaceFacts,
		PluginState:      func(string) PluginState { return PluginState{Installed: true, Version: "1.0.0", Enabled: true} },
	}), Values{Theme: theme, Language: language.Code()})
	w.sess.page = pagePlugins
	return w
}

// interfaceFilters are the interface filters with their group, slash word and the plugins each
// one keeps.
var interfaceFilters = []struct {
	group, filter int
	token         string
	want          []string
}{
	{installedByKind, installedInterface, "ui", []string{"Library Panel", "Mixed Panels", "Own Process", "Page Panel", "Settings Page", "Terminal Provider", "Text Notes"}},
	{installedByInterface, installedNativeUI, "native", []string{"Library Panel", "Mixed Panels", "Terminal Provider"}},
	{installedByInterface, installedProcessUI, "process", []string{"Own Process"}},
	{installedByInterface, installedWebView, "webview", []string{"Mixed Panels", "Page Panel"}},
	{installedByInterface, installedDeclarativeUI, "declarative", []string{"Mixed Panels", "Settings Page"}},
}

// listed are the names of the plugins the list shows.
func (s *installedState) listed() []string {
	var names []string
	for _, row := range s.rows {
		if row.heading == "" {
			names = append(names, row.name)
		}
	}
	return names
}

// filterInstalled picks filter in its group through the funnel's panel and closes the panel.
func (d *windowDriver) filterInstalled(group, filter int) {
	d.t.Helper()
	language := d.w.marketLanguage()
	funnel := i18n.Shared(language, "native.filterResults")
	title, option := installedGroupTitle(language, group)
	if filter != installedAll {
		option = installedFilterTitle(language, filter)
	}
	d.click(funnel)
	d.pump()
	d.clickRole(title, gfx.RoleCombobox)
	d.pump()
	d.clickRole(option, gfx.RoleOption)
	d.pump()
	if d.w.installed.filters[group] != filter {
		d.t.Fatalf("%s: choosing %q left filter %d", title, option, d.w.installed.filters[group])
	}
	d.click(funnel)
	d.pump()
	if d.w.installed.filterOpen {
		d.t.Fatal("the funnel did not close its panel")
	}
}

// clickRole clicks the control with the label and the role, which other controls may share the
// label with.
func (d *windowDriver) clickRole(label string, role gfx.Role) {
	d.t.Helper()
	hit, ok := findRoleHit(d, label, role)
	if !ok {
		d.t.Fatalf("no control %q with role %v", label, role)
	}
	d.clickHit(hit)
}

func openInterfaceFilterWindow(t *testing.T) (*window, *windowDriver) {
	t.Helper()
	w := interfaceFilterWindow(i18n.English, "light")
	d := openWindow(t, w, func(config *app.Config) { config.Width, config.Height = 1100, 800 })
	d.until("the marketplace index", func() bool { return w.market.status == marketReady })
	d.pump()
	return w, d
}

func TestInstalledFiltersByHowPluginsDrawTheirInterface(t *testing.T) {
	for _, item := range interfaceFilters {
		t.Run(item.token, func(t *testing.T) {
			w, d := openInterfaceFilterWindow(t)
			d.filterInstalled(item.group, item.filter)
			if !slices.Equal(w.installed.listed(), item.want) {
				t.Fatalf("lists %q, want %q", w.installed.listed(), item.want)
			}
		})
	}
}

// Every group narrows the list, a choice takes effect while the panel is open, and Reset brings
// every plugin back.
func TestInstalledFilterGroupsCombineUntilReset(t *testing.T) {
	w, d := openInterfaceFilterWindow(t)
	all := len(w.installed.listed())
	d.filterInstalled(installedByInterface, installedNativeUI)
	d.filterInstalled(installedByKind, installedInterface)
	d.filterInstalled(installedBySource, installedOfficial)
	if got := w.installed.listed(); len(got) != 0 {
		t.Fatalf("local plugins pass the official filter: %q", got)
	}
	d.filterInstalled(installedBySource, installedLocal)
	d.filterInstalled(installedByStatus, installedDisabled)
	if got := w.installed.listed(); len(got) != 0 {
		t.Fatalf("enabled plugins pass the disabled filter: %q", got)
	}
	d.click(i18n.Shared(i18n.English, "native.filterResults"))
	d.pump()
	d.clickRole(i18n.Shared(i18n.English, "native.status"), gfx.RoleCombobox)
	d.pump()
	d.clickRole(i18n.Shared(i18n.English, "native.enabled.variant2"), gfx.RoleOption)
	d.pump()
	want := []string{"Library Panel", "Mixed Panels", "Terminal Provider"}
	if !w.installed.filterOpen || !slices.Equal(w.installed.listed(), want) {
		t.Fatalf("panel open %v lists %q, want %q at once", w.installed.filterOpen, w.installed.listed(), want)
	}
	d.click(i18n.Shared(i18n.English, "desktop.plugins.resetFilters"))
	d.pump()
	if w.installed.filtered() || len(w.installed.listed()) != all {
		t.Fatalf("reset left filters %v listing %q", w.installed.filters, w.installed.listed())
	}
}

// A filter that moves the chosen plugin to another row moves the highlight with it.
func TestInstalledFilterMovesTheHighlightWithTheChosenPlugin(t *testing.T) {
	w, d := openInterfaceFilterWindow(t)
	highlighted := func() string {
		if row := w.installed.list.Selected(); row >= 0 && row < len(w.installed.rows) {
			return w.installed.rows[row].name
		}
		return ""
	}
	d.click("Settings Page")
	d.pump()
	for _, filter := range []int{installedDeclarativeUI, installedAll} {
		d.filterInstalled(installedByInterface, filter)
		if w.installed.selected != "dev.lithe.test.settings" || highlighted() != "Settings Page" {
			t.Fatalf("filter %d: chosen %q, highlighted %q", filter, w.installed.selected, highlighted())
		}
	}
	d.click("Page Panel")
	d.pump()
	if w.installed.selected != "dev.lithe.test.page" || highlighted() != "Page Panel" {
		t.Fatalf("a click after filtering chose %q, highlighted %q", w.installed.selected, highlighted())
	}
}

// filterHelp is the info button of the open panel. The overview beside it has one with the same
// help, so the panel's is the one over its interface choices.
func (d *windowDriver) filterHelp() gfx.Hit {
	d.t.Helper()
	language := d.w.marketLanguage()
	title, _ := installedGroupTitle(language, installedByInterface)
	choices, ok := findRoleHit(d, title, gfx.RoleCombobox)
	if !ok {
		d.t.Fatal("the filter panel is not open")
	}
	help := i18n.Shared(language, "desktop.plugins.interfaceHelp")
	for _, hit := range d.driver.Snapshot().Hits {
		if hit.Hint == help && !hit.IsLabel && !hit.Backdrop &&
			hit.Bounds.X >= choices.Bounds.X && hit.Bounds.X+hit.Bounds.Width <= choices.Bounds.X+choices.Bounds.Width {
			return hit
		}
	}
	d.t.Fatal("the filter panel does not explain the interface kinds")
	return gfx.Hit{}
}

// hoverFilterHelp opens the help of the panel's info button.
func (d *windowDriver) hoverFilterHelp() {
	d.t.Helper()
	info := d.filterHelp().Bounds
	if err := d.driver.Move(info.X+info.Width/2, info.Y+info.Height/2); err != nil {
		d.t.Fatal(err)
	}
	for range 2 {
		if err := d.driver.Advance(time.Second); err != nil {
			d.t.Fatal(err)
		}
	}
	if !d.showsHelp(i18n.Shared(d.w.marketLanguage(), "desktop.plugins.interfaceHelp")) {
		d.t.Fatal("the help of the interface filters is not shown")
	}
}

func TestInstalledFilterPanelExplainsTheInterfaces(t *testing.T) {
	_, d := openInterfaceFilterWindow(t)
	d.click(i18n.Shared(i18n.English, "native.filterResults"))
	d.pump()
	d.hoverFilterHelp()
}

func TestInstalledSlashOffersTheInterfaceFilters(t *testing.T) {
	for _, item := range interfaceFilters {
		t.Run(item.token, func(t *testing.T) {
			w, d := openInterfaceFilterWindow(t)
			d.click(i18n.Shared(i18n.English, "native.typeToSeeOptions"))
			d.typeText("/" + item.token)
			d.pump()
			d.click(installedFilterTitle(i18n.English, item.filter))
			d.pump()
			if w.installed.filters[item.group] != item.filter || w.installed.query != "" || !slices.Equal(w.installed.listed(), item.want) {
				t.Fatalf("filters %v with query %q list %q, want %q", w.installed.filters, w.installed.query, w.installed.listed(), item.want)
			}
		})
	}
}

// Every filter belongs to one group, so the slash menu can place it.
func TestInstalledFiltersBelongToOneGroup(t *testing.T) {
	for filter := installedAll + 1; filter < installedFilterCount; filter++ {
		groups := 0
		for _, filters := range installedGroupFilters {
			if slices.Contains(filters, filter) {
				groups++
			}
		}
		if groups != 1 || installedFilterTokens[filter] == "" {
			t.Fatalf("filter %d (%q) is in %d groups", filter, installedFilterTokens[filter], groups)
		}
	}
}

// The overview tags a plugin with every way it draws its interface.
func TestInstalledOverviewTagsEveryInterface(t *testing.T) {
	w, d := openInterfaceFilterWindow(t)
	native, web, declarative := installedFilterTitle(i18n.English, installedNativeUI), installedFilterTitle(i18n.English, installedWebView), installedFilterTitle(i18n.English, installedDeclarativeUI)
	for _, item := range []struct {
		id, name string
		want     [3]bool
	}{
		{"dev.lithe.test.mixed", "Mixed Panels", [3]bool{true, true, true}},
		{"dev.lithe.test.settings", "Settings Page", [3]bool{false, false, true}},
		{"dev.lithe.test.server", "Plain Server", [3]bool{}},
	} {
		d.click(item.name)
		d.pump()
		if w.installed.selected != item.id {
			t.Fatalf("clicking %q chose %q", item.name, w.installed.selected)
		}
		if got := [3]bool{d.text(native), d.text(web), d.text(declarative)}; got != item.want {
			t.Fatalf("%s: tags %v, want %v", item.id, got, item.want)
		}
	}
}

// A terminal provider's card on the Features tab names its kind.
func TestTerminalProviderCapabilityHasATitle(t *testing.T) {
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		if capabilityKindTitle(language, CapabilityTerminal) == "" {
			t.Fatalf("%s: the terminal provider kind has no title", language.Code())
		}
	}
}
