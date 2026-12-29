package library

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	skillsDirectory = "skills"
	sourcesFile     = "sources.json"
	skillFile       = "SKILL.md"
	maxSkillFile    = 64 << 10
	maxSkillFiles   = 1024
	maxSkillBytes   = 16 << 20
	maxSkillDepth   = 16

	kindLibrary = "library"
	kindOwn     = "own"
	kindLink    = "link"
)

func (at *place) skill(name string) string { return at.path(skillsDirectory, name) }

// skillDescription is what the SKILL.md in directory says about it. ok is false when there is none.
func skillDescription(directory string) (description string, ok bool) {
	data, err := readFile(filepath.Join(directory, skillFile), maxSkillFile)
	if errors.Is(err, errTooLarge) {
		return "", true
	}
	if err != nil || data == nil {
		return "", false
	}
	text := []rune(parseFrontMatter(strings.ToValidUTF8(string(data), "\uFFFD")).description)
	return string(text[:min(len(text), maxDescription)]), true
}

// skills are the skills of the library by name.
func (at *place) skills() []agents.LibrarySkill {
	skills := []agents.LibrarySkill{}
	for _, name := range at.skillNames() {
		if description, ok := skillDescription(at.skill(name)); ok && len(skills) < maxSkills {
			skills = append(skills, agents.LibrarySkill{Name: name, Description: description})
		}
	}
	return skills
}

// skillNames are the directories that can be skills.
func (at *place) skillNames() []string {
	entries, err := os.ReadDir(at.path(skillsDirectory))
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && validSkillName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names
}

// agentSkills are the skills in the directory of an agent.
func (to *target) agentSkills() ([]agents.AgentSkill, error) {
	entries, err := os.ReadDir(to.skills)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return nil, err
	}
	var skills []agents.AgentSkill
	for _, entry := range entries {
		name, path := entry.Name(), filepath.Join(to.skills, entry.Name())
		kind := kindOwn
		if entry.Type()&fs.ModeSymlink != 0 {
			if kind = kindLink; leadsInto(path, to.at.path(skillsDirectory)) {
				kind = kindLibrary
			}
		} else if !entry.IsDir() {
			continue
		}
		if name[0] == '.' || !validName(name) || len(skills) == maxSkills {
			continue
		}
		if description, ok := skillDescription(path); ok {
			skills = append(skills, agents.AgentSkill{Name: name, Kind: kind, Description: description})
		}
	}
	return skills, nil
}

func skillState(name string, skills []agents.AgentSkill) string {
	at := slices.IndexFunc(skills, func(skill agents.AgentSkill) bool { return skill.Name == name })
	switch {
	case at < 0:
		return agents.ItemOff
	case skills[at].Kind == kindLibrary:
		return agents.ItemOn
	}
	return agents.ItemConflict
}

func noSkills() error {
	return agents.Refuse(coreapi.CodeNotSupported, "agentLibrary.noSkills", "The agent keeps no skills directory.")
}

func invalidSkillName() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidSkillName", "The name of a skill is letters, digits, dots, underscores and hyphens.")
}

// linkSkill turns a skill of the library on for an agent, by a link in its directory.
func (l *Library) linkSkill(to *target, name string) (bool, error) {
	if to.skills == "" {
		return false, noSkills()
	}
	if !validSkillName(name) {
		return false, invalidChange("A skill change names a library skill.")
	}
	skill, link := to.at.skill(name), filepath.Join(to.skills, name)
	l.writing.Lock()
	defer l.writing.Unlock()
	if info, err := os.Stat(filepath.Join(skill, skillFile)); err != nil || !info.Mode().IsRegular() {
		return false, unknownItem()
	}
	if isLink(link) && leadsInto(link, skill) {
		return false, nil
	}
	if exists(link) {
		return false, agents.Refuse(coreapi.CodeEntryExists, "agentLibrary.agentSkillExists", "The agent already has a skill of this name.")
	}
	if os.MkdirAll(to.skills, 0o755) != nil {
		return false, writeFailed()
	}
	if os.Symlink(skill, link) != nil {
		return false, agents.Refuse(coreapi.CodePermissionDenied, "agentLibrary.linkFailed", "The skill could not be linked into the agent's skills directory.")
	}
	return true, nil
}

