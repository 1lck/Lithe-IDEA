package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/projectgen"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// pageHit finds a control of the New Project page by its accessible name, the
// front-most first. The backdrop and the text labels beside controls are not controls.
func (h *harness) pageHit(name string) gfx.Hit {
	h.t.Helper()
	hit, ok := h.findPageHit(name)
	if !ok {
		h.t.Fatalf("no control named %q", name)
	}
	return hit
}

// findPageHit is the topmost control named name that the pages declared and the pointer can
// reach. The window's own caption buttons, which Viva draws on Linux and Windows over everything
// on a layer of their own, are not page controls: the window's "Close" must not stand in for a
// dialog's. A control scrolled out of its area stays a keyboard tab stop and is declared offscreen
// with no area the pointer can reach; it is skipped.
func (h *harness) findPageHit(name string) (gfx.Hit, bool) {
	hits := h.driver.Snapshot().Hits
	caption, captioned := uint16(0), false
	for _, hit := range hits {
		if hit.Label == h.app.text.Window.Minimize && !hit.IsLabel {
			caption, captioned = hit.Layer, true
			break
		}
	}
	for i := len(hits) - 1; i >= 0; i-- {
		hit := hits[i]
		if captioned && hit.Layer == caption {
			continue
		}
		if hit.Label == name && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() && !hit.Offscreen {
			return hit, true
		}
	}
	return gfx.Hit{}, false
}

func (h *harness) clickNamed(name string) {
	h.t.Helper()
	h.click(center(h.pageHit(name).Bounds))
}

// openNewProjectSheet opens the sheet from the welcome page and waits until the
// catalog the plugins declared has been listed.
func (h *harness) openNewProjectSheet() {
	h.t.Helper()
	h.clickNamed(h.app.text.Welcome.NewProject)
	h.await("the generator catalog", func() bool { return h.app.newProject.catalogLoaded })
}

// generatorFixtures is a function, not a package variable: this test binary also runs as the
// AskPass helper, whose environment Core cuts to what ssh needs, and package initialisation runs
// before TestMain can see that mode.
func generatorFixtures() string {
	return contractfixture.Path("fixtures/project-generators")
}

const (
	generatorToolPlugin    = "dev.lithe.test.generator-tools"
	generatorToolWanted    = "fixture-wanted"
	generatorToolUnrelated = "fixture-unrelated"
)

type generatorToolKernel struct{ *testKernel }

func (k generatorToolKernel) ToolchainCandidatesOf(_ context.Context, request core.ToolchainCandidatesRequest) (core.ToolchainCandidates, error) {
	if request.Tool == generatorToolUnrelated {
		return core.ToolchainCandidates{}, errors.New("unrelated tool discovery failed")
	}
	return core.ToolchainCandidates{Installations: []core.ToolchainInstallation{{Home: "fixture-home", Version: "1.0"}}}, nil
}

func TestNewProjectOnlyDiscoversToolsRequestedByTheForm(t *testing.T) {
	client := core.NewClient()
	preferences, pluginRoot := store.At(t.TempDir()), t.TempDir()
	service, err := pluginservice.Open(client, preferences, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })
	fixture, err := os.ReadFile("../toolchain/testdata/compiler.plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]json.RawMessage
	if err := json.Unmarshal(fixture, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["id"], err = json.Marshal(generatorToolPlugin)
	if err != nil {
		t.Fatal(err)
	}
	var tools []json.RawMessage
	if err := json.Unmarshal(manifest["toolDefinitions"], &tools); err != nil {
		t.Fatal(err)
	}
	var template map[string]json.RawMessage
	if err := json.Unmarshal(tools[0], &template); err != nil {
		t.Fatal(err)
	}
	delete(template, "discovery")
	delete(template, "homeLayouts")
	tools = nil
	for _, id := range []string{generatorToolWanted, generatorToolUnrelated} {
		template["id"], err = json.Marshal(id)
		if err != nil {
			t.Fatal(err)
		}
		definition, err := json.Marshal(template)
		if err != nil {
			t.Fatal(err)
		}
		tools = append(tools, definition)
	}
	manifest["toolDefinitions"], err = json.Marshal(tools)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(pluginRoot, generatorToolPlugin, "1.0.0")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled(generatorToolPlugin, true); err != nil {
		t.Fatal(err)
	}
	a := &App{kernel: generatorToolKernel{&testKernel{Client: client}}, store: preferences, plugins: service}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, name := range []string{generatorToolWanted, generatorToolPlugin + ":" + generatorToolWanted} {
		lists, err := a.loadProjectTools(ctx, []string{name})
		if err != nil {
			t.Fatal(err)
		}
		if installations := lists[name].Installations; len(installations) != 1 || installations[0].Home != "fixture-home" {
			t.Errorf("tool %s installations = %+v", name, installations)
		}
	}
}

func TestNewProjectToolDiscoveryMatchesSecondarySharedPluginAlias(t *testing.T) {
	client := core.NewClient()
	preferences, pluginRoot := store.At(t.TempDir()), t.TempDir()
	service, err := pluginservice.Open(client, preferences, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })
	fixture, err := os.ReadFile("../toolchain/testdata/compiler.plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var baseManifest map[string]json.RawMessage
	if err := json.Unmarshal(fixture, &baseManifest); err != nil {
		t.Fatal(err)
	}
	var tools []json.RawMessage
	if err := json.Unmarshal(baseManifest["toolDefinitions"], &tools); err != nil {
		t.Fatal(err)
	}
	var template map[string]json.RawMessage
	if err := json.Unmarshal(tools[0], &template); err != nil {
		t.Fatal(err)
	}
	delete(template, "discovery")
	delete(template, "homeLayouts")
	template["id"], err = json.Marshal(generatorToolWanted)
	if err != nil {
		t.Fatal(err)
	}
	definition, err := json.Marshal(template)
	if err != nil {
		t.Fatal(err)
	}
	sharedTools, err := json.Marshal([]json.RawMessage{definition})
	if err != nil {
		t.Fatal(err)
	}
	baseManifest["toolDefinitions"] = sharedTools

	for _, id := range []string{"dev.example.alpha", "dev.example.beta"} {
		baseManifest["id"], err = json.Marshal(id)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(baseManifest)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(pluginRoot, id, "1.0.0")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := pluginstate.New(preferences).SetEnabled(id, true); err != nil {
			t.Fatal(err)
		}
	}

	a := &App{kernel: generatorToolKernel{&testKernel{Client: client}}, store: preferences, plugins: service}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, name := range []string{generatorToolWanted, "dev.example.alpha:" + generatorToolWanted, "dev.example.beta:" + generatorToolWanted} {
		lists, err := a.loadProjectTools(ctx, []string{name})
		if err != nil {
			t.Fatal(err)
		}
		if installations := lists[name].Installations; len(installations) != 1 || installations[0].Home != "fixture-home" {
			t.Errorf("tool %s installations = %+v", name, installations)
		}
	}
}

func fixtureGeneratorPlugin(t *testing.T) pluginservice.GeneratorPlugin {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(generatorFixtures(), "project-generator.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	path, err := filepath.Abs(generatorFixtures())
	if err != nil {
		t.Fatal(err)
	}
	return pluginservice.GeneratorPlugin{PluginID: "dev.lithe.fixture.project-generator", Version: "1.0.0", Path: path, Enabled: true, Manifest: data}
}

func fixtureJavaTools() map[string]toolList {
	return map[string]toolList{"java": {
		Installations: []toolInstall{
			{ProjectToolInstallation: core.ProjectToolInstallation{Home: "/opt/jdk-21", Executable: "/opt/jdk-21/bin/java", Version: "21.0.4"}, Provider: "host:system"},
			{ProjectToolInstallation: core.ProjectToolInstallation{Home: "/opt/jdk-11", Executable: "/opt/jdk-11/bin/java", Version: "11.0.2"}, Provider: "host:system"},
		},
	}}
}

// newGeneratorHarness is a window whose plugins and tool discovery are the
// fixtures'. The sheet is not opened yet.
func newGeneratorHarness(t *testing.T, kernel Kernel, plugins ...pluginservice.GeneratorPlugin) *harness {
	t.Helper()
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.offerGenerators(plugins...)
	return h
}

// offerGenerators makes the plugins the app's project generators, with the fixture
// tools as the tool lists their requirements resolve against.
func (h *harness) offerGenerators(plugins ...pluginservice.GeneratorPlugin) {
	h.app.generatorPlugins = func(context.Context) ([]pluginservice.GeneratorPlugin, error) { return plugins, nil }
	h.app.projectToolLists = func(_ context.Context, tools []string) (map[string]toolList, error) {
		lists := map[string]toolList{}
		for _, tool := range tools {
			lists[tool] = fixtureJavaTools()[tool]
		}
		return lists, nil
	}
}

// The localized link must stay inside the sidebar even for the long English
// sentence, and remain reachable and activatable by keyboard.
func TestNewProjectMarketplaceLinkFitsSidebar(t *testing.T) {
	for _, language := range []string{"en-US", "zh-Hans"} {
		t.Run(language, func(t *testing.T) {
			h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{language})
			log := &treeRecordingLog{}
			h.app.logSink = log
			t.Cleanup(func() { h.app.logSink = nil })
			h.clickNamed(h.app.text.Welcome.NewProject)
			label := i18n.Shared(h.app.language(), "native.getMoreLanguagesAndFrameworksFromPlugins")
			hit := h.pageHit(label)
			if hit.Bounds.Width <= 0 || hit.Bounds.Width > 240 {
				t.Fatalf("marketplace link bounds = %+v, want within the 240px sidebar", hit.Bounds)
			}
			if hit.Role != gfx.RoleButton || !hit.Focusable || hit.SkipTab {
				t.Fatalf("marketplace link hit = %+v, want focusable RoleButton in Tab order", hit)
			}
			if !h.showsWrapped(label) {
				t.Fatalf("the complete %s marketplace label is not visible", language)
			}
			reached := false
			for range 12 {
				if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
					t.Fatal(err)
				}
				if h.driver.Snapshot().Focused == hit.ID {
					reached = true
					break
				}
			}
			if !reached {
				t.Fatalf("Tab did not reach marketplace link %q (focused=%q)", label, h.focusedName())
			}
			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			log.mu.Lock()
			defer log.mu.Unlock()
			opened := false
			for _, event := range log.events {
				if event.Event == "app.action.performed" && event.Fields["action"] == "settings.open" {
					opened = true
					break
				}
			}
			if !opened {
				t.Fatal("Enter on focused marketplace link did not invoke plugin settings")
			}
		})
	}
}

