package aiwindow

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The library's skills are made, edited and copied again from their folders by Core: the window
// sends the name, description and text the user typed, and shows the refusals in the dialog they
// came from.

// skillDialog makes a new library skill: its name, the one-line description agents read to know
// when to use it, and its instructions, which Core starts with a heading of the name when left
// empty.
type skillDialog struct {
	open                    bool
	name, description, body string
	// problem is the i18n key or the refusal code of why the skill was not made.
	problem string
	saving  bool
}

// skillEditor edits a library skill's SKILL.md whole: its front matter and its instructions.
type skillEditor struct {
	open bool
	name string
	seq  int
	// loading says the file is being read; err is the code of a read that failed.
	loading bool
	err     string
	// read is the file as last read, with its revision and the skill's other files; text is what
	// the editor holds.
	read agents.SkillText
	text string
	// problem is the refusal code of a save; a revisionChanged one offers to read the file again.
	problem string
	saving  bool
}

// skillSources is what checking the folders library skills were copied from found, by skill name.
// key is the skills with a folder as last checked, so a read of the library that changes none of
// them checks nothing; stale asks for a check after the next read whatever key says.
type skillSources struct {
	seq      int
	checking bool
	checked  map[string]agents.SkillSourceCheck
	err      string
	key      string
	stale    bool
}

// The codes of a skill the dialogs answer in place, not over the page: a name, a description or
// a file the user can fix.
var (
	skillCreateCodes = []string{
		"agentLibrary.invalidSkillName", "agentLibrary.skillExists", "agentLibrary.skillNameTaken",
		"agentLibrary.invalidSkillDescription", "agentLibrary.libraryFull", "agentLibrary.skillTooLarge",
	}
	skillWriteCodes = []string{
		"agentLibrary.revisionChanged", "agentLibrary.skillNameMismatch", "agentLibrary.invalidSkillDescription",
		"agentLibrary.invalidSkillFile", "agentLibrary.skillTooLarge", "agentLibrary.fileTooLarge",
	}
)

// skillsBusy is the busy key of the whole Skills tab: an import or a new skill runs.
var skillsBusy = tabBusyKey(librarySkills)

// openNewSkill opens the dialog that makes a library skill, empty.
func (m *Model) openNewSkill() {
	if m.library.newSkill.saving {
		return
	}
	m.library.newSkill = skillDialog{open: true}
}

