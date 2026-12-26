package aiwindow

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// libraryWindow is the window on the Library page's tab over the library of three agents, painted
// once the library is read.
func libraryWindow(t *testing.T, tab libraryTab) (*window, *app.Driver, *fakeSource, *hostLog) {
	t.Helper()
	w, log := openScenario(t, i18n.English, false, PageLibrary)
	withThreeAgents(w.model)
	w.model.showLibraryTab(tab)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	paint(t, driver)
	settle(t, w.model)
	paint(t, driver)
	return w, driver, w.model.opts.Source.(*fakeSource), log
}

// hitsOf are the hits of the frame with the label, in the order they were declared.
func hitsOf(driver *app.Driver, label string) []gfx.Hit {
	var hits []gfx.Hit
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label {
			hits = append(hits, hit)
		}
	}
	return hits
}

func clickHit(t *testing.T, driver *app.Driver, hit gfx.Hit) {
	t.Helper()
	if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	paint(t, driver)
}

// An item's agent switches lie stacked, each over the one before it, and fan out where the pointer
// is on them: the stack is as wide as one switch and the visible part of each of the others, and
// fanned, the switches lie a gap apart.
func TestLibraryAgentSwitchesStackAndFanOutUnderThePointer(t *testing.T) {
	_, driver, _, _ := libraryWindow(t, libraryServers)
	en := i18n.English
	name := func(key, agent string) string {
		return i18n.SharedFormat(en, key, map[string]string{"agent": agent})
	}
	// docs-search is on in Alpha and Gamma and off in Beta: the only server with Beta's off.
	beta := hitsOf(driver, name("desktop.aiWindow.library.chip.off", "Beta Agent"))
	if len(beta) != 1 {
		t.Fatalf("%d switches of Beta being off, want 1", len(beta))
	}
	var alpha gfx.Hit
	for _, hit := range hitsOf(driver, name("desktop.aiWindow.library.chip.on", "Alpha Agent")) {
		if hit.Bounds.Y == beta[0].Bounds.Y {
			alpha = hit
		}
	}
	gamma := hitsOf(driver, name("desktop.aiWindow.library.chip.on", "Gamma Agent"))
	if alpha.Bounds.Width != chipSize || alpha.Bounds.Height != chipSize || len(gamma) == 0 {
		t.Fatalf("alpha %v, %d switches of Gamma", alpha.Bounds, len(gamma))
	}
	if pitch := beta[0].Bounds.X - alpha.Bounds.X; pitch != chipStack {
		t.Fatalf("stacked, the switches start %v apart, want %v", pitch, float32(chipStack))
	}

	// The pointer on the stack fans it out; the last switch, which keeps its place, is the one to rest on.
	last := gamma[0]
	if err := driver.Move(last.Bounds.X+last.Bounds.Width/2, last.Bounds.Y+last.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	// The switches glide to their places over a moment.
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	alpha = hitsOf(driver, name("desktop.aiWindow.library.chip.on", "Alpha Agent"))[0]
	beta = hitsOf(driver, name("desktop.aiWindow.library.chip.off", "Beta Agent"))
	if pitch := beta[0].Bounds.X - alpha.Bounds.X; pitch != chipSize+chipFan {
		t.Fatalf("fanned, the switches start %v apart, want %v", pitch, float32(chipSize+chipFan))
	}
}

// The checkbox of a row selects it; the bar that shows then turns the selected items on for the
// agents that lack them.
func TestLibraryRowCheckboxesSelectAndTheBarTurnsTheSelectionOn(t *testing.T) {
	w, driver, source, log := libraryWindow(t, libraryServers)
	l := &w.model.library
	en := i18n.English
	row := func(name string) string {
		return i18n.SharedFormat(en, "desktop.aiWindow.library.pick.row", map[string]string{"name": name})
	}
	turnOn := i18n.Shared(en, "desktop.aiWindow.library.pick.turnOn")
	if len(hitsOf(driver, turnOn)) != 0 {
		t.Fatal("the bar shows with nothing selected")
	}

	for _, name := range []string{"docs-search", "web-fetch"} {
		hits := hitsOf(driver, row(name))
		if len(hits) != 1 {
			t.Fatalf("%d checkboxes of %s", len(hits), name)
		}
		clickHit(t, driver, hits[0])
	}
	if got := l.pickedKeys(libraryServers); !slices.Equal(got, []string{"docs-search", "web-fetch"}) {
		t.Fatalf("selected %v", got)
	}
	bar := hitsOf(driver, turnOn)
	if len(bar) != 1 {
		t.Fatalf("%d turn on buttons with two rows selected", len(bar))
	}
	clickHit(t, driver, bar[0])
	settle(t, w.model)
	want := []appliedChange{
		{betaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"}},
		{gammaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "web-fetch"}},
	}
	wantChanges(t, source, want...)
	wantActions(t, log, "aiWindow.library.batch.apply")

	// The checkbox over the list selects every row, and clears them once all are selected.
	paint(t, driver)
	all := hitsOf(driver, i18n.Shared(en, "desktop.aiWindow.library.pick.all"))
	if len(all) == 0 {
		t.Fatal("no select-all checkbox")
	}
	clickHit(t, driver, all[0])
	if got := l.pickedKeys(libraryServers); len(got) != 3 {
		t.Fatalf("select all gave %v", got)
	}
}

// A click on the path of an agent's instruction file shows the file in the file manager and does
// not open the row's editor.
func TestLibraryInstructionPathShowsTheFileInTheFileManager(t *testing.T) {
	w, driver, _, log := libraryWindow(t, libraryInstructions)
	hits := hitsOf(driver, w.revealLabel())
	if len(hits) < 2 {
		t.Fatalf("%d paths, want one for each agent", len(hits))
	}
	clickHit(t, driver, hits[0])
	settle(t, w.model)
	if !slices.Equal(log.revealed, []string{testHome + "/.alpha/AGENTS.md"}) {
		t.Fatalf("revealed %v", log.revealed)
	}
	if w.model.library.openAgent != "" {
		t.Fatalf("the click on the path opened the row of %q", w.model.library.openAgent)
	}
}

// The header's folder button shows the directory Core keeps the library in.
func TestTheLibraryFolderButtonShowsCoresDirectory(t *testing.T) {
	w, driver, _, log := libraryWindow(t, libraryServers)
	hits := hitsOf(driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.openFolder"))
	if len(hits) != 1 {
		t.Fatalf("%d folder buttons, want 1", len(hits))
	}
	clickHit(t, driver, hits[0])
	settle(t, w.model)
	if !slices.Equal(log.revealed, []string{testHome + "/.lithe/agent-library"}) {
		t.Fatalf("revealed %v", log.revealed)
	}
}

// A file that is not there yet shows its directory.
func TestLibraryInstructionPathOfAMissingFileShowsItsDirectory(t *testing.T) {
	w, driver, _, log := libraryWindow(t, libraryInstructions)
	hits := hitsOf(driver, w.revealLabel())
	if len(hits) != 3 {
		t.Fatalf("%d paths, want 3", len(hits))
	}
	clickHit(t, driver, hits[2])
	settle(t, w.model)
	if !slices.Equal(log.revealed, []string{filepath.FromSlash(testHome + "/.gamma")}) {
		t.Fatalf("revealed %v", log.revealed)
	}
}

func TestLibraryCodeAreasUseMonospace(t *testing.T) {
	// The set row previews the first line. Only the editor paints the second.
	const line = "echo 'Wi  00'"
	const value = "first line\n" + line
	for _, tc := range []struct {
		name string
		tab  libraryTab
		open func(*Model)
	}{
		{"instruction-set", libraryInstructions, func(m *Model) {
			set := m.library.draft.sets[0]
			m.library.openSet = set.ID
			set.Text = value
		}},
		{"agent-extra", libraryInstructions, func(m *Model) {
			m.library.openAgent = alphaKey
			m.library.draft.agent(alphaKey).Extra = value
		}},
		{"server-args", libraryServers, func(m *Model) {
			m.openServer("")
			m.library.server.args = value
		}},
		{"hook-command", libraryHooks, func(m *Model) {
			m.openHook("")
			m.library.hook.command = value
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, driver, _, _ := libraryWindow(t, tc.tab)
			tc.open(w.model)
			paint(t, driver)
			for _, text := range driver.Snapshot().Texts {
				if text.Value == line {
					if !text.Style.Mono {
						t.Errorf("%q painted in a proportional font", line)
					}
					return
				}
			}
			t.Fatalf("did not paint %q", line)
		})
	}
}