func (l *Library) unlinkSkill(to *target, name string) (bool, error) {
	if to.skills == "" {
		return false, noSkills()
	}
	if !validSkillName(name) {
		return false, invalidChange("A skill change names a library skill.")
	}
	link := filepath.Join(to.skills, name)
	l.writing.Lock()
	defer l.writing.Unlock()
	if !exists(link) {
		return false, nil
	}
	if !isLink(link) || !leadsInto(link, to.at.path(skillsDirectory)) {
		return false, agents.Refuse(coreapi.CodePermissionDenied, "agentLibrary.notLibraryLink", "The agent's skill of this name is its own, not a link into the library.")
	}
	if os.Remove(link) != nil {
		return false, writeFailed()
	}
	return true, nil
}

func isLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

// skillSource is where a skill was copied from. Digest is of the files that were copied.
type skillSource struct {
	Path          string `json:"path"`
	InstalledAtMs int64  `json:"installedAtMs"`
	Digest        string `json:"digest"`
}

type skillSources struct {
	Version int                    `json:"version"`
	Skills  map[string]skillSource `json:"skills"`
}

func (at *place) loadSources() map[string]skillSource {
	var file skillSources
	if ok, err := readJSON(at.path(sourcesFile), &file); !ok || err != nil || file.Version != 0 || file.Skills == nil {
		return map[string]skillSource{} // the skills stay, only where they came from is lost
	}
	return file.Skills
}

// setSource notes where a skill came from; nil for one that came from nowhere.
func (at *place) setSource(name string, source *skillSource) error {
	sources := at.loadSources()
	if _, ok := sources[name]; !ok && source == nil {
		return nil
	}
	if delete(sources, name); source != nil {
		sources[name] = *source
	}
	if writeJSON(at.path(sourcesFile), skillSources{Skills: sources}) != nil {
		return writeFailed()
	}
	return nil
}

// tree is what a copy of a skill has: every file but links, .git and .DS_Store.
type tree struct {
	files, skipped int
	digest         string
}

func notSkill() error {
	return agents.Refuse(coreapi.CodeEntryNotFound, "agentLibrary.notSkill", "The directory has no SKILL.md that is a regular file.")
}

func skillTooLarge() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.skillTooLarge", "The skill has more files, bytes or levels than Lithe copies.")
}

// walkSkill reads the files of a skill, and copies them to the new directory copyTo unless that is "".
// It never follows a link, not even one that takes the place of a directory meanwhile.
func walkSkill(from, copyTo string) (tree, error) {
	var found tree
	root, err := os.OpenRoot(from)
	if err != nil {
		return found, agents.Refuse(coreapi.CodeEntryNotFound, "agentLibrary.sourceMissing", "The folder the skill was installed from is no longer a directory.")
	}
	defer root.Close()
	if info, err := root.Lstat(skillFile); err != nil || !info.Mode().IsRegular() {
		return found, notSkill()
	}
	var lines []string
	size := int64(0)
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return unreadable()
		}
		if base := entry.Name(); base == ".git" || base == ".DS_Store" || entry.Type()&fs.ModeSymlink != 0 {
			found.skipped++
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		target := filepath.Join(copyTo, filepath.FromSlash(name))
		if entry.IsDir() {
			if name != "." && strings.Count(name, "/")+1 > maxSkillDepth {
				return skillTooLarge()
			}
			if copyTo != "" && os.MkdirAll(target, 0o755) != nil {
				return writeFailed()
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.specialFile",
				"The skill directory holds a device, socket, pipe or other entry that is not a file, directory or link.")
		}
		info, err := entry.Info()
		if err != nil {
			return unreadable()
		}
		if found.files++; found.files > maxSkillFiles || size+info.Size() > maxSkillBytes {
			return skillTooLarge()
		}
		data, err := root.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return unreadable()
		}
		if size += int64(len(data)); size > maxSkillBytes {
			return skillTooLarge()
		}
		mode, mark := fs.FileMode(0o644), "-"
		if info.Mode()&0o111 != 0 {
			mode, mark = 0o755, "x"
		}
		if copyTo != "" && os.WriteFile(target, data, mode) != nil {
			return writeFailed()
		}
		lines = append(lines, name+"\x00"+mark+"\x00"+digest(data)+"\n")
		return nil
	})
	slices.Sort(lines)
	found.digest = digest([]byte(strings.Join(lines, "")))
	return found, err
}

