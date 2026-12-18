package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// Two open tabs of projects with the same folder name get the folder above them in the title,
// so the taskbar and Alt+Tab can tell the checkouts apart; a name nobody shares stays as it is.
func TestProjectDisplayNameTellsSameNamedProjectsApart(t *testing.T) {
	first := &App{project: &project{name: "app", root: filepath.Join("/work", "one", "app")}}
	second := &App{project: &project{name: "app", root: filepath.Join("/work", "two", "app")}}
	sessions := &windowSessions{list: []*App{first, second}}
	first.sessions, second.sessions = sessions, sessions

	if got, want := first.projectDisplayName(first.project), filepath.Join("one", "app"); got != want {
		t.Fatalf("first title = %q, want %q", got, want)
	}
	if got, want := second.projectDisplayName(second.project), filepath.Join("two", "app"); got != want {
		t.Fatalf("second title = %q, want %q", got, want)
	}

	alone := &App{project: &project{name: "app", root: filepath.Join("/work", "one", "app")}}
	alone.sessions = &windowSessions{list: []*App{alone}}
	if got := alone.projectDisplayName(alone.project); got != "app" {
		t.Fatalf("an unshared name = %q, want app", got)
	}
}

// A Linux file name need not be valid UTF-8, and Window.SetTitle refuses such a title and
// keeps the old one, so the title Lithe hands over replaces each invalid sequence and NUL
// with U+FFFD and leaves a valid title untouched.
func TestSystemTitleIsValidUTF8WithoutNUL(t *testing.T) {
	for _, test := range []struct{ title, want string }{
		{"app – main.go", "app – main.go"},
		{"app – caf\xe9.txt", "app – caf\uFFFD.txt"},
		{"app – a\x00b", "app – a\uFFFDb"},
	} {
		got := systemTitle(test.title)
		if got != test.want {
			t.Errorf("systemTitle(%q) = %q, want %q", test.title, got, test.want)
		}
		if !utf8.ValidString(got) || strings.IndexByte(got, 0) >= 0 {
			t.Errorf("systemTitle(%q) = %q, which Window.SetTitle refuses", test.title, got)
		}
	}
}

func titleTestApp(sessions *windowSessions, name string, language string) *App {
	a := &App{
		project:  &project{name: name, root: filepath.Join("/work", name)},
		sessions: sessions,
		settings: settings{Language: language},
	}
	sessions.list = append(sessions.list, a)
	return a
}

// On Windows every window leads with its stable workspace number and names up to three of the
// window's open projects in recent-use order, newest first. The full title is handed to the
// system without shortening here.
func TestWindowsWindowTitleShowsWorkspaceNumberAndMostRecentProjects(t *testing.T) {
	sessions := &windowSessions{workspaceNumber: 4}
	alpha := titleTestApp(sessions, "alpha", "en")
	beta := titleTestApp(sessions, "beta", "en")
	gamma := titleTestApp(sessions, "gamma", "en")
	delta := titleTestApp(sessions, "delta", "en")
	sessions.active = delta
	for _, tab := range []*App{alpha, beta, gamma, delta} {
		sessions.noteProjectUsed(tab)
	}

	if got, want := delta.windowTitleFor("windows"), "Workspace 4 – delta – gamma – beta"; got != want {
		t.Fatalf("English Windows title = %q, want %q", got, want)
	}
	for _, a := range []*App{alpha, beta, gamma, delta} {
		a.settings.Language = "zh-Hans"
	}
	if got, want := delta.windowTitleFor("windows"), "工作区 4 – delta – gamma – beta"; got != want {
		t.Fatalf("Chinese Windows title = %q, want %q", got, want)
	}

	sessions.forgetProject(delta)
	if got, want := gamma.windowTitleFor("windows"), "工作区 4 – gamma – beta – alpha"; got != want {
		t.Fatalf("Windows title after closing the active project = %q, want %q", got, want)
	}
}

