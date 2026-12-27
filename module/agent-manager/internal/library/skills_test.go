package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const reviewText = "---\nname: review\ndescription: Reviews code\n---\n\n# Review\n"

func (f *fake) source() string {
	folder := filepath.Join(f.home, "source")
	f.write(filepath.Join(folder, "SKILL.md"), reviewText)
	f.write(filepath.Join(folder, "scripts", "run.sh"), "echo")
	f.must(os.Chmod(filepath.Join(folder, "scripts", "run.sh"), 0o755))
	f.write(filepath.Join(folder, ".git", "HEAD"), "ref")
	return folder
}

func TestASkillIsMadeAndEdited(t *testing.T) {
	f := newFake(t)
	made, err := f.client.CreateSkill(t.Context(), "review", " Reviews:  code # all ", "")
	f.must(err)
	read, err := f.client.ReadSkill(t.Context(), "review")
	f.must(err)
	if read.Revision != made.Revision || read.Text != "---\nname: review\ndescription: 'Reviews: code # all'\n---\n\n# review\n" {
		t.Fatalf("skill = %+v", read)
	}
	if skills := f.see(agents.LibraryQuery{}).Skills; len(skills) != 1 || skills[0].Description != "Reviews: code # all" || skills[0].Agents[alpha] != agents.ItemOff {
		t.Fatalf("skills = %+v", skills)
	}
	_, err = f.client.CreateSkill(t.Context(), "Review", "Other", "")
	f.refuses(err, "agentLibrary.skillExists")
	for name, code := range map[string]string{"../up": "agentLibrary.invalidSkillName", "con": "agentLibrary.invalidSkillName", "": "agentLibrary.invalidSkillName"} {
		_, err = f.client.CreateSkill(t.Context(), name, "Other", "")
		f.refuses(err, code)
	}
	_, err = f.client.CreateSkill(t.Context(), "other", " \n", "")
	f.refuses(err, "agentLibrary.invalidSkillDescription")

	for text, code := range map[string]string{
		"no front matter": "agentLibrary.invalidSkillFile",
		strings.Replace(read.Text, "name: review", "name: x", 1): "agentLibrary.skillNameMismatch",
		"---\nname: review\n---\n":                               "agentLibrary.invalidSkillDescription",
		read.Text + strings.Repeat("a", maxSkillFile):            "agentLibrary.fileTooLarge",
	} {
		_, err = f.client.WriteSkill(t.Context(), "review", read.Revision, text)
		f.refuses(err, code)
	}
	written, err := f.client.WriteSkill(t.Context(), "review", read.Revision, reviewText)
	f.must(err)
	if !written.Changed || written.Revision != digest([]byte(reviewText)) {
		t.Fatalf("written = %+v", written)
	}
	_, err = f.client.WriteSkill(t.Context(), "review", read.Revision, reviewText)
	f.refuses(err, "agentLibrary.revisionChanged")
	if baseline := f.read(baselineOf(f.library.at.Load().backupsOf(skillKey("review")), skillFile)); baseline != read.Text {
		t.Fatalf("the backup has %q", baseline)
	}
}

func TestASkillIsLinkedIntoAgents(t *testing.T) {
	f := newFake(t)
	_, err := f.client.CreateSkill(t.Context(), "review", "Reviews", "")
	f.must(err)
	link := agents.LibraryChange{Category: "skills", Op: "link", Name: "review"}
	f.write(f.path("beta", "skills", "review", "SKILL.md"), reviewText)
	f.apply(alpha, link, true)
	f.apply(alpha, link, false)
	f.refusesChange(beta, link, "agentLibrary.agentSkillExists")
	view := f.see(agents.LibraryQuery{})
	if states := view.Skills[0].Agents; states[alpha] != agents.ItemOn || states[beta] != agents.ItemConflict {
		t.Fatalf("states = %v", states)
	}
	if own := entryOf(view, beta).Skills.Items; len(own) != 1 || own[0].Kind != kindOwn || own[0].Description != "Reviews code" {
		t.Fatalf("beta has %+v", own)
	}
	link.Op = "unlink"
	f.refusesChange(beta, link, "agentLibrary.notLibraryLink")
	f.apply(alpha, link, true)
	f.apply(alpha, link, false)
	link.Op = "link"
	f.apply(alpha, link, true)
	unlinked, err := f.client.RemoveSkill(t.Context(), "review")
	f.must(err)
	if unlinked != 1 || exists(f.path("alpha", "skills", "review")) || !exists(f.path("beta", "skills", "review")) {
		t.Fatalf("unlinked = %d", unlinked)
	}
	f.refusesChange(alpha, link, "agentLibrary.unknownItem")
}