// roomFor refuses a new skill whose name is taken, whatever its case, or that is one too many.
func (at *place) roomFor(name string) error {
	entries, err := os.ReadDir(at.path(skillsDirectory))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return unreadable()
	}
	taken := slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return strings.EqualFold(entry.Name(), name) })
	skills := at.skills()
	switch {
	case slices.ContainsFunc(skills, func(skill agents.LibrarySkill) bool { return strings.EqualFold(skill.Name, name) }):
		return agents.Refuse(coreapi.CodeEntryExists, "agentLibrary.skillExists", "The library already has a skill of this name.")
	case taken:
		return agents.Refuse(coreapi.CodeEntryExists, "agentLibrary.skillNameTaken", "The library's skills folder holds an entry of this name that is not a skill.")
	case len(skills) >= maxSkills:
		return libraryFull()
	}
	return nil
}

// addSkill moves a finished directory into the library, so that a skill is never there in part.
func (l *Library) addSkill(at *place, staged, name string, source *skillSource) error {
	l.writing.Lock()
	defer l.writing.Unlock()
	if err := at.roomFor(name); err != nil {
		return err
	}
	if os.MkdirAll(at.path(skillsDirectory), 0o755) != nil {
		return writeFailed()
	}
	if err := at.setSource(name, source); err != nil {
		return err
	}
	if os.Rename(staged, at.skill(name)) != nil {
		return writeFailed()
	}
	return nil
}

// newStaged is a path for a skill in the making; done removes what is left there.
func (l *Library) newStaged(at *place) (path string, done func(), err error) {
	if os.MkdirAll(at.path(stagingDirectory), 0o700) != nil {
		return "", nil, writeFailed()
	}
	parent, err := os.MkdirTemp(at.path(stagingDirectory), "skill-")
	if err != nil {
		return "", nil, writeFailed()
	}
	return filepath.Join(parent, "skill"), func() { l.remove(parent) }, nil
}

func validDescription(text string) bool {
	return !blank(text) && utf8.RuneCountInString(text) <= maxDescription &&
		!strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && !unicode.IsSpace(r) })
}

func invalidDescription() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidSkillDescription", "A skill's description is 1 to 1024 characters without control characters.")
}

// checkSkillText refuses a SKILL.md the CLIs would not take. kept is a name it had before and may keep.
func checkSkillText(name, text, kept string) error {
	matter := parseFrontMatter(text)
	switch {
	case len(text) > maxSkillFile:
		return tooLarge()
	case !matter.closed || strings.Contains(text, "\x00"):
		return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidSkillFile",
			"A SKILL.md is text that starts with YAML front matter between two --- lines.")
	case matter.name == "" || matter.name != name && matter.name != kept:
		return agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.skillNameMismatch", "The front matter's name is not the skill's name.")
	case !validDescription(matter.description):
		return invalidDescription()
	}
	return nil
}

type skillRequest struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Body         string `json:"body"`
	Revision     string `json:"revision"`
	Text         string `json:"text"`
	DiscardEdits bool   `json:"discardEdits"`
}

func (l *Library) createSkill(at *place, asked skillRequest) (agents.SkillCreated, error) {
	var none agents.SkillCreated
	name, description := asked.Name, strings.Join(strings.Fields(asked.Description), " ")
	if !validSkillName(name) || !portable(name) {
		return none, invalidSkillName()
	}
	if !validDescription(description) {
		return none, invalidDescription()
	}
	body := strings.TrimSuffix(cmp.Or(asked.Body, "# "+name), "\n")
	text := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s\n", quoted(name), quoted(description), body)
	if err := checkSkillText(name, text, ""); err != nil {
		return none, err
	}
	staged, done, err := l.newStaged(at)
	if err != nil {
		return none, err
	}
	defer done()
	if errors.Join(os.Mkdir(staged, 0o755), os.WriteFile(filepath.Join(staged, skillFile), []byte(text), 0o644)) != nil {
		return none, writeFailed()
	}
	if err := l.addSkill(at, staged, name, nil); err != nil {
		return none, err
	}
	return agents.SkillCreated{Name: name, Revision: digest([]byte(text))}, nil
}

// knownSkill refuses a name that is no skill of the library.
func (at *place) knownSkill(name string) error {
	if !validSkillName(name) {
		return invalidSkillName()
	}
	if !slices.Contains(at.skillNames(), name) {
		return unknownItem()
	}
	return nil
}

