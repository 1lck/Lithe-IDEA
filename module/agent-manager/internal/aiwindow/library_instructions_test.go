package aiwindow

import (
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// The words of the Instructions tab the tests look for, in English.
var (
	writeLabel     = i18n.Shared(i18n.English, "desktop.aiWindow.library.instructions.write")
	overwriteLabel = i18n.Shared(i18n.English, "desktop.aiWindow.library.instructions.replace")
	mergeLabel     = i18n.Shared(i18n.English, "desktop.aiWindow.library.instructions.import")
)

// setInstructionFile makes the instruction file of the agent of key hold state with ownLines lines
// of the user's own text, and the agent follow the library or not, in the library the fake reads.
func setInstructionFile(view *agents.LibraryView, key, state string, ownLines uint64, follows bool) {
	agent := libraryAgentOf(view, key)
	agent.Instructions.State, agent.Instructions.OwnLines = state, ownLines
	settings := view.Library.Instructions.Agents
	if settings == nil {
		settings = map[string]agents.AgentInstructions{}
		view.Library.Instructions.Agents = settings
	}
	settings[key] = agents.AgentInstructions{Enabled: follows, Extra: settings[key].Extra}
}

// instructionsWindow is the window on the Instructions tab over the library of three agents, with
// mutate having changed the library the fake reads before the window reads it. The two agents it
// does not mention are up to date and do not follow the library, so they offer nothing.
func instructionsWindow(t *testing.T, mutate func(view *agents.LibraryView)) (*window, *app.Driver, *fakeSource, *hostLog) {
	t.Helper()
	w, log := openScenario(t, i18n.English, false, PageLibrary)
	withThreeAgents(w.model)
	source := w.model.opts.Source.(*fakeSource)
	for _, key := range []string{alphaKey, betaKey, gammaKey} {
		setInstructionFile(&source.library, key, agents.InstructionsCurrent, 0, false)
	}
	if mutate != nil {
		mutate(&source.library)
	}
	w.model.showLibraryTab(libraryInstructions)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	paint(t, driver)
	settle(t, w.model)
	paint(t, driver)
	return w, driver, source, log
}

// The buttons of an agent's row follow what its file holds: Write for a block that lags the
// library or is missing, and only for an agent that follows the library; Overwrite for a block
// edited outside Lithe; Merge into Library whenever the file holds text of the user's own; and
// nothing for a file Lithe cannot read or is too large for it, which only its state explains.
func TestInstructionRowsOfferWhatTheStateOfTheFileAllows(t *testing.T) {
	cases := []struct {
		name     string
		state    string
		ownLines uint64
		follows  bool
		want     []string
	}{
		{"absent file of an agent that follows", agents.InstructionsAbsent, 0, true, []string{writeLabel}},
		{"no block", agents.InstructionsNoBlock, 0, true, []string{writeLabel}},
		{"no block with the user's own text", agents.InstructionsNoBlock, 2, true, []string{writeLabel, mergeLabel}},
		{"stale block", agents.InstructionsStale, 0, true, []string{writeLabel}},
		{"stale block of an agent that does not follow", agents.InstructionsStale, 0, false, nil},
		{"edited block", agents.InstructionsEdited, 3, true, []string{overwriteLabel, mergeLabel}},
		{"edited block of an agent that does not follow", agents.InstructionsEdited, 3, false, []string{mergeLabel}},
		{"up to date", agents.InstructionsCurrent, 0, true, nil},
		{"up to date with the user's own text", agents.InstructionsCurrent, 4, true, []string{mergeLabel}},
		{"too large", agents.InstructionsTooLarge, 0, true, nil},
		{"unreadable", agents.InstructionsUnreadable, 0, true, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, driver, _, _ := instructionsWindow(t, func(view *agents.LibraryView) {
				setInstructionFile(view, alphaKey, tc.state, tc.ownLines, tc.follows)
			})
			var got []string
			for _, label := range []string{writeLabel, overwriteLabel, mergeLabel} {
				if n := len(hitsOf(driver, label)); n > 1 {
					t.Fatalf("%d buttons named %q, want at most 1", n, label)
				} else if n == 1 {
					got = append(got, label)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("buttons = %v, want %v", got, tc.want)
			}
		})
	}
}

// Each state that needs the user's attention is told in the row, with the explanation in a note.
func TestInstructionRowsSayWhatStateTheFileIsIn(t *testing.T) {
	for state, label := range map[string]string{
		agents.InstructionsAbsent:     "desktop.aiWindow.library.state.absent",
		agents.InstructionsNoBlock:    "desktop.aiWindow.library.state.noBlock",
		agents.InstructionsCurrent:    "desktop.aiWindow.library.state.current",
		agents.InstructionsStale:      "desktop.aiWindow.library.state.stale",
		agents.InstructionsEdited:     "desktop.aiWindow.library.state.edited",
		agents.InstructionsTooLarge:   "desktop.aiWindow.library.state.tooLarge",
		agents.InstructionsUnreadable: "desktop.aiWindow.library.state.unreadable",
	} {
		t.Run(state, func(t *testing.T) {
			_, driver, _, _ := instructionsWindow(t, func(view *agents.LibraryView) {
				setInstructionFile(view, alphaKey, state, 0, true)
			})
			// Every agent but Alpha is up to date, so a state other than that is Alpha's.
			want := i18n.Shared(i18n.English, label)
			if state == agents.InstructionsCurrent {
				if n := countTexts(driver, want); n != 3 {
					t.Fatalf("%q painted %d times, want 3", want, n)
				}
				return
			}
			if n := countTexts(driver, want); n != 1 {
				t.Fatalf("%q painted %d times, want 1", want, n)
			}
		})
	}
}

// countTexts counts the texts of the driver's last frame that are exactly text.
func countTexts(driver *app.Driver, text string) int {
	n := 0
	for _, painted := range driver.Snapshot().Texts {
		if painted.Value == text {
			n++
		}
	}
	return n
}

// Write needs no confirmation: it brings Lithe's block up to date and leaves the user's text alone,
// and writes without replace, so that a block edited outside Lithe is never written over unasked.
func TestWriteBringsTheBlockUpToDateWithoutAsking(t *testing.T) {
	w, driver, source, log := instructionsWindow(t, func(view *agents.LibraryView) {
		setInstructionFile(view, alphaKey, agents.InstructionsStale, 0, true)
	})
	clickHit(t, driver, hitsOf(driver, writeLabel)[0])
	settle(t, w.model)
	if w.model.library.confirm.open {
		t.Fatal("Write asked before it wrote")
	}
	wantChanges(t, source, appliedChange{alphaKey, agents.LibraryChange{Category: "instructions", Op: "write"}})
	wantActions(t, log, "aiWindow.library.apply")
	paint(t, driver)
	if len(hitsOf(driver, writeLabel)) != 0 {
		t.Fatal("the file is up to date and the row still offers to write it")
	}
}

// Overwrite replaces a block edited outside Lithe, whose text then lives only in the backup, so it
// asks first, says which file, and writes with replace once the user confirms.
func TestOverwriteAsksAndThenWritesWithReplace(t *testing.T) {
	w, driver, source, log := instructionsWindow(t, func(view *agents.LibraryView) {
		setInstructionFile(view, alphaKey, agents.InstructionsEdited, 0, true)
	})
	m := w.model
	clickHit(t, driver, hitsOf(driver, overwriteLabel)[0])
	confirm := &m.library.confirm
	wantTitle := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.confirmReplaceTitle", map[string]string{"agent": "Alpha Agent"})
	wantText := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.confirmReplaceText", map[string]string{"path": "~/.alpha/AGENTS.md"})
	if !confirm.open || confirm.title != wantTitle || confirm.text != wantText || confirm.action != overwriteLabel {
		t.Fatalf("confirmation = %+v", *confirm)
	}
	wantChanges(t, source)

	confirm.run()
	*confirm = confirmDialog{}
	settle(t, m)
	wantChanges(t, source, appliedChange{alphaKey, agents.LibraryChange{Category: "instructions", Op: "write", Replace: true}})
	wantActions(t, log, "aiWindow.library.apply")
	if file := m.instructionFile(alphaKey); file == nil || file.State != agents.InstructionsCurrent {
		t.Fatalf("after the overwrite the file is %+v", file)
	}
}

// A refusal of a write over an edited block, which a stale view of the state can still send, is
// Core's answer and not something to hide: the code shows over the page.
func TestWriteRefusedOverAnEditedBlockShowsItsCode(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	setInstructionFile(&source.library, alphaKey, agents.InstructionsEdited, 0, true)
	m.writeInstructions(alphaKey, false)
	settle(t, m)
	if m.library.notice != "agentLibrary.otherInstructions" || len(log.failures) != 1 {
		t.Fatalf("notice %q, failures %v", m.library.notice, log.failures)
	}
}

// What a save did to each following agent's file is listed on the tab: written, unchanged, skipped
// and failed, the last two with the reason in words.
func TestSavedInstructionsListWhatCoreDidToEachFile(t *testing.T) {
	w, driver, source, _ := instructionsWindow(t, nil)
	m := w.model
	source.syncs = []agents.InstructionSync{
		{Agent: alphaKey, Result: agents.SyncWritten},
		{Agent: betaKey, Result: agents.SyncSkipped, Reason: "agentLibrary.otherInstructions"},
		{Agent: gammaKey, Result: agents.SyncFailed, Reason: "agentLibrary.unreadable"},
	}
	m.library.draft.sets[0].Text = "Changed."
	m.saveInstructions()
	settle(t, m)
	paint(t, driver)
	if m.library.notice != "" {
		t.Fatalf("a file Core could not write was shown over the page as %q", m.library.notice)
	}
	en := i18n.English
	for _, key := range []string{
		"desktop.aiWindow.library.instructions.synced",
		"desktop.aiWindow.library.instructions.sync.written",
		"desktop.aiWindow.library.instructions.sync.skipped",
		"desktop.aiWindow.library.instructions.sync.failed",
		"desktop.aiWindow.error.otherInstructions",
		"desktop.aiWindow.error.unreadable",
	} {
		if text := i18n.Shared(en, key); !paints(driver, text) {
			t.Errorf("the tab does not show %q", text)
		}
	}
	if paints(driver, i18n.Shared(en, "desktop.aiWindow.library.instructions.sync.unchanged")) {
		t.Error("the tab shows an agent as unchanged that Core wrote")
	}

	// The list goes away when the user puts it away.
	clickHit(t, driver, hitsOf(driver, i18n.Shared(en, "desktop.aiWindow.dismiss"))[0])
	if len(m.library.synced) != 0 || paints(driver, i18n.Shared(en, "desktop.aiWindow.library.instructions.synced")) {
		t.Fatal("the list stayed after it was dismissed")
	}
}

// A save from another tab, of a server, writes the blocks too, and a file Core could not write is
// not dropped: it is listed and logged like one of the instructions' own save.
func TestAServerSaveListsAFailedInstructionWrite(t *testing.T) {
	source := newFakeSource()
	source.syncs = []agents.InstructionSync{{Agent: alphaKey, Result: agents.SyncFailed, Reason: "agentLibrary.fileTooLarge"}}
	m, log := startedModel(t, source, PageLibrary)
	m.openServer("docs-search")
	m.library.server.command = "npx2"
	m.saveServer()
	settle(t, m)
	if want := source.syncs; !slices.Equal(m.library.synced, want) {
		t.Fatalf("synced = %+v, want %+v", m.library.synced, want)
	}
	if want := [][2]string{{"agentLibrary.instructions.write", "agentLibrary.fileTooLarge"}}; len(log.failures) != 1 || log.failures[0] != want[0] {
		t.Fatalf("failures = %v, want %v", log.failures, want)
	}
}

// A set shows its own switch and whom it applies to: every agent, the agents it names, or their
// number once there are more than two.
func TestInstructionSetsShowTheirScope(t *testing.T) {
	_, driver, _, _ := instructionsWindow(t, func(view *agents.LibraryView) {
		sets := view.Library.Instructions.Sets
		sets[0].Agents = nil
		sets[1].Agents = []string{betaKey, alphaKey}
		view.Library.Instructions.Sets = append(sets, agents.InstructionSet{ID: "set-3", Name: "Everyone listed", Text: "x", On: true, Agents: []string{alphaKey, betaKey, gammaKey}})
	})
	en := i18n.English
	for _, want := range []string{
		i18n.Shared(en, "desktop.aiWindow.library.instructions.scope.all"),
		"Alpha Agent, Beta Agent",
		i18n.SharedFormat(en, "desktop.aiWindow.library.instructions.scope.many", map[string]string{"count": "3"}),
	} {
		if countTexts(driver, want) != 1 {
			t.Errorf("%q painted %d times, want 1", want, countTexts(driver, want))
		}
	}
	for _, name := range []string{"Team rules", "Reviews", "Everyone listed"} {
		label := i18n.SharedFormat(en, "desktop.aiWindow.library.instructions.turnOn", map[string]string{"name": name})
		if len(hitsOf(driver, label)) != 1 {
			t.Errorf("no switch for %q", name)
		}
	}
}

// The switch of a set changes the draft, not the library: nothing is written until Save.
func TestInstructionSetSwitchEditsTheDraftUntilSave(t *testing.T) {
	w, driver, source, _ := instructionsWindow(t, nil)
	label := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.turnOn", map[string]string{"name": "Reviews"})
	clickHit(t, driver, hitsOf(driver, label)[0])
	l := &w.model.library
	if !l.draft.sets[1].On || !l.dirty() || len(source.saves) != 0 {
		t.Fatalf("switch: on %v, dirty %v, %d saves", l.draft.sets[1].On, l.dirty(), len(source.saves))
	}
	if l.view.Library.Instructions.Sets[1].On {
		t.Fatal("the switch changed the library as read")
	}
}

// Merge moves the user's own text into the library. With a name it makes a new set, on and for this
// agent alone; the library is read again, the file holds only the block, and the agent follows.
func TestMergeMovesTheOwnTextIntoANewSet(t *testing.T) {
	w, driver, source, log := instructionsWindow(t, func(view *agents.LibraryView) {
		setInstructionFile(view, gammaKey, agents.InstructionsNoBlock, 2, false)
	})
	m := w.model
	l := &m.library
	clickHit(t, driver, hitsOf(driver, mergeLabel)[0])
	d := &l.importing
	wantName := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.import.setName", map[string]string{"agent": "Gamma Agent"})
	if !d.open || d.agent != gammaKey || d.existing || d.name != wantName {
		t.Fatalf("dialog = %+v", *d)
	}

	d.name = "  Gamma habits  "
	reads := source.reads
	m.saveImport()
	if d.open {
		t.Fatal("the dialog stayed open over the merge")
	}
	settle(t, m)
	if len(source.instructionImports) != 1 {
		t.Fatalf("imports = %+v", source.instructionImports)
	}
	got := source.instructionImports[0]
	if got.agent != gammaKey || got.source.Name != "Gamma habits" || got.source.Revision != "rev-1" || got.source.Replace || got.source.ID != "set-3" {
		t.Fatalf("import = %+v", got)
	}
	wantActions(t, log, "aiWindow.library.instructions.import")
	if source.reads != reads+1 {
		t.Fatalf("the merge read the library %d times, want 1", source.reads-reads)
	}
	sets := l.view.Library.Instructions.Sets
	if len(sets) != 3 || sets[2].ID != "set-3" || !sets[2].On || !slices.Equal(sets[2].Agents, []string{gammaKey}) ||
		!l.view.Library.Instructions.Agents[gammaKey].Enabled || l.view.Revision != "rev-2" {
		t.Fatalf("library after the merge = %+v at %q", l.view.Library.Instructions, l.view.Revision)
	}
	if file := m.instructionFile(gammaKey); file == nil || file.OwnLines != 0 || file.State != agents.InstructionsCurrent {
		t.Fatalf("the file after the merge = %+v", file)
	}
	if l.dirty() || len(l.draft.sets) != 3 || !l.draft.agent(gammaKey).Enabled {
		t.Fatalf("the draft did not follow the merge: dirty %v", l.dirty())
	}
	if want := []agents.InstructionSync{{Agent: gammaKey, Result: agents.SyncWritten}}; !slices.Equal(l.synced, want) {
		t.Fatalf("synced = %+v", l.synced)
	}
	paint(t, driver)
	done := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.import.done", map[string]string{"agent": "Gamma Agent"})
	if !paints(driver, done) {
		t.Fatalf("no toast %q", done)
	}
	if len(hitsOf(driver, mergeLabel)) != 0 {
		t.Fatal("the row still offers to merge text that was merged")
	}
}

// Merge can also add the text at the end of a set the library has, without a name.
func TestMergeAppendsTheOwnTextToAnExistingSet(t *testing.T) {
	w, driver, source, _ := instructionsWindow(t, func(view *agents.LibraryView) {
		setInstructionFile(view, gammaKey, agents.InstructionsNoBlock, 2, false)
	})
	m := w.model
	l := &m.library
	m.openImport(gammaKey)
	d := &l.importing
	d.existing, d.target = true, "set-2"
	paint(t, driver)
	m.saveImport()
	settle(t, m)
	if len(source.instructionImports) != 1 {
		t.Fatalf("imports = %+v", source.instructionImports)
	}
	// An existing set is named by its ID alone: Core adds a set only when it is given a name.
	if got := source.instructionImports[0]; got.source != (agents.InstructionsImport{ID: "set-2", Revision: "rev-1"}) {
		t.Fatalf("import = %+v", got)
	}
	sets := l.view.Library.Instructions.Sets
	if len(sets) != 2 || !sets[1].On || !slices.Equal(sets[1].Agents, []string{alphaKey, gammaKey}) {
		t.Fatalf("sets after the merge = %+v", sets)
	}
}

// The dialog checks what Core would refuse before it asks: a name that is not one, a library that
// is full, and no set to add to.
func TestMergeDialogChecksTheFormBeforeAsking(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	setInstructionFile(&source.library, alphaKey, agents.InstructionsNoBlock, 2, false)
	m.refresh()
	settle(t, m)
	d := &m.library.importing

	m.openImport(alphaKey)
	d.name = "   "
	m.saveImport()
	if d.problem != "desktop.aiWindow.library.problem.name" || !d.open || len(source.instructionImports) != 0 {
		t.Fatalf("a blank name gave %q, open %v", d.problem, d.open)
	}
	d.existing, d.target = true, "no-such-set"
	m.saveImport()
	if d.problem != "desktop.aiWindow.library.problem.noSet" || !d.open || len(source.instructionImports) != 0 {
		t.Fatalf("an unknown set gave %q", d.problem)
	}
	d.existing = false
	sets := make([]agents.InstructionSet, maxInstructionSets)
	for i := range sets {
		sets[i] = agents.InstructionSet{ID: "full-" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Name: "Set"}
	}
	m.library.view.Library.Instructions.Sets = sets
	d.name = "Gamma habits"
	m.saveImport()
	if d.problem != "desktop.aiWindow.library.problem.full" || len(source.instructionImports) != 0 {
		t.Fatalf("a full library gave %q", d.problem)
	}
}

// Each refusal of a merge shows in words, none as the generic message with its code, and the
// library is read again either way; a refusal is logged by its code alone.
func TestMergeRefusalsShowInWords(t *testing.T) {
	for _, code := range []string{
		"agentLibrary.revisionChanged", "agentLibrary.setExists", "agentLibrary.unknownItem", "agentLibrary.invalidChange",
		"agentLibrary.invalidLibrary", "agentLibrary.fileTooLarge", "agentLibrary.unreadable", "agentProviders.backupFailed",
	} {
		t.Run(code, func(t *testing.T) {
			w, _, source, log := instructionsWindow(t, func(view *agents.LibraryView) {
				setInstructionFile(view, gammaKey, agents.InstructionsNoBlock, 2, false)
			})
			m := w.model
			source.fail["ImportInstructions"] = refusal(code)
			reads := source.reads
			m.importInstructions(gammaKey, agents.InstructionsImport{ID: "set-3", Name: "Gamma habits", Revision: "rev-1"})
			settle(t, m)
			if m.library.notice != code || len(log.failures) != 1 || log.failures[0] != [2]string{"agentLibrary.apply", code} {
				t.Fatalf("notice %q, failures %v", m.library.notice, log.failures)
			}
			if text := w.failureText(code); text == "" || text == i18n.SharedFormat(i18n.English, "desktop.aiWindow.error.failed", map[string]string{"code": code}) {
				t.Fatalf("%s has no words of its own: %q", code, text)
			}
			if source.reads != reads+1 {
				t.Fatalf("the refused merge read the library %d times, want 1", source.reads-reads)
			}
			if m.library.confirm.open {
				t.Fatal("a refusal other than otherInstructions asked to retry")
			}
		})
	}
}

// A merge over a block edited outside Lithe is refused by Core, which is an answer: it is not
// logged or shown as a failure; the user is asked, and the merge is made again with replace.
func TestMergeOverAnEditedBlockAsksThenRetriesWithReplace(t *testing.T) {
	w, driver, source, log := instructionsWindow(t, func(view *agents.LibraryView) {
		setInstructionFile(view, betaKey, agents.InstructionsEdited, 3, false)
	})
	m := w.model
	l := &m.library
	m.openImport(betaKey)
	l.importing.existing, l.importing.target = true, "set-1"
	m.saveImport()
	settle(t, m)
	if len(source.instructionImports) != 1 || source.instructionImports[0].source.Replace {
		t.Fatalf("imports = %+v", source.instructionImports)
	}
	if l.notice != "" || len(log.failures) != 0 {
		t.Fatalf("a block edited outside Lithe was shown as a failure: notice %q, failures %v", l.notice, log.failures)
	}
	wantTitle := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.import.replaceTitle", map[string]string{"agent": "Beta Agent"})
	wantText := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.import.replaceText", map[string]string{"path": "~/.beta/BETA.md"})
	confirm := &l.confirm
	if !confirm.open || confirm.title != wantTitle || confirm.text != wantText ||
		confirm.action != i18n.Shared(i18n.English, "desktop.aiWindow.library.instructions.import.replaceAction") {
		t.Fatalf("confirmation = %+v", *confirm)
	}
	if len(source.instructionImports) != 1 {
		t.Fatal("the merge was made again before the user said yes")
	}
	paint(t, driver)

	confirm.run()
	*confirm = confirmDialog{}
	settle(t, m)
	if len(source.instructionImports) != 2 {
		t.Fatalf("imports = %+v", source.instructionImports)
	}
	if again := source.instructionImports[1]; again.source != (agents.InstructionsImport{ID: "set-1", Revision: "rev-1", Replace: true}) {
		t.Fatalf("second import = %+v", again)
	}
	wantActions(t, log, "aiWindow.library.instructions.import")
	if file := m.instructionFile(betaKey); file == nil || file.OwnLines != 0 || file.State != agents.InstructionsCurrent {
		t.Fatalf("the file after the merge = %+v", file)
	}
	if l.notice != "" || len(log.failures) != 0 {
		t.Fatalf("notice %q, failures %v", l.notice, log.failures)
	}
}

// A refusal after the replace is a failure like any other: it shows, and asks nothing more.
func TestMergeWithReplaceRefusedShowsItsCode(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	source.fail["ImportInstructions"] = refusal("agentLibrary.otherInstructions")
	m.importInstructions(betaKey, agents.InstructionsImport{ID: "set-1", Revision: "rev-1", Replace: true})
	settle(t, m)
	if m.library.notice != "agentLibrary.otherInstructions" || m.library.confirm.open || len(log.failures) != 1 {
		t.Fatalf("notice %q, confirm open %v, failures %v", m.library.notice, m.library.confirm.open, log.failures)
	}
}

// A file with no text of the user's own gives nothing to merge: Core says so, nothing changes, and
// the user is told rather than shown a merge that happened.
func TestMergeOfNothingSaysSo(t *testing.T) {
	w, driver, source, log := instructionsWindow(t, nil)
	m := w.model
	m.importInstructions(alphaKey, agents.InstructionsImport{ID: "set-1", Revision: "rev-1"})
	settle(t, m)
	paint(t, driver)
	nothing := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.import.nothing", map[string]string{"agent": "Alpha Agent"})
	if !paints(driver, nothing) || len(log.actions) != 0 || m.library.view.Revision != "rev-1" || len(source.instructionImports) != 1 {
		t.Fatalf("nothing toast %v, actions %v, revision %q", paints(driver, nothing), log.actions, m.library.view.Revision)
	}
}

// A restore that put an instruction file back turns the agent's following of the library off, and
// the window shows it: the toast says it, and the library read after the restore has the agent's
// switch off, in the draft too, also while other instructions wait to be saved.
func TestRestoreThatUnfollowsShowsItAndReadsTheLibraryAgain(t *testing.T) {
	w, driver, source, log := instructionsWindow(t, func(view *agents.LibraryView) {
		setInstructionFile(view, alphaKey, agents.InstructionsCurrent, 0, true)
	})
	m := w.model
	l := &m.library
	source.mu.Lock()
	source.setBackup(alphaKey, func(backup **agents.ConfigBackup) { *backup = &agents.ConfigBackup{SavedAtMs: ago(time.Hour)} })
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	// Another edit waits to be saved while the restore runs.
	l.draft.sets[0].Text = "Edited, not saved."
	if !l.view.Library.Instructions.Agents[alphaKey].Enabled || !l.draft.agent(alphaKey).Enabled {
		t.Fatal("alpha does not follow the library before the restore")
	}

	reads := source.reads
	m.askRestoreConfiguration(alphaKey)
	m.library.confirm.run()
	m.library.confirm = confirmDialog{}
	settle(t, m)
	paint(t, driver)
	if source.reads != reads+1 {
		t.Fatalf("the restore read the library %d times, want 1", source.reads-reads)
	}
	if l.view.Library.Instructions.Agents[alphaKey].Enabled {
		t.Fatal("the library read after the restore still has alpha following it")
	}
	if l.draft.agent(alphaKey).Enabled {
		t.Fatal("the draft still has alpha following the library after the restore")
	}
	if l.draft.sets[0].Text != "Edited, not saved." {
		t.Fatal("the restore threw away the edit waiting to be saved")
	}
	restored := i18n.SharedFormat(i18n.English, "desktop.aiWindow.providers.restored", map[string]string{"agent": "Alpha Agent"})
	unfollowed := i18n.Shared(i18n.English, "desktop.aiWindow.providers.restoredUnfollowed")
	if !paints(driver, restored) || !paints(driver, unfollowed) {
		t.Fatal("the toast does not say the agent stopped following the library")
	}
	wantActions(t, log, "aiWindow.providers.restore")
}

// A restore of an agent that did not follow the library says only that it restored.
func TestRestoreThatLeavesTheFollowingAloneSaysOnlyThatItRestored(t *testing.T) {
	w, driver, source, _ := instructionsWindow(t, nil)
	m := w.model
	source.mu.Lock()
	source.setBackup(betaKey, func(backup **agents.ConfigBackup) { *backup = &agents.ConfigBackup{SavedAtMs: ago(time.Hour)} })
	source.mu.Unlock()
	m.refresh()
	settle(t, m)
	m.askRestoreConfiguration(betaKey)
	m.library.confirm.run()
	m.library.confirm = confirmDialog{}
	settle(t, m)
	paint(t, driver)
	if !paints(driver, i18n.SharedFormat(i18n.English, "desktop.aiWindow.providers.restored", map[string]string{"agent": "Beta Agent"})) ||
		paints(driver, i18n.Shared(i18n.English, "desktop.aiWindow.providers.restoredUnfollowed")) {
		t.Fatal("the toast of a restore that left the following alone is wrong")
	}
}

// The bin at the end of a set's row removes the set without opening its editor, once the user
// confirms in its place.
func TestAnInstructionSetIsRemovedFromItsRow(t *testing.T) {
	w, driver, source, _ := libraryWindow(t, libraryInstructions)
	l := &w.model.library
	bin := i18n.SharedFormat(i18n.English, "desktop.aiWindow.library.instructions.removeNamedSet", map[string]string{"name": "Reviews"})
	remove := i18n.Shared(i18n.English, "desktop.aiWindow.library.remove")
	sets := len(l.draft.sets)

	clickNamed(t, driver, bin)
	if len(l.draft.sets) != sets || l.openSet != "" {
		t.Fatalf("the bin removed the set or opened it: %d sets, open %q", len(l.draft.sets), l.openSet)
	}
	clickNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.cancel"))
	if hasHit(driver, remove) || len(l.draft.sets) != sets {
		t.Fatal("Cancel did not take the question away")
	}
	clickNamed(t, driver, bin)
	clickNamed(t, driver, remove)
	if len(l.draft.sets) != sets-1 || hasHit(driver, bin) {
		t.Fatalf("%d sets after removing one of %d", len(l.draft.sets), sets)
	}
	if len(source.saves) != 0 || !l.dirty() {
		t.Fatal("removing a set wrote it before the user saved the page")
	}
}
