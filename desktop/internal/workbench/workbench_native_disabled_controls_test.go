package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

func syntheticLockedFormGeneratorPlugin(t *testing.T) pluginservice.GeneratorPlugin {
	t.Helper()
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion":    0,
		"id":               "dev.lithe.test.locked-form",
		"displayName":      "Locked Form Fixture",
		"version":          "1.0.0",
		"pluginAPIVersion": 0,
		"requires":         map[string]int{"projectGenerators": 0},
		"vendor":           map[string]string{"id": "org.example", "displayName": "Example", "signatureRequirement": "publisherPackage"},
		"permissions":      []string{"project.generate"},
		"activationEvents": []string{},
		"projectGenerators": []map[string]any{{
			"id":          "locked-form",
			"displayName": "Synthetic Locked Form",
			"description": "Synthetic generator covering every form control kind.",
			"section":     "generator",
			"requirements": []map[string]any{{
				"languageID": "synthetic-lang",
			}},
			"fields": []map[string]any{
				{"id": "pkg", "type": "text", "title": "Package", "default": "com.example"},
				{
					"id":    "build",
					"type":  "enum",
					"title": "Build System",
					"options": []map[string]any{
						{"value": "alpha", "title": "Alpha Builder"},
						{"value": "beta", "title": "Beta Builder"},
					},
				},
				{
					"id":           "edition",
					"type":         "enum",
					"title":        "Edition",
					"presentation": "segmented",
					"options": []map[string]any{
						{"value": "std", "title": "Standard"},
						{"value": "pro", "title": "Pro"},
					},
				},
				{
					"id":          "sample",
					"type":        "boolean",
					"title":       "Include Sample Code",
					"description": "Adds a starter file",
					"default":     true,
				},
				{
					"id":    "features",
					"type":  "multiSelect",
					"title": "Features",
					"options": []map[string]any{
						{"value": "opt_a", "title": "Feature A", "group": "Core"},
						{"value": "opt_b", "title": "Feature B", "group": "Core"},
					},
				},
				{
					"id":       "sdk",
					"type":     "tool",
					"title":    "Tool SDK",
					"tool":     "synthetic-sdk",
					"optional": false,
				},
			},
			"steps": []map[string]any{
				{"kind": "files", "source": "templates"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	templatesDir := filepath.Join(dir, "templates")
	if err := os.MkdirAll(templatesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(templatesDir, "README.md"), []byte("# Locked Form\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return pluginservice.GeneratorPlugin{
		PluginID: "dev.lithe.test.locked-form",
		Version:  "1.0.0",
		Path:     dir,
		Enabled:  true,
		Manifest: manifest,
	}
}

func offerLockedFormTools(h *harness) {
	h.app.projectToolLists = func(_ context.Context, tools []string) (map[string]toolList, error) {
		lists := make(map[string]toolList, len(tools))
		for _, tool := range tools {
			lists[tool] = toolList{Installations: []toolInstall{
				{ProjectToolInstallation: core.ProjectToolInstallation{Home: "/opt/synthetic-sdk-1", Executable: "/opt/synthetic-sdk-1/bin/sdk", Version: "1.0.0"}, Provider: "host:system"},
				{ProjectToolInstallation: core.ProjectToolInstallation{Home: "/opt/synthetic-sdk-2", Executable: "/opt/synthetic-sdk-2/bin/sdk", Version: "2.0.0"}, Provider: "host:system"},
			}}
		}
		return lists, nil
	}
}

// TestNewProjectLockedGeneratorFieldsUseNativeDisabledControls verifies that once a generator
// project directory is created on disk and the New Project modal stays open locked (n.created != ""),
// every generator field kind stays rendered as a native disabled Viva control (keeping human-readable
// labels, checkbox captions, and help buttons) and closes any open dropdown on transition (#1821).
func TestNewProjectLockedGeneratorFieldsUseNativeDisabledControls(t *testing.T) {
	parent := t.TempDir()
	h := newGeneratorHarness(t, &failingNewProjectGitKernel{&testKernel{Client: core.NewClient()}}, syntheticLockedFormGeneratorPlugin(t))
	offerLockedFormTools(h)

	h.openNewProjectSheet()
	h.chooseGenerator("Synthetic Locked Form", "dev.lithe.test.locked-form/locked-form")
	n := &h.app.newProject
	form := n.forms["dev.lithe.test.locked-form/locked-form"]
	if form == nil {
		t.Fatal("generator form not initialized")
	}

	n.parent = parent
	n.name = "locked-gen"
	n.git = true
	h.app.invalidator.Invalidate()
	h.awaitValidForm()

	lang := h.app.language()
	nameLabel := i18n.Shared(lang, "desktop.newProject.name")
	locationLabel := i18n.Shared(lang, "desktop.newProject.location")
	chooseLabel := i18n.Shared(lang, "desktop.newProject.choose")
	gitLabel := i18n.Shared(lang, "desktop.newProject.git")
	infoLabel := i18n.Shared(lang, "native.moreInformation")
	findPluginLabel := i18n.Shared(lang, "desktop.newProject.findPlugin")

	// Open the Build System dropdown while idle and lock the dialog on the next frame so the
	// transition-frame identity split must close the open popup immediately.
	h.clickNamed("Build System")
	h.settle()
	if _, ok := h.findPageHit("Beta Builder"); !ok {
		t.Fatal("expected Build System popup option \"Beta Builder\" to be open while idle")
	}

	h.app.post(func(a *App) {
		a.newProject.created = filepath.Join(parent, "locked-gen")
		a.newProject.err = i18n.Shared(lang, "desktop.newProject.gitFailed")
	})
	h.settle()

	if _, ok := h.findPageHit("Beta Builder"); ok {
		t.Fatal("open Build System select popup remained visible after locking")
	}

	pkgField := form.byID["pkg"]
	buildField := form.byID["build"]
	editionField := form.byID["edition"]
	sampleField := form.byID["sample"]
	featuresField := form.byID["features"]
	sdkField := form.byID["sdk"]

	assertClickedDisabledInputRejectsEdits(t, h, nameLabel, func() string { return n.name }, "locked-gen")
	assertClickedDisabledInputRejectsEdits(t, h, locationLabel, func() string { return n.parent }, parent)
	assertClickedDisabledInputRejectsEdits(t, h, "Package", func() string { return pkgField.text }, "com.example")

	if !h.pageHit(chooseLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while locked, want true", chooseLabel)
	}
	if hit := h.pageHit(gitLabel); hit.Role != gfx.RoleCheckbox || !hit.Disabled {
		t.Fatalf("%q hit = role %v disabled %v, want RoleCheckbox disabled=true", gitLabel, hit.Role, hit.Disabled)
	}
	h.sendClick(center(h.pageHit(gitLabel).Bounds))
	if !n.git {
		t.Fatal("clicking disabled Git checkbox toggled n.git")
	}

	buildHit := h.pageHit("Build System")
	if buildHit.Role != gfx.RoleCombobox || !buildHit.Disabled {
		t.Fatalf("Build System hit = role %v disabled %v, want RoleCombobox disabled=true", buildHit.Role, buildHit.Disabled)
	}
	if buildHit.Value != "Alpha Builder" {
		t.Fatalf("Build System value = %q, want human title %q", buildHit.Value, "Alpha Builder")
	}
	h.sendClick(center(buildHit.Bounds))
	if _, ok := h.findPageHit("Beta Builder"); ok {
		t.Fatal("clicking disabled Build System select opened its popup")
	}
	if buildField.text != "alpha" {
		t.Fatalf("build field mutated while locked: %q", buildField.text)
	}

	stdHit := h.pageHit("Standard")
	proHit := h.pageHit("Pro")
	if !stdHit.Disabled || !proHit.Disabled {
		t.Fatalf("segmented edition disabled = (std:%v pro:%v), want (true, true)", stdHit.Disabled, proHit.Disabled)
	}
	h.sendClick(center(proHit.Bounds))
	if editionField.text != "std" {
		t.Fatalf("edition field mutated while locked: %q", editionField.text)
	}

	sampleHit := h.pageHit("Include Sample Code")
	if sampleHit.Role != gfx.RoleCheckbox || !sampleHit.Disabled {
		t.Fatalf("Include Sample Code hit = role %v disabled %v, want RoleCheckbox disabled=true", sampleHit.Role, sampleHit.Disabled)
	}
	h.sendClick(center(sampleHit.Bounds))
	if !sampleField.flag {
		t.Fatal("clicking disabled boolean field toggled sampleField.flag")
	}
	if _, ok := h.findPageHit(infoLabel); !ok {
		t.Fatalf("boolean field help button %q disappeared while locked", infoLabel)
	}

	for _, opt := range []struct {
		value string
		title string
	}{
		{"opt_a", "Feature A"},
		{"opt_b", "Feature B"},
	} {
		hit := h.pageHit(opt.title)
		if hit.Role != gfx.RoleCheckbox || !hit.Disabled {
			t.Fatalf("multiSelect %q hit = role %v disabled %v, want RoleCheckbox disabled=true", opt.title, hit.Role, hit.Disabled)
		}
		h.sendClick(center(hit.Bounds))
		if featuresField.chosen[opt.value] != nil && *featuresField.chosen[opt.value] {
			t.Fatalf("clicking disabled multiSelect option %q mutated its state", opt.title)
		}
	}

	sdkHit := h.pageHit("Tool SDK")
	if sdkHit.Role != gfx.RoleCombobox || !sdkHit.Disabled {
		t.Fatalf("Tool SDK hit = role %v disabled %v, want RoleCombobox disabled=true", sdkHit.Role, sdkHit.Disabled)
	}
	wantSDK := sdkField.text
	h.sendClick(center(sdkHit.Bounds))
	if sdkField.text != wantSDK {
		t.Fatalf("tool SDK field mutated while locked: %q, want %q", sdkField.text, wantSDK)
	}

	if hit := h.pageHit(findPluginLabel); !hit.Disabled {
		t.Fatalf("%q button hit disabled = false while locked, want true", findPluginLabel)
	}
}

// TestMarkdownPageModeSwitchUsesNativeRadioBase verifies that the Markdown/HTML/SVG mode switch
// renders native Viva ui.RadioBase controls (exposing RoleRadio, Value, Checked, and Selected)
// and updates pageMode on pointer click (#1821 Item 2).
func TestMarkdownPageModeSwitchUsesNativeRadioBase(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	d := openMarkdown(t, h, "# Title\n\nBody.\n")
	if d == nil {
		t.Fatal("markdown document not opened")
	}

	lang := h.app.language()
	sourceLabel := i18n.Shared(lang, "editor.markdownSourceView")
	splitLabel := i18n.Shared(lang, "editor.markdownSplitView")
	previewLabel := i18n.Shared(lang, "editor.markdownPreviewView")

	assertModes := func(want pageMode) {
		t.Helper()
		for _, tc := range []struct {
			mode  pageMode
			label string
		}{
			{pageSource, sourceLabel},
			{pageSplit, splitLabel},
			{pageOnly, previewLabel},
		} {
			hit := h.pageHit(tc.label)
			chosen := tc.mode == want
			if hit.Role != gfx.RoleRadio {
				t.Fatalf("%q role = %v, want RoleRadio", tc.label, hit.Role)
			}
			if hit.Value != tc.label {
				t.Fatalf("%q value = %q, want %q (native RadioBase sets Value)", tc.label, hit.Value, tc.label)
			}
			if hit.Checked != chosen || hit.Selected != chosen {
				t.Fatalf("%q checked=%v selected=%v, want (%v, %v)", tc.label, hit.Checked, hit.Selected, chosen, chosen)
			}
		}
		if d.pageMode != want {
			t.Fatalf("d.pageMode = %d, want %d", d.pageMode, want)
		}
	}

	assertModes(pageSplit)
	h.clickNamed(previewLabel)
	assertModes(pageOnly)
	h.clickNamed(sourceLabel)
	assertModes(pageSource)
	h.clickNamed(splitLabel)
	assertModes(pageSplit)
}

type blockingMultiGitRemotesKernel struct {
	*gitKernel
	listGate  atomic.Pointer[blockingGate]
	editGate  atomic.Pointer[blockingGate]
	listCalls atomic.Int32
	editCalls atomic.Int32
	editErr   error
}

func (k *blockingMultiGitRemotesKernel) GitRemotes(ctx context.Context, root string) ([]core.GitRemote, error) {
	k.listCalls.Add(1)
	if gate := k.listGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return nil, err
		}
	}
	return k.gitKernel.GitRemotes(ctx, root)
}

func (k *blockingMultiGitRemotesKernel) GitSetRemoteURLs(ctx context.Context, root, name string, urls, pushURLs []string) error {
	k.editCalls.Add(1)
	if gate := k.editGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return err
		}
	}
	if k.editErr != nil {
		return k.editErr
	}
	return k.gitKernel.GitSetRemoteURLs(ctx, root, name, urls, pushURLs)
}

// TestGitRemotesListAndFormBusyGuards verifies that Manage Remotes disables and closes any open
// repository dropdown while loading, ignores double-click/form open while loading, and guards
// URL list mutations while running or non-editable (#1821).
func TestGitRemotesListAndFormBusyGuards(t *testing.T) {
	requireTestGit(t)
	parent := newWorkspaceFolder(t, "alpha", "beta")
	for _, name := range []string{"alpha", "beta"} {
		gitRun(t, filepath.Join(parent, name), "remote", "add", "origin", "https://example.invalid/"+name)
	}
	kernel := &blockingMultiGitRemotesKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		editErr:   errors.New("remote url update blocked"),
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openWorkspaceFolder(parent)
	s := &p.remotes

	h.app.openGitRemotes(p, surfacePalette)
	h.settleUntil("initial remotes loaded", func() bool { return !s.loading && len(s.remotes) == 1 })

	findOption := func(label string) (gfx.Hit, bool) {
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == label && hit.Role == gfx.RoleOption && !hit.Offscreen {
				return hit, true
			}
		}
		return gfx.Hit{}, false
	}

	repoLabel := h.app.text.Sync.Pull.Repository
	h.clickNamed(repoLabel)
	h.settle()
	if _, ok := findOption("beta"); !ok {
		t.Fatal("expected repository dropdown option \"beta\" to be open while idle")
	}

	listGate := newBlockingGate(t)
	kernel.listGate.Store(listGate)
	h.app.post(func(a *App) { a.loadGitRemotes(p, "") })
	pumpBusyFrame(t, h)
	listGate.AwaitStarted(t, "GitRemotes reload")
	pumpBusyFrame(t, h)

	if hit, ok := findOption("beta"); ok {
		t.Fatalf("open repository dropdown option remained visible while loading: %+v", hit)
	}
	repoHit := h.pageHit(repoLabel)
	if !repoHit.Disabled {
		t.Fatalf("repository select disabled = false while loading, want true")
	}

	callsWhileLoading := kernel.listCalls.Load()
	h.app.post(func(a *App) { a.selectGitRemotesRepository(p, 1) })
	pumpBusyFrame(t, h)
	if s.repo != 0 || kernel.listCalls.Load() != callsWhileLoading {
		t.Fatalf("selectGitRemotesRepository mutated state while loading: repo=%d calls=%d want %d", s.repo, kernel.listCalls.Load(), callsWhileLoading)
	}

	// Double-clicking a loaded remote row or calling openGitRemoteForm while loading must be ignored.
	lang := h.app.language()
	addLabel := i18n.Shared(lang, "desktop.gitRemotes.add")
	editLabel := i18n.Shared(lang, "desktop.gitRemotes.edit")
	removeLabel := i18n.Shared(lang, "desktop.gitRemotes.remove")
	trackingLabel := i18n.Shared(lang, "desktop.git.branchTracking")
	for _, label := range []string{addLabel, editLabel, removeLabel, trackingLabel} {
		if !h.pageHit(label).Disabled {
			t.Fatalf("%q disabled = false while loading, want true", label)
		}
	}
	addHit := h.pageHit(addLabel)
	rowPoint := gfx.Point{X: addHit.Bounds.X + 40, Y: addHit.Bounds.Y + addHit.Bounds.Height + 6 + 4 + gitRemoteRowHeight/2}
	h.sendClick(rowPoint)
	h.sendClick(rowPoint)
	pumpBusyFrame(t, h)
	h.app.post(func(a *App) { a.openGitRemoteForm(p, gitRemoteEditForm) })
	pumpBusyFrame(t, h)
	if s.form != gitRemoteNoForm {
		t.Fatalf("form opened while loading: %v", s.form)
	}

	kernel.listGate.Store(nil)
	listGate.Release()
	h.await("remotes reload finished", func() bool { return !s.loading })
	h.settle()

	// Verify URL add/move mutations are refused while a form write is running and when non-editable.
	h.app.post(func(a *App) { a.openGitRemoteForm(p, gitRemoteEditForm) })
	h.redraw()
	if s.form != gitRemoteEditForm || !s.urlsEditable() || len(s.urls) != 1 {
		t.Fatalf("unexpected edit form state: form=%v editable=%v urls=%d", s.form, s.urlsEditable(), len(s.urls))
	}
	s.urls[0].field.SetText("https://example.invalid/alpha-updated")
	editGate := newBlockingGate(t)
	kernel.editGate.Store(editGate)
	h.app.post(func(a *App) { a.submitGitRemoteForm(p) })
	pumpBusyFrame(t, h)
	editGate.AwaitStarted(t, "GitSetRemoteURLs")
	pumpBusyFrame(t, h)

	s.addGitRemoteURL(false)
	s.addGitRemoteURL(true)
	if len(s.urls) != 1 || len(s.pushURLs) != 0 {
		t.Fatalf("URL lists mutated while running: urls=%d pushURLs=%d", len(s.urls), len(s.pushURLs))
	}
	s.moveGitRemoteURL(false, 0, 0)
	if len(s.urls) != 1 {
		t.Fatalf("fetch URL removed while running: urls=%d", len(s.urls))
	}

	kernel.editGate.Store(nil)
	editGate.Release()
	h.await("edit form error settled", func() bool { return !s.running })
	h.settle()

	s.target.Editable = false
	s.addGitRemoteURL(false)
	s.moveGitRemoteURL(false, 0, 0)
	if len(s.urls) != 1 {
		t.Fatalf("non-editable URL list mutated: urls=%d", len(s.urls))
	}

	// Once idle and editable, switching repositories works normally.
	h.app.post(func(a *App) { a.closeGitRemoteForm(p) })
	h.settle()
	h.clickNamed(repoLabel)
	h.clickNamed("beta")
	h.settleUntil("switched to beta", func() bool {
		return !s.loading && s.repo == 1 && len(s.remotes) == 1 && s.remotes[0].URL == "https://example.invalid/beta"
	})
}