func (at *place) skillText(name string) (string, error) {
	if err := at.knownSkill(name); err != nil {
		return "", err
	}
	path := filepath.Join(at.skill(name), skillFile)
	if isLink(path) {
		return "", unreadable()
	}
	data, err := readFile(path, maxSkillFile)
	switch {
	case err != nil:
		return "", readRefused(err)
	case data == nil:
		return "", unknownItem()
	case !utf8.Valid(data):
		return "", unreadable()
	}
	return string(data), nil
}

func (l *Library) readSkill(at *place, asked skillRequest) (agents.SkillText, error) {
	text, err := at.skillText(asked.Name)
	if err != nil {
		return agents.SkillText{}, err
	}
	answer := agents.SkillText{Name: asked.Name, Text: text, Revision: digest([]byte(text)), Files: []agents.SkillFile{}}
	err = fs.WalkDir(os.DirFS(at.skill(asked.Name)), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && name != "." && strings.Count(name, "/")+1 > maxSkillDepth {
			answer.Truncated = true
			return fs.SkipDir
		}
		if !entry.Type().IsRegular() || name == skillFile {
			return nil
		}
		if len(answer.Files) == maxSkillFiles {
			answer.Truncated = true
			return fs.SkipAll
		}
		info, err := entry.Info()
		if err == nil {
			answer.Files = append(answer.Files, agents.SkillFile{Path: name, Size: uint64(info.Size())})
		}
		return err
	})
	if err != nil {
		return agents.SkillText{}, unreadable()
	}
	slices.SortFunc(answer.Files, func(a, b agents.SkillFile) int { return strings.Compare(a.Path, b.Path) })
	return answer, nil
}

func skillKey(name string) string { return "lithe:skill:" + name }

func (l *Library) writeSkill(at *place, asked skillRequest) (agents.SkillWritten, error) {
	var none agents.SkillWritten
	l.writing.Lock()
	defer l.writing.Unlock()
	current, err := at.skillText(asked.Name)
	if err != nil {
		return none, err
	}
	if digest([]byte(current)) != asked.Revision {
		return none, revisionChanged()
	}
	if err := checkSkillText(asked.Name, asked.Text, parseFrontMatter(current).name); err != nil {
		return none, err
	}
	if asked.Text == current {
		return agents.SkillWritten{Revision: asked.Revision}, nil
	}
	if _, err := l.write(at, skillKey(asked.Name), skillFile, filepath.Join(at.skill(asked.Name), skillFile), []byte(current), []byte(asked.Text)); err != nil {
		return none, err
	}
	return agents.SkillWritten{Changed: true, Revision: digest([]byte(asked.Text))}, nil
}

func (l *Library) importSkill(at *place, asked agents.SkillImport) (agents.SkillImported, error) {
	var none agents.SkillImported
	from, name := asked.Directory, asked.Name
	switch {
	case from != "" && asked.Agent == "" && name == "":
		if !filepath.IsAbs(from) {
			return none, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidSkillDirectory", "The skill directory must be an absolute path.")
		}
	case from == "" && asked.Agent != "" && name != "":
		agent, err := l.agent(asked.Agent)
		if err != nil {
			return none, err
		}
		to := at.target(agent)
		if to.skills == "" {
			return none, noSkills()
		}
		if !validSkillName(name) {
			return none, invalidSkillName()
		}
		if from = filepath.Join(to.skills, name); isLink(from) {
			return none, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.notOwnSkill", "Only a skill directory of the agent's own is imported.")
		}
	default:
		return none, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.invalidImport", "A skill is imported from an agent and a name, or from a directory.")
	}
	if info, err := os.Lstat(filepath.Join(from, skillFile)); err != nil || !info.Mode().IsRegular() {
		return none, notSkill()
	}
	if name == "" {
		// A file that cannot be read is refused by the copy.
		data, _ := readFile(filepath.Join(from, skillFile), maxSkillFile)
		name = cmp.Or(parseFrontMatter(string(data)).name, filepath.Base(from))
	}
	if !validSkillName(name) || !portable(name) {
		return none, invalidSkillName()
	}
	if err := at.roomFor(name); err != nil {
		return none, err
	}
	staged, done, err := l.newStaged(at)
	if err != nil {
		return none, err
	}
	defer done()
	copied, err := walkSkill(from, staged)
	if err != nil {
		return none, err
	}
	var source *skillSource
	if asked.Directory != "" {
		source = &skillSource{from, time.Now().UnixMilli(), copied.digest}
	}
	if err := l.addSkill(at, staged, name, source); err != nil {
		return none, err
	}
	return agents.SkillImported{Name: name, Files: uint64(copied.files), Skipped: uint64(copied.skipped)}, nil
}

