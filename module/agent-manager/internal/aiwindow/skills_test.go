package aiwindow

import (
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// skillsOf is the fake's skills part, read under its lock.
func skillsOf(source *fakeSource, read func(s *skillsFake)) {
	source.mu.Lock()
	defer source.mu.Unlock()
	read(&source.skillsFake)
}

// skillsModel is a model on the Library page's Skills tab, settled.
func skillsModel(t *testing.T, setUp func(m *Model)) (*Model, *fakeSource, *hostLog) {
	t.Helper()
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	if setUp != nil {
		setUp(m)
	}
	m.showLibraryTab(librarySkills)
	settle(t, m)
	return m, source, log
}

func librarySkillNames(m *Model) []string {
	var names []string
	for _, skill := range m.library.view.Skills {
		names = append(names, skill.Name)
	}
	return names
}

// A new skill takes a name and a description before it goes to Core: the name without its outer
// spaces, the description on one line, and the instructions as typed. Once made, the dialog
// closes, the library is read again and a toast names the skill.
func TestNewSkillGoesToCoreAsTyped(t *testing.T) {
	m, source, log := skillsModel(t, nil)
	m.openNewSkill()
	d := &m.library.newSkill
	d.description = "Writes the changelog"
	m.createSkill()
	if d.problem != "desktop.aiWindow.library.skills.problem.name" {
		t.Fatalf("problem %q, want the name's", d.problem)
	}
	d.name, d.description = "  changelog ", "  "
	m.createSkill()
	if d.problem != "desktop.aiWindow.library.skills.problem.description" {
		t.Fatalf("problem %q, want the description's", d.problem)
	}
	skillsOf(source, func(s *skillsFake) {
		if len(s.creates) != 0 {
			t.Fatalf("a skill without a name or description was sent: %v", s.creates)
		}
	})

	d.description = " Writes the\nchangelog  "
	d.body = "# Changelog\n\nOne line per change.\n"
	m.createSkill()
	settle(t, m)
	skillsOf(source, func(s *skillsFake) {
		want := []skillCreateCall{{"changelog", "Writes the changelog", "# Changelog\n\nOne line per change.\n"}}
		if !slices.Equal(s.creates, want) {
			t.Fatalf("creates %v, want %v", s.creates, want)
		}
	})
	if d.open || !slices.Contains(librarySkillNames(m), "changelog") || m.toaster.Len() != 1 {
		t.Fatalf("open %v, skills %v, toasts %d", d.open, librarySkillNames(m), m.toaster.Len())
	}
	wantActionsInclude(t, log, "aiWindow.library.skills.create")

	// Instructions of blanks are none: Core starts the skill with a heading of its name.
	m.openNewSkill()
	d.name, d.description, d.body = "notes", "Keeps notes", " \n "
	m.createSkill()
	settle(t, m)
	skillsOf(source, func(s *skillsFake) {
		if last := s.creates[len(s.creates)-1]; last.body != "" {
			t.Fatalf("blank instructions were sent as %q", last.body)
		}
	})
}

// A name Core refuses stays in the dialog with why, and is not a failure of the window.
func TestRefusedSkillNameStaysInTheDialog(t *testing.T) {
	m, _, log := skillsModel(t, nil)
	m.openNewSkill()
	d := &m.library.newSkill
	d.name, d.description = "Release-Notes", "Another"
	m.createSkill()
	settle(t, m)
	if !d.open || d.problem != "agentLibrary.skillExists" || m.library.notice != "" {
		t.Fatalf("open %v, problem %q, notice %q", d.open, d.problem, m.library.notice)
	}
	if len(log.failures) != 0 {
		t.Fatalf("a refused name was logged: %v", log.failures)
	}
}

// The editor reads SKILL.md whole and writes it back at the revision read. A save with nothing
// changed writes nothing, and a front matter Core refuses stays in the editor.
func TestEditingASkillWritesItAtTheRevisionRead(t *testing.T) {
	m, source, log := skillsModel(t, nil)
	m.openSkill("release-notes")
	settle(t, m)
	e := &m.library.skillEdit
	var read agents.SkillText
	skillsOf(source, func(s *skillsFake) { read = s.texts["release-notes"] })
	if !e.open || e.text != read.Text || len(e.read.Files) != 2 {
		t.Fatalf("open %v, text %q, files %v", e.open, e.text, e.read.Files)
	}
	m.saveSkill()
	settle(t, m)
	skillsOf(source, func(s *skillsFake) {
		if len(s.writes) != 0 {
			t.Fatalf("an unchanged file was written: %v", s.writes)
		}
	})
	if e.open {
		t.Fatal("saving an unchanged file left the editor open")
	}

	m.openSkill("release-notes")
	settle(t, m)
	e.text = strings.Replace(read.Text, "name: release-notes", "name: notes", 1)
	m.saveSkill()
	settle(t, m)
	if !e.open || e.problem != "agentLibrary.skillNameMismatch" || len(log.failures) != 0 {
		t.Fatalf("open %v, problem %q, failures %v", e.open, e.problem, log.failures)
	}
	e.text = read.Text + "Mention who reviewed each change.\n"
	m.saveSkill()
	settle(t, m)
	skillsOf(source, func(s *skillsFake) {
		last := s.writes[len(s.writes)-1]
		if last.revision != read.Revision || last.text != e.read.Text+"Mention who reviewed each change.\n" {
			t.Fatalf("wrote %+v", last)
		}
	})
	if e.open || m.toaster.Len() != 1 {
		t.Fatalf("open %v, toasts %d", e.open, m.toaster.Len())
	}
	wantActionsInclude(t, log, "aiWindow.library.skills.edit")
}

// A file changed outside Lithe after it was read is not written over: the editor keeps the edits
// and says so, and reading again shows the file as it is now.
func TestAChangedSkillFileIsReadAgainNotOverwritten(t *testing.T) {
	m, source, log := skillsModel(t, nil)
	m.openSkill("triage")
	settle(t, m)
	e := &m.library.skillEdit
	skillsOf(source, func(s *skillsFake) { s.moved = true })
	edited := e.text + "Close duplicates.\n"
	e.text = edited
	m.saveSkill()
	settle(t, m)
	if !e.open || e.problem != "agentLibrary.revisionChanged" || e.text != edited || len(log.failures) != 0 {
		t.Fatalf("open %v, problem %q, kept %v, failures %v", e.open, e.problem, e.text == edited, log.failures)
	}
	m.readSkill()
	settle(t, m)
	if e.problem != "" || !strings.Contains(e.text, "Edited outside Lithe.") {
		t.Fatalf("problem %q, text %q", e.problem, e.text)
	}
}

// The folders skills came from are checked when the Skills tab shows, when the user asks and
// when the skills with a folder change; a read of the library that changes none of them checks
// nothing, and a library without such skills asks Core nothing.
func TestSkillFoldersAreCheckedWhenShownOrAsked(t *testing.T) {
	m, source, _ := skillsModel(t, nil)
	skillsOf(source, func(s *skillsFake) {
		if s.checkReads != 0 {
			t.Fatalf("checked %d times without a skill from a folder", s.checkReads)
		}
	})

	withSkillSources(m)
	m.loadLibrary()
	settle(t, m)
	reads := func() (n int) {
		skillsOf(source, func(s *skillsFake) { n = s.checkReads })
		return n
	}
	if reads() != 1 || m.library.sources.checked["release-notes"].State != agents.SkillSourceChanged {
		t.Fatalf("reads %d, checked %v", reads(), m.library.sources.checked)
	}
	m.loadLibrary()
	settle(t, m)
	if reads() != 1 {
		t.Fatalf("a read that changed no skill's folder checked again (%d)", reads())
	}
	m.recheckSkillSources()
	settle(t, m)
	m.refresh()
	settle(t, m)
	m.showLibraryTab(libraryServers)
	m.showLibraryTab(librarySkills)
	settle(t, m)
	if reads() != 4 {
		t.Fatalf("reads %d, want one for the button, the refresh and the tab", reads())
	}

	// On another tab the folders wait for the Skills tab.
	m.showLibraryTab(libraryServers)
	m.library.sources.stale = true
	m.loadLibrary()
	settle(t, m)
	if reads() != 4 {
		t.Fatalf("checked on the Servers tab (%d)", reads())
	}
}

// A skill whose folder changed is copied again at once; one edited in the library since asks
// first, and the copy goes only once the user confirms. When Core finds the copy edited after the
// window checked, its refusal asks the same.
func TestCopyingASkillAgainAsksBeforeDroppingEdits(t *testing.T) {
	m, source, log := skillsModel(t, withSkillSources)
	m.askReinstallSkill("release-notes", false)
	settle(t, m)
	skillsOf(source, func(s *skillsFake) {
		if want := []skillReinstallCall{{"release-notes", false}}; !slices.Equal(s.reinstalls, want) {
			t.Fatalf("reinstalls %v, want %v", s.reinstalls, want)
		}
	})
	if m.library.sources.checked["release-notes"].State != agents.SkillSourceUnchanged || m.toaster.Len() != 1 {
		t.Fatalf("checked %v, toasts %d", m.library.sources.checked["release-notes"], m.toaster.Len())
	}
	wantActionsInclude(t, log, "aiWindow.library.skills.reinstall")

	skillsOf(source, func(s *skillsFake) {
		s.checks[1].State = agents.SkillSourceUnchanged
	})
	m.askReinstallSkill("triage", true)
	if !m.library.confirm.open {
		t.Fatal("an edited copy was replaced without asking")
	}
	m.library.confirm.run()
	settle(t, m)
	skillsOf(source, func(s *skillsFake) {
		if last := s.reinstalls[len(s.reinstalls)-1]; last != (skillReinstallCall{"triage", true}) {
			t.Fatalf("reinstalled %+v", last)
		}
	})

	// The window checked before the copy was edited: Core refuses, and the window asks.
	skillsOf(source, func(s *skillsFake) { s.checks[1].Edited = true })
	m.library.confirm = confirmDialog{}
	m.askReinstallSkill("triage", false)
	settle(t, m)
	if !m.library.confirm.open || len(log.failures) != 0 || m.library.notice != "" {
		t.Fatalf("confirm %v, failures %v, notice %q", m.library.confirm.open, log.failures, m.library.notice)
	}
}

// The Skills tab says which skills came from a folder and what the check found, and offers to copy
// again the skills whose folder changed.
func TestSkillRowsSayWhatTheirFoldersHold(t *testing.T) {
	w, log := openScenario(t, i18n.English, false, PageLibrary)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	withSkillSources(w.model)
	w.model.showLibraryTab(librarySkills)
	w.model.loadLibrary()
	settle(t, w.model)
	paint(t, driver)
	for _, text := range []string{"From folder", "Folder changed", "Folder unavailable", "Edited", "Check Folders", "New Skill"} {
		if !paints(driver, text) {
			t.Errorf("the Skills tab does not show %q", text)
		}
	}
	// Only release-notes, whose folder changed, offers to copy again; triage's folder is gone.
	if hits := hitsOf(driver, i18n.Shared(i18n.English, "desktop.aiWindow.library.skills.reinstall")); len(hits) != 1 {
		t.Fatalf("%d buttons copy a skill again, want 1", len(hits))
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
}
