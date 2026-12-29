package aiwindow

import (
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// instructionFileSpec is what an agent's instruction file holds in a scene, and whether the agent
// follows the library.
type instructionFileSpec struct {
	state   string
	own     uint64
	follows bool
}

// sceneInstructionSets are the sets of the instruction scenes: one for every agent, one for two
// named agents, one that is off, and one that names every agent there is.
func sceneInstructionSets() []agents.InstructionSet {
	return []agents.InstructionSet{
		{ID: "set-1", Name: "Team rules", Text: "Write the test before the fix.\nKeep each commit to one change.\nRun the checks before you push.", On: true},
		{ID: "set-2", Name: "Reviews", Text: "Name the file and line of every finding.", On: true, Agents: []string{alphaKey, betaKey}},
		{ID: "set-3", Name: "Release checklist", Text: "Update the changelog.\nTag the release.", Agents: []string{gammaKey}},
		{ID: "set-4", Name: "Commit messages", Text: "Say why, not what.", On: true, Agents: []string{alphaKey, betaKey, gammaKey}},
	}
}

// withInstructionFiles gives the model's source the library of three agents with the sets of the
// instruction scenes and what each agent's instruction file holds, and reads it again.
func withInstructionFiles(m *Model, files map[string]instructionFileSpec) {
	source := m.opts.Source.(*fakeSource)
	m.opts.Agents = threeAgentAgents
	source.mu.Lock()
	source.library = threeAgentLibrary()
	source.library.Library.Instructions.Sets = sceneInstructionSets()
	for key, spec := range files {
		setInstructionFile(&source.library, key, spec.state, spec.own, spec.follows)
	}
	source.mu.Unlock()
	m.showLibraryTab(libraryInstructions)
	m.refresh()
	m.wait()
}

// The files of the instruction scenes: a block that lags the library, one edited outside Lithe with
// text of the user's own, and a file that is not there; then the other states.
var (
	sceneFilesLagging = map[string]instructionFileSpec{
		alphaKey: {state: agents.InstructionsStale, follows: true},
		betaKey:  {state: agents.InstructionsEdited, own: 3, follows: true},
		gammaKey: {state: agents.InstructionsAbsent},
	}
	sceneFilesOwnText = map[string]instructionFileSpec{
		alphaKey: {state: agents.InstructionsNoBlock, own: 2, follows: true},
		betaKey:  {state: agents.InstructionsCurrent, own: 4, follows: true},
		gammaKey: {state: agents.InstructionsTooLarge, follows: true},
	}
	sceneFilesBroken = map[string]instructionFileSpec{
		alphaKey: {state: agents.InstructionsUnreadable, follows: true},
		betaKey:  {state: agents.InstructionsCurrent, follows: true},
		gammaKey: {state: agents.InstructionsAbsent, follows: true},
	}
	// Gamma has text of its own in a file Lithe has not written to, and does not follow the library.
	sceneFilesToMerge = map[string]instructionFileSpec{
		alphaKey: {state: agents.InstructionsCurrent, follows: true},
		betaKey:  {state: agents.InstructionsEdited, own: 3, follows: true},
		gammaKey: {state: agents.InstructionsNoBlock, own: 2},
	}
)

// instructionScenes are the states of the Instructions tab the change that gave Core the
// instruction block brought: the sets with their switch and agents, each state of an agent's file
// and what it offers, what a save did to each file, the confirmations, and the merge of an agent's
// own text into the library. TestEveryPagePaints paints them; TestVisualInstructions saves each as a screenshot, so none is
// marked captured for the general capture.
func instructionScenes() []pageScenario {
	lagging := func(m *Model) { withInstructionFiles(m, sceneFilesLagging) }
	return []pageScenario{
		{id: "instructions", page: PageLibrary, setUp: lagging},
		{id: "instructions-own-text", page: PageLibrary, setUp: func(m *Model) { withInstructionFiles(m, sceneFilesOwnText) }},
		{id: "instructions-broken", page: PageLibrary, setUp: func(m *Model) { withInstructionFiles(m, sceneFilesBroken) }},
		{id: "instructions-set-open", page: PageLibrary, setUp: func(m *Model) {
			lagging(m)
			m.library.openSet = "set-2"
		}},
		{id: "instructions-set-removing", page: PageLibrary, setUp: func(m *Model) {
			lagging(m)
			m.library.removingSet = "set-2"
		}},
		{id: "instructions-agent-open", page: PageLibrary, setUp: func(m *Model) {
			lagging(m)
			m.library.openAgent = betaKey
		}},
		// A save shows what Core did to each file that follows the library; the file it could not
		// write is logged too, which the scene does on purpose.
		{id: "instructions-saved", page: PageLibrary, logged: true, setUp: func(m *Model) {
			withInstructionFiles(m, map[string]instructionFileSpec{
				alphaKey: {state: agents.InstructionsStale, follows: true},
				betaKey:  {state: agents.InstructionsEdited, own: 3, follows: true},
				gammaKey: {state: agents.InstructionsCurrent, follows: true},
			})
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.syncs = []agents.InstructionSync{
				{Agent: alphaKey, Result: agents.SyncWritten},
				{Agent: betaKey, Result: agents.SyncSkipped, Reason: "agentLibrary.otherInstructions"},
				{Agent: gammaKey, Result: agents.SyncFailed, Reason: "agentLibrary.writeFailed"},
			}
			source.mu.Unlock()
			m.library.draft.sets[0].Text += "\nAsk before you delete a branch."
			m.saveInstructions()
			m.wait()
			// The write Core answered with brought Alpha's file up to date, which the library read
			// after the save shows.
			source.mu.Lock()
			libraryAgentOf(&source.library, alphaKey).Instructions.State = agents.InstructionsCurrent
			source.mu.Unlock()
			m.refresh()
			m.wait()
		}},
		{id: "instructions-overwrite", page: PageLibrary, setUp: func(m *Model) {
			lagging(m)
			m.askOverwriteInstructions(betaKey)
		}},
		{id: "instructions-merge-new", page: PageLibrary, setUp: func(m *Model) {
			withInstructionFiles(m, sceneFilesToMerge)
			m.openImport(gammaKey)
		}},
		{id: "instructions-merge-existing", page: PageLibrary, setUp: func(m *Model) {
			withInstructionFiles(m, sceneFilesToMerge)
			m.openImport(gammaKey)
			m.library.importing.existing, m.library.importing.target = true, "set-2"
		}},
		{id: "instructions-merge-problem", page: PageLibrary, setUp: func(m *Model) {
			withInstructionFiles(m, sceneFilesToMerge)
			m.openImport(gammaKey)
			m.library.importing.name = "  "
			m.saveImport()
		}},
		// Core refuses a merge over a block edited outside Lithe; that is asked about, not shown as
		// a failure, and the merge is made again with replace once the user says yes.
		{id: "instructions-merge-replace", page: PageLibrary, setUp: func(m *Model) {
			withInstructionFiles(m, sceneFilesToMerge)
			m.importInstructions(betaKey, agents.InstructionsImport{ID: "set-1", Revision: m.library.view.Revision})
		}},
		{id: "instructions-merged", page: PageLibrary, setUp: func(m *Model) {
			withInstructionFiles(m, sceneFilesToMerge)
			m.importInstructions(gammaKey, agents.InstructionsImport{ID: "set-5", Name: "Gamma habits", Revision: m.library.view.Revision})
		}},
		// A restore of Alpha's files turned off its following of the library, which the window shows
		// in the toast and in Alpha's switch.
		{id: "instructions-unfollowed", page: PageLibrary, setUp: func(m *Model) {
			withInstructionFiles(m, sceneFilesToMerge)
			source := m.opts.Source.(*fakeSource)
			source.mu.Lock()
			source.setBackup(alphaKey, func(backup **agents.ConfigBackup) {
				*backup = &agents.ConfigBackup{SavedAtMs: ago(26 * time.Hour)}
			})
			source.mu.Unlock()
			m.refresh()
			m.wait()
			m.restoreConfiguration(alphaKey, false)
		}},
	}
}