type checkSourcesRequest struct {
	// Names are the skills to check, nil for all.
	Names []string `json:"names"`
}

type checkedSources struct {
	Skills []agents.SkillSourceCheck `json:"skills"`
}

func (l *Library) checkSkillSources(at *place, asked checkSourcesRequest) (checkedSources, error) {
	answer, names, sources := checkedSources{Skills: []agents.SkillSourceCheck{}}, at.skillNames(), at.loadSources()
	for _, name := range sortedKeys(sources) {
		if !slices.Contains(names, name) || asked.Names != nil && !slices.Contains(asked.Names, name) {
			continue
		}
		source := sources[name]
		kept, err := walkSkill(at.skill(name), "")
		row := agents.SkillSourceCheck{Name: name, Path: source.Path, InstalledAtMs: source.InstalledAtMs,
			Edited: err != nil || kept.digest != source.Digest, State: agents.SkillSourceUnchanged}
		if now, err := walkSkill(source.Path, ""); err != nil {
			row.State, row.Reason = agents.SkillSourceUnavailable, refusalCode(err)
		} else if now.digest != source.Digest {
			row.State = agents.SkillSourceChanged
		}
		answer.Skills = append(answer.Skills, row)
	}
	return answer, nil
}

// reinstallSkill copies a skill again from where it came. The copy it replaces stays with the backups.
func (l *Library) reinstallSkill(at *place, asked skillRequest) (agents.SkillReinstalled, error) {
	var none agents.SkillReinstalled
	name := asked.Name
	if err := at.knownSkill(name); err != nil {
		return none, err
	}
	source, ok := at.loadSources()[name]
	if !ok {
		return none, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.noSource", "The skill was not installed from a folder.")
	}
	staged, done, err := l.newStaged(at)
	if err != nil {
		return none, err
	}
	defer done()
	fresh, err := walkSkill(source.Path, staged)
	if err != nil {
		return none, err
	}
	answer := agents.SkillReinstalled{Name: name, Files: uint64(fresh.files), Skipped: uint64(fresh.skipped)}
	l.writing.Lock()
	defer l.writing.Unlock()
	if err := at.knownSkill(name); err != nil {
		return none, err
	}
	kept, err := walkSkill(at.skill(name), "")
	if err == nil && kept.digest == fresh.digest {
		source.Digest = fresh.digest
		return answer, at.setSource(name, &source)
	}
	if (err != nil || kept.digest != source.Digest) && !asked.DiscardEdits {
		return none, agents.Refuse(coreapi.CodeInvalidRequest, "agentLibrary.skillEdited", "The library's copy of the skill changed since it was installed.")
	}
	replaced := filepath.Join(at.backupsOf(skillKey(name)), replacedSkill)
	l.remove(replaced)
	if errors.Join(os.MkdirAll(filepath.Dir(replaced), 0o700), os.Rename(at.skill(name), replaced)) != nil {
		return none, backupFailed()
	}
	err = at.setSource(name, &skillSource{source.Path, time.Now().UnixMilli(), fresh.digest})
	if err == nil && os.Rename(staged, at.skill(name)) != nil {
		err = errors.Join(writeFailed(), at.setSource(name, &source))
	}
	if err != nil {
		l.leftBehind(os.Rename(replaced, at.skill(name)))
		return none, err
	}
	answer.Changed = true
	return answer, nil
}

type skillRemoved struct {
	Unlinked uint64 `json:"unlinked"`
}

func (l *Library) removeSkill(at *place, asked skillRequest) (answer skillRemoved, err error) {
	if err := at.knownSkill(asked.Name); err != nil {
		return answer, err
	}
	skill := at.skill(asked.Name)
	l.writing.Lock()
	defer l.writing.Unlock()
	for _, agent := range l.configurable() {
		if !agent.MayConfigure {
			continue
		}
		to := at.target(agent)
		if link := filepath.Join(to.skills, asked.Name); to.skills != "" && isLink(link) && leadsInto(link, skill) {
			if os.Remove(link) != nil {
				return answer, writeFailed()
			}
			answer.Unlinked++
		}
	}
	if os.RemoveAll(skill) != nil {
		return answer, writeFailed()
	}
	l.leftBehind(at.setSource(asked.Name, nil))
	l.remove(at.backupsOf(skillKey(asked.Name)))
	return answer, nil
}
