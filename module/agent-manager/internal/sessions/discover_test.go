package sessions

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

// tree writes empty files below a new directory.
func tree(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func source(t *testing.T, root string, include ...string) Source {
	t.Helper()
	source, err := NewSource(root, include)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func below(t *testing.T, root string, files []string) string {
	t.Helper()
	var names []string
	for _, path := range files {
		name, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, filepath.ToSlash(name))
	}
	return strings.Join(names, " ")
}

const noCache = "/no/such/cache"

func TestPatterns(t *testing.T) {
	for _, test := range []struct {
		pattern, matches, not string
	}{
		{"*.jsonl", "a.jsonl .jsonl", "a.jsonl.bak d/a.jsonl a.json"},
		{"**/*.jsonl", "a.jsonl d/a.jsonl d/e/a.jsonl", "a.txt d/a.jsonl/b"},
		{"d/**", "d/a d/e/a", "d da/b"},
		{"d/**/x", "d/x d/e/x d/e/f/x", "dx d/e/y"},
		{"a**b", "ab axxb", "a/b"},
		{"?.txt", "a.txt 中.txt", "ab.txt /.txt"},
		{"[a-c]1", "a1 c1", "d1 -1"},
		{"[!a-c]1", "d1", "a1 /1"},
		{"[]x]", "] x", "y"},
		{"x.{json,jsonl}", "x.json x.jsonl", "x.js x."},
		{"{a,b/c}/d", "a/d b/c/d", "b/d"},
		{`a\*b`, "a*b", "axb"},
		{"a.b+c", "a.b+c", "axb+c abbc"},
	} {
		compiled, err := compilePattern(test.pattern)
		if err != nil {
			t.Fatalf("%s: %v", test.pattern, err)
		}
		for path := range strings.FieldsSeq(test.matches) {
			if !compiled.matches(path) {
				t.Errorf("%s does not match %s", test.pattern, path)
			}
			// Every directory above a match is entered.
			for at, letter := range path {
				if letter == '/' && at > 0 && !compiled.enters(path[:at]) {
					t.Errorf("%s does not enter %s", test.pattern, path[:at])
				}
			}
		}
		for path := range strings.FieldsSeq(test.not) {
			if compiled.matches(path) {
				t.Errorf("%s matches %s", test.pattern, path)
			}
		}
	}
	for _, invalid := range []string{"a[", "[!]", "{a", `a\`, "[z-a]"} {
		if _, err := NewSource("/r", []string{"*", invalid}); !hasCode(err, coreapi.CodeInvalidRequest) {
			t.Errorf("%s: %v", invalid, err)
		}
	}
}

func TestDirectoriesWithoutAMatchAreNotEntered(t *testing.T) {
	for _, test := range []struct {
		pattern, enters, not string
	}{
		{"*.jsonl", "", "d"},
		{"*/.logs/x.jsonl", "a a/.logs", "a/b a/.logs/c"},
		{"sub/**/x", "sub sub/a sub/a/b", "other"},
		{"{a,b}/x", "a c", ""},
	} {
		source := source(t, "/r", test.pattern)
		for path := range strings.FieldsSeq(test.enters) {
			if !source.enters(path) {
				t.Errorf("%s does not enter %s", test.pattern, path)
			}
		}
		for path := range strings.FieldsSeq(test.not) {
			if source.enters(path) {
				t.Errorf("%s enters %s", test.pattern, path)
			}
		}
	}
}

func TestDiscover(t *testing.T) {
	root := tree(t, "a.jsonl", "b.txt", "sub/c.jsonl", "sub/deep/d.jsonl", "cache/e.jsonl",
		"logs/live.jsonl", "logs/live.jsonl.zst", "logs/live.jsonl.gz", "logs/old.jsonl.zst", "logs/old.jsonl.gz", "logs/older.jsonl.gz", "logs/x.txt.gz")
	for _, test := range []struct {
		include []string
		want    string
	}{
		{[]string{"*.jsonl"}, "a.jsonl"},
		{[]string{"*"}, "a.jsonl b.txt"},
		{[]string{"*.txt", "sub/deep/*"}, "b.txt sub/deep/d.jsonl"},
		{[]string{"**/*.jsonl"}, "a.jsonl logs/live.jsonl logs/old.jsonl.zst logs/older.jsonl.gz sub/c.jsonl sub/deep/d.jsonl"},
		{[]string{"logs/live.jsonl.gz"}, "logs/live.jsonl.gz"},
		{nil, ""},
	} {
		found := source(t, root, test.include...).Discover(filepath.Join(root, "cache"))
		if got := below(t, root, found.Files); got != test.want || found.Truncated || found.Unreadable != 0 {
			t.Errorf("%v: %q %+v", test.include, got, found)
		}
	}
	if found := source(t, filepath.Join(root, "missing"), "**").Discover(noCache); len(found.Files) != 0 || found.Unreadable != 0 {
		t.Errorf("a missing root has %+v", found)
	}
	if found := source(t, filepath.Join(root, "cache"), "**").Discover(filepath.Join(root, "cache")); len(found.Files) != 0 {
		t.Errorf("the cache has %+v", found)
	}
	listed := source(t, root, "sub/*.jsonl")
	if !listed.Matches(filepath.Join(root, "sub", "new.jsonl")) || listed.Matches(filepath.Join(root, "new.jsonl")) || listed.Matches(filepath.Join(filepath.Dir(root), "sub", "new.jsonl")) {
		t.Error("Matches does not follow the pattern")
	}
}

func TestInputs(t *testing.T) {
	root := tree(t, "data.db", "sub/a.db", "sub/b.db", "cache/c.db", strings.Repeat("d/", maxDepth+2)+"x.db")
	cache := filepath.Join(root, "cache")
	list := func(limit int, include ...string) (string, error) {
		files, err := source(t, root, include...).Inputs(cache, limit)
		return below(t, root, files), err
	}
	// Compressed names stand for themselves, and a deep tree that cannot match does not matter.
	if got, err := list(2, "data.db", "sub/*"); err == nil || got != "" || !hasDetails(err, "agentSessions.conversionLimit") {
		t.Errorf("more than the limit: %q, %v", got, err)
	}
	if got, err := list(3, "data.db", "sub/*"); err != nil || got != "data.db sub/a.db sub/b.db" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := list(9, "**/x.db"); !hasDetails(err, "agentSessions.conversionLimit") {
		t.Errorf("a tree that is too deep: %v", err)
	}
	if files, err := source(t, filepath.Join(root, "missing"), "*").Inputs(cache, 9); err != nil || len(files) != 0 {
		t.Errorf("a missing root: %v, %v", files, err)
	}
	if _, err := source(t, cache, "*").Inputs(cache, 9); !hasDetails(err, "agentSessions.discoveryFailed") {
		t.Errorf("the cache: %v", err)
	}
}

func hasDetails(err error, details string) bool {
	failed, ok := err.(*coreapi.Error)
	return ok && failed.Details == details
}

func TestSymbolicLinksAreNotFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating a link needs a privilege")
	}
	outside, root := tree(t, "secret.jsonl"), tree(t, "a.jsonl")
	for name, target := range map[string]string{"dir": outside, "b.jsonl": filepath.Join(outside, "secret.jsonl")} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if got := below(t, root, source(t, root, "**/*.jsonl").Discover(noCache).Files); got != "a.jsonl" {
		t.Errorf("found %q", got)
	}
	if _, err := source(t, root, "*.jsonl").Inputs(noCache, 9); !hasDetails(err, "agentSessions.discoveryFailed") {
		t.Errorf("a link among the inputs: %v", err)
	}
	if _, err := source(t, filepath.Join(root, "dir"), "*").Inputs(noCache, 9); !hasDetails(err, "agentSessions.discoveryFailed") {
		t.Errorf("a root that is a link: %v", err)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		closed := filepath.Join(root, "closed")
		if err := os.Mkdir(closed, 0); err != nil {
			t.Fatal(err)
		}
		found := source(t, root, "**/*.jsonl").Discover(noCache)
		if found.Unreadable != 1 || !slices.Equal(found.Files, []string{filepath.Join(root, "a.jsonl")}) {
			t.Errorf("with a closed directory %+v", found)
		}
		if _, err := source(t, root, "a.jsonl").Inputs(noCache, 9); err != nil {
			t.Errorf("a closed directory that cannot match: %v", err)
		}
	}
}