type blockingMultiGitReflogKernel struct {
	*gitKernel
	gate  atomic.Pointer[blockingGate]
	calls atomic.Int32
}

func (k *blockingMultiGitReflogKernel) GitReflog(ctx context.Context, root string, limit int) (core.GitReflog, error) {
	k.calls.Add(1)
	if gate := k.gate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.GitReflog{}, err
		}
	}
	return k.gitKernel.GitReflog(ctx, root, limit)
}

// TestGitReflogBusyClosesOpenRepoSelectAndBlocksReloadReentry verifies that Reflog closes an open
// repository dropdown when loading starts, disables lostOnly via a separate identity, and ignores
// duplicate loadGitReflog calls while already loading (#1821).
func TestGitReflogBusyClosesOpenRepoSelectAndBlocksReloadReentry(t *testing.T) {
	requireTestGit(t)
	parent := newWorkspaceFolder(t, "alpha", "beta")
	kernel := &blockingMultiGitReflogKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	p := h.openWorkspaceFolder(parent)
	s := &p.reflog

	h.app.openGitReflog(p, surfacePalette)
	h.await("initial reflog loaded", func() bool { return !s.loading && s.open })
	if got := kernel.calls.Load(); got != 1 {
		t.Fatalf("initial GitReflog calls = %d, want 1", got)
	}

	findOption := func(label string) (gfx.Hit, bool) {
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == label && hit.Role == gfx.RoleOption && !hit.Offscreen {
				return hit, true
			}
		}
		return gfx.Hit{}, false
	}

	repoLabel := h.app.text.Sync.Pull.Repository
	lostLabel := i18n.SharedFormat(h.app.language(), "desktop.gitReflog.lostOnly", map[string]string{"count": "0"})
	h.clickNamed(repoLabel)
	h.settle()
	if _, ok := findOption("beta"); !ok {
		t.Fatal("expected Reflog repository dropdown option \"beta\" to be open while idle")
	}

	gate := newBlockingGate(t)
	kernel.gate.Store(gate)
	h.app.post(func(a *App) { a.loadGitReflog(p) })
	pumpBusyFrame(t, h)
	gate.AwaitStarted(t, "GitReflog reload")
	pumpBusyFrame(t, h)

	if hit, ok := findOption("beta"); ok {
		t.Fatalf("open Reflog repository dropdown option remained visible while loading: %+v", hit)
	}
	if !h.pageHit(repoLabel).Disabled {
		t.Fatal("Reflog repository select disabled = false while loading, want true")
	}
	lostHit := h.pageHit(lostLabel)
	if lostHit.Role != gfx.RoleCheckbox || !lostHit.Disabled {
		t.Fatalf("lostOnly hit = role %v disabled %v, want RoleCheckbox disabled=true", lostHit.Role, lostHit.Disabled)
	}
	h.sendClick(center(lostHit.Bounds))
	if s.lostOnly {
		t.Fatal("clicking disabled lostOnly checkbox toggled s.lostOnly")
	}

	callsBefore := kernel.calls.Load()
	h.app.post(func(a *App) { a.loadGitReflog(p) })
	pumpBusyFrame(t, h)
	if got := kernel.calls.Load(); got != callsBefore {
		t.Fatalf("overlapping loadGitReflog dispatched RPC: got %d, want %d", got, callsBefore)
	}

	kernel.gate.Store(nil)
	gate.Release()
	h.await("reflog reload finished", func() bool { return !s.loading })
	h.settle()

	// Normal interactions recover after loading ends.
	h.clickNamed(lostLabel)
	if !s.lostOnly {
		t.Fatal("lostOnly did not toggle after reload finished")
	}
	h.clickNamed(repoLabel)
	h.clickNamed("beta")
	h.await("switched reflog repository", func() bool { return !s.loading && s.repo == 1 })
}