func TestASkillFromAFolderIsInstalledAgain(t *testing.T) {
	f := newFake(t)
	folder := f.source()
	f.must(os.Symlink("/etc", filepath.Join(folder, "link")))
	imported, err := f.client.ImportSkill(t.Context(), agents.SkillImport{Directory: folder})
	f.must(err)
	if imported != (agents.SkillImported{Name: "review", Files: 2, Skipped: 2}) {
		t.Fatalf("imported = %+v", imported)
	}
	kept := f.library.at.Load().skill("review")
	// Chmod marks the fixture executable on Unix. Windows file modes
	// do not expose execute bits, so check the mode of the actual source.
	script := filepath.Join("scripts", "run.sh")
	source, err := os.Stat(filepath.Join(folder, script))
	f.must(err)
	copied, err := os.Lstat(filepath.Join(kept, script))
	f.must(err)
	if !copied.Mode().IsRegular() || copied.Mode()&0o100 != source.Mode()&0o100 {
		t.Fatalf("script mode = %v, source = %v", copied.Mode(), source.Mode())
	}
	if _, err := os.Lstat(filepath.Join(kept, "link")); !os.IsNotExist(err) {
		t.Fatalf("expected the link to be omitted, got %v", err)
	}
	read, err := f.client.ReadSkill(t.Context(), "review")
	f.must(err)
	if len(read.Files) != 1 || read.Files[0] != (agents.SkillFile{Path: "scripts/run.sh", Size: 4}) {
		t.Fatalf("files = %+v", read.Files)
	}
	check := func(state string, edited bool) {
		t.Helper()
		checks, err := f.client.CheckSkillSources(t.Context(), nil)
		f.must(err)
		if len(checks) != 1 || checks[0].State != state || checks[0].Edited != edited {
			t.Fatalf("checks = %+v", checks)
		}
	}
	reinstall := func(discard, changed bool) {
		t.Helper()
		did, err := f.client.ReinstallSkill(t.Context(), "review", discard)
		f.must(err)
		if did.Changed != changed {
			t.Fatalf("reinstalled = %+v", did)
		}
	}
	check(agents.SkillSourceUnchanged, false)
	reinstall(false, false)
	f.write(filepath.Join(folder, "scripts", "run.sh"), "echo again")
	check(agents.SkillSourceChanged, false)
	reinstall(false, true)
	check(agents.SkillSourceUnchanged, false)

	f.write(filepath.Join(kept, "scripts", "run.sh"), "mine")
	check(agents.SkillSourceUnchanged, true)
	_, err = f.client.ReinstallSkill(t.Context(), "review", false)
	f.refuses(err, "agentLibrary.skillEdited")
	reinstall(true, true)
	if replaced := f.read(filepath.Join(f.library.at.Load().backupsOf(skillKey("review")), replacedSkill, "scripts", "run.sh")); replaced != "mine" {
		t.Fatalf("the replaced copy has %q", replaced)
	}
	f.must(os.RemoveAll(folder))
	check(agents.SkillSourceUnavailable, false)
	_, err = f.client.ReinstallSkill(t.Context(), "review", true)
	f.refuses(err, "agentLibrary.sourceMissing")
	if left, err := os.ReadDir(f.library.at.Load().path(stagingDirectory)); err != nil || len(left) > 0 {
		t.Fatalf("left in staging: %v %v", left, err)
	}
}

func TestACopyThatWouldBeTooMuchIsRefused(t *testing.T) {
	f := newFake(t)
	folder := f.source()
	deep := filepath.Join(folder, strings.Repeat("d/", maxSkillDepth+1))
	f.must(os.MkdirAll(deep, 0o755))
	_, err := f.client.ImportSkill(t.Context(), agents.SkillImport{Directory: folder})
	f.refuses(err, "agentLibrary.skillTooLarge")
	f.must(os.RemoveAll(filepath.Join(folder, "d")))
	f.write(filepath.Join(folder, "big"), strings.Repeat("a", maxSkillBytes))
	_, err = f.client.ImportSkill(t.Context(), agents.SkillImport{Directory: folder})
	f.refuses(err, "agentLibrary.skillTooLarge")
	_, err = f.client.ImportSkill(t.Context(), agents.SkillImport{Directory: filepath.Join(folder, "scripts")})
	f.refuses(err, "agentLibrary.notSkill")
	if len(f.see(agents.LibraryQuery{}).Skills) > 0 {
		t.Error("a refused skill is in the library")
	}
}

func TestFrontMatterIsReadAsTheCLIsDo(t *testing.T) {
	for text, want := range map[string]frontMatter{
		"---\nname: a\ndescription: b\n---\n":                                 {"a", "b", true},
		"---\r\nname: a # note\r\ndescription: 'it''s' # note\r\n---\r\n":     {"a", "it's", true},
		"---\nname: \"a\\\"b\"\ndescription: say: hi#there\n---":              {`a"b`, "say: hi#there", true},
		"---\ndescription: >-\n  one\n  two\n\n  three\nname: a\n---\n":       {"a", "one two three", true},
		"---\ndescription: |\n  one\n\n  two\n---\n":                          {"", "one\n\ntwo", true},
		"---\nmetadata:\n  name: inner\nname: outer\ndescription: 'open\n---": {"outer", "'open", true},
		"---\nname: a\n": {"a", "", false},
		"name: a\n":      {},
	} {
		if got := parseFrontMatter(text); got != want {
			t.Errorf("%q = %+v, want %+v", text, got, want)
		}
	}
	for _, value := range []string{"plain", "Yes", "a: b", "a #b", "it's: x", "1st", "ends:", ""} {
		if got := scalar(quoted(value)); got != value {
			t.Errorf("%q becomes %q", value, got)
		}
	}
}