func TestWelcomeCreatesEmptyProjectWithGitThroughCore(t *testing.T) {
	parent := t.TempDir()
	h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
	h.clickNamed(h.app.text.Welcome.NewProject)
	if !h.app.newProject.open || !h.shows("Empty Project") {
		t.Fatal("the welcome action did not open New Project")
	}
	if !h.showsWrapped("Get more languages and frameworks from plugins…") {
		t.Fatal("the marketplace entry is missing its localized label")
	}
	h.app.newProject.parent = parent
	h.app.newProject.name = "hello project"
	h.app.invalidator.Invalidate()
	h.settle()
	h.clickNamed("Create Git repository")
	if !h.app.newProject.git {
		t.Fatal("the Git checkbox did not toggle")
	}
	h.clickNamed("Create")
	destination := filepath.Join(parent, "hello project")
	if h.app.newProject.open || h.app.project == nil || h.app.project.root != destination {
		t.Fatalf("new project open = %v, project = %+v", h.app.newProject.open, h.app.project)
	}
	info, err := os.Stat(filepath.Join(destination, ".git"))
	if err != nil || !info.IsDir() {
		t.Fatalf("Git directory = %v, error = %v", info, err)
	}
}

func TestNewProjectNameAcceptsTypingAndShowsPreview(t *testing.T) {
	parent := t.TempDir()
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.clickNamed(h.app.text.Welcome.NewProject)
	h.app.newProject.parent = parent
	h.app.invalidator.Invalidate()
	h.settle()
	h.clickNamed("Name")
	if _, err := h.driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("typed"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.newProject.name != "typed" || !h.shows(filepath.Join(parent, "typed")) {
		t.Fatalf("name = %q, preview shown = %v", h.app.newProject.name, h.shows(filepath.Join(parent, "typed")))
	}
}

func TestNewProjectExplainsInvalidNameAndExistingFolderBeforeCreating(t *testing.T) {
	parent := t.TempDir()
	if err := os.Mkdir(filepath.Join(parent, "taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.clickNamed(h.app.text.Welcome.NewProject)
	n := &h.app.newProject
	n.parent, n.name = parent, "taken"
	h.app.invalidator.Invalidate()
	h.await("the existing folder to be reported", func() bool { return h.shows("already exists") })
	if hit := h.pageHit("Create"); !hit.Disabled {
		t.Fatal("Create stays enabled for an existing folder")
	}
	n.name = "-option"
	h.app.invalidator.Invalidate()
	h.await("the invalid name to be reported", func() bool { return h.shows("Enter a valid project name") })
	if hit := h.pageHit("Create"); !hit.Disabled {
		t.Fatal("Create stays enabled for an invalid name")
	}
}

func TestNewProjectRejectsInvalidNamesAndExistingDirectories(t *testing.T) {
	parent := t.TempDir()
	kernel := &testKernel{Client: core.NewClient()}
	for _, name := range []string{"../outside", "-option", "project:other", " trailing "} {
		result := createEmptyProject(context.Background(), kernel, parent, name, false)
		if result.reason != "invalidName" || result.created {
			t.Fatalf("name %q: %+v", name, result)
		}
	}
	if err := os.Mkdir(filepath.Join(parent, "existing"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(parent, "existing", "marker")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	result := createEmptyProject(context.Background(), kernel, parent, "existing", false)
	if result.reason != "exists" || result.created {
		t.Fatalf("existing destination: %+v", result)
	}
	if content, err := os.ReadFile(marker); err != nil || string(content) != "keep" {
		t.Fatalf("existing content = %q, error = %v", content, err)
	}
}

func TestNewProjectGitRefusesToInitializeInsideExistingRepository(t *testing.T) {
	parent := newTestRepository(t)
	kernel := &testKernel{Client: core.NewClient()}
	result := createEmptyProject(context.Background(), kernel, parent, "nested", true)
	if !result.created || result.reason != "gitFailed" || result.err == nil {
		t.Fatalf("nested Git initialization = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(parent, "nested")); err != nil {
		t.Fatalf("created folder was lost: %v", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "nested", ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected nested repository: %v", err)
	}
}

func TestNewProjectCancellationBeforeCreationLeavesNoDirectory(t *testing.T) {
	parent := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := createEmptyProject(ctx, &testKernel{Client: core.NewClient()}, parent, "cancelled", false)
	if result.created || !errors.Is(result.err, context.Canceled) {
		t.Fatalf("cancelled creation = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(parent, "cancelled")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled creation left a directory: %v", err)
	}
}

func TestProjectParentExpandsOnlyHomeShorthand(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "home", "user")
	if got := projectParent("~/projects", home); got != filepath.Join(home, "projects") {
		t.Fatalf("expanded home: %q", got)
	}
	if got := projectParent("~other/projects", home); got != "~other/projects" {
		t.Fatalf("expanded another user: %q", got)
	}
}

type failingNewProjectGitKernel struct{ *testKernel }

func (k *failingNewProjectGitKernel) InitializeGit(context.Context, string) error {
	return errors.New("fixture Git initialization failed")
}

func TestNewProjectGitFailureKeepsDirectoryAndOffersToOpen(t *testing.T) {
	parent := t.TempDir()
	h := newHarnessWithLanguages(t, &failingNewProjectGitKernel{&testKernel{Client: core.NewClient()}}, []string{"en-US"})
	h.clickNamed(h.app.text.Welcome.NewProject)
	h.app.newProject.parent = parent
	h.app.newProject.name = "created"
	h.app.newProject.git = true
	h.app.submitNewProject()
	h.settle()
	path := filepath.Join(parent, "created")
	if h.app.newProject.created != path || h.app.newProject.err == "" || h.app.project != nil {
		t.Fatalf("failed Git initialization: %+v", h.app.newProject)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	h.clickNamed("Open Created Project")
	if h.app.project == nil || h.app.project.root != path {
		t.Fatal("could not open the created directory")
	}
}

// The sheet is a Frame popup and the start screen a page, so the sheet cannot
// name the button to give the keyboard back to: closing only has to close.
func TestNewProjectEscapeClosesTheSheetOnTheWelcomeScreen(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.clickNamed(h.app.text.Welcome.NewProject)
	if h.driver.Snapshot().Focused != h.pageHit("Search").ID {
		t.Fatal("search did not receive focus")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.newProject.open {
		t.Fatal("Escape did not close the dialog")
	}
}

func TestNewProjectSearchUsesCoreAndKeepsSelectedDetails(t *testing.T) {
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, fixtureGeneratorPlugin(t))
	h.openNewProjectSheet()
	for _, name := range []string{"App", "Initializr", "Archetype", "Empty Project"} {
		if !h.shows(name) {
			t.Fatalf("%s is not listed", name)
		}
	}
	h.app.newProject.search = "Initial"
	h.app.invalidator.Invalidate()
	h.await("the search to hide the other entries", func() bool { return !h.shows("Archetype") })
	if !h.shows("Initializr") || h.shows("Empty Project") {
		t.Fatalf("search kept the wrong rows: initializr=%v empty=%v", h.shows("Initializr"), h.shows("Empty Project"))
	}
	if !h.shows("A basic project with a free structure.") {
		t.Fatal("search hid the selected entry's form")
	}
	h.click(center(h.pageHit("Clear search").Bounds))
	h.await("the search to be cleared", func() bool { return h.shows("Empty Project") && h.shows("Archetype") })
	if h.app.newProject.search != "" {
		t.Fatalf("search = %q", h.app.newProject.search)
	}
}

type delayedNewProjectSearchKernel struct {
	*testKernel
	started, release chan struct{}
	once             sync.Once
}

func (k *delayedNewProjectSearchKernel) RankNames(ctx context.Context, query string, candidates []core.RankCandidate) ([]int, error) {
	if query == "unmatch-xyz" {
		k.once.Do(func() { close(k.started) })
		<-k.release // Deliberately returns an old result after the query changed.
		return nil, nil
	}
	return k.Client.RankNames(ctx, query, candidates)
}

func TestNewProjectSearchDropsStaleResults(t *testing.T) {
	k := &delayedNewProjectSearchKernel{testKernel: &testKernel{Client: core.NewClient()}, started: make(chan struct{}), release: make(chan struct{})}
	h := newHarnessWithLanguages(t, k, []string{"en-US"})
	released := false
	t.Cleanup(func() {
		if !released {
			close(k.release)
		}
	})
	h.clickNamed(h.app.text.Welcome.NewProject)
	h.app.newProject.search = "unmatch-xyz"
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-k.started:
	case <-timer.C:
		t.Fatal("search did not start")
	}
	h.app.newProject.search = ""
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	close(k.release)
	released = true
	h.settle()
	if !h.shows("Empty Project") {
		t.Fatal("stale search result hid the restored row")
	}
}

func TestNewProjectSheetBackdropDismissesWithoutOpeningUnderlyingProject(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.clickNamed(h.app.text.Welcome.NewProject)
	if err := h.driver.Click(2, 2); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.app.newProject.open || h.app.project != nil {
		t.Fatal("backdrop did not dismiss only the sheet")
	}
}

func TestNewProjectSheetKeepsFocusAndBlocksSurfaceClicks(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.clickNamed(h.app.text.Welcome.NewProject)
	if err := h.driver.Click(600, 400); err != nil {
		t.Fatal(err)
	}
	if !h.app.newProject.open || h.app.project != nil {
		t.Fatal("an empty area inside the sheet dismissed it or reached the background")
	}
	for range 8 {
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
		focus := h.focusedName()
		if focus == h.app.text.Welcome.NewProject || focus == h.app.text.Welcome.Open || focus == h.app.text.Welcome.Clone || focus == i18n.Shared(h.app.language(), "desktop.remote.title") {
			t.Fatalf("keyboard focus escaped the sheet to %q", focus)
		}
	}
}

type blockedNewProjectKernel struct {
	*testKernel
	started chan struct{}
	once    sync.Once
}

func (k *blockedNewProjectKernel) CheckProjectName(ctx context.Context, _ string) (core.ProjectNameProblem, error) {
	k.once.Do(func() { close(k.started) })
	<-ctx.Done()
	return "", ctx.Err()
}

func TestClosingWindowCancelsPendingNewProject(t *testing.T) {
	kernel := &blockedNewProjectKernel{testKernel: &testKernel{Client: core.NewClient()}, started: make(chan struct{})}
	h := newHarness(t, kernel)
	h.app.openNewProject(surfaceButton)
	h.app.newProject.parent = t.TempDir()
	h.app.newProject.name = "not-created"
	h.app.submitNewProject()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-kernel.started:
	case <-timer.C:
		t.Fatal("project validation did not start")
	}
	h.app.closed()
	h.settle()
	if h.app.newProject.open || h.app.project != nil {
		t.Fatal("closing the window left a new project operation active")
	}
}

func TestNewProjectCancelWaitsForValidation(t *testing.T) {
	kernel := &blockedNewProjectKernel{testKernel: &testKernel{Client: core.NewClient()}, started: make(chan struct{})}
	h := newHarness(t, kernel)
	h.app.openNewProject(surfaceButton)
	parent := t.TempDir()
	h.app.newProject.parent = parent
	h.app.newProject.name = "not-created"
	h.app.submitNewProject()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-kernel.started:
	case <-timer.C:
		t.Fatal("project validation did not start")
	}
	h.app.cancelNewProject()
	if !h.app.newProject.busy || !h.app.newProject.cancelling {
		t.Fatal("cancel did not wait for the worker")
	}
	h.settle()
	if h.app.newProject.open || h.app.project != nil {
		t.Fatal("cancelled validation did not close the sheet")
	}
	if _, err := os.Stat(filepath.Join(parent, "not-created")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled validation created a directory: %v", err)
	}
}

type blockedNewProjectGitKernel struct {
	*testKernel
	started chan struct{}
}

func (k *blockedNewProjectGitKernel) InitializeGit(ctx context.Context, _ string) error {
	close(k.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestNewProjectCancelAfterMkdirOffersCreatedFolder(t *testing.T) {
	kernel := &blockedNewProjectGitKernel{testKernel: &testKernel{Client: core.NewClient()}, started: make(chan struct{})}
	h := newHarness(t, kernel)
	h.app.openNewProject(surfaceButton)
	parent := t.TempDir()
	h.app.newProject.parent = parent
	h.app.newProject.name = "created"
	h.app.newProject.git = true
	h.app.submitNewProject()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-kernel.started:
	case <-timer.C:
		t.Fatal("Git initialization did not start")
	}
	h.app.cancelNewProject()
	h.settle()
	if !h.app.newProject.open || h.app.newProject.created != filepath.Join(parent, "created") || h.app.newProject.err == "" {
		t.Fatal("cancelled Git initialization did not retain and explain the created folder")
	}
}

func TestNewProjectFolderPickerAndGitLabel(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.clickNamed(h.app.text.Welcome.NewProject)
	parent := t.TempDir()
	if err := h.driver.QueueOpenDirectory(parent, nil); err != nil {
		t.Fatal(err)
	}
	h.clickNamed("Choose…")
	if h.app.newProject.parent != parent {
		t.Fatal("folder picker did not set the location")
	}
	h.clickNamed("Create Git repository")
	if !h.app.newProject.git {
		t.Fatal("clicking the Git checkbox did not select it")
	}
}

func TestNewProjectMarketplaceEntryInvokesPluginSettings(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	log := &treeRecordingLog{}
	h.app.logSink = log
	t.Cleanup(func() { h.app.logSink = nil })
	h.clickNamed(h.app.text.Welcome.NewProject)
	h.clickNamed("Get more languages and frameworks from plugins…")
	log.mu.Lock()
	defer log.mu.Unlock()
	for _, event := range log.events {
		if event.Event == "app.action.performed" && event.Fields["action"] == "settings.open" {
			return
		}
	}
	t.Fatal("marketplace entry did not invoke plugin settings")
}

// TestNewProjectHelperProcess is the scaffolding tool the command steps run: the
// test binary starts itself with the arguments the generator's plan carries.
func TestNewProjectHelperProcess(t *testing.T) {
	mode := os.Getenv("LITHE_NP_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "scaffold":
		name := os.Getenv("LITHE_NP_NAME")
		_ = os.MkdirAll(filepath.Join(name, "src"), 0o755)
		_ = os.WriteFile(filepath.Join(name, "pom.xml"), []byte("<project/>"), 0o644)
		_ = os.WriteFile(filepath.Join(name, "src", "label.txt"), []byte(os.Getenv("LITHE_NP_LABEL")), 0o644)
		fmt.Println("scaffolded " + name)
		os.Exit(0)
	case "fail":
		fmt.Println("about to fail")
		os.Exit(3)
	case "block":
		fmt.Println("ready")
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(9)
}

// commandGeneratorPlugin declares generators that run the test binary as their
// scaffolding command, so no installed developer tool is needed.
func commandGeneratorPlugin(t *testing.T) pluginservice.GeneratorPlugin {
	t.Helper()
	step := func(mode string) map[string]any {
		step := map[string]any{
			"kind": "command", "command": "scaffold-tool", "mayUseNetwork": false, "timeoutSeconds": 60,
			"arguments": []string{"-test.run=^TestNewProjectHelperProcess$"},
			"environment": map[string]string{
				"LITHE_NP_HELPER": mode, "LITHE_NP_NAME": "${project.name}", "LITHE_NP_LABEL": "${field.label}",
			},
		}
		if mode == "scaffold" {
			step["collect"] = "${project.name}"
		}
		return step
	}
	generator := func(id, title, mode string) map[string]any {
		return map[string]any{
			"id": id, "displayName": title, "section": "generator",
			"fields": []map[string]any{{"id": "label", "type": "text", "title": "Label", "default": "hello"}},
			"steps":  []map[string]any{step(mode)},
		}
	}
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion": 0, "id": "dev.lithe.test.scaffold", "displayName": "Scaffold", "version": "1.0.0",
		"pluginAPIVersion": 0, "requires": map[string]int{"projectGenerators": 0},
		"vendor":      map[string]string{"id": "org.example", "displayName": "Example", "signatureRequirement": "publisherPackage"},
		"permissions": []string{"project.generate"}, "activationEvents": []string{},
		"projectGenerators": []map[string]any{
			generator("scaffold", "Scaffold", "scaffold"), generator("failing", "Failing", "fail"), generator("blocking", "Blocking", "block"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return pluginservice.GeneratorPlugin{PluginID: "dev.lithe.test.scaffold", Version: "1.0.0", Path: t.TempDir(), Enabled: true, Manifest: manifest}
}

func useHelperExecutable(t *testing.T, h *harness) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h.app.projectCommand = func(_ context.Context, command string) (projectgen.Command, error) {
		if command != "scaffold-tool" {
			return projectgen.Command{}, fmt.Errorf("%w: %s", projectgen.ErrCommandMissing, command)
		}
		return projectgen.Command{Executable: executable}, nil
	}
}

// chooseGenerator selects an entry of the list and waits for its form.
func (h *harness) chooseGenerator(name, key string) {
	h.t.Helper()
	h.clickNamed(name)
	h.await("the form of "+name, func() bool {
		form := h.app.newProject.forms[key]
		if form != nil && form.form != nil && form.formKey == form.currentKey && !form.form.Valid {
			h.t.Fatalf("the form of %s is not valid: %+v (name problem %v)", name, form.form.Fields, form.form.ProjectName.Problem)
		}
		return h.app.newProject.choice == key && form != nil && form.ready()
	})
}

func (h *harness) directoryEntries(directory string) []string {
	h.t.Helper()
	found, err := os.ReadDir(directory)
	if err != nil {
		h.t.Fatal(err)
	}
	names := []string{}
	for _, entry := range found {
		names = append(names, entry.Name())
	}
	return names
}

func TestNewProjectListsPluginGeneratorsInTheirSections(t *testing.T) {
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, fixtureGeneratorPlugin(t))
	h.openNewProjectSheet()
	rows := h.app.newProject.sidebarRows(h.app.language())
	var listed []string
	for _, row := range rows {
		listed = append(listed, row.title)
	}
	// "New Project" holds the plugin's project entry and then the host's empty
	// project; "Generators" follows by order, then name.
	want := []string{"New Project", "App", "Empty Project", "Generators", "Initializr", "Archetype"}
	if strings.Join(listed, "|") != strings.Join(want, "|") {
		t.Fatalf("list = %v, want %v", listed, want)
	}
	if h.app.newProject.choice != emptyProjectKey || !h.shows("A basic project with a free structure.") {
		t.Fatal("the empty project is not selected first")
	}
}

func TestNewProjectDisabledPluginGeneratorsAreNotListed(t *testing.T) {
	plugin := fixtureGeneratorPlugin(t)
	plugin.Enabled = false
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, plugin)
	h.openNewProjectSheet()
	if h.shows("Archetype") || h.shows("Initializr") || !h.shows("Empty Project") {
		t.Fatal("a disabled plugin's generators are listed")
	}
}

func TestNewProjectConditionalFieldsAndTemplateFilesFromCore(t *testing.T) {
	parent := t.TempDir()
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, fixtureGeneratorPlugin(t))
	h.openNewProjectSheet()
	h.chooseGenerator("App", "dev.lithe.fixture.project-generator/app")
	n := &h.app.newProject
	n.parent, n.name = parent, "demo"
	h.app.invalidator.Invalidate()
	if !h.shows("Build system") || !h.shows("JDK") || !h.shows("Add sample code") {
		t.Fatal("the declared fields are not drawn")
	}
	if h.shows("Advanced Settings") {
		t.Fatal("the field that is only visible with Maven is offered without Maven")
	}
	h.clickNamed("Maven")
	h.await("the Maven-only field", func() bool { return h.shows("Advanced Settings") })
	h.clickNamed("Advanced Settings")
	h.await("the group field", func() bool { return h.shows("Group") })
	h.clickNamed("None")
	h.await("the Maven-only field to disappear", func() bool { return !h.shows("Advanced Settings") })
	h.clickNamed("Maven")
	h.await("the Maven-only field again", func() bool { return h.shows("Advanced Settings") })
	h.awaitValidForm()
	h.clickNamed("Create")
	h.awaitProjectOpen()
	root := filepath.Join(parent, "demo")
	if h.app.project.root != root {
		t.Fatalf("opened %q, want %q", h.app.project.root, root)
	}
	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil || !strings.HasPrefix(string(readme), "# demo\n") {
		t.Fatalf("README.md = %q, %v", readme, err)
	}
	main, err := os.ReadFile(filepath.Join(root, "src", "com", "example", "Main.java"))
	if err != nil || string(main) != "package com.example;\n\nclass Main {}\n" {
		t.Fatalf("Main.java = %q, %v", main, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".gitignore")); err != nil {
		t.Fatalf("the dot- file was not written: %v", err)
	}
	if names := h.directoryEntries(parent); len(names) != 1 {
		t.Fatalf("the parent holds %v, want only the project", names)
	}
	h.await("the declared file to open", func() bool {
		return h.app.project != nil && h.app.project.docs.byPath(filepath.Join(root, "src", "com", "example", "Main.java")) != nil
	})
}

func TestNewProjectGeneratorNeedsAValidFormAndOffersToEnableRequirements(t *testing.T) {
	plugin := fixtureGeneratorPlugin(t)
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, plugin)
	// No installation of the tool: the required runtime field is not satisfied.
	h.app.projectToolLists = func(context.Context, []string) (map[string]toolList, error) { return map[string]toolList{}, nil }
	h.openNewProjectSheet()
	h.chooseGeneratorWithoutWaiting("App")
	h.await("the form", func() bool { return h.app.newProject.form() != nil && h.app.newProject.form().form != nil })
	if !h.shows("No installation was found.") {
		t.Fatal("a tool without installations is not explained")
	}
	if !h.pageHit("Create").Disabled {
		t.Fatal("Create is enabled while a required tool field has no installation")
	}
	if _, offered := h.findPageHit("Find in Marketplace"); !h.shows("This generator needs java.") || !offered {
		t.Fatal("the missing language plugin is not offered in the marketplace")
	}
}

// describedGeneratorPlugin declares a generator whose text, choice and checkbox
// fields describe themselves, and one field that does not.
func describedGeneratorPlugin(t *testing.T) pluginservice.GeneratorPlugin {
	t.Helper()
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion": 0, "id": "dev.lithe.test.described", "displayName": "Described", "version": "1.0.0",
		"pluginAPIVersion": 0, "requires": map[string]int{"projectGenerators": 0},
		"vendor":      map[string]string{"id": "org.example", "displayName": "Example", "signatureRequirement": "publisherPackage"},
		"permissions": []string{"project.generate"}, "activationEvents": []string{},
		"projectGenerators": []map[string]any{{
			"id": "described", "displayName": "Described", "section": "generator",
			"fields": []map[string]any{
				{"id": "flavor", "type": "enum", "title": "Flavor", "description": "The flavor the project starts from.", "default": "plain",
					"options": []map[string]string{{"value": "plain", "title": "Plain"}, {"value": "rich", "title": "Rich"}}},
				{"id": "label", "type": "text", "title": "Label", "description": "The label written into the project.", "default": "hello"},
				{"id": "note", "type": "text", "title": "Note", "default": "none"},
				{"id": "sample", "type": "boolean", "title": "Add sample code", "description": "Adds a sample source file.", "default": true},
			},
			"steps": []map[string]any{{"kind": "command", "command": "scaffold-tool", "mayUseNetwork": false, "timeoutSeconds": 60}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return pluginservice.GeneratorPlugin{PluginID: "dev.lithe.test.described", Version: "1.0.0", Path: t.TempDir(), Enabled: true, Manifest: manifest}
}

// A field's description is the tip of an ⓘ beside the field, each ⓘ its own
// field's; a plain label cannot carry a tip, and drawing one there broke the
// whole form.
func TestNewProjectFieldDescriptionsAreInformationTips(t *testing.T) {
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, describedGeneratorPlugin(t))
	h.openNewProjectSheet()
	h.chooseGenerator("Described", "dev.lithe.test.described/described")
	more := i18n.Shared(h.app.language(), "native.moreInformation")
	var help []gfx.Hit
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == more && !hit.IsLabel {
			help = append(help, hit)
		}
	}
	want := []string{"The flavor the project starts from.", "The label written into the project.", "Adds a sample source file."}
	if len(help) != len(want) {
		t.Fatalf("%d ⓘ controls, want one per described field: %+v", len(help), help)
	}
	ids := map[gfx.ID]int{}
	for i, hit := range help {
		if hit.Hint != want[i] {
			t.Fatalf("ⓘ %d tells assistive technology %q, want %q", i, hit.Hint, want[i])
		}
		if other, taken := ids[hit.ID]; taken {
			t.Fatalf("ⓘ %d and ⓘ %d are one control %v", other, i, hit.ID)
		}
		ids[hit.ID] = i
	}
	for i, hit := range help {
		at := center(hit.Bounds)
		if err := h.driver.Move(at.X, at.Y); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if tips := h.tooltips(); len(tips) != 1 || tips[0].Value != want[i] {
			t.Fatalf("resting on ⓘ %d shows the tips %+v, want only %q", i, tips, want[i])
		}
	}
}

// awaitValidForm paints what the test just entered, then waits until Core has
// answered for it and the form can be submitted. Checking before the paint
// would trust the previous frame's button.
func (h *harness) awaitValidForm() {
	h.t.Helper()
	h.app.invalidator.Invalidate()
	h.settle()
	h.await("a valid form", func() bool {
		form := h.app.newProject.form()
		return form != nil && form.ready() && !h.pageHit("Create").Disabled
	})
}

// awaitProjectOpen waits until the created project is open, and reports the
// window's own explanation if creating it failed instead.
func (h *harness) awaitProjectOpen() {
	h.t.Helper()
	h.await("the project to open", func() bool {
		if n := &h.app.newProject; n.err != "" {
			h.t.Fatalf("creating the project failed: %s", n.err)
		}
		return h.app.project != nil && !h.app.newProject.open
	})
}

func (h *harness) chooseGeneratorWithoutWaiting(name string) {
	h.t.Helper()
	h.clickNamed(name)
	h.await("the selection of "+name, func() bool { return h.app.newProject.choice != emptyProjectKey })
}

func TestNewProjectCommandStepRunsTheToolAndCollectsItsOutput(t *testing.T) {
	parent := t.TempDir()
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, commandGeneratorPlugin(t))
	useHelperExecutable(t, h)
	h.openNewProjectSheet()
	h.chooseGenerator("Scaffold", "dev.lithe.test.scaffold/scaffold")
	n := &h.app.newProject
	n.parent, n.name = parent, "demo"
	h.app.invalidator.Invalidate()
	h.awaitValidForm()
	h.clickNamed("Create")
	h.awaitProjectOpen()
	root := filepath.Join(parent, "demo")
	label, err := os.ReadFile(filepath.Join(root, "src", "label.txt"))
	if err != nil || string(label) != "hello" {
		t.Fatalf("label.txt = %q, %v (the field default must reach the tool through the plan)", label, err)
	}
	if _, err := os.Stat(filepath.Join(root, "pom.xml")); err != nil {
		t.Fatalf("the collected project root has no pom.xml: %v", err)
	}
	if names := h.directoryEntries(parent); len(names) != 1 || names[0] != "demo" {
		t.Fatalf("the parent holds %v", names)
	}
}

func TestNewProjectFailedCommandShowsItsOutputAndLeavesNothing(t *testing.T) {
	parent := t.TempDir()
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, commandGeneratorPlugin(t))
	useHelperExecutable(t, h)
	h.openNewProjectSheet()
	h.chooseGenerator("Failing", "dev.lithe.test.scaffold/failing")
	n := &h.app.newProject
	n.parent, n.name = parent, "demo"
	h.app.invalidator.Invalidate()
	h.awaitValidForm()
	h.clickNamed("Create")
	h.await("the failure", func() bool { return !n.busy && n.err != "" })
	if !strings.Contains(n.err, "command failed") || !h.shows("about to fail") {
		t.Fatalf("err = %q, output shown = %v", n.err, h.shows("about to fail"))
	}
	if n.created != "" || h.app.project != nil || len(h.directoryEntries(parent)) != 0 {
		t.Fatalf("a failed command left %v (created %q)", h.directoryEntries(parent), n.created)
	}
	// The user can fix the form and try again: the window is still usable.
	if h.pageHit("Create").Disabled {
		t.Fatal("Create stays disabled after a failure")
	}
}

func TestNewProjectCancelStopsARunningCommand(t *testing.T) {
	parent := t.TempDir()
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, commandGeneratorPlugin(t))
	useHelperExecutable(t, h)
	h.openNewProjectSheet()
	h.chooseGenerator("Blocking", "dev.lithe.test.scaffold/blocking")
	n := &h.app.newProject
	n.parent, n.name = parent, "demo"
	h.app.invalidator.Invalidate()
	h.awaitValidForm()
	// The command blocks by design, so the click must not wait for every task.
	point := center(h.pageHit("Create").Bounds)
	if err := h.driver.Click(point.X, point.Y); err != nil {
		t.Fatal(err)
	}
	h.await("the command's output", func() bool { return n.busy && h.shows("ready") })
	if !h.shows("Step 1 of 1") {
		t.Fatal("the run does not show its step")
	}
	point = center(h.pageHit("Cancel").Bounds)
	if err := h.driver.Click(point.X, point.Y); err != nil {
		t.Fatal(err)
	}
	h.await("the cancelled run to close the sheet", func() bool { return !n.open })
	h.settle()
	if names := h.directoryEntries(parent); len(names) != 0 || h.app.project != nil {
		t.Fatalf("cancelling left %v", names)
	}
}

func TestNewProjectGeneratorKeepsTheCreatedDirectoryWhenGitFails(t *testing.T) {
	parent := t.TempDir()
	h := newGeneratorHarness(t, &failingNewProjectGitKernel{&testKernel{Client: core.NewClient()}}, fixtureGeneratorPlugin(t))
	h.openNewProjectSheet()
	h.chooseGenerator("App", "dev.lithe.fixture.project-generator/app")
	n := &h.app.newProject
	n.parent, n.name, n.git = parent, "demo", true
	h.app.invalidator.Invalidate()
	h.awaitValidForm()
	h.clickNamed("Create")
	h.await("the Git failure", func() bool { return !n.busy && n.created != "" })
	path := filepath.Join(parent, "demo")
	if n.created != path || n.err == "" || h.app.project != nil {
		t.Fatalf("created = %q, err = %q", n.created, n.err)
	}
	if _, err := os.Stat(filepath.Join(path, "README.md")); err != nil {
		t.Fatalf("the generated project was not kept: %v", err)
	}
	h.clickNamed("Open Created Project")
	if h.app.project == nil || h.app.project.root != path {
		t.Fatal("could not open the kept project")
	}
}

func TestNewProjectToolFieldListsInstallationsAndPinsTheChoice(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(generatorFixtures(), "project-generator-tool-field.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	path, _ := filepath.Abs(generatorFixtures())
	plugin := pluginservice.GeneratorPlugin{PluginID: "dev.lithe.fixture.project-generator-tool-field", Version: "1.0.0", Path: path, Enabled: true, Manifest: data}
	parent := t.TempDir()
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, plugin)
	h.app.projectToolLists = func(_ context.Context, tools []string) (map[string]toolList, error) {
		lists := map[string]toolList{}
		for _, tool := range tools {
			lists[tool] = toolList{Installations: []toolInstall{
				{ProjectToolInstallation: core.ProjectToolInstallation{Home: "/opt/python-3.10", Executable: "/opt/python-3.10/bin/python3", Version: "3.10.14"}, Provider: "host:system"},
				{ProjectToolInstallation: core.ProjectToolInstallation{Home: "/opt/python-3.12", Executable: "/opt/python-3.12/bin/python3", Version: "3.12.4"}, Provider: "host:system"},
			}}
		}
		return lists, nil
	}
	h.openNewProjectSheet()
	var entry *projectChoice
	for index := range h.app.newProject.choices {
		if choice := &h.app.newProject.choices[index]; choice.entry != nil && choice.entry.Generator.ID == "python-app" {
			entry = choice
		}
	}
	if entry == nil {
		t.Fatalf("python-app is not listed: %+v", h.app.newProject.choices)
	}
	h.chooseGenerator(entry.name, entry.key)
	form := h.app.newProject.forms[entry.key]
	field := form.byID["python"]
	if field == nil || field.text != "/opt/python-3.12" {
		t.Fatalf("Core's newest installation was not selected: %+v", field)
	}
	if len(field.state.Installations) != 2 || field.state.Installations[0].MeetsMinimum {
		t.Fatalf("installations = %+v", field.state.Installations)
	}
	n := &h.app.newProject
	n.parent, n.name = parent, "pinned"
	// The fixture's command step would run uv; this test is about the tool pin.
	h.clickNamed("Create a virtual environment")
	h.awaitValidForm()
	h.clickNamed("Create")
	h.awaitProjectOpen()
	pin, err := os.ReadFile(filepath.Join(parent, "pinned", ".lithe", "toolchains", "local.json"))
	if err != nil || !strings.Contains(string(pin), "/opt/python-3.12") {
		t.Fatalf("the project's tool pin = %q, %v", pin, err)
	}
}

func TestNewProjectSidebarKeysStayValidAcrossFiltering(t *testing.T) {
	n := newProjectState{choices: []projectChoice{
		{key: "empty", name: "Empty", section: "project"},
		{key: "template", name: "Template", section: "generator"},
	}}
	before := map[string]int{}
	seen := map[int]bool{}
	for _, row := range n.sidebarRows(i18n.English) {
		if row.id < 0 || uint64(row.id) >= 1<<31 || seen[row.id] {
			t.Fatalf("invalid or duplicate sidebar identity %d", row.id)
		}
		seen[row.id] = true
		before[row.title] = row.id
	}
	n.visible = map[string]bool{"template": true}
	for _, row := range n.sidebarRows(i18n.English) {
		if row.id != before[row.title] {
			t.Fatalf("filtering changed %q identity", row.title)
		}
	}
}

func TestNewProjectTypingTriggersPrecheckWithoutExtraInvalidate(t *testing.T) {
	parent := t.TempDir()
	altParent := t.TempDir()
	if err := os.Mkdir(filepath.Join(parent, "taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(altParent, "fresh-demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.openNewProjectSheet()
	n := &h.app.newProject
	n.parent = parent
	h.app.invalidator.Invalidate()
	h.settle()
	h.awaitWithin(2*time.Second, "initial checkFx settled", func() bool {
		return n.checked && n.check.key == parent+"\x00"+n.name && n.check.problem == "" && !h.pageHit("Create").Disabled
	})

	h.sendClick(center(h.pageHit("Name").Bounds))
	if _, err := h.driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("taken"); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(2*time.Second, "exists precheck after typing taken without extra Invalidate", func() bool {
		return n.checked && n.check.key == parent+"\x00taken" && h.shows("already exists") && h.pageHit("Create").Disabled
	})

	if _, err := h.driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("fresh-demo"); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(2*time.Second, "cleared precheck after typing fresh-demo without extra Invalidate", func() bool {
		return n.checked && n.check.key == parent+"\x00fresh-demo" && n.check.problem == "" && !h.shows("already exists") && !h.pageHit("Create").Disabled
	})

	h.sendClick(center(h.pageHit("Location").Bounds))
	if _, err := h.driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type(altParent); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(2*time.Second, "exists precheck after typing altParent without extra Invalidate", func() bool {
		return n.checked && n.check.key == altParent+"\x00fresh-demo" && h.shows("already exists") && h.pageHit("Create").Disabled
	})
}

func TestNewProjectTypingSearchFiltersWithoutExtraInvalidate(t *testing.T) {
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, fixtureGeneratorPlugin(t))
	h.openNewProjectSheet()
	for _, name := range []string{"App", "Initializr", "Archetype", "Empty Project"} {
		if !h.shows(name) {
			t.Fatalf("%s is not listed", name)
		}
	}

	if err := h.driver.Type("Initial"); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(2*time.Second, "search results filtered after typing without extra Invalidate", func() bool {
		return h.shows("Initializr") && !h.shows("Archetype") && !h.shows("Empty Project")
	})

	if _, err := h.driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(2*time.Second, "search results restored after clearing by keyboard without extra Invalidate", func() bool {
		return h.shows("Empty Project") && h.shows("Archetype") && h.shows("Initializr")
	})
}

func liveFormGeneratorPlugin(t *testing.T) pluginservice.GeneratorPlugin {
	t.Helper()
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion": 0, "id": "dev.lithe.test.live-form", "displayName": "LiveForm", "version": "1.0.0",
		"pluginAPIVersion": 0, "requires": map[string]int{"projectGenerators": 0},
		"vendor":      map[string]string{"id": "org.example", "displayName": "Example", "signatureRequirement": "publisherPackage"},
		"permissions": []string{"project.generate"}, "activationEvents": []string{},
		"projectGenerators": []map[string]any{{
			"id": "live-form", "displayName": "LiveForm", "section": "generator",
			"fields": []map[string]any{
				{"id": "artifact", "type": "text", "title": "Artifact", "default": "demo", "pattern": "[a-z]+"},
				{"id": "derived", "type": "text", "title": "Derived", "default": "${project.name|lower}"},
			},
			"steps": []map[string]any{{"kind": "command", "command": "scaffold-tool", "mayUseNetwork": false, "timeoutSeconds": 60}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return pluginservice.GeneratorPlugin{PluginID: "dev.lithe.test.live-form", Version: "1.0.0", Path: t.TempDir(), Enabled: true, Manifest: manifest}
}

func TestNewProjectTypingGeneratorFormEvaluatesWithoutExtraInvalidate(t *testing.T) {
	parent := t.TempDir()
	h := newGeneratorHarness(t, &testKernel{Client: core.NewClient()}, liveFormGeneratorPlugin(t))
	h.openNewProjectSheet()
	h.chooseGenerator("LiveForm", "dev.lithe.test.live-form/live-form")
	n := &h.app.newProject
	n.parent = parent
	h.awaitValidForm()

	h.sendClick(center(h.pageHit("Artifact").Bounds))
	if _, err := h.driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("BAD!"); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(2*time.Second, "generator field problem shown after typing invalid value without extra Invalidate", func() bool {
		return h.shows("The value has an invalid format.") && h.pageHit("Create").Disabled
	})

	if _, err := h.driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("good"); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(2*time.Second, "generator form valid after typing valid value without extra Invalidate", func() bool {
		form := n.form()
		return form != nil && form.ready() && !h.shows("The value has an invalid format.") && !h.pageHit("Create").Disabled
	})

	h.sendClick(center(h.pageHit("Name").Bounds))
	if _, err := h.driver.ShortcutChord(ui.Primary, 'a'); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type("MyApp"); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(2*time.Second, "derived field follows typed project name without extra Invalidate", func() bool {
		form := n.form()
		return form != nil && form.ready() && form.byID["derived"].text == "myapp" && !h.pageHit("Create").Disabled
	})
}

func TestNewProjectFormApplyDoesNotOverwriteUnmarkedFieldEdit(t *testing.T) {
	entry := core.ProjectGeneratorEntry{
		PluginID: "dev.lithe.test.live-form",
		Generator: core.ProjectGeneratorDeclaration{
			ID: "live-form",
			Fields: []core.ProjectGeneratorField{
				{ID: "artifact", Type: fieldText, Title: "Artifact"},
				{ID: "derived", Type: fieldText, Title: "Derived"},
			},
		},
	}
	form := newGeneratorForm("dev.lithe.test.live-form/live-form", entry, pluginservice.GeneratorPlugin{})
	form.apply(core.ProjectGeneratorForm{
		Valid: true,
		Fields: []core.ProjectFieldState{
			{ID: "artifact", Visible: true, Value: "alpha"},
			{ID: "derived", Visible: true, Value: "proj"},
		},
	})

	// Simulate an edit synced into the bound string before form.input runs.
	form.byID["artifact"].text = "custom"

	form.apply(core.ProjectGeneratorForm{
		Valid: true,
		Fields: []core.ProjectFieldState{
			{ID: "artifact", Visible: true, Value: "alpha"},
			{ID: "derived", Visible: true, Value: "proj-v2"},
		},
	})

	if got := form.byID["artifact"]; got.text != "custom" || !got.edited {
		t.Fatalf("edited artifact field overwritten: text=%q edited=%v, want custom / true", got.text, got.edited)
	}
	if got := form.byID["derived"]; got.text != "proj-v2" || got.edited {
		t.Fatalf("unedited derived field = text:%q edited:%v, want proj-v2 / false", got.text, got.edited)
	}
}

type gatedGeneratorFormKernel struct {
	*testKernel
	slowGate *blockingGate
	fastGate *blockingGate
}

func (k *gatedGeneratorFormKernel) ProjectGeneratorFormOf(ctx context.Context, manifest json.RawMessage, generatorID string, input core.ProjectGeneratorFormInput) (core.ProjectGeneratorForm, error) {
	switch generatorID {
	case "slow":
		if err := k.slowGate.SignalAndWait(ctx); err != nil {
			return core.ProjectGeneratorForm{}, err
		}
	case "fast":
		if err := k.fastGate.SignalAndWait(ctx); err != nil {
			return core.ProjectGeneratorForm{}, err
		}
	}
	return k.testKernel.ProjectGeneratorFormOf(ctx, manifest, generatorID, input)
}

func TestNewProjectApplyFormDropsMismatchedGeneratorResult(t *testing.T) {
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion": 0, "id": "dev.lithe.test.switch-race", "displayName": "SwitchRace", "version": "1.0.0",
		"pluginAPIVersion": 0, "requires": map[string]int{"projectGenerators": 0},
		"vendor":      map[string]string{"id": "org.example", "displayName": "Example", "signatureRequirement": "publisherPackage"},
		"permissions": []string{"project.generate"}, "activationEvents": []string{},
		"projectGenerators": []map[string]any{
			{
				"id": "slow", "displayName": "SlowGen", "section": "generator",
				"fields": []map[string]any{{"id": "slowField", "type": "text", "title": "SlowField", "default": "slow-val"}},
				"steps":  []map[string]any{{"kind": "command", "command": "scaffold-tool", "mayUseNetwork": false, "timeoutSeconds": 60}},
			},
			{
				"id": "fast", "displayName": "FastGen", "section": "generator",
				"fields": []map[string]any{{"id": "fastField", "type": "text", "title": "FastField", "default": "fast-val"}},
				"steps":  []map[string]any{{"kind": "command", "command": "scaffold-tool", "mayUseNetwork": false, "timeoutSeconds": 60}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	plugin := pluginservice.GeneratorPlugin{PluginID: "dev.lithe.test.switch-race", Version: "1.0.0", Path: t.TempDir(), Enabled: true, Manifest: manifest}
	kernel := &gatedGeneratorFormKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		slowGate:   newBlockingGate(t),
		fastGate:   newBlockingGate(t),
	}
	h := newGeneratorHarness(t, kernel, plugin)
	h.openNewProjectSheet()
	// Wait for the initial checkFx started on open before draining wakes and arming SlowGen.
	h.awaitWithin(2*time.Second, "initial checkFx settled", func() bool {
		return h.app.newProject.checked
	})
	h.settle()
	for len(h.driver.Wakes()) > 0 {
		<-h.driver.Wakes()
	}

	h.sendNamed("SlowGen")
	kernel.slowGate.AwaitStarted(t, "slow generator formFx")
	kernel.slowGate.Release()

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-h.driver.Wakes():
	case <-timer.C:
		t.Fatal("timed out waiting for slow formFx wake")
	}

	// Switch to FastGen before pumping SlowGen's completed formResult so
	// applyNewProjectForm sees SlowGen's buffered result while FastGen is active.
	fastKey := "dev.lithe.test.switch-race/fast"
	h.app.newProject.choice = fastKey
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	kernel.fastGate.AwaitStarted(t, "fast generator formFx")

	fastForm := h.app.newProject.forms[fastKey]
	if fastForm == nil {
		t.Fatal("missing FastGen form state")
	}
	if fastForm.form != nil || fastForm.formKey != "" || fastForm.ready() {
		t.Fatalf("stale SlowGen result leaked onto FastGen: form=%+v formKey=%q", fastForm.form, fastForm.formKey)
	}
	if !h.pageHit("Create").Disabled {
		t.Fatal("Create enabled while FastGen is still loading")
	}

	kernel.fastGate.Release()
	h.awaitWithin(2*time.Second, "FastGen form ready", func() bool {
		return fastForm.ready() && !h.pageHit("Create").Disabled
	})
}
