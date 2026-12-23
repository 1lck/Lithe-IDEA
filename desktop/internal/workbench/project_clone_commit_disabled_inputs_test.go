package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

func awaitSignal(t testing.TB, what string, ch <-chan struct{}) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatalf("timed out after 5s waiting for %s", what)
	}
}

type slowCancelNewProjectKernel struct {
	*testKernel
	started   chan struct{}
	release   chan struct{}
	startOnce sync.Once
	relOnce   sync.Once
}

func newSlowCancelNewProjectKernel() *slowCancelNewProjectKernel {
	return &slowCancelNewProjectKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		started:    make(chan struct{}),
		release:    make(chan struct{}),
	}
}

func (k *slowCancelNewProjectKernel) CheckProjectName(ctx context.Context, name string) (core.ProjectNameProblem, error) {
	if name == "busy-empty" {
		k.startOnce.Do(func() { close(k.started) })
		<-k.release
		return "", context.Canceled
	}
	return k.testKernel.CheckProjectName(ctx, name)
}

func (k *slowCancelNewProjectKernel) finish() {
	k.relOnce.Do(func() { close(k.release) })
}

type slowCancelCloneKernel struct {
	*testKernel
	started    chan struct{}
	cancelled  chan struct{}
	release    chan struct{}
	startOnce  sync.Once
	cancelOnce sync.Once
	relOnce    sync.Once
}

func newSlowCancelCloneKernel() *slowCancelCloneKernel {
	return &slowCancelCloneKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		started:    make(chan struct{}),
		cancelled:  make(chan struct{}),
		release:    make(chan struct{}),
	}
}

func (k *slowCancelCloneKernel) GitClone(ctx context.Context, _, _, _ string) error {
	k.startOnce.Do(func() { close(k.started) })
	select {
	case <-ctx.Done():
		k.cancelOnce.Do(func() { close(k.cancelled) })
		<-k.release
		return ctx.Err()
	case <-k.release:
		return context.Canceled
	}
}

func (k *slowCancelCloneKernel) finish() {
	k.relOnce.Do(func() { close(k.release) })
}

type reviewTargetBlockingCommitKernel struct {
	*realGitStatusKernel
	gate     atomic.Pointer[blockingGate]
	calls    atomic.Int32
	repoRoot string
}

func newReviewTargetBlockingCommitKernel(root string) *reviewTargetBlockingCommitKernel {
	return &reviewTargetBlockingCommitKernel{realGitStatusKernel: newRealGitStatusKernel(), repoRoot: root}
}

func (k *reviewTargetBlockingCommitKernel) WorkspaceCommitPrepare(ctx context.Context, request core.WorkspaceCommitRequest) (core.WorkspaceCommitPreparation, error) {
	call := k.calls.Add(1)
	if gate := k.gate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.WorkspaceCommitPreparation{}, err
		}
		return core.WorkspaceCommitPreparation{}, errors.New("prepare stopped for test")
	}
	if call == 1 {
		var session core.WorkspaceCommitSession
		raw := `{
			"plan": {
				"message": "` + request.Message + `",
				"amend": false,
				"push": true,
				"isRetry": false,
				"orderedIds": ["."],
				"repositories": [{"id": ".", "root": ` + jsonString(k.repoRoot) + `}],
				"states": {".": {"branch": "refs/heads/feature", "head": "1234567890", "stagedPaths": ["changed.txt"], "conflictedPaths": []}}
			},
			"results": {},
			"blocked": [],
			"commandFailed": false,
			"finished": false,
			"succeeded": false,
			"canRetry": false
		}`
		if err := json.Unmarshal([]byte(raw), &session); err != nil {
			return core.WorkspaceCommitPreparation{}, err
		}
		return core.WorkspaceCommitPreparation{
			Session:              session,
			RequiresConfirmation: true,
			PushTargetQuestions: []core.PushTargetQuestion{
				{
					RepositoryID:   commitRepositoryID,
					LocalBranch:    "feature",
					Remote:         "origin",
					Upstream:       "origin/release",
					UpstreamBranch: "release",
				},
			},
		}, nil
	}
	return core.WorkspaceCommitPreparation{}, errors.New("unexpected prepare call")
}

