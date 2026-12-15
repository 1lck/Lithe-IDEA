package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprefs"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

// ignoredPathsManifest is a declarative build system found wherever a fixture.build file is, with one
// option, so its instances open the Build options with an instance section.
const ignoredPathsManifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.ignored-paths",
  "displayName": "Ignored Paths Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"buildSystems": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["process.build"],
  "activationEvents": ["onBuildSystem:fixture-ignored"],
  "languages": [],
  "buildSystems": [{
    "id": "fixture-ignored",
    "displayName": "Fixture Build",
    "detection": {"markers": ["fixture.build"], "ignoredPaths": ["snapshots/"]},
    "invocation": {"executables": [{"kind": "command", "command": "fixture-build"}]},
    "options": [{"id": "release", "displayName": "Release Profile", "kind": "boolean", "arguments": ["--release"]}],
    "tasks": [{"id": "build", "displayName": "Fixture Task", "group": "build", "scopes": ["workspace", "project"], "arguments": ["build"]}]
  }]
}`

// openIgnoredPathsProject installs the fixture build system, opens a project with a fixture.build file
// in its root, in .claude/copy and in tools, writes team as the team Build options document when it is not
// empty, and opens the Build tool window once detection has finished.
func openIgnoredPathsProject(t *testing.T, team string, kernel Kernel) (*harness, *project) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	preferences := store.At(dir)
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.ignored-paths", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(ignoredPathsManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(preferences).SetEnabled("dev.lithe.test.ignored-paths", true); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, folder := range []string{".", ".claude/copy", "tools"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, folder, "fixture.build"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if team != "" {
		if err := os.MkdirAll(filepath.Join(root, ".lithe", "build"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(buildTeamOptionsFile)), []byte(team), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if kernel == nil {
		kernel = &testKernel{Client: core.NewClient()}
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        preferences,
		Languages:    []string{"en-US"},
	})
	h.open(root)
	p := h.app.project
	if p == nil {
		t.Fatal("the project did not open")
	}
	h.app.reduceChrome(core.ToggleChrome(itemBuild))
	h.awaitBuildDetection(p)
	return h, p
}

// settleUntil observes the requested state, without waiting for unrelated work or
// imposing a fixed number of background turns on a valid chain.
func (h *harness) settleUntil(what string, condition func() bool) {
	h.t.Helper()
	if err := h.driver.Pump(); err != nil {
		h.t.Fatal(err)
	}
	h.await(what, condition)
	// A result can satisfy the model predicate in an after-frame callback. Paint
	// its invalidation before the caller sends input to the newly enabled view.
	if err := h.driver.Pump(); err != nil {
		h.t.Fatal(err)
	}
}

// awaitBuildDetection waits until the Build tool window has detected the instances of p.
func (h *harness) awaitBuildDetection(p *project) {
	h.t.Helper()
	h.settleUntil("build detection", func() bool {
		return p.build.loaded && !p.build.loading && !p.build.reloadPending
	})
	if p.build.failed != "" {
		h.t.Fatalf("build detection failed: %s", p.build.failed)
	}
}

// buildRoots are the roots of the detected instances, sorted.
func buildRoots(p *project) []string {
	var roots []string
	for _, instance := range p.build.instances {
		roots = append(roots, instance.Root)
	}
	slices.Sort(roots)
	return roots
}

// storedIgnoredPaths is the ignored-path list Core picks from what the project stores now.
func (h *harness) storedIgnoredPaths(p *project) core.BuildIgnoredPaths {
	h.t.Helper()
	ctx := context.Background()
	docs, err := buildprefs.Read(ctx, h.app.buildPrefsStore(), p.root)
	if err != nil {
		h.t.Fatal(err)
	}
	storage, err := core.NewClient().ResolveStoredBuildOptions(ctx, docs.Team, docs.Local)
	if err != nil {
		h.t.Fatal(err)
	}
	return storage.IgnoredPaths
}

// awaitIgnoredPathsLoaded waits until the dialog has resolved its values and
// runtime rows, so later input uses the final control positions.
func (h *harness) awaitIgnoredPathsLoaded(p *project) {
	h.t.Helper()
	h.settleUntil("the ignored paths", func() bool {
		e := &p.build.options
		return e.open && !e.loading && e.ignored.loaded && !e.ignored.restoring &&
			(e.instance == "" || e.runtimesLoaded)
	})
}

// typeIgnoredPaths replaces the ignored-path field of the open dialog with text, typed into the field.
func (h *harness) typeIgnoredPaths(p *project, text string) {
	h.t.Helper()
	h.typeInto(h.shared("desktop.build.ignoredPaths"), func() {
		h.app.post(func(*App) { p.build.options.ignored.text = "" })
	}, text)
	if got := p.build.options.ignored.text; got != text {
		h.t.Fatalf("the ignored-path field holds %q, want %q", got, text)
	}
}

// Detection skips every dot-named folder until the project stores its own list. The Build window's header
// opens the Build options on the ignored paths alone; a list typed there is saved on this machine and the
// build systems are detected again with it, and Restore Default removes it.
func TestBuildOptionsIgnoredPathsAreSavedOnThisMachineAndRestored(t *testing.T) {
	h, p := openIgnoredPathsProject(t, "", nil)
	if got := buildRoots(p); !slices.Equal(got, []string{".", "tools"}) {
		t.Fatalf("by default the build systems are at %q, want the dot-named folder skipped", got)
	}

	h.clickNamed(h.shared("desktop.build.ignoredPaths"))
	h.awaitIgnoredPathsLoaded(p)
	e := &p.build.options
	if e.instance != "" || len(e.fields) != 0 {
		t.Fatalf("the header opened the options of instance %q with %d fields, want the ignored paths alone", e.instance, len(e.fields))
	}
	const caption = "Defaults for Fixture Build: snapshots/"
	const pluginID = "dev.lithe.test.ignored-paths"
	h.tabToBuildOption(h.pageHit(caption).ID)
	if !h.shows(pluginID) {
		t.Fatal("focusing the rule with Tab did not show its source plugin")
	}
	h.key(gfx.KeyTab)
	if h.shows(pluginID) {
		t.Fatal("the source plugin is still shown after Tab left the rule")
	}
	at := center(h.hitLabeled(caption))
	if err := h.driver.Move(at.X, at.Y); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if tips := h.tooltips(); !h.showsWrapped(caption) || len(tips) != 1 || tips[0].Value != pluginID {
		t.Fatalf("want %q with the declaring plugin in its tooltip, got %v", caption, tips)
	}
	if e.ignored.text != ".*" || !h.showsWrapped(h.shared("desktop.build.ignoredPathsDefault")) {
		t.Fatalf("the field holds %q under %q, want the default", e.ignored.text, e.ignored.source)
	}
	if _, shown := h.findPageHit(h.shared("native.restoreDefault")); shown {
		t.Fatal("Restore Default is offered while the default applies")
	}

	h.typeIgnoredPaths(p, ".*\n!.claude\n\n/tools")
	h.clickNamed(h.shared("ui.save"))
	h.settleUntil("the dialog to close", func() bool { return !p.build.options.open })
	h.awaitBuildDetection(p)
	if got := buildRoots(p); !slices.Equal(got, []string{".", ".claude/copy"}) {
		t.Fatalf("after the edit the build systems are at %q", got)
	}
	if got := h.storedIgnoredPaths(p); !slices.Equal(got.Patterns, []string{".*", "!.claude", "/tools"}) || got.Source != core.BuildIgnoredPathsLocal {
		t.Fatalf("the project stores %+v, want the typed list on this machine", got)
	}

	h.clickNamed(h.shared("desktop.build.ignoredPaths"))
	h.awaitIgnoredPathsLoaded(p)
	if !h.showsWrapped(h.shared("desktop.build.ignoredPathsLocal")) {
		t.Fatal("the dialog does not say the list is the one saved on this machine")
	}
	h.clickNamed(h.shared("native.restoreDefault"))
	h.awaitIgnoredPathsLoaded(p)
	if e := &p.build.options; e.ignored.text != ".*" || !e.ignored.inherit {
		t.Fatalf("Restore Default shows %q (inherit %v), want the default list", e.ignored.text, e.ignored.inherit)
	}
	if got := h.storedIgnoredPaths(p); got.Source != core.BuildIgnoredPathsLocal {
		t.Fatalf("Restore Default stored %+v before Save", got)
	}
	h.clickNamed(h.shared("ui.save"))
	h.settleUntil("the dialog to close", func() bool { return !p.build.options.open })
	h.awaitBuildDetection(p)
	if got := buildRoots(p); !slices.Equal(got, []string{".", "tools"}) {
		t.Fatalf("after Restore Default the build systems are at %q", got)
	}
	if got := h.storedIgnoredPaths(p); got.Source != core.BuildIgnoredPathsDefault {
		t.Fatalf("after Restore Default the project stores %+v, want no list", got)
	}
}

// scrollBuildOptionsToBottom wheels over the Detection heading of a newly opened dialog.
func (h *harness) scrollBuildOptionsToBottom() {
	h.t.Helper()
	at := center(h.labelBounds(h.shared("desktop.build.detection")))
	if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: 20000, Precise: true}); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
}

type buildIgnoredPathsKernel struct {
	*testKernel
	rules func([]core.BuildPluginIgnoredPaths) []core.BuildPluginIgnoredPaths
}

func (k *buildIgnoredPathsKernel) DetectBuildSystemsWithOptions(ctx context.Context, root string, manifests []json.RawMessage, options core.BuildDetectOptions) (core.BuildDetection, error) {
	detection, err := k.testKernel.DetectBuildSystemsWithOptions(ctx, root, manifests, options)
	if err == nil && len(detection.PluginIgnoredPaths) != 0 {
		detection.PluginIgnoredPaths = k.rules(detection.PluginIgnoredPaths)
	}
	return detection, err
}

// Provide the fixture rules on every detection, including a refresh from the marker watcher.
func ignoredPathsWithRules(rules func([]core.BuildPluginIgnoredPaths) []core.BuildPluginIgnoredPaths) Kernel {
	return &buildIgnoredPathsKernel{testKernel: &testKernel{Client: core.NewClient()}, rules: rules}
}

func TestBuildOptionsScrollToLastPluginRule(t *testing.T) {
	const last = "tail/"
	h, p := openIgnoredPathsProject(t, "", ignoredPathsWithRules(func(groups []core.BuildPluginIgnoredPaths) []core.BuildPluginIgnoredPaths {
		var patterns []string
		for i := range 64 {
			patterns = append(patterns, fmt.Sprintf("generated/dependencies/fixture-%03d/cache/", i))
		}
		groups[0].Patterns = append(patterns, last)
		return groups
	}))
	if err := h.driver.Resize(minWindowWidth, minWindowHeight); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.clickNamed(h.shared("desktop.build.ignoredPaths"))
	h.awaitIgnoredPathsLoaded(p)
	save := h.pageHit(h.shared("ui.save")).Bounds
	cancel := h.pageHit(h.shared("desktop.git.cancel")).Bounds
	var lastBounds gfx.Rect
	lastVisible := func() bool {
		for _, label := range h.driver.Snapshot().Labels {
			if strings.HasSuffix(label.Value, last) {
				lastBounds = label.Bounds
				return label.Bounds.Y >= 0 && label.Bounds.Y+label.Bounds.Height <= save.Y
			}
		}
		return false
	}
	if save.Y+save.Height > minWindowHeight || lastVisible() {
		t.Fatalf("expected a visible footer and an offscreen last rule, Save at %v", save)
	}
	h.scrollBuildOptionsToBottom()
	if !lastVisible() || h.pageHit(h.shared("ui.save")).Bounds != save || h.pageHit(h.shared("desktop.git.cancel")).Bounds != cancel {
		t.Fatalf("after scrolling, last rule at %v, Save at %v (was %v), Cancel at %v (was %v)", lastBounds, h.pageHit(h.shared("ui.save")).Bounds, save, h.pageHit(h.shared("desktop.git.cancel")).Bounds, cancel)
	}
	h.click(center(cancel))
	if p.build.options.open {
		t.Fatal("Cancel did not close the scrolled dialog")
	}

	// Open an instance form and use only the keyboard to reach and edit its option below the rules.
	h.app.openBuildOptions(p, p.selectedBuildInstance())
	h.settleUntil("the instance options", func() bool { return !p.build.options.loading && p.build.options.ignored.loaded })
	h.tabToBuildOption(p.build.options.scrollID)
	h.key(gfx.KeyEnd)
	h.tabToBuildOption(h.pageHit("Release Profile").ID)
	h.key(gfx.KeySpace)
	if !p.build.options.fields[0].flag {
		t.Fatal("Space did not select the offscreen option after scrolling to it")
	}
}

func (h *harness) tabToBuildOption(id gfx.ID) {
	h.t.Helper()
	for range len(h.driver.Snapshot().Hits) + 1 {
		if !id.IsZero() && h.driver.Snapshot().Focused == id {
			return
		}
		h.key(gfx.KeyTab)
	}
	h.t.Fatalf("Tab did not reach %v", id)
}

func TestBuildOptionsKeepFocusAtScrollEdge(t *testing.T) {
	// The last source wraps, while the preceding rules have a one-line source.
	longID := "dev." + strings.Repeat("example.", 15) + "last"
	h, p := openIgnoredPathsProject(t, "", ignoredPathsWithRules(func(groups []core.BuildPluginIgnoredPaths) []core.BuildPluginIgnoredPaths {
		for i := range 20 {
			group := groups[0]
			group.BuildSystemID = fmt.Sprintf("fixture-%d", i)
			group.DisplayName = group.BuildSystemID
			groups = append(groups, group)
		}
		groups[len(groups)-1].PluginID = longID
		return groups
	}))
	h.clickNamed(h.shared("desktop.build.ignoredPaths"))
	h.awaitIgnoredPathsLoaded(p)
	h.scrollBuildOptionsToBottom()

	const caption = "Defaults for fixture-19: snapshots/"
	rule := h.pageHit(caption)
	var viewport gfx.Rect
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.ID == p.build.options.scrollID {
			viewport = hit.Bounds
			break
		}
	}
	if viewport.Height == 0 {
		t.Fatal("missing rule viewport")
	}
	// Leave only the top two pixels of the last rule inside the viewport.
	at := center(viewport)
	if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: rule.Bounds.Y - (viewport.Bottom() - 2), Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if y := h.pageHit(caption).Bounds.Y; y <= viewport.Bottom()-5 || y >= viewport.Bottom() {
		t.Fatalf("rule top = %v, want it just inside viewport bottom %v", y, viewport.Bottom())
	}
	scroll := h.app.root.View.ScrollState(p.build.options.scrollID)
	height := scroll.Viewport
	h.tabToBuildOption(rule.ID)
	h.app.invalidator.Invalidate()
	h.settle()
	if scroll.Viewport != height {
		t.Fatalf("viewport height changed from %v to %v on focus", height, scroll.Viewport)
	}
	if h.driver.Snapshot().Focused != rule.ID || !h.showsWrapped(longID) {
		t.Fatal("the partially visible rule lost its focus or source after repaint")
	}
	h.key(gfx.KeyTab)
	if h.driver.Snapshot().Focused != h.pageHit(h.shared("desktop.git.cancel")).ID || h.showsWrapped(longID) {
		t.Fatal("Tab did not advance from the last rule to Cancel and clear its source")
	}
}

// Two plugins can each give default ignored paths for a build system of the same ID. Their rules
// are siblings in one paint, so the build system alone does not name a rule: each plugin's rule
// shows, and the window keeps painting.
func TestBuildOptionsShowTheRulesOfTwoPluginsForOneBuildSystem(t *testing.T) {
	h, p := openIgnoredPathsProject(t, "", ignoredPathsWithRules(func(groups []core.BuildPluginIgnoredPaths) []core.BuildPluginIgnoredPaths {
		group := groups[0]
		group.PluginID = "dev.lithe.test.second-ignored-paths"
		return append(groups, group)
	}))
	h.clickNamed(h.shared("desktop.build.ignoredPaths"))
	h.awaitIgnoredPathsLoaded(p)

	group := p.build.pluginIgnoredPaths[0]
	language := h.app.language()
	caption := i18n.SharedFormat(language, "desktop.build.ignoredPathsPlugin", map[string]string{
		"system": group.DisplayName, "patterns": strings.Join(group.Patterns, i18n.Shared(language, "desktop.buildSettings.listSeparator")),
	})
	rules := map[gfx.ID]bool{}
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == caption && !hit.IsLabel {
			rules[hit.ID] = true
		}
	}
	if len(rules) != 2 {
		t.Fatalf("rules for %q = %d, want one for each plugin", caption, len(rules))
	}
}

// The same folder can be linked for two build systems. Their rows are siblings in the Linked
// Projects section, so the folder alone does not name a row: each link keeps its own row and
// Unlink, and the window keeps painting.
func TestBuildOptionsListTheSameFolderLinkedForTwoBuildSystems(t *testing.T) {
	h, p := openIgnoredPathsProject(t, "", nil)
	h.clickNamed(h.shared("desktop.build.ignoredPaths"))
	h.awaitIgnoredPathsLoaded(p)
	p.build.options.localLinkedRoots = map[string][]string{
		"dev-first":  {"shared/module"},
		"dev-second": {"shared/module"},
	}
	h.app.invalidator.Invalidate()
	h.settle()
	h.scrollBuildOptionsToBottom()

	unlink := map[gfx.ID]bool{}
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == h.shared("desktop.build.unlinkAction") && !hit.IsLabel {
			unlink[hit.ID] = true
		}
	}
	if len(unlink) != 2 {
		t.Fatalf("Unlink buttons = %d, want one for each build system", len(unlink))
	}
}

// A build system's options open with the ignored paths above them, here the team file's list. A pattern
// Core refuses keeps the dialog open, names its line in the field and stores nothing.
func TestBuildOptionsNameTheLineOfARefusedIgnoredPath(t *testing.T) {
	h, p := openIgnoredPathsProject(t, `{"version":1,"systems":{},"ignoredPaths":["/tools"]}`, nil)
	if got := buildRoots(p); !slices.Equal(got, []string{".", ".claude/copy"}) {
		t.Fatalf("with the team's list the build systems are at %q", got)
	}

	h.clickNamed(h.instanceOptions(p))
	h.awaitIgnoredPathsLoaded(p)
	e := &p.build.options
	if selected := p.selectedBuildInstance(); selected == nil || e.instance != selected.ID || len(e.fields) != 1 || e.name != "Fixture Build" {
		t.Fatalf("the group's options opened instance %q named %q with %d fields", e.instance, e.name, len(e.fields))
	}
	team := i18n.SharedFormat(h.app.language(), "desktop.build.ignoredPathsTeam", map[string]string{"file": buildTeamOptionsFile})
	if e.ignored.text != "/tools" || !h.showsWrapped(team) {
		t.Fatalf("the field holds %q under %q, want the team's list", e.ignored.text, e.ignored.source)
	}

	h.typeIgnoredPaths(p, "/tools\n\n# note")
	h.clickNamed(h.shared("ui.save"))
	h.settleUntil("the refusal", func() bool { return !p.build.options.saving })
	want := i18n.SharedFormat(h.app.language(), "desktop.build.invalidIgnoredPath", map[string]string{"line": "3"})
	if e := &p.build.options; !e.open || e.failure != want || !h.showsWrapped(want) {
		t.Fatalf("the refused list left the dialog open %v with %q, want %q", e.open, e.failure, want)
	}
	if got := h.storedIgnoredPaths(p); got.Source != core.BuildIgnoredPathsTeam {
		t.Fatalf("the refused list stored %+v", got)
	}
}

type buildOptionResolutionGate struct {
	Kernel
	started chan struct{}
	release context.Context
}

func (g *buildOptionResolutionGate) ResolveBuildOptions(ctx context.Context, manifest json.RawMessage, systemID string, request core.BuildResolveOptionsRequest) (core.BuildResolvedOptions, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case g.started <- struct{}{}:
	case <-ctx.Done():
		return core.BuildResolvedOptions{}, ctx.Err()
	}
	select {
	case <-g.release.Done():
		return g.Kernel.ResolveBuildOptions(ctx, manifest, systemID, request)
	case <-ctx.Done():
		return core.BuildResolvedOptions{}, ctx.Err()
	}
}

func TestBuildOptionsWaitForResolutionBeforeEditAndSave(t *testing.T) {
	release, finishResolution := context.WithCancel(t.Context())
	defer finishResolution()
	gate := &buildOptionResolutionGate{
		Kernel: &testKernel{Client: core.NewClient()}, started: make(chan struct{}, 1), release: release,
	}
	h, p := openIgnoredPathsProject(t, "", gate)
	clickWithoutSettling := func(label string) {
		at := center(h.pageHit(label).Bounds)
		if err := h.driver.Click(at.X, at.Y); err != nil {
			t.Fatal(err)
		}
	}

	const option = "Release Profile"
	save := h.shared("ui.save")
	clickWithoutSettling(h.instanceOptions(p))
	awaitValueWithin(t, h, 5*time.Second, gate.started, "Build options resolution to start")

	// The frame paints the declared checkbox while Core is still resolving the editor.
	clickWithoutSettling(option)
	if hit := h.pageHit(option); !hit.Disabled || hit.Checked {
		t.Errorf("pending checkbox: disabled %v, checked %v; want disabled and unchecked", hit.Disabled, hit.Checked)
	}
	if !h.pageHit(save).Disabled {
		t.Error("Save is enabled while options are resolving")
	}
	if h.pageHit(h.shared("desktop.git.cancel")).Disabled {
		t.Error("Cancel is disabled while options are resolving")
	}
	clickWithoutSettling(save)
	if !p.build.options.open {
		t.Fatal("Save closed the dialog before resolution completed")
	}

	finishResolution()
	h.awaitIgnoredPathsLoaded(p)
	h.clickNamed(option)
	if hit := h.pageHit(option); hit.Disabled || !hit.Checked {
		t.Fatalf("resolved checkbox: disabled %v, checked %v; want enabled and checked", hit.Disabled, hit.Checked)
	}
	h.clickNamed(save)
	h.settleUntil("the saved dialog to close", func() bool { return !p.build.options.open })
	h.awaitBuildDetection(p)
	instance := p.selectedBuildInstance()
	if instance == nil {
		t.Fatal("the build instance was not detected again after saving")
	}
	if got := string(instance.Options["release"]); got != "true" {
		t.Fatalf("release option after saving and reloading = %q, want true", got)
	}
}

func TestWorkspaceBuildSettingsLinkOpensDetectedInstanceWithoutResettingDraft(t *testing.T) {
	h, p := openIgnoredPathsProject(t, "", nil)
	targets := h.app.workspaceBuildOptions(p)["fixture-ignored"]
	for _, target := range targets {
		if target.Root != "tools" {
			continue
		}
		target.Open()
		h.settleUntil("nested options loaded", func() bool {
			e := &p.build.options
			return e.open && !e.loading && e.instance == target.InstanceID && e.root == "tools" && len(e.fields) > 0
		})
		session := p.build.options.session
		target.Open()
		h.settle()
		if p.build.options.session != session {
			t.Fatal("clicking the settings link replaced the active options editor")
		}
		return
	}
	t.Fatal("no workspace settings link for the detected tools project")
}