// createSkill makes the skill the dialog holds. A name or description Core refuses stays in the
// dialog with why.
func (m *Model) createSkill() {
	l := &m.library
	d := &l.newSkill
	if d.saving {
		return
	}
	name, description := strings.TrimSpace(d.name), strings.Join(strings.Fields(d.description), " ")
	switch {
	case name == "":
		d.problem = "desktop.aiWindow.library.skills.problem.name"
		return
	case description == "":
		d.problem = "desktop.aiWindow.library.skills.problem.description"
		return
	}
	d.problem, d.saving = "", true
	body := d.body
	if strings.TrimSpace(body) == "" {
		body = ""
	}
	expected := func(err error) bool { return slices.Contains(skillCreateCodes, errorCode(err)) }
	m.changeExpecting("agentLibrary.createSkill", []string{skillsBusy}, func(ctx context.Context, source Source) error {
		_, err := source.CreateSkill(ctx, name, description, body)
		return err
	}, expected, func(err error) {
		d.saving = false
		if err != nil {
			if expected(err) {
				d.problem = errorCode(err)
			}
			return
		}
		d.open = false
		m.record("aiWindow.library.skills.create")
		m.libraryWritten(i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.skills.created", map[string]string{"name": name}))
	})
}

// openSkill opens the editor on the library skill of name and reads its SKILL.md.
func (m *Model) openSkill(name string) {
	e := &m.library.skillEdit
	if e.saving {
		return
	}
	seq := e.seq
	*e = skillEditor{open: true, name: name, seq: seq}
	m.readSkill()
}

// readSkill reads the editor's skill again, replacing what the editor holds.
func (m *Model) readSkill() {
	e := &m.library.skillEdit
	if e.saving {
		return
	}
	name, source := e.name, m.opts.Source
	e.loading, e.err, e.problem = true, "", ""
	load(m, &e.seq, "agentLibrary.readSkill", func(ctx context.Context) (agents.SkillText, error) {
		return source.ReadSkill(ctx, name)
	}, func(read agents.SkillText, err error) {
		e.loading = false
		if err != nil {
			e.err = errorCode(err)
			return
		}
		e.read, e.text = read, read.Text
	})
}

// skillEdited says the editor holds text other than the file as read.
func (e *skillEditor) edited() bool {
	return !e.loading && e.err == "" && e.text != e.read.Text
}

// saveSkill writes what the editor holds over the skill's SKILL.md, at the revision read. A file
// changed since, or a front matter Core refuses, stays in the editor with why.
func (m *Model) saveSkill() {
	e := &m.library.skillEdit
	if e.saving {
		return
	}
	if !e.edited() {
		m.closeSkill()
		return
	}
	name, revision, text := e.name, e.read.Revision, e.text
	e.problem, e.saving = "", true
	expected := func(err error) bool { return slices.Contains(skillWriteCodes, errorCode(err)) }
	m.changeExpecting("agentLibrary.writeSkill", []string{"skill:" + name}, func(ctx context.Context, source Source) error {
		_, err := source.WriteSkill(ctx, name, revision, text)
		return err
	}, expected, func(err error) {
		e.saving = false
		if !e.open || e.name != name {
			return
		}
		if err != nil {
			if expected(err) {
				e.problem = errorCode(err)
			}
			return
		}
		e.open = false
		m.record("aiWindow.library.skills.edit")
		m.libraryWritten(i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.skills.saved", map[string]string{"name": name}))
		m.library.sources.stale = true
	})
}

// closeSkill closes the editor, dropping what it holds.
func (m *Model) closeSkill() {
	e := &m.library.skillEdit
	if e.saving {
		return
	}
	e.seq++
	*e = skillEditor{seq: e.seq}
}

// sourcesKey is the library's skills with a folder, each with the folder and when it was copied.
func sourcesKey(skills []agents.LibrarySkill) string {
	var key strings.Builder
	for _, skill := range skills {
		if skill.Source != nil {
			key.WriteString(skill.Name + "\x00" + skill.Source.Path + "\x00" + strconv.FormatInt(skill.Source.InstalledAtMs, 10) + "\x00")
		}
	}
	return key.String()
}

// checkSkillSourcesIfShown checks the folders the library's skills came from when the Skills tab
// shows and the skills with a folder changed since the last check, or a check was asked for. Core
// reads every file of each folder, so a read of the library that changes none of them checks
// nothing.
func (m *Model) checkSkillSourcesIfShown() {
	l := &m.library
	s := &l.sources
	if m.page != PageLibrary || l.tab != librarySkills || !l.loaded {
		return
	}
	key := sourcesKey(l.view.Skills)
	if key == s.key && !s.stale {
		return
	}
	s.key, s.stale = key, false
	if key == "" {
		s.seq++
		s.checking, s.checked, s.err = false, nil, ""
		return
	}
	source := m.opts.Source
	s.checking = true
	load(m, &s.seq, "agentLibrary.checkSkillSources", func(ctx context.Context) ([]agents.SkillSourceCheck, error) {
		return source.CheckSkillSources(ctx, nil)
	}, func(checks []agents.SkillSourceCheck, err error) {
		s.checking = false
		if err != nil {
			s.err, s.checked = errorCode(err), nil
			return
		}
		s.err = ""
		s.checked = make(map[string]agents.SkillSourceCheck, len(checks))
		for _, check := range checks {
			s.checked[check.Name] = check
		}
	})
}

// recheckSkillSources checks the folders again, as the button over the skills asks.
func (m *Model) recheckSkillSources() {
	m.library.sources.stale = true
	m.checkSkillSourcesIfShown()
}

// reinstallSkill copies the library skill of name again from its folder. A copy edited in the
// library since is replaced only with discardEdits; without it, Core's refusal asks the user.
func (m *Model) reinstallSkill(name string, discardEdits bool) {
	expected := func(err error) bool { return errorCode(err) == "agentLibrary.skillEdited" }
	var reinstalled agents.SkillReinstalled
	m.changeExpecting("agentLibrary.reinstallSkill", []string{"skill:" + name}, func(ctx context.Context, source Source) error {
		var err error
		reinstalled, err = source.ReinstallSkill(ctx, name, discardEdits)
		return err
	}, expected, func(err error) {
		m.library.sources.stale = true
		if err != nil {
			if expected(err) {
				m.askReinstallSkill(name, true)
			}
			return
		}
		m.record("aiWindow.library.skills.reinstall")
		if !reinstalled.Changed {
			m.written(i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.skills.reinstalledSame", map[string]string{"name": name}))
			return
		}
		m.libraryWritten(i18n.SharedFormat(m.lang(), "desktop.aiWindow.library.skills.reinstalled", map[string]string{"name": name}))
	})
}

// askReinstallSkill copies the skill of name again from its folder, asking first when the
// library's copy was edited since it was copied: the copy goes, and Core keeps it with the
// skill's backups.
func (m *Model) askReinstallSkill(name string, edited bool) {
	if !edited {
		m.reinstallSkill(name, false)
		return
	}
	lang := m.lang()
	m.ask(i18n.SharedFormat(lang, "desktop.aiWindow.library.skills.reinstallTitle", map[string]string{"name": name}),
		i18n.Shared(lang, "desktop.aiWindow.library.skills.reinstallEditedText"),
		i18n.Shared(lang, "desktop.aiWindow.library.skills.reinstall"),
		func() { m.reinstallSkill(name, true) })
}