// A window with no open project still has a distinguishable workspace number on Windows, and
// the other platforms keep their existing project-based titles.
func TestWindowTitleKeepsNonWindowsTitlesAndNamesEmptyWindows(t *testing.T) {
	welcome := &App{sessions: &windowSessions{workspaceNumber: 2}, settings: settings{Language: "en"}}
	welcome.text = i18n.For(i18n.English)
	if got, want := welcome.windowTitleFor("windows"), "Workspace 2"; got != want {
		t.Fatalf("empty Windows title = %q, want %q", got, want)
	}
	if got, want := welcome.windowTitleFor("linux"), "Lithe"; got != want {
		t.Fatalf("empty Linux title = %q, want %q", got, want)
	}
	if got, want := welcome.windowTitleFor("darwin"), "Lithe"; got != want {
		t.Fatalf("empty macOS title = %q, want %q", got, want)
	}

	sessions := &windowSessions{workspaceNumber: 2}
	projectApp := titleTestApp(sessions, "app", "en")
	projectApp.text = i18n.For(i18n.English)
	sessions.active = projectApp
	sessions.noteProjectUsed(projectApp)
	if got, want := projectApp.windowTitleFor("linux"), "app"; got != want {
		t.Fatalf("project Linux title = %q, want %q", got, want)
	}
	if got, want := projectApp.windowTitleFor("darwin"), "app"; got != want {
		t.Fatalf("project macOS title = %q, want %q", got, want)
	}

	solo := &App{
		project:  &project{name: "solo", root: filepath.Join("/work", "solo")},
		settings: settings{Language: "en"},
	}
	if got, want := solo.windowTitleFor("windows"), "Workspace 1 – solo"; got != want {
		t.Fatalf("sessionless Windows title = %q, want %q", got, want)
	}
}

// Switching project tabs moves the shown project to the front of the Windows title.
func TestWindowsWindowTitleFollowsTabActivation(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	h.app.sessions.workspaceNumber = 2
	betaTab := h.app.sessions.active
	if got, want := betaTab.windowTitleFor("windows"), "工作区 2 – beta – alpha"; got != want {
		t.Fatalf("title before switching = %q, want %q", got, want)
	}
	h.app.sessions.activate(h.app)
	if got, want := h.app.windowTitleFor("windows"), "工作区 2 – alpha – beta"; got != want {
		t.Fatalf("title after switching = %q, want %q", got, want)
	}
}

// The platform passed to windowTitleFor decides whether the focused file is appended, so the
// macOS rule is verified on every host instead of only where the tests run on macOS.
func TestWindowTitleForUsesRequestedPlatform(t *testing.T) {
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha")
	if err := os.Mkdir(alpha, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(alpha, "main.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(alpha)
	h.app.openFile(h.app.project, path)
	h.await("project file opened", func() bool {
		return h.app.project.selectedDocument(h.app.project.docs.group) != nil
	})
	h.app.project.terms.bench.FocusedGroup = h.app.project.docs.group
	h.app.sessions.workspaceNumber = 7

	if got, want := h.app.windowTitleFor("linux"), "alpha – main.go"; got != want {
		t.Fatalf("Linux title = %q, want %q", got, want)
	}
	if got, want := h.app.windowTitleFor("darwin"), "alpha"; got != want {
		t.Fatalf("macOS title = %q, want %q", got, want)
	}
	if got, want := h.app.windowTitleFor("windows"), "工作区 7 – alpha – main.go"; got != want {
		t.Fatalf("Windows title = %q, want %q", got, want)
	}
}

// A single-file window on Windows still has a workspace number and names its document.
func TestWindowsWindowTitleNamesStandaloneDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(path, []byte("# Notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.openStandaloneFile(path)
	h.await("standalone document opened", func() bool {
		return h.app.project != nil && h.app.project.standalone && h.app.selectedEditorDocument() != nil
	})
	h.app.sessions.workspaceNumber = 3
	if got, want := h.app.windowTitleFor("windows"), "工作区 3 – notes.md"; got != want {
		t.Fatalf("standalone Windows title = %q, want %q", got, want)
	}
	if got, want := h.app.windowTitleFor("linux"), "notes.md – Lithe"; got != want {
		t.Fatalf("standalone Linux title = %q, want %q", got, want)
	}
}
