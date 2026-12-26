package aiwindow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// skillsFake is the skills part of fakeSource: each library skill's SKILL.md and other files,
// what checking the folders answers, and every change the window made.
type skillsFake struct {
	texts  map[string]agents.SkillText
	checks []agents.SkillSourceCheck
	// moved makes the next write find the file changed since it was read, as an edit outside
	// Lithe does.
	moved bool

	creates    []skillCreateCall
	writes     []skillWriteCall
	reinstalls []skillReinstallCall
	checkReads int
}

type skillCreateCall struct{ name, description, body string }
type skillWriteCall struct{ name, revision, text string }
type skillReinstallCall struct {
	name    string
	discard bool
}

func revisionOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func skillFile(name, description, body string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n\n" + body
}

// testSkills are the SKILL.md of the library's two skills; release-notes has a template and a
// script beside it.
func testSkills() skillsFake {
	notes := skillFile("release-notes", "Drafts release notes from the merged changes",
		"# Release notes\n\nList the merged pull requests since the last tag, grouped by area.\nWrite one line per change in the past tense.\n")
	triage := skillFile("triage", "Sorts new issues by area", "# Triage\n\nLabel each new issue with its area.\n")
	return skillsFake{texts: map[string]agents.SkillText{
		"release-notes": {Name: "release-notes", Text: notes, Revision: revisionOf(notes), Files: []agents.SkillFile{
			{Path: "scripts/collect.sh", Size: 1830}, {Path: "template.md", Size: 412},
		}},
		"triage": {Name: "triage", Text: triage, Revision: revisionOf(triage), Files: []agents.SkillFile{}},
	}}
}

// withSkillSources makes release-notes a skill copied from a folder that changed since, and
// triage one copied from a folder that is gone and edited in the library since.
func withSkillSources(m *Model) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	defer source.mu.Unlock()
	notes := &agents.SkillSource{Path: testHome + "/skills/release-notes", InstalledAtMs: testNow.Add(-72 * 3600e9).UnixMilli()}
	triage := &agents.SkillSource{Path: testHome + "/old/triage", InstalledAtMs: testNow.Add(-240 * 3600e9).UnixMilli()}
	skills := slices.Clone(source.library.Skills)
	for i := range skills {
		switch skills[i].Name {
		case "release-notes":
			skills[i].Source = notes
		case "triage":
			skills[i].Source = triage
		}
	}
	source.library.Skills = skills
	source.skillsFake.checks = []agents.SkillSourceCheck{
		{Name: "release-notes", Path: notes.Path, InstalledAtMs: notes.InstalledAtMs, State: agents.SkillSourceChanged},
		{Name: "triage", Path: triage.Path, InstalledAtMs: triage.InstalledAtMs, State: agents.SkillSourceUnavailable, Reason: "agentLibrary.sourceMissing", Edited: true},
	}
}

func (f *fakeSource) CreateSkill(ctx context.Context, name, description, body string) (agents.SkillCreated, error) {
	if err := userOnly(ctx); err != nil {
		return agents.SkillCreated{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.skillsFake.creates = append(f.skillsFake.creates, skillCreateCall{name, description, body})
	if err := f.failure("CreateSkill"); err != nil {
		return agents.SkillCreated{}, err
	}
	if strings.ContainsAny(name, " /\\") || strings.HasPrefix(name, ".") {
		return agents.SkillCreated{}, refusal("agentLibrary.invalidSkillName")
	}
	if slices.ContainsFunc(f.library.Skills, func(skill agents.LibrarySkill) bool { return strings.EqualFold(skill.Name, name) }) {
		return agents.SkillCreated{}, refusal("agentLibrary.skillExists")
	}
	if body == "" {
		body = "# " + name + "\n"
	}
	text := skillFile(name, description, body)
	f.skillsFake.texts[name] = agents.SkillText{Name: name, Text: text, Revision: revisionOf(text), Files: []agents.SkillFile{}}
	skills := slices.Clone(f.library.Skills)
	skills = append(skills, agents.LibrarySkill{Name: name, Description: description, Agents: map[string]string{alphaKey: agents.ItemOff, betaKey: agents.ItemOff}})
	f.library.Skills = skills
	return agents.SkillCreated{Name: name, Revision: revisionOf(text)}, nil
}

func (f *fakeSource) ReadSkill(_ context.Context, name string) (agents.SkillText, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure("ReadSkill"); err != nil {
		return agents.SkillText{}, err
	}
	read, ok := f.skillsFake.texts[name]
	if !ok {
		return agents.SkillText{}, refusal("agentLibrary.unknownItem")
	}
	read.Files = slices.Clone(read.Files)
	return read, nil
}

func (f *fakeSource) WriteSkill(ctx context.Context, name, revision, text string) (agents.SkillWritten, error) {
	if err := userOnly(ctx); err != nil {
		return agents.SkillWritten{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.skillsFake.writes = append(f.skillsFake.writes, skillWriteCall{name, revision, text})
	if err := f.failure("WriteSkill"); err != nil {
		return agents.SkillWritten{}, err
	}
	current, ok := f.skillsFake.texts[name]
	if !ok {
		return agents.SkillWritten{}, refusal("agentLibrary.unknownItem")
	}
	if f.skillsFake.moved {
		f.skillsFake.moved = false
		current.Text += "\nEdited outside Lithe.\n"
		current.Revision = revisionOf(current.Text)
		f.skillsFake.texts[name] = current
	}
	if current.Revision != revision {
		return agents.SkillWritten{}, refusal("agentLibrary.revisionChanged")
	}
	if !strings.Contains(text, "\nname: "+name+"\n") {
		return agents.SkillWritten{}, refusal("agentLibrary.skillNameMismatch")
	}
	changed := text != current.Text
	current.Text, current.Revision = text, revisionOf(text)
	f.skillsFake.texts[name] = current
	return agents.SkillWritten{Changed: changed, Revision: current.Revision}, nil
}

func (f *fakeSource) CheckSkillSources(_ context.Context, names []string) ([]agents.SkillSourceCheck, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.skillsFake.checkReads++
	if err := f.failure("CheckSkillSources"); err != nil {
		return nil, err
	}
	var checks []agents.SkillSourceCheck
	for _, check := range f.skillsFake.checks {
		if names == nil || slices.Contains(names, check.Name) {
			checks = append(checks, check)
		}
	}
	return checks, nil
}

func (f *fakeSource) ReinstallSkill(ctx context.Context, name string, discardEdits bool) (agents.SkillReinstalled, error) {
	if err := userOnly(ctx); err != nil {
		return agents.SkillReinstalled{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.skillsFake.reinstalls = append(f.skillsFake.reinstalls, skillReinstallCall{name, discardEdits})
	if err := f.failure("ReinstallSkill"); err != nil {
		return agents.SkillReinstalled{}, err
	}
	at := slices.IndexFunc(f.skillsFake.checks, func(check agents.SkillSourceCheck) bool { return check.Name == name })
	if at < 0 {
		return agents.SkillReinstalled{}, refusal("agentLibrary.noSource")
	}
	check := &f.skillsFake.checks[at]
	if check.State == agents.SkillSourceUnavailable {
		return agents.SkillReinstalled{}, refusal(check.Reason)
	}
	if check.Edited && !discardEdits {
		return agents.SkillReinstalled{}, refusal("agentLibrary.skillEdited")
	}
	changed := check.State == agents.SkillSourceChanged || check.Edited
	check.State, check.Edited = agents.SkillSourceUnchanged, false
	return agents.SkillReinstalled{Name: name, Files: 3, Changed: changed}, nil
}