func jsonString(value string) string {
	b, _ := json.Marshal(value)
	return string(b)
}

// syntheticRequirementGeneratorPlugin returns a synthetic generator plugin whose active
// requirement shows the "Find in Marketplace" button, avoiding any dependency on a concrete plugin.
func syntheticRequirementGeneratorPlugin(t *testing.T) pluginservice.GeneratorPlugin {
	t.Helper()
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion":    0,
		"id":               "dev.lithe.test.reqgen",
		"displayName":      "ReqGen",
		"version":          "1.0.0",
		"pluginAPIVersion": 0,
		"requires":         map[string]int{"projectGenerators": 0},
		"vendor":           map[string]string{"id": "org.example", "displayName": "Example", "signatureRequirement": "publisherPackage"},
		"permissions":      []string{"project.generate"},
		"activationEvents": []string{},
		"projectGenerators": []map[string]any{{
			"id":          "reqgen",
			"displayName": "Synthetic ReqGen",
			"description": "Synthetic generator with a missing capability notice.",
			"section":     "generator",
			"requirements": []map[string]any{{
				"languageID": "synthetic-lang",
			}},
			"fields": []map[string]any{
				{"id": "note", "type": "text", "title": "Note", "default": "demo"},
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
	if err := os.WriteFile(filepath.Join(templatesDir, "README.md"), []byte("# Demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return pluginservice.GeneratorPlugin{
		PluginID: "dev.lithe.test.reqgen",
		Version:  "1.0.0",
		Path:     dir,
		Enabled:  true,
		Manifest: manifest,
	}
}

// TestNewProjectSidebarAndCancellingLockedWhileBusyOrCreated verifies that New Project locks
// its sidebar search, clear-search action, generator list selection, marketplace link, requirement
// notices, and modal dismissal/NoClose while creating or cancelling, as well as sidebar controls
// when a created folder locks the dialog (#1821 Item 1).
func TestNewProjectSidebarAndCancellingLockedWhileBusyOrCreated(t *testing.T) {
	t.Run("busy_and_cancelling", func(t *testing.T) {
		kernel := newSlowCancelNewProjectKernel()
		h := newGeneratorHarness(t, kernel, syntheticRequirementGeneratorPlugin(t))
		t.Cleanup(kernel.finish)
		log := &treeRecordingLog{}
		h.app.logSink = log
		t.Cleanup(func() { h.app.logSink = nil })

		h.openNewProjectSheet()
		n := &h.app.newProject
		lang := h.app.language()
		searchLabel := i18n.Shared(lang, "search.search")
		clearSearchLabel := i18n.Shared(lang, "native.clearSearch")
		marketplaceLabel := i18n.Shared(lang, "native.getMoreLanguagesAndFrameworksFromPlugins")
		createLabel := i18n.Shared(lang, "desktop.newProject.create")
		cancelLabel := i18n.Shared(lang, "desktop.newProject.cancel")
		const dialogCloseLabel = "Close dialog"

		parent := t.TempDir()
		n.parent = parent
		n.name = "busy-precheck"
		h.app.invalidator.Invalidate()
		h.settle()
		h.await("checkFx ready", func() bool {
			return n.checked && n.check.key == n.parent+"\x00"+n.name && !h.pageHit(createLabel).Disabled
		})

		h.sendClick(center(h.pageHit(searchLabel).Bounds))
		if err := h.driver.Type("Project"); err != nil {
			t.Fatalf("typing initial sidebar search: %v", err)
		}
		h.settle()
		if n.search != "Project" {
			t.Fatalf("sidebar search while idle = %q, want Project", n.search)
		}
		searchFocusID := h.driver.Snapshot().Focused
		if searchFocusID != h.pageHit(searchLabel).ID {
			t.Fatalf("focused ID = %v, want search field %v", searchFocusID, h.pageHit(searchLabel).ID)
		}

		// Keep a non-empty search text to verify Clear search stays locked while busy, while
		// holding checkFx on "busy-precheck" and invoking submitNewProject once name is "busy-empty".
		n.name = "busy-empty"
		n.visible = nil
		h.app.submitNewProject()
		awaitSignal(t, "CheckProjectName", kernel.started)
		pumpBusyFrame(t, h)
		if !n.open || !n.busy || n.cancelling {
			t.Fatalf("state while creating = open:%v busy:%v cancelling:%v, want open && busy && !cancelling", n.open, n.busy, n.cancelling)
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, searchLabel, searchFocusID, func() string { return n.search }, "Project")
		if clearHit, ok := h.findPageHit(clearSearchLabel); ok {
			h.sendClick(center(clearHit.Bounds))
			if n.search != "Project" {
				t.Fatalf("Clear search mutated n.search while busy: %q", n.search)
			}
		}

		genRow := h.pageHit("Synthetic ReqGen")
		if !genRow.Disabled {
			t.Fatalf("sidebar row Synthetic ReqGen hit disabled = false while busy, want true")
		}
		h.sendClick(center(genRow.Bounds))
		if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
			t.Fatalf("sending KeyDown while busy: %v", err)
		}
		if n.choice != emptyProjectKey {
			t.Fatalf("sidebar selection changed while busy: got %q, want %q", n.choice, emptyProjectKey)
		}

		linkHit := h.pageHit(marketplaceLabel)
		if !linkHit.Disabled {
			t.Fatalf("marketplace link hit disabled = false while busy, want true")
		}
		h.sendClick(center(linkHit.Bounds))
		log.mu.Lock()
		for _, event := range log.events {
			if event.Event == "app.action.performed" && event.Fields["action"] == "settings.open" {
				log.mu.Unlock()
				t.Fatal("clicking disabled marketplace link while busy opened plugin settings")
			}
		}
		log.mu.Unlock()

		// Choose directory guard while busy must be a no-op without consuming queued picker answers.
		if err := h.driver.QueueOpenDirectory(t.TempDir(), nil); err != nil {
			t.Fatal(err)
		}
		h.app.chooseNewProjectParent()
		pumpBusyFrame(t, h)
		if n.parent != parent {
			t.Fatalf("chooseNewProjectParent changed n.parent while busy: got %q, want %q", n.parent, parent)
		}

		// Trigger Cancel -> cancelling == true while worker is still blocked.
		h.sendClick(center(h.pageHit(cancelLabel).Bounds))
		pumpBusyFrame(t, h)
		if !n.open || !n.busy || !n.cancelling {
			t.Fatalf("state while cancelling = open:%v busy:%v cancelling:%v, want open && busy && cancelling", n.open, n.busy, n.cancelling)
		}
		if cancelHit := h.pageHit(cancelLabel); !cancelHit.Disabled {
			t.Fatalf("Cancel button disabled = false while cancelling, want true")
		}
		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while cancelling new project")
		}
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("sending Escape while cancelling: %v", err)
		}
		pumpBusyFrame(t, h)
		if !n.open || !n.busy || !n.cancelling {
			t.Fatalf("Escape dismissed modal while cancelling: open:%v busy:%v cancelling:%v", n.open, n.busy, n.cancelling)
		}

		kernel.finish()
		h.await("new project closed after cancellation", func() bool { return !n.open && !n.busy })
	})

	t.Run("created_locked_generator_and_sidebar", func(t *testing.T) {
		parent := t.TempDir()
		h := newGeneratorHarness(t, &failingNewProjectGitKernel{&testKernel{Client: core.NewClient()}}, syntheticRequirementGeneratorPlugin(t))
		log := &treeRecordingLog{}
		h.app.logSink = log
		t.Cleanup(func() { h.app.logSink = nil })

		h.openNewProjectSheet()
		h.chooseGenerator("Synthetic ReqGen", "dev.lithe.test.reqgen/reqgen")
		n := &h.app.newProject
		lang := h.app.language()
		searchLabel := i18n.Shared(lang, "search.search")
		clearSearchLabel := i18n.Shared(lang, "native.clearSearch")
		marketplaceLabel := i18n.Shared(lang, "native.getMoreLanguagesAndFrameworksFromPlugins")
		findPluginLabel := i18n.Shared(lang, "desktop.newProject.findPlugin")
		nameLabel := i18n.Shared(lang, "desktop.newProject.name")
		createLabel := i18n.Shared(lang, "desktop.newProject.create")

		n.search = "Req"
		n.parent = parent
		n.name = ""
		n.git = true
		h.app.invalidator.Invalidate()
		h.settle()
		h.await("sidebar search filtered to Synthetic ReqGen", func() bool {
			_, hasEmpty := h.findPageHit("Empty Project")
			return n.visible != nil && !hasEmpty
		})

		h.sendClick(center(h.pageHit(nameLabel).Bounds))
		if err := h.driver.Type("locked-reqgen"); err != nil {
			t.Fatalf("typing generator project name: %v", err)
		}
		h.awaitValidForm()

		h.clickNamed(createLabel)
		h.await("created locked state", func() bool { return !n.busy && n.created != "" })
		wantChoice := n.choice
		wantErr := n.err

		// Restore visible rows in state to verify sidebar row clicks cannot switch away from locked created folder.
		n.visible = nil
		h.app.invalidator.Invalidate()
		h.settle()

		assertClickedDisabledInputRejectsEdits(t, h, searchLabel, func() string { return n.search }, "Req")
		if clearHit, ok := h.findPageHit(clearSearchLabel); ok {
			h.sendClick(center(clearHit.Bounds))
			if n.search != "Req" {
				t.Fatalf("Clear search mutated n.search while created-locked: %q", n.search)
			}
		}

		emptyRow := h.pageHit("Empty Project")
		if !emptyRow.Disabled {
			t.Fatal("sidebar row Empty Project hit disabled = false while created-locked, want true")
		}
		h.sendClick(center(emptyRow.Bounds))
		if n.choice != wantChoice || n.err != wantErr {
			t.Fatalf("clicking disabled row while created-locked changed choice=%q err=%q, want choice=%q err=%q", n.choice, n.err, wantChoice, wantErr)
		}

		findHit := h.pageHit(findPluginLabel)
		if !findHit.Disabled {
			t.Fatalf("%q requirement button disabled = false while created-locked, want true", findPluginLabel)
		}
		h.sendClick(center(findHit.Bounds))

		linkHit := h.pageHit(marketplaceLabel)
		if !linkHit.Disabled {
			t.Fatalf("%q link disabled = false while created-locked, want true", marketplaceLabel)
		}
		h.sendClick(center(linkHit.Bounds))

		log.mu.Lock()
		for _, event := range log.events {
			if event.Event == "app.action.performed" && event.Fields["action"] == "settings.open" {
				log.mu.Unlock()
				t.Fatal("clicking disabled requirement/marketplace controls while created-locked opened settings")
			}
		}
		log.mu.Unlock()
	})
}

// TestCloneModalNoCloseAndGuardedWhileCancelling verifies that Clone Repository hides the modal
// Close dialog button, blocks Escape dismissal, disables Cancel while cancelling, and rejects
// chooseCloneParent calls while busy (#1821 Item 1).
func TestCloneModalNoCloseAndGuardedWhileCancelling(t *testing.T) {
	kernel := newSlowCancelCloneKernel()
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	t.Cleanup(kernel.finish)
	lang := h.app.language()
	parentDir := t.TempDir()
	chooseLabel := i18n.Shared(lang, "desktop.clone.choose")
	submitLabel := i18n.Shared(lang, "desktop.clone.submit")
	cancelLabel := i18n.Shared(lang, "desktop.clone.cancel")
	const dialogCloseLabel = "Close dialog"

	h.app.openClone(surfaceButton)
	h.app.clone.source.SetText("https://example.invalid/repo.git")
	h.app.clone.parent.SetText(parentDir)
	h.app.clone.name.SetText("demo")
	h.app.invalidator.Invalidate()
	h.settle()

	if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
		t.Fatal("expected Close dialog button while clone dialog is idle")
	}

	h.sendClick(center(h.pageHit(submitLabel).Bounds))
	awaitSignal(t, "GitClone", kernel.started)
	pumpBusyFrame(t, h)
	if !h.app.clone.open || !h.app.clone.busy || h.app.clone.cancelling {
		t.Fatalf("clone state while busy = open:%v busy:%v cancelling:%v", h.app.clone.open, h.app.clone.busy, h.app.clone.cancelling)
	}
	if !h.pageHit(chooseLabel).Disabled {
		t.Fatalf("%q button disabled = false while busy, want true", chooseLabel)
	}
	if err := h.driver.QueueOpenDirectory(t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	h.app.chooseCloneParent()
	pumpBusyFrame(t, h)
	if got := h.app.clone.parent.Text(); got != parentDir {
		t.Fatalf("chooseCloneParent changed parent while busy: got %q, want %q", got, parentDir)
	}

	// Cancel enters cancelling state: Cancel button disabled, NoClose hides Close dialog, Escape blocked.
	h.sendClick(center(h.pageHit(cancelLabel).Bounds))
	awaitSignal(t, "GitClone context cancelled", kernel.cancelled)
	pumpBusyFrame(t, h)
	if !h.app.clone.open || !h.app.clone.busy || !h.app.clone.cancelling {
		t.Fatalf("clone state while cancelling = open:%v busy:%v cancelling:%v, want all true", h.app.clone.open, h.app.clone.busy, h.app.clone.cancelling)
	}
	if !h.pageHit(cancelLabel).Disabled {
		t.Fatalf("%q button disabled = false while cancelling, want true", cancelLabel)
	}
	if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
		t.Fatal("Close dialog button shown while clone is cancelling")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("sending Escape while cancelling clone: %v", err)
	}
	pumpBusyFrame(t, h)
	if !h.app.clone.open || !h.app.clone.busy || !h.app.clone.cancelling {
		t.Fatalf("Escape closed or cleared cancelling clone: open:%v busy:%v cancelling:%v", h.app.clone.open, h.app.clone.busy, h.app.clone.cancelling)
	}

	kernel.finish()
	h.await("clone closed after cancellation", func() bool { return !h.app.clone.open && !h.app.clone.busy })
	if h.app.project != nil {
		t.Fatal("cancelled clone opened a project")
	}
}

