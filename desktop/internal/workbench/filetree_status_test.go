package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
)

// The tree colors exactly the paths the repository reports, rebased onto the project
// root, and folds each change into the folders above it so a collapsed folder still
// shows that something changed.
func TestNewTreeStatusIndexesChangesForTheProjectRoot(t *testing.T) {
	status := core.GitStatus{
		RepositoryRoot: ".",
		Changes: []core.GitChange{
			{Path: "src/app.go", Status: " M"},
			{Path: "src/util/x.go", Status: "A "},
			{Path: "docs/readme.md", Status: "??", Untracked: true},
			{Path: "gone.txt", Status: " D"},
			{Path: "old/name.go", Status: "R ", OriginalPath: "old/before.go"},
		},
		IgnoredPaths: []string{"logs/ignored.log", "build/"},
	}
	index := newTreeStatus("/work/project", status)
	want := map[string]string{
		"src/app.go":       "M",
		"src":              "M",
		"src/util/x.go":    "A",
		"src/util":         "A",
		"docs/readme.md":   "?",
		"docs":             "?",
		"gone.txt":         "D",
		"old/name.go":      "R",
		"old":              "R",
		"logs/ignored.log": "I",
		"build":            "I",
	}
	for path, letter := range want {
		if got := index[path]; got != letter {
			t.Fatalf("index[%q] = %q, want %q", path, got, letter)
		}
	}
	if len(index) != len(want) {
		t.Fatalf("index has %d entries, want %d: %+v", len(index), len(want), index)
	}
}

// A project that is a folder inside a larger repository rebases the repository's paths
// onto its own root, and a project outside its repository colors nothing.
func TestTreeStatusPrefixRebasesOntoTheProjectRoot(t *testing.T) {
	root := t.TempDir()
	inside := root + "/module"
	if prefix, ok := treeStatusPrefix(inside, root); !ok || prefix != "module/" {
		t.Fatalf("prefix = %q, %v; want module/", prefix, ok)
	}
	if prefix, ok := treeStatusPrefix(root+"/..env", root); !ok || prefix != "..env/" {
		t.Fatalf("..env prefix = %q, %v; want ..env/", prefix, ok)
	}
	if prefix, ok := treeStatusPrefix(root, "."); !ok || prefix != "" {
		t.Fatalf("same-directory prefix = %q, %v; want empty", prefix, ok)
	}
	if _, ok := treeStatusPrefix(root, ""); ok {
		t.Fatal("a directory outside a repository must not be colored")
	}
	if _, ok := treeStatusPrefix("/elsewhere", root); ok {
		t.Fatal("a project outside the repository root must not be colored")
	}
}

// Untracked wins over the porcelain letters, a conflict keeps its own color, and every
// other state reads whichever side carries the change.
func TestTreeStatusLetterReadsBothSidesOfAChange(t *testing.T) {
	cases := []struct {
		change core.GitChange
		want   string
	}{
		{core.GitChange{Status: "??", Untracked: true}, "?"},
		{core.GitChange{Status: "!!"}, "I"},
		{core.GitChange{Status: "UU"}, "!"},
		{core.GitChange{Status: "AA"}, "!"},
		{core.GitChange{Status: "R ", Staged: true}, "R"},
		{core.GitChange{Status: " M", Worktree: true}, "M"},
		{core.GitChange{Status: "M ", Staged: true}, "M"},
		{core.GitChange{Status: "A ", Staged: true}, "A"},
		{core.GitChange{Status: " D"}, "D"},
		{core.GitChange{Status: "T "}, "M"},
		{core.GitChange{}, ""},
	}
	for _, c := range cases {
		if got := treeStatusLetter(c.change); got != c.want {
			t.Fatalf("treeStatusLetter(%q) = %q, want %q", c.change.Status, got, c.want)
		}
	}
}

// Git exclusions and plugin VCS ignored paths use the ignored yellow; a manual mark on the
// path or its nearest excluded ancestor stays the subtle color.
func TestTreeVcsExcludedDistinguishesGitFromManualMarks(t *testing.T) {
	p := &project{}
	p.indexing.status.ExcludedDirectories = map[string]string{
		"build":        "git",
		"build/manual": "manual",
		"docs/out":     "manual",
	}
	p.indexing.presentation = map[string]core.ResolvedDirectoryEntry{
		"build":          {Excluded: true, Source: "vcs"},
		"build/nested":   {Excluded: true, Source: "inherited"},
		"docs/out":       {Excluded: true, Source: "user"},
		"docs/out/child": {Excluded: true, Source: "inherited"},
		"vendor":         {Excluded: true, Source: "vcs"},
	}
	cases := []struct {
		path string
		want bool
	}{
		{"build", true},
		{"build/nested", true},
		{"build/nested/deep/file.txt", true},
		{"build/manual", false},
		{"build/manual/file.txt", false},
		{"docs/out", false},
		{"docs/out/child", false},
		{"vendor", true},
		{"src", false},
		{"", false},
	}
	for _, c := range cases {
		if got := p.treeVcsExcluded(c.path); got != c.want {
			t.Fatalf("treeVcsExcluded(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

// A conflicted change uses the conflict red instead of the warning yellow that ignored
// paths now use, while an untracked change keeps its own color.
func TestChangeColorConflictUsesConflictedToken(t *testing.T) {
	for _, look := range []func() (gfx.Theme, palette){lightLook, darkLook} {
		_, pal := look()
		a := &App{colors: pal}
		if got := a.changeColor(core.GitChange{Status: "UU"}); got != pal.GitConflicted {
			t.Fatalf("conflict change color = %+v, want GitConflicted %+v", got, pal.GitConflicted)
		}
		if got := a.changeColor(core.GitChange{Status: "??", Untracked: true}); got != pal.GitUntracked {
			t.Fatalf("untracked change color = %+v, want GitUntracked %+v", got, pal.GitUntracked)
		}
		if pal.GitConflicted == pal.GitIgnored || pal.GitConflicted == pal.Warning {
			t.Fatal("conflict color must differ from ignored and warning colors")
		}
	}
}
