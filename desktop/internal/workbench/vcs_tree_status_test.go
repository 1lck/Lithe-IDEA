package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/gfx"
)

func treeColorOnly(c gfx.Color, _ bool) gfx.Color { return c }

const vcsTreeFixtureManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.provider-tests",
  "displayName": "VCS Tree Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"vcsProviders": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["languageServer.launch", "process.vcs"],
  "activationEvents": ["onVcsRoot:fakevcs"],
  "languages": [],
  "vcsProviders": [{
    "id": "fakevcs",
    "displayName": "Fake VCS",
    "detection": {"markers": [{"name": ".fakevcs-tree", "type": "directory"}]},
    "metadataPaths": [".fakevcs-tree/db"],
    "launch": {"kind": "packaged", "path": "provider"},
    "arguments": ["-test.run=^TestProviderTreeStatusFixture$", "--", "vcs-tree-fixture"],
    "mayUseNetwork": false
  }]
}`

// TestProviderTreeStatusFixture is a per-root synthetic VCS provider process supporting
// nested and enclosing working copies with independent changes.json files.
func TestProviderTreeStatusFixture(t *testing.T) {
	// A symlinked working directory can have different lexical and physical
	// parents. Only the manifest launches the provider; requests name the roots.
	if flag.Arg(0) != "vcs-tree-fixture" {
		t.Skip("only run as the tree status fixture provider")
	}

	changesByRoot := map[string][]map[string]any{}
	loadRootChanges := func(root string) []map[string]any {
		key := filepath.Clean(root)
		if existing, ok := changesByRoot[key]; ok {
			return existing
		}
		var loaded []map[string]any
		if raw, err := os.ReadFile(filepath.Join(key, ".fakevcs-tree", "changes.json")); err == nil {
			if err := json.Unmarshal(raw, &loaded); err != nil {
				os.Exit(9)
			}
		}
		changesByRoot[key] = loaded
		return loaded
	}

	reader := bufio.NewReader(os.Stdin)
	write := func(value any) {
		body, err := json.Marshal(value)
		if err != nil {
			os.Exit(2)
		}
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			os.Exit(3)
		}
	}
	reply := func(id json.RawMessage, result any) {
		write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	revision := func(id string) map[string]any {
		return map[string]any{"id": id, "display": "r" + id, "kind": "number"}
	}
	capabilities := map[string]any{"status": 0, "baseContent": 0, "checkin": 0, "rollback": 0}
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				os.Exit(0)
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if key, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(key, "Content-Length") {
				length, err = strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					os.Exit(4)
				}
			}
		}
		if length < 0 || length > 1<<20 {
			os.Exit(5)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			os.Exit(6)
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			os.Exit(7)
		}
		if len(request.ID) == 0 {
			continue
		}
		var params struct {
			Root struct {
				Path string `json:"path"`
			} `json:"root"`
			Paths []string `json:"paths"`
		}
		_ = json.Unmarshal(request.Params, &params)
		switch request.Method {
		case "initialize":
			reply(request.ID, map[string]any{"capabilities": map[string]any{"experimental": map[string]any{
				"litheVcs": map[string]any{"version": 0, "vcs": "fakevcs", "capabilities": capabilities},
			}}})
		case "lithe/vcs/status":
			changes := loadRootChanges(params.Root.Path)
			if changes == nil {
				changes = []map[string]any{}
			}
			reply(request.ID, map[string]any{
				"head":      map[string]any{"revision": revision("7"), "branch": nil, "location": "https://vcs.example.invalid/trunk"},
				"changes":   changes,
				"truncated": false,
			})
		case "lithe/vcs/checkin":
			key := filepath.Clean(params.Root.Path)
			changesByRoot[key] = slices.DeleteFunc(loadRootChanges(key), func(change map[string]any) bool {
				return slices.Contains(params.Paths, change["path"].(string))
			})
			reply(request.ID, map[string]any{"revision": revision("8")})
		case "lithe/vcs/rollback":
			key := filepath.Clean(params.Root.Path)
			changesByRoot[key] = slices.DeleteFunc(loadRootChanges(key), func(change map[string]any) bool {
				return slices.Contains(params.Paths, change["path"].(string))
			})
			reply(request.ID, map[string]any{})
		case "shutdown":
			reply(request.ID, nil)
		case "exit":
			os.Exit(0)
		default:
			reply(request.ID, nil)
		}
	}
}

func writeFakeVcsTreeJSON(t *testing.T, root, name string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".fakevcs-tree", name), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestVcsTreeStatusLetterMappingAndFolderPropagation(t *testing.T) {
	cases := []struct {
		name   string
		change core.VcsChange
		want   string
	}{
		{"modified", core.VcsChange{Path: "a", Status: "modified"}, "M"},
		{"typeChanged", core.VcsChange{Path: "a", Status: "typeChanged"}, "M"},
		{"switched", core.VcsChange{Path: "a", Status: "switched"}, "M"},
		{"renamed", core.VcsChange{Path: "a", Status: "renamed"}, "R"},
		{"replaced", core.VcsChange{Path: "a", Status: "replaced"}, "R"},
		{"added", core.VcsChange{Path: "a", Status: "added"}, "A"},
		{"copied", core.VcsChange{Path: "a", Status: "copied"}, "A"},
		{"deleted", core.VcsChange{Path: "a", Status: "deleted"}, "D"},
		{"missing", core.VcsChange{Path: "a", Status: "missing"}, "D"},
		{"unversioned", core.VcsChange{Path: "a", Status: "unversioned"}, "?"},
		{"ignored", core.VcsChange{Path: "a", Status: "ignored"}, "I"},
		{"conflicted", core.VcsChange{Path: "a", Status: "conflicted"}, "!"},
		{"treeConflictFlag", core.VcsChange{Path: "a", Status: "modified", Flags: []string{"treeConflict"}}, "!"},
		{"unknown", core.VcsChange{Path: "a", Status: "mystery"}, ""},
	}
	for _, tc := range cases {
		if got := vcsTreeStatusLetter(tc.change); got != tc.want {
			t.Fatalf("%s: vcsTreeStatusLetter(%+v) = %q, want %q", tc.name, tc.change, got, tc.want)
		}
	}

	entries := []vcsTreeEntry{
		{path: "pkg/gone.txt", letter: "D"},
		{path: "pkg/mod.txt", letter: "M"},
		{path: "pkg/sub/new.txt", letter: "A"},
		{path: "pkg/sub/clash.txt", letter: "!"},
		{path: "notes/todo.txt", letter: "?"},
		{path: "logs/debug.log", letter: "I"},
		{path: "directdir", letter: "M"},
		{path: "directdir/clash.txt", letter: "!"},
		{path: "container/mixed/inside.txt", letter: "M"},
	}
	ambiguous := []core.VcsAmbiguous{{ID: "container/mixed", Vcs: []string{"git", "fakevcs"}}}
	folded, direct := foldVcsTreeStatus(entries, ambiguous)

	want := map[string]string{
		"pkg/gone.txt":               "D",
		"pkg/mod.txt":                "M",
		"pkg/sub/new.txt":            "A",
		"pkg/sub/clash.txt":          "!",
		"pkg/sub":                    "!",
		"pkg":                        "!",
		"notes/todo.txt":             "?",
		"notes":                      "?",
		"logs/debug.log":             "I",
		"directdir":                  "M",
		"directdir/clash.txt":        "!",
		"container/mixed/inside.txt": "M",
		"container":                  "M",
	}
	for p, letter := range want {
		if got := folded[p]; got != letter {
			t.Fatalf("folded[%q] = %q, want %q", p, got, letter)
		}
	}
	if _, hasLogs := folded["logs"]; hasLogs {
		t.Fatalf("ignored file propagated to parent folder logs: %+v", folded)
	}
	if _, hasAmbig := folded["container/mixed"]; hasAmbig {
		t.Fatalf("unmapped ambiguous directory was colored: %+v", folded)
	}
	if !direct["directdir"] || direct["pkg"] {
		t.Fatalf("direct map unexpected: %+v", direct)
	}
}

func TestVcsTreeStatusColorPalette(t *testing.T) {
	_, lightPal := lightLook()
	_, darkPal := darkLook()
	for _, pal := range []palette{lightPal, darkPal} {
		if pal.treeStatusColor("") != pal.Text {
			t.Fatal("empty letter did not keep Text color")
		}
		if pal.treeStatusColor("?") != pal.GitUntracked {
			t.Fatal("untracked letter did not map to GitUntracked")
		}
		if pal.treeStatusColor("!") != pal.GitConflicted {
			t.Fatal("conflict letter did not map to GitConflicted")
		}
		if pal.treeStatusColor("I") != pal.GitIgnored {
			t.Fatal("ignored letter did not map to GitIgnored")
		}
		if pal.treeStatusColor("M") != pal.GitModified || pal.treeStatusColor("R") != pal.GitRenamed || pal.treeStatusColor("A") != pal.GitAdded || pal.treeStatusColor("D") != pal.GitFileDeleted {
			t.Fatal("versioned status letters did not map to Git status palette")
		}
	}
}

func TestVcsTreeStatusColorsProjectTreeFromProviderStatus(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	root := t.TempDir()
	for _, dir := range []string{
		filepath.Join(root, ".fakevcs"),
		filepath.Join(root, "src"),
		filepath.Join(root, "logs"),
		filepath.Join(root, "nested", "sub", "leaf"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []struct {
		rel  string
		body string
	}{
		{"conflict.txt", "mine\n"},
		{"notes.txt", "untracked\n"},
		{"src/main.txt", "modified\n"},
		{"src/clean.txt", "clean\n"},
		{"logs/ignored.log", "ignored\n"},
		{"nested/sub/leaf/app.txt", "added\n"},
	} {
		if err := os.WriteFile(filepath.Join(root, f.rel), []byte(f.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "conflict.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "notes.txt", "oldPath": nil, "status": "unversioned", "flags": []string{}},
		{"path": "logs/ignored.log", "oldPath": nil, "status": "ignored", "flags": []string{}},
		{"path": "src/gone.txt", "oldPath": nil, "status": "missing", "flags": []string{}},
		{"path": "nested/sub/leaf/app.txt", "oldPath": nil, "status": "added", "flags": []string{}},
	})

	h.open(root)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "src", "logs", "nested", "nested/sub", "nested/sub/leaf")

	// Opening the project must not start the VCS provider session or color the tree yet.
	if p.vcs.sessions != nil && len(p.vcs.sessions.clients) > 0 {
		t.Fatalf("provider session launched prematurely before VCS window opened: %d clients", len(p.vcs.sessions.clients))
	}
	plain := treelist.Text(h.app.colors.Dark)
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))); got != plain {
		t.Fatalf("treeTextColor(src/main.txt) before provider status = %+v, want plain %+v", got, plain)
	}

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	var view *vcsView
	var state *vcsRootView
	awaitStateWithin(t, h, 60*time.Second, "provider status", func() bool {
		view = p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		state = view.roots[view.root]
		return state != nil && !state.loading && (state.status != nil || state.failure != "")
	})
	if state.failure != "" || view.failure != "" {
		t.Fatalf("provider status failed: %q %q", state.failure, view.failure)
	}
	h.settle()

	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("conflict.txt"))), h.app.colors.treeStatusColor("!"); got != want {
		t.Fatalf("treeTextColor(conflict.txt) = %+v, want %+v", got, want)
	}
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(src/main.txt) = %+v, want %+v", got, want)
	}
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(src) = %+v, want %+v", got, want)
	}
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("notes.txt"))), h.app.colors.treeStatusColor("?"); got != want {
		t.Fatalf("treeTextColor(notes.txt) = %+v, want %+v", got, want)
	}
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("logs/ignored.log"))), h.app.colors.GitIgnored; got != want {
		t.Fatalf("treeTextColor(logs/ignored.log) = %+v, want %+v", got, want)
	}
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("logs"))); got != plain {
		t.Fatalf("treeTextColor(logs) with only ignored child = %+v, want plain %+v", got, plain)
	}
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/clean.txt"))); got != plain {
		t.Fatalf("treeTextColor(src/clean.txt) = %+v, want plain %+v", got, plain)
	}

	// Compact folder chains share the leaf node row and preserve ancestor VCS coloring.
	h.app.toggleFolder(p, p.tree.find("nested"))
	h.settle()
	h.app.toggleFolder(p, p.tree.find("nested"))
	h.settle()
	leaf := p.tree.find("nested/sub/leaf")
	if got, want := treeColorOnly(h.app.treeTextColor(p, leaf)), h.app.colors.treeStatusColor("A"); got != want {
		t.Fatalf("treeTextColor(compact leaf %q) = %+v, want %+v", leaf.path, got, want)
	}

	// Directory metadata tint must not override plugin VCS status; a manual exclusion no longer
	// grays the text (IDEA marks it with an excluded icon), so VCS status still wins, and
	// non-VCS directories keep readable metadata tint.
	if p.indexing.presentation == nil {
		p.indexing.presentation = map[string]core.ResolvedDirectoryEntry{}
	}
	srcEntry := core.ResolvedDirectoryEntry{Color: "#4EC9B0", TintText: true}
	excludedEntry := core.ResolvedDirectoryEntry{Color: "#4EC9B0", TintText: true, Excluded: true}
	p.indexing.presentation["src"] = srcEntry
	p.indexing.presentation["logs"] = excludedEntry
	h.settle()
	if got, want := h.app.treeDisplayTextColor(p, p.tree.find("src"), srcEntry, true), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeDisplayTextColor(src with metadata tint) = %+v, want VCS status %+v", got, want)
	}
	if got, want := h.app.treeDisplayTextColor(p, p.tree.find("logs"), srcEntry, true), func() gfx.Color {
		tinted, _ := readableTreeTint(srcEntry.Color, h.app.colors.Dark)
		return tinted
	}(); got != want {
		t.Fatalf("treeDisplayTextColor(non-VCS logs with tint) = %+v, want metadata tint %+v", got, want)
	}
	if got, want := h.app.treeDisplayTextColor(p, p.tree.find("src"), excludedEntry, true), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeDisplayTextColor(manual excluded src) = %+v, want VCS status %+v", got, want)
	}
	vcsExcluded := core.ResolvedDirectoryEntry{Excluded: true, Source: "vcs"}
	if got, want := h.app.treeDisplayTextColor(p, p.tree.find("src"), vcsExcluded, true), h.app.colors.GitIgnored; got != want {
		t.Fatalf("treeDisplayTextColor(VCS excluded src) = %+v, want GitIgnored %+v", got, want)
	}

	// Rolling back src/gone.txt and committing src/main.txt clears src color once refreshed.
	h.rightClickNamed("src/gone.txt")
	h.click(center(h.menuItemHit(h.shared("native.rollBack.variant2"))))
	h.clickNamed(h.shared("native.rollBack"))
	h.await("rollback removes src/gone.txt", func() bool { return view.busy == "" && state.change("src/gone.txt") == nil })

	h.app.post(func(*App) { view.message.SetText("Commit src/main.txt and nested") })
	h.settle()
	h.click(center(h.vcsCommitButton("notes.txt")))
	h.await("check-in clears src/main.txt", func() bool { return view.busy == "" && state.change("src/main.txt") == nil })
	h.settle()
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))); got != plain {
		t.Fatalf("treeTextColor(src/main.txt) after commit = %+v, want plain %+v", got, plain)
	}
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src"))); got != plain {
		t.Fatalf("treeTextColor(src) after commit+rollback = %+v, want plain %+v", got, plain)
	}
}

func newRealGitProviderHarness(t *testing.T, manifest string) *harness {
	t.Helper()
	h := providerTestsHarnessWith(t, manifest)
	base := h.app.kernel.(*testKernel)
	h.app.kernel = &realGitStatusKernel{testKernel: base}
	return h
}

type realGitStatusKernel struct {
	*testKernel
}

func (k *realGitStatusKernel) GitStatus(ctx context.Context, root string) (core.GitStatus, error) {
	return k.Client.GitStatus(ctx, root)
}

func (k *realGitStatusKernel) GitStatusWithIgnored(ctx context.Context, root string) (core.GitStatus, error) {
	return k.Client.GitStatusWithIgnored(ctx, root)
}

func TestVcsTreeStatusRespectsNestedGitAndAmbiguousOwnership(t *testing.T) {
	requireTestGit(t)
	h := newRealGitProviderHarness(t, vcsTreeFixtureManifest)
	root := t.TempDir()

	gitRun(t, root, "init")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "README.md")
	gitRun(t, root, "commit", "-m", "initial")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("modified in git\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, dir := range []string{
		filepath.Join(root, "services", "legacy", ".fakevcs-tree"),
		filepath.Join(root, "mixed", ".git"),
		filepath.Join(root, "mixed", ".fakevcs-tree"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []struct {
		rel  string
		body string
	}{
		{"services/legacy/clean.txt", "clean in fakevcs\n"},
		{"services/legacy/app.txt", "modified in fakevcs\n"},
		{"mixed/a.txt", "ambiguous file\n"},
	} {
		if err := os.WriteFile(filepath.Join(root, f.rel), []byte(f.body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFakeVcsTreeJSON(t, filepath.Join(root, "services", "legacy"), "changes.json", []map[string]any{
		{"path": "app.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})
	writeFakeVcsTreeJSON(t, filepath.Join(root, "mixed"), "changes.json", []map[string]any{
		{"path": "a.txt", "oldPath": nil, "status": "added", "flags": []string{}},
	})

	h.open(root)
	if err := h.driver.Resize(1280, 1200); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.await("git status and vcs detection settled", func() bool {
		return p.git.loaded && p.vcs.detected && p.vcs.tree.gitFilteredGen == p.vcs.generation && p.vcs.tree.gitFilteredRev == p.git.revision
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "services", "services/legacy", "mixed")

	plain := treelist.Text(h.app.colors.Dark)
	// Git owns README.md, so README.md gets Git Modified color.
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("README.md"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(README.md) = %+v, want %+v", got, want)
	}
	// Nested plugin root & unmapped ambiguous directory must NOT receive Git's untracked color.
	for _, unownedByGit := range []string{"services/legacy/clean.txt", "services/legacy", "services", "mixed/a.txt", "mixed"} {
		if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find(unownedByGit))); got != plain {
			t.Fatalf("treeTextColor(%q) before provider load = %+v, want plain %+v (Git leaked across ownership boundary)", unownedByGit, got, plain)
		}
	}

	// Open Fake VCS window: loads services/legacy status.
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	var view *vcsView
	awaitStateWithin(t, h, 60*time.Second, "services/legacy provider status", func() bool {
		view = p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots["services/legacy"]
		return st != nil && !st.loading && st.status != nil
	})
	h.settle()

	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("services/legacy/app.txt"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(services/legacy/app.txt) = %+v, want %+v", got, want)
	}
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("services/legacy"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(services/legacy) = %+v, want %+v", got, want)
	}
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("services"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(services) = %+v, want %+v", got, want)
	}
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("services/legacy/clean.txt"))); got != plain {
		t.Fatalf("treeTextColor(services/legacy/clean.txt) = %+v, want plain %+v", got, plain)
	}
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("mixed/a.txt"))); got != plain {
		t.Fatalf("treeTextColor(mixed/a.txt) while ambiguous = %+v, want plain %+v", got, plain)
	}

	// Map ambiguous directory "mixed" to fakevcs and confirm reconciliation preserves
	// services/legacy while allowing mixed to load and color mixed/a.txt.
	beforeGen := p.vcs.generation
	h.app.mapVcsRoot(p, "mixed", "fakevcs")
	h.await("mapped mixed root reconciled", func() bool {
		return p.vcs.generation > beforeGen && p.vcs.detected && !p.vcs.detecting &&
			p.vcs.tree.generation == p.vcs.generation && len(p.vcs.tree.roots) == 1
	})
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("services/legacy/app.txt"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(services/legacy/app.txt) after reconcile = %+v, want %+v", got, want)
	}
	var mixedRoot core.VcsRoot
	for _, r := range p.vcs.detection.Roots {
		if r.ID == "mixed" && r.Vcs == "fakevcs" {
			mixedRoot = r
			break
		}
	}
	if mixedRoot.Path == "" {
		t.Fatalf("mapped mixed root missing from detection: %+v", p.vcs.detection.Roots)
	}
	target := p.vcsTargetForRoot(vcsFixtureID, h.app.vcsFixtureWindowByID(vcsFixtureID), mixedRoot)
	h.app.refreshVcsStatus(p, target)
	awaitStateWithin(t, h, 60*time.Second, "mixed provider status", func() bool {
		st := view.roots["mixed"]
		return st != nil && !st.loading && st.status != nil
	})
	h.settle()
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("mixed/a.txt"))), h.app.colors.treeStatusColor("A"); got != want {
		t.Fatalf("treeTextColor(mixed/a.txt) after mapping = %+v, want %+v", got, want)
	}
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("mixed"))), h.app.colors.treeStatusColor("A"); got != want {
		t.Fatalf("treeTextColor(mixed) after mapping = %+v, want %+v", got, want)
	}
}

func TestVcsTreeStatusEnclosingPluginCannotColorNestedOrAmbiguous(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsTreeFixtureManifest)
	root := t.TempDir()
	for _, dir := range []string{
		filepath.Join(root, ".fakevcs-tree"),
		filepath.Join(root, "subgit", ".git"),
		filepath.Join(root, "mixed", ".git"),
		filepath.Join(root, "mixed", ".fakevcs-tree"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"own.txt", "subgit/inside.txt", "mixed/a.txt"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("data\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Misbehaving provider reports paths inside nested Git and ambiguous directory.
	writeFakeVcsTreeJSON(t, root, "changes.json", []map[string]any{
		{"path": "own.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "subgit/inside.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "mixed/a.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
	})

	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "subgit", "mixed")

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	awaitStateWithin(t, h, 60*time.Second, "enclosing provider status", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[""]
		return st != nil && !st.loading && st.status != nil
	})
	h.settle()

	plain := treelist.Text(h.app.colors.Dark)
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("own.txt"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(own.txt) = %+v, want %+v", got, want)
	}
	for _, rejected := range []string{"subgit/inside.txt", "subgit", "mixed/a.txt", "mixed"} {
		if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find(rejected))); got != plain {
			t.Fatalf("treeTextColor(%q) = %+v, want plain %+v (enclosing provider leaked into nested/ambiguous)", rejected, got, plain)
		}
	}
}

func (a *App) vcsFixtureWindowByID(id string) *vcsWindow {
	for _, w := range a.vcsWindowsShown() {
		if w != nil && vcsItemID(w) == id {
			return w
		}
	}
	return nil
}

func TestVcsTreeStatusEnclosingAndSymlinkWorkspaceRoot(t *testing.T) {
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	realParent := filepath.Join(sandbox, "real-parent")
	realSub := filepath.Join(realParent, "sub")
	realNested := filepath.Join(realSub, "nested")
	for _, dir := range []string{
		filepath.Join(realParent, ".fakevcs-tree"),
		filepath.Join(realParent, "other"),
		filepath.Join(realSub, "pkg"),
		filepath.Join(realNested, ".fakevcs-tree"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{
		filepath.Join(realParent, "other", "sibling.txt"),
		filepath.Join(realSub, "pkg", "top.txt"),
		filepath.Join(realNested, "inside.txt"),
	} {
		if err := os.WriteFile(f, []byte("text\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFakeVcsTreeJSON(t, realParent, "changes.json", []map[string]any{
		{"path": "other/sibling.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
		{"path": "sub/pkg/top.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
		{"path": "sub/nested/inside.txt", "oldPath": nil, "status": "conflicted", "flags": []string{}},
	})
	writeFakeVcsTreeJSON(t, realNested, "changes.json", []map[string]any{
		{"path": "inside.txt", "oldPath": nil, "status": "added", "flags": []string{}},
	})

	linkWS := filepath.Join(sandbox, "links", "ws")
	createWorkbenchSymlinkOrSkip(t, realSub, linkWS)

	h := providerTestsHarnessWith(t, vcsTreeFixtureManifest)
	h.open(linkWS)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "pkg", "nested")

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	awaitStateWithinDiag(t, h, 60*time.Second, "enclosing root status", func() bool {
		if p.vcs.failure != "" {
			t.Fatalf("root detection failed: %s", p.vcs.failure)
		}
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[".."]
		if st != nil && !st.loading && st.failure != "" {
			t.Fatalf("enclosing root status failed: %s", st.failure)
		}
		return st != nil && !st.loading && st.status != nil
	}, func() string {
		ids, ambiguous := vcsDetectionIDs(p.vcs.detection.Roots, p.vcs.detection.Ambiguous)
		return fmt.Sprintf("detected=%t roots=%q ambiguous=%q", p.vcs.detected, ids, ambiguous)
	})
	h.settle()

	plain := treelist.Text(h.app.colors.Dark)
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("pkg/top.txt"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(pkg/top.txt) = %+v, want %+v", got, want)
	}
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("pkg"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(pkg) = %+v, want %+v", got, want)
	}
	// Enclosing root's claim over sub/nested/inside.txt must be filtered out because "nested" owns it.
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("nested/inside.txt"))); got != plain {
		t.Fatalf("treeTextColor(nested/inside.txt) from enclosing root = %+v, want plain %+v", got, plain)
	}
	if _, leakingSibling := p.vcs.tree.merged["other/sibling.txt"]; leakingSibling {
		t.Fatalf("enclosing sibling leaked into workspace merged map: %+v", p.vcs.tree.merged)
	}
}

func TestVcsTreeStatusClearsOnSafeModeAndInvalidation(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	root := t.TempDir()
	for _, dir := range []string{filepath.Join(root, ".fakevcs"), filepath.Join(root, "src")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("modified\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})

	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "src")

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	awaitStateWithin(t, h, 60*time.Second, "provider status loaded", func() bool {
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		st := view.roots[view.root]
		return st != nil && !st.loading && st.status != nil
	})
	h.settle()

	plain := treelist.Text(h.app.colors.Dark)
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(src/main.txt) before revocation = %+v, want %+v", got, want)
	}

	// Revoking trust clears tree colors immediately, and re-trusting does not resurrect stale colors.
	h.app.applyProjectTrust(p, false)
	h.settle()
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))); got != plain {
		t.Fatalf("treeTextColor(src/main.txt) in safe mode = %+v, want plain %+v", got, plain)
	}
	h.app.applyProjectTrust(p, true)
	h.settle()
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))); got != plain {
		t.Fatalf("treeTextColor(src/main.txt) immediately after re-trust = %+v, want plain %+v", got, plain)
	}

	// Reloading status under the new trust revision restores coloring; invalidating clears it again.
	view := p.vcs.views[vcsFixtureID]
	target := p.vcsTargetForRoot(vcsFixtureID, h.app.vcsFixtureWindowByID(vcsFixtureID), p.vcs.detection.Roots[0])
	prevVer := view.roots[target.root.ID].statusVersion
	h.app.refreshVcsStatus(p, target)
	awaitStateWithin(t, h, 60*time.Second, "reloaded provider status after re-trust", func() bool {
		st := view.roots[target.root.ID]
		return st != nil && !st.loading && st.statusVersion > prevVer
	})
	h.settle()
	if got, want := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))), h.app.colors.treeStatusColor("M"); got != want {
		t.Fatalf("treeTextColor(src/main.txt) after fresh status = %+v, want %+v", got, want)
	}

	h.app.invalidateVcs(p)
	h.settle()
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))); got != plain {
		t.Fatalf("treeTextColor(src/main.txt) after invalidateVcs = %+v, want plain %+v", got, plain)
	}
}

func TestVcsTreeStatusDropsStaleOwnerFilterWhenInvalidated(t *testing.T) {
	gateKernel := &gatedOwnerKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		started:    make(chan struct{}),
		gate:       make(chan struct{}),
	}
	released := false
	t.Cleanup(func() {
		if !released {
			close(gateKernel.gate)
		}
	})

	h := newHarnessWithLanguages(t, gateKernel, []string{"en-US"})
	root := t.TempDir()
	h.open(root)
	h.settle()
	p := h.app.project

	p.vcs.detected = true
	p.vcs.generation = 1
	p.vcs.detection.Roots = []core.VcsRoot{
		{ID: "", Vcs: "git", Path: root},
		{ID: "sub", Vcs: "fakevcs", Path: filepath.Join(root, "sub")},
	}
	p.git = gitState{
		loaded:   true,
		revision: 1,
		status: core.GitStatus{
			RepositoryRoot: ".",
			Changes:        []core.GitChange{{Path: "README.md", Status: " M"}},
		},
		tree: treeStatus{"README.md": "M"},
	}

	h.app.refreshGitTreeOwnership(p)
	awaitTaskGroupSignal(t, gateKernel.started, "git tree ownership filter started")

	// Invalidate VCS state while the ownership request is in flight.
	h.app.invalidateVcs(p)
	close(gateKernel.gate)
	released = true
	h.settle()

	if p.vcs.tree.gitFilteredGen != 0 || p.vcs.tree.gitFiltered != nil {
		t.Fatalf("stale ownership filter populated invalidated state: gen=%d map=%+v", p.vcs.tree.gitFilteredGen, p.vcs.tree.gitFiltered)
	}
}

type controllableVcsTreeOwnerKernel struct {
	*testKernel
	fail atomic.Bool

	mu      sync.Mutex
	armed   bool
	started chan struct{}
	gate    chan struct{}
}

func (k *controllableVcsTreeOwnerKernel) armOnce() (started, gate chan struct{}) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.armed = true
	k.started = make(chan struct{})
	k.gate = make(chan struct{})
	return k.started, k.gate
}

func (k *controllableVcsTreeOwnerKernel) VcsOwnerOf(ctx context.Context, roots, ambiguous, paths []string) ([]core.VcsFileOwner, error) {
	k.mu.Lock()
	armed := k.armed
	started := k.started
	gate := k.gate
	if armed {
		k.armed = false
	}
	k.mu.Unlock()

	if armed {
		close(started)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-gate:
		}
	}
	if k.fail.Load() {
		return nil, errors.New("injected vcs.ownerOf failure")
	}
	return k.Client.VcsOwnerOf(ctx, roots, ambiguous, paths)
}

func TestVcsTreeStatusReconcilesWhenStatusCompletesAfterDetectVcsRoots(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	ctrlKernel := &controllableVcsTreeOwnerKernel{testKernel: h.app.kernel.(*testKernel)}
	h.app.kernel = ctrlKernel

	root := t.TempDir()
	for _, dir := range []string{filepath.Join(root, ".fakevcs"), filepath.Join(root, "src")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("modified\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})

	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok && p.vcs.detected && !p.vcs.detecting
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "src")

	initialGen := p.vcs.generation
	started, gate := ctrlKernel.armOnce()
	released := false
	t.Cleanup(func() {
		if !released {
			close(gate)
		}
	})

	// Open VCS window so refreshVcsStatus begins under initialGen and blocks in VcsOwnerOf.
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	waitTimer := time.NewTimer(60 * time.Second)
	defer waitTimer.Stop()
	select {
	case <-started:
	case <-waitTimer.C:
		t.Fatal("timed out waiting for refreshVcsStatus owner lookup started")
	}

	// While refreshVcsStatus has not yet stored st.status, trigger root re-detection.
	h.app.detectVcsRoots(p)
	h.await("root re-detection completes before status returns", func() bool {
		return p.vcs.generation > initialGen && p.vcs.detected && !p.vcs.detecting
	})

	// Allow the in-flight refreshVcsStatus to deliver its snapshot under the stale vcsGen.
	close(gate)
	released = true
	awaitStateWithin(t, h, 60*time.Second, "project tree colored after re-detection race", func() bool {
		got, hasVcs := h.app.treeTextColor(p, p.tree.find("src/main.txt"))
		return hasVcs && got == h.app.colors.treeStatusColor("M")
	})
}

func TestVcsTreeStatusClearsStaleRootOnOwnerError(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	ctrlKernel := &controllableVcsTreeOwnerKernel{testKernel: h.app.kernel.(*testKernel)}
	h.app.kernel = ctrlKernel

	root := t.TempDir()
	for _, dir := range []string{filepath.Join(root, ".fakevcs"), filepath.Join(root, "src")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("modified\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})

	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "src")

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	awaitStateWithin(t, h, 60*time.Second, "initial status colored", func() bool {
		got, hasVcs := h.app.treeTextColor(p, p.tree.find("src/main.txt"))
		return hasVcs && got == h.app.colors.treeStatusColor("M")
	})

	// When a subsequent refresh hits a non-canceled vcs.ownerOf error, stale root entries clear.
	ctrlKernel.fail.Store(true)
	view := p.vcs.views[vcsFixtureID]
	target := p.vcsTargetForRoot(vcsFixtureID, h.app.vcsFixtureWindowByID(vcsFixtureID), p.vcs.detection.Roots[0])
	prevVer := view.roots[target.root.ID].statusVersion
	h.app.refreshVcsStatus(p, target)
	awaitStateWithin(t, h, 60*time.Second, "refresh completes with owner error", func() bool {
		st := view.roots[target.root.ID]
		return st != nil && !st.loading && st.statusVersion > prevVer
	})
	h.settle()

	plain := treelist.Text(h.app.colors.Dark)
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))); got != plain {
		t.Fatalf("treeTextColor(src/main.txt) after owner error = %+v, want plain %+v", got, plain)
	}
}

func TestVcsTreeStatusClearsWhenPluginDisabled(t *testing.T) {
	h := providerTestsHarnessWith(t, vcsFixtureManifest)
	root := t.TempDir()
	for _, dir := range []string{filepath.Join(root, ".fakevcs"), filepath.Join(root, "src")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("modified\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeVcsJSON(t, root, "changes.json", []map[string]any{
		{"path": "src/main.txt", "oldPath": nil, "status": "modified", "flags": []string{}},
	})

	h.open(root)
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project

	awaitStateWithin(t, h, 20*time.Second, "plugin VCS window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	expandProjectTreeFolders(t, h, p, "src")

	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	awaitStateWithin(t, h, 60*time.Second, "provider status colored", func() bool {
		got, hasVcs := h.app.treeTextColor(p, p.tree.find("src/main.txt"))
		return hasVcs && got == h.app.colors.treeStatusColor("M")
	})

	if err := pluginstate.New(h.app.store).SetEnabled("dev.lithe.test.provider-tests", false); err != nil {
		t.Fatal(err)
	}
	h.app.reloadPluginLanguages()
	h.settle()

	plain := treelist.Text(h.app.colors.Dark)
	if got := treeColorOnly(h.app.treeTextColor(p, p.tree.find("src/main.txt"))); got != plain {
		t.Fatalf("treeTextColor(src/main.txt) after disabling plugin = %+v, want plain %+v", got, plain)
	}
	if p.vcs.tree.merged != nil {
		t.Fatalf("p.vcs.tree.merged not cleared when plugin disabled: %+v", p.vcs.tree.merged)
	}
}

func TestVcsTreeStatusRejectsInvalidOwnerPathsAndCompactsChainHighestRank(t *testing.T) {
	invalid := []string{
		"", ".", "..", "/abs", "a\\b", "a//b", "a/../b", "a/./b",
		"c:/foo", "dir:/file", "bad\x00path", "bad\npath", strings.Repeat("a", vcsMaxOwnerPathBytes+1),
	}
	for _, p := range invalid {
		if isValidVcsOwnerPath(p) {
			t.Fatalf("isValidVcsOwnerPath(%q) = true, want false", p)
		}
	}
	valid := []string{"src/main.txt", "dir/a:b.txt", "..repo/a.txt", strings.Repeat("a", vcsMaxOwnerPathBytes)}
	for _, p := range valid {
		if !isValidVcsOwnerPath(p) {
			t.Fatalf("isValidVcsOwnerPath(%q) = false, want true", p)
		}
	}

	// In a compacted folder chain a -> a/b -> a/b/c, a higher-rank status on an outer folder
	// must win even when the compacted leaf itself carries a lower-rank status.
	root := &treeNode{dir: true}
	a := &treeNode{path: "a", name: "a", dir: true, head: root}
	ab := &treeNode{path: "a/b", name: "b", dir: true, head: root}
	abc := &treeNode{path: "a/b/c", name: "c", dir: true, head: a}
	a.head = a
	ab.head = a
	root.children = []*treeNode{a}
	a.children = []*treeNode{ab}
	ab.children = []*treeNode{abc}

	proj := &project{
		standalone: true,
		tree: fileTree{
			root: root,
			byPath: map[string]*treeNode{
				"":      root,
				"a":     a,
				"a/b":   ab,
				"a/b/c": abc,
			},
		},
		vcs: vcsState{
			detected:   true,
			generation: 1,
			tree: vcsTreeStatusState{
				generation: 1,
				merged: treeStatus{
					"a":     "!",
					"a/b/c": "A",
				},
				mergedDirect: map[string]bool{
					"a": true,
				},
			},
		},
	}
	if letter, ok := proj.treeNodeVcsStatus(abc); !ok || letter != "!" {
		t.Fatalf("treeNodeVcsStatus(compacted chain with outer conflict) = (%q, %v), want (!, true)", letter, ok)
	}
}

func TestGitIgnoredPathsColorTreeRows(t *testing.T) {
	requireTestGit(t)
	h := newRealGitProviderHarness(t, vcsTreeFixtureManifest)
	root := t.TempDir()

	gitRun(t, root, "init")
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.log\nbuild/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", ".gitignore", "README.md")
	gitRun(t, root, "commit", "-m", "initial")
	if err := os.WriteFile(filepath.Join(root, "single.log"), []byte("ignored file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "build"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "build", "out.txt"), []byte("ignored dir\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h.open(root)
	if err := h.driver.Resize(1280, 1200); err != nil {
		t.Fatal(err)
	}
	h.settle()
	p := h.app.project
	h.await("git status with ignored paths settled", func() bool {
		return p.git.loaded && p.git.tree["single.log"] == "I"
	})
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.await("project tree loaded", func() bool { return p.tree.root != nil && p.tree.root.listed })
	h.settle()

	for _, rel := range []string{"single.log", "build"} {
		n := p.tree.find(rel)
		if n == nil {
			t.Fatalf("tree node %q missing", rel)
		}
		if got, want := treeColorOnly(h.app.treeTextColor(p, n)), h.app.colors.GitIgnored; got != want {
			t.Fatalf("treeTextColor(%q) = %+v, want GitIgnored %+v", rel, got, want)
		}
	}
}