// TestCommitReviewAndResultsLockedWhileBusy verifies that the Commit Review modal disables
// Cancel, push target choice buttons, and modal close/Escape while confirmReview is in flight,
// and that Commit Results disables Dismiss while retryCommit is in flight (#1821 Item 1).
func TestCommitReviewAndResultsLockedWhileBusy(t *testing.T) {
	t.Run("review_modal", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := newReviewTargetBlockingCommitKernel(dir)
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		p := h.openCommit(dir)
		h.stageAll(p)
		p.commit.editor.Insert("Commit with push target")
		h.settle()

		target := p.projectCommit()
		h.app.prepareCommit(p, target, h.app.commitRequest(target, true), true)
		h.await("commit review modal", func() bool { return !p.commit.busy && p.commit.review != nil })

		tc := h.app.text.Commit
		publishLabel := tc.PublishTo("origin", "feature")
		upstreamLabel := tc.PushTo("origin/release")
		const dialogCloseLabel = "Close dialog"

		if _, hasClose := h.findPageHit(dialogCloseLabel); !hasClose {
			t.Fatal("expected Close dialog button while commit review is idle")
		}
		h.sendClick(center(h.pageHit(publishLabel).Bounds))
		if got := p.commit.review.choices[commitRepositoryID]; got != core.PushTargetPublish {
			t.Fatalf("selected push target = %q, want %q", got, core.PushTargetPublish)
		}

		gate := newBlockingGate(t)
		kernel.gate.Store(gate)
		h.sendClick(center(h.pageHit(tc.CommitAndPush).Bounds))
		gate.AwaitStarted(t, "WorkspaceCommitPrepare confirmReview")
		pumpBusyFrame(t, h)
		if !p.commit.busy || p.commit.review == nil {
			t.Fatalf("commit review while busy = busy:%v review:%v, want busy && review!=nil", p.commit.busy, p.commit.review != nil)
		}

		if _, hasClose := h.findPageHit(dialogCloseLabel); hasClose {
			t.Fatal("Close dialog button shown while commit review confirmation is busy")
		}
		cancelHit := h.pageHit(tc.Cancel)
		if !cancelHit.Disabled {
			t.Fatalf("%q button disabled = false while busy, want true", tc.Cancel)
		}
		h.sendClick(center(cancelHit.Bounds))
		if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
			t.Fatalf("sending Escape while commit review busy: %v", err)
		}
		pumpBusyFrame(t, h)
		if p.commit.review == nil {
			t.Fatal("commit review was dismissed while confirmReview was busy")
		}

		for _, label := range []string{publishLabel, upstreamLabel} {
			hit := h.pageHit(label)
			if !hit.Disabled {
				t.Fatalf("push target button %q disabled = false while busy, want true", label)
			}
		}
		h.sendClick(center(h.pageHit(upstreamLabel).Bounds))
		if got := p.commit.review.choices[commitRepositoryID]; got != core.PushTargetPublish {
			t.Fatalf("clicking disabled push target mutated choice to %q, want %q", got, core.PushTargetPublish)
		}

		kernel.gate.Store(nil)
		gate.Release()
		h.await("commit review finished", func() bool { return !p.commit.busy })
	})

	t.Run("results_dismiss_while_retrying", func(t *testing.T) {
		dir := newTestRepository(t)
		kernel := newReviewTargetBlockingCommitKernel(dir)
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		p := h.openCommit(dir)

		var session core.WorkspaceCommitSession
		raw := `{
			"plan": {
				"message": "Partial commit",
				"amend": false,
				"push": false,
				"isRetry": false,
				"orderedIds": ["."],
				"repositories": [{"id": ".", "root": ` + jsonString(dir) + `}],
				"states": {".": {"branch": "refs/heads/main", "head": "1234567890", "stagedPaths": ["changed.txt"], "conflictedPaths": []}}
			},
			"results": {".": {"committed": false, "pushed": false, "status": "failed", "detail": "hook failed"}},
			"blocked": [],
			"commandFailed": true,
			"finished": true,
			"succeeded": false,
			"canRetry": true
		}`
		if err := json.Unmarshal([]byte(raw), &session); err != nil {
			t.Fatal(err)
		}
		p.commit.attempt = &session
		h.app.invalidator.Invalidate()
		h.settle()

		tc := h.app.text.Commit
		if hit := h.pageHit(tc.Dismiss); hit.Disabled {
			t.Fatal("Dismiss button disabled while idle")
		}

		gate := newBlockingGate(t)
		kernel.gate.Store(gate)
		h.sendClick(center(h.pageHit(tc.Retry).Bounds))
		gate.AwaitStarted(t, "WorkspaceCommitPrepare retryCommit")
		pumpBusyFrame(t, h)
		if !p.commit.busy || p.commit.attempt == nil {
			t.Fatalf("retry state = busy:%v attempt:%v, want busy && attempt!=nil", p.commit.busy, p.commit.attempt != nil)
		}

		dismissHit := h.pageHit(tc.Dismiss)
		if !dismissHit.Disabled {
			t.Fatalf("%q button disabled = false while retryCommit is busy, want true", tc.Dismiss)
		}
		h.sendClick(center(dismissHit.Bounds))
		pumpBusyFrame(t, h)
		if p.commit.attempt == nil {
			t.Fatal("Dismiss cleared commit attempt while retryCommit was busy")
		}

		kernel.gate.Store(nil)
		gate.Release()
		h.await("retryCommit settled", func() bool { return !p.commit.busy })
	})
}
