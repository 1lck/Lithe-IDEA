package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

type blockingGate struct {
	started     chan struct{}
	release     chan struct{}
	startOnce   sync.Once
	releaseOnce sync.Once
	calls       atomic.Int32
}

func newBlockingGate(t testing.TB) *blockingGate {
	t.Helper()
	gate := &blockingGate{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	t.Cleanup(gate.Release)
	return gate
}

func (g *blockingGate) SignalAndWait(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.calls.Add(1)
	g.startOnce.Do(func() { close(g.started) })
	select {
	case <-g.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *blockingGate) AwaitStarted(t testing.TB, what string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-g.started:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s to start", what)
	}
}

func (g *blockingGate) Release() {
	g.releaseOnce.Do(func() { close(g.release) })
}

func newTestDarkStore(t testing.TB) *store.Store {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return store.At(dir)
}

func pumpBusyFrame(t testing.TB, h *harness) {
	t.Helper()
	h.app.invalidator.Invalidate()
	if err := h.driver.Pump(); err != nil {
		t.Fatalf("pump busy frame: %v", err)
	}
}

// assertDisabledControlRejectsEdits verifies that a disabled text field or area rejects edits.
// When priorFocusID is non-zero, it first checks that the target was focused before disabling,
// lost focus cleanly on disabling, and still rejects typing and backspace both immediately and after click.
func assertDisabledControlRejectsEdits(t testing.TB, h *harness, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	hit := h.pageHit(label)
	if hit.Role != gfx.RoleTextField || !hit.Disabled {
		t.Fatalf("%q hit = role %v disabled %v, want RoleTextField disabled=true", label, hit.Role, hit.Disabled)
	}
	if !priorFocusID.IsZero() {
		if hit.ID != priorFocusID {
			t.Fatalf("%q hit ID = %v, want previously focused ID %v", label, hit.ID, priorFocusID)
		}
		if focused := h.driver.Snapshot().Focused; focused == priorFocusID {
			t.Fatalf("%q retained focus after becoming disabled (snapshot.Focused=%v)", label, focused)
		}
		if err := h.driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q after focused->disabled accepted typing: %v (want app.ErrNoTextInput)", label, err)
		}
		if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatalf("%q backspace after focused->disabled: %v", label, err)
		}
		if got := current(); got != want {
			t.Fatalf("%q text changed after focused->disabled: got %q, want %q", label, got, want)
		}
	} else if h.driver.Snapshot().Focused == hit.ID {
		t.Fatalf("%q disabled hit unexpectedly holds focus", label)
	}

	h.sendClick(center(hit.Bounds))
	if h.driver.Snapshot().Focused == hit.ID {
		t.Fatalf("%q gained focus after click while disabled", label)
	}
	if err := h.driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("%q after click while disabled accepted typing: %v (want app.ErrNoTextInput)", label, err)
	}
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatalf("%q backspace after click: %v", label, err)
	}
	if got := current(); got != want {
		t.Fatalf("%q text changed after click+disabled: got %q, want %q", label, got, want)
	}
}

func assertFocusedInputDisabledAndRejectsEdits(t testing.TB, h *harness, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	if priorFocusID.IsZero() {
		t.Fatalf("%q expected non-zero priorFocusID before transition", label)
	}
	assertDisabledControlRejectsEdits(t, h, label, priorFocusID, current, want)
}

func assertClickedDisabledInputRejectsEdits(t testing.TB, h *harness, label string, current func() string, want string) {
	t.Helper()
	assertDisabledControlRejectsEdits(t, h, label, gfx.ID{}, current, want)
}

type blockingCloneKernel struct {
	*testKernel
	gate atomic.Pointer[blockingGate]
	err  error
}

func (k *blockingCloneKernel) GitClone(ctx context.Context, _, _, _ string) error {
	if err := k.gate.Load().SignalAndWait(ctx); err != nil {
		return err
	}
	return k.err
}

func TestCloneDialogDisabledFieldsRejectInputWhileBusy(t *testing.T) {
	kernel := &blockingCloneKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		err:        errors.New("clone blocked"),
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	// Register gate cleanup after newHarnessWithLanguages so LIFO releases the gate before harness teardown waits on background tasks.
	gate := newBlockingGate(t)
	kernel.gate.Store(gate)
	lang := h.app.language()
	sourceLabel := i18n.Shared(lang, "desktop.clone.source")
	parentLabel := i18n.Shared(lang, "desktop.clone.parent")
	nameLabel := i18n.Shared(lang, "desktop.clone.name")
	busyLabel := i18n.Shared(lang, "desktop.clone.busy")

	h.app.openClone(surfaceButton)
	h.app.invalidator.Invalidate()
	h.settle()

	parentDir := t.TempDir()
	h.app.clone.parent.SetText(parentDir)
	h.app.invalidator.Invalidate()
	h.settle()

	var focusedNameID gfx.ID
	for _, field := range []struct {
		label string
		text  string
	}{
		{label: sourceLabel, text: "https://example.invalid/repo.git"},
		{label: nameLabel, text: "demo"},
	} {
		hit := h.pageHit(field.label)
		if hit.Disabled {
			t.Fatalf("%q is disabled before clone starts", field.label)
		}
		h.sendClick(center(hit.Bounds))
		if err := h.driver.Type(field.text); err != nil {
			t.Fatalf("typing into %q while idle: %v", field.label, err)
		}
		h.settle()
		if field.label == nameLabel {
			focusedNameID = h.driver.Snapshot().Focused
			if focusedNameID != h.pageHit(nameLabel).ID {
				t.Fatalf("focused ID = %v, want clone name field %v", focusedNameID, h.pageHit(nameLabel).ID)
			}
		}
	}

	if got, want := h.app.clone.source.Text(), "https://example.invalid/repo.git"; got != want {
		t.Fatalf("source draft = %q, want %q", got, want)
	}
	if got, want := h.app.clone.parent.Text(), parentDir; got != want {
		t.Fatalf("parent draft = %q, want %q", got, want)
	}
	if got, want := h.app.clone.name.Text(), "demo"; got != want {
		t.Fatalf("name draft = %q, want %q", got, want)
	}

	// Start cloning via Enter while the name field still holds focus.
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("submitting clone from focused name field: %v", err)
	}
	gate.AwaitStarted(t, "GitClone")
	pumpBusyFrame(t, h)
	if !h.app.clone.busy {
		t.Fatal("clone dialog did not enter busy state")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, nameLabel, focusedNameID, h.app.clone.name.Text, "demo")
	assertClickedDisabledInputRejectsEdits(t, h, sourceLabel, h.app.clone.source.Text, "https://example.invalid/repo.git")
	assertClickedDisabledInputRejectsEdits(t, h, parentLabel, h.app.clone.parent.Text, parentDir)
	busyHit := h.pageHit(busyLabel)
	if !busyHit.Disabled {
		t.Fatalf("%q button hit disabled = false while busy, want true", busyLabel)
	}
	h.sendClick(center(busyHit.Bounds))
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("GitClone calls while busy = %d, want 1", got)
	}

	gate.Release()
	h.settle()
	if !h.app.clone.open || h.app.clone.busy {
		t.Fatalf("clone state after blocked failure = open:%v busy:%v, want open && !busy", h.app.clone.open, h.app.clone.busy)
	}
	nameHit := h.pageHit(nameLabel)
	if nameHit.Disabled {
		t.Fatal("clone name field remained disabled after clone finished")
	}
	h.sendClick(center(nameHit.Bounds))
	if err := h.driver.Type("-retry"); err != nil {
		t.Fatalf("typing into clone name field after recovery: %v", err)
	}
	h.settle()
	if got := h.app.clone.name.Text(); got != "demo-retry" {
		t.Fatalf("clone name after recovery = %q, want %q", got, "demo-retry")
	}
}

type blockingCommitKernel struct {
	*gitKernel
	gate atomic.Pointer[blockingGate]
	err  error
}

func (k *blockingCommitKernel) WorkspaceCommitPrepare(ctx context.Context, _ core.WorkspaceCommitRequest) (core.WorkspaceCommitPreparation, error) {
	if err := k.gate.Load().SignalAndWait(ctx); err != nil {
		return core.WorkspaceCommitPreparation{}, err
	}
	return core.WorkspaceCommitPreparation{}, k.err
}

func TestCommitPanelDisabledInputsRejectInputWhileBusy(t *testing.T) {
	dir := newTestRepository(t)
	kernel := &blockingCommitKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		err:       errors.New("commit prepare blocked"),
	}
	h := newHarness(t, kernel)
	p := h.openCommit(dir)
	h.stageAll(p)
	gate := newBlockingGate(t)
	kernel.gate.Store(gate)

	tc := h.app.text.Commit
	// Verify idle typing in both message TextArea and author TextField inside options popover.
	h.sendClick(center(h.pageHit(tc.Options).Bounds))
	authorHit := h.pageHit(tc.Author)
	if authorHit.Disabled {
		t.Fatal("commit author field is disabled while idle")
	}
	h.sendClick(center(authorHit.Bounds))
	if err := h.driver.Type("Alice <alice@example.invalid>"); err != nil {
		t.Fatalf("typing author while idle: %v", err)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("dismiss commit options: %v", err)
	}
	h.settle()

	msgHit := h.pageHit(tc.MessageLabel)
	if msgHit.Disabled {
		t.Fatal("commit message field is disabled while idle")
	}
	h.sendClick(center(msgHit.Bounds))
	if err := h.driver.Type("initial message"); err != nil {
		t.Fatalf("typing commit message while idle: %v", err)
	}
	h.settle()
	if got := p.commit.message(); got != "initial message" {
		t.Fatalf("commit message before start = %q, want %q", got, "initial message")
	}
	if got := p.commit.authorText(); got != "Alice <alice@example.invalid>" {
		t.Fatalf("commit author before start = %q, want %q", got, "Alice <alice@example.invalid>")
	}
	msgFocusID := h.driver.Snapshot().Focused
	if msgFocusID != h.pageHit(tc.MessageLabel).ID {
		t.Fatalf("focused ID = %v, want commit message field %v", msgFocusID, h.pageHit(tc.MessageLabel).ID)
	}

	// Start commit via Primary+Enter while the commit message TextArea holds focus.
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("submitting commit via Primary+Enter from message field: %v", err)
	}
	gate.AwaitStarted(t, "WorkspaceCommitPrepare")
	pumpBusyFrame(t, h)
	if !p.commit.busy {
		t.Fatal("commit state did not become busy")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, tc.MessageLabel, msgFocusID, p.commit.message, "initial message")
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("Primary+Enter on disabled commit message: %v", err)
	}

	// Open Commit Options while commit is busy and check the author TextField as well.
	h.sendNamed(tc.Options)
	assertClickedDisabledInputRejectsEdits(t, h, tc.Author, p.commit.authorText, "Alice <alice@example.invalid>")
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatalf("close commit options while busy: %v", err)
	}
	pumpBusyFrame(t, h)
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("WorkspaceCommitPrepare calls while busy = %d, want 1", got)
	}

	gate.Release()
	h.settle()
	if p.commit.busy {
		t.Fatal("commit state remained busy after prepare returned")
	}
	msgHit = h.pageHit(tc.MessageLabel)
	if msgHit.Disabled {
		t.Fatal("commit message remained disabled after commit stopped")
	}
	h.sendClick(center(msgHit.Bounds))
	if err := h.driver.Type(" edited"); err != nil {
		t.Fatalf("typing commit message after recovery: %v", err)
	}
	h.settle()
	if got := p.commit.message(); got != "initial message edited" {
		t.Fatalf("commit message after recovery = %q, want %q", got, "initial message edited")
	}
}

type blockingAIKernel struct {
	*ai.Client
	gate atomic.Pointer[blockingGate]
}

func (k *blockingAIKernel) ConfigurationSources(ctx context.Context, _, _ string, _ map[string]string) ([]ai.ConfigurationFile, error) {
	if err := k.gate.Load().SignalAndWait(ctx); err != nil {
		return nil, err
	}
	return nil, nil
}

func TestInlineEditDisabledInstructionRejectsInputWhileRunning(t *testing.T) {
	client := core.NewClient()
	aiKernel := &blockingAIKernel{Client: ai.NewClient(client)}
	h := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: client},
		AIKernel:  aiKernel,
		Store:     newTestDarkStore(t),
		Languages: []string{"en-US"},
	})
	h.open(t.TempDir())
	gate := newBlockingGate(t)
	aiKernel.gate.Store(gate)
	p, d := openSyncDocumentText(t, h, h.app.project.root, "main.go", "package main\nfunc demo() {}\n")
	d.view.GoToNavigation(0, 1, false)
	h.app.requestInlineEdit(p, d.view)
	h.app.invalidator.Invalidate()
	h.settle()

	if !h.app.inline.open || h.app.inline.running {
		t.Fatalf("inline edit state = open:%v running:%v, want open && !running", h.app.inline.open, h.app.inline.running)
	}
	instructionLabel := h.app.text.AI.InlineEdit.Instruction
	instructionHit := h.pageHit(instructionLabel)
	if instructionHit.Disabled {
		t.Fatal("inline edit instruction field is disabled while idle")
	}
	h.sendClick(center(instructionHit.Bounds))
	if err := h.driver.Type("rename function"); err != nil {
		t.Fatalf("typing inline edit instruction while idle: %v", err)
	}
	h.settle()
	if got := h.app.inline.instruction.Text(); got != "rename function" {
		t.Fatalf("instruction before run = %q, want %q", got, "rename function")
	}
	instrFocusID := h.driver.Snapshot().Focused
	if instrFocusID != h.pageHit(instructionLabel).ID {
		t.Fatalf("focused ID = %v, want inline edit instruction %v", instrFocusID, h.pageHit(instructionLabel).ID)
	}

	// Start running via Enter while instruction field has focus.
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("submitting inline edit: %v", err)
	}
	gate.AwaitStarted(t, "AI ConfigurationSources")
	pumpBusyFrame(t, h)
	if !h.app.inline.running {
		t.Fatal("inline edit did not enter running state")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, instructionLabel, instrFocusID, h.app.inline.instruction.Text, "rename function")
	runHit := h.pageHit(h.app.text.AI.InlineEdit.Run)
	if !runHit.Disabled {
		t.Fatalf("%q button hit disabled = false while running, want true", h.app.text.AI.InlineEdit.Run)
	}
	h.sendClick(center(runHit.Bounds))
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("AI discovery calls while running = %d, want 1", got)
	}

	gate.Release()
	h.settle()
	if !h.app.inline.open || h.app.inline.running {
		t.Fatalf("inline edit state after recovery = open:%v running:%v, want open && !running", h.app.inline.open, h.app.inline.running)
	}
	instructionHit = h.pageHit(instructionLabel)
	if instructionHit.Disabled {
		t.Fatal("inline edit instruction remained disabled after run finished")
	}
	h.sendClick(center(instructionHit.Bounds))
	if err := h.driver.Type(" now"); err != nil {
		t.Fatalf("typing inline edit instruction after recovery: %v", err)
	}
	h.settle()
	if got := h.app.inline.instruction.Text(); got != "rename function now" {
		t.Fatalf("instruction after recovery = %q, want %q", got, "rename function now")
	}
}

func TestRenameDialogDisabledNameFieldRejectsInputWhileBusy(t *testing.T) {
	f := newSemanticFixture(t)
	h := f.h
	renameLabel := i18n.Shared(h.app.language(), "desktop.semantics.renameName")
	confirmLabel := i18n.Shared(h.app.language(), "desktop.semantics.renameButton")
	cancelLabel := i18n.Shared(h.app.language(), "desktop.semantics.renameCancel")

	f.d.view.GoToNavigation(0, 1, false)
	if err := h.driver.Key(gfx.KeyF2, 0); err != nil {
		t.Fatalf("open rename dialog: %v", err)
	}
	state := &h.app.semantics.rename
	if !state.open || state.busy {
		t.Fatalf("rename state = open:%v busy:%v, want open && !busy", state.open, state.busy)
	}

	nameHit := h.pageHit(renameLabel)
	if nameHit.Disabled {
		t.Fatal("rename name field is disabled while idle")
	}
	h.sendClick(center(nameHit.Bounds))
	if err := h.driver.Type("Two"); err != nil {
		t.Fatalf("typing rename suffix while idle: %v", err)
	}
	h.settle()
	wantName := state.name.Text()
	if !strings.Contains(wantName, "Two") {
		t.Fatalf("rename field text = %q, want suffix Two", wantName)
	}
	nameFocusID := h.driver.Snapshot().Focused
	if nameFocusID != h.pageHit(renameLabel).ID {
		t.Fatalf("focused ID = %v, want rename name field %v", nameFocusID, h.pageHit(renameLabel).ID)
	}

	// Submit via Enter while the rename name field still holds focus.
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("submitting rename from focused name field: %v", err)
	}
	f.waitForRequests(t, 1)
	pumpBusyFrame(t, h)
	if !state.busy {
		t.Fatal("rename dialog did not become busy after confirm")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, renameLabel, nameFocusID, state.name.Text, wantName)
	confirmHit := h.pageHit(confirmLabel)
	if !confirmHit.Disabled {
		t.Fatalf("%q button hit disabled = false while busy, want true", confirmLabel)
	}
	h.sendClick(center(confirmHit.Bounds))
	if got := f.kernel.requestCount(); got != 1 {
		t.Fatalf("rename requests while busy = %d, want 1", got)
	}

	h.sendNamed(cancelLabel)
	h.settle()
	if state.open {
		t.Fatal("rename dialog stayed open after cancel")
	}
}

type blockingRecentKernel struct {
	*testKernel
	block atomic.Bool
	gate  atomic.Pointer[blockingGate]
}

func (k *blockingRecentKernel) ReduceRecentProjects(ctx context.Context, entries []core.RecentProject, action core.RecentAction, capacity int) (core.RecentProjectsResult, error) {
	if k.block.Load() {
		if err := k.gate.Load().SignalAndWait(ctx); err != nil {
			return core.RecentProjectsResult{}, err
		}
	}
	return k.testKernel.ReduceRecentProjects(ctx, entries, action, capacity)
}

func TestWelcomeTagsDialogDisabledFieldRejectsInputWhileBusy(t *testing.T) {
	kernel := &blockingRecentKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	dir := welcomeRecentDir(t, t.TempDir(), "tagged-repo")
	h.seedRecent([]core.RecentProject{{Path: dir, LastOpenedAt: 100}})
	h.resizeWelcome()

	h.app.editWelcomeTags(dir)
	h.app.invalidator.Invalidate()
	h.settle()

	lang := h.app.language()
	tagsLabel := i18n.Shared(lang, "desktop.welcome.tagsInput")
	saveLabel := i18n.Shared(lang, "ui.save")

	tagsHit := h.pageHit(tagsLabel)
	if tagsHit.Disabled {
		t.Fatal("welcome tags field is disabled while idle")
	}
	h.sendClick(center(tagsHit.Bounds))
	if err := h.driver.Type("backend"); err != nil {
		t.Fatalf("typing welcome tags while idle: %v", err)
	}
	h.settle()
	if got := h.app.welcome.tagEdit.field.Text(); got != "backend" {
		t.Fatalf("tags draft = %q, want %q", got, "backend")
	}
	tagsFocusID := h.driver.Snapshot().Focused
	if tagsFocusID != h.pageHit(tagsLabel).ID {
		t.Fatalf("focused ID = %v, want welcome tags field %v", tagsFocusID, h.pageHit(tagsLabel).ID)
	}

	gate := newBlockingGate(t)
	kernel.gate.Store(gate)
	kernel.block.Store(true)
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("submitting welcome tags from focused field: %v", err)
	}
	gate.AwaitStarted(t, "ReduceRecentProjects")
	pumpBusyFrame(t, h)
	if !h.app.welcome.tagEdit.saving {
		t.Fatal("welcome tags dialog did not enter saving state")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, tagsLabel, tagsFocusID, h.app.welcome.tagEdit.field.Text, "backend")
	saveHit := h.pageHit(saveLabel)
	if !saveHit.Disabled {
		t.Fatalf("%q button hit disabled = false while saving tags, want true", saveLabel)
	}
	h.sendClick(center(saveHit.Bounds))
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("ReduceRecentProjects calls while saving = %d, want 1", got)
	}

	gate.Release()
	h.settle()
	if h.app.welcome.tagEdit.path != "" {
		t.Fatalf("welcome tags dialog remained open after save completed: path=%q", h.app.welcome.tagEdit.path)
	}
	if len(h.app.recent) == 0 || len(h.app.recent[0].Tags) != 1 || h.app.recent[0].Tags[0] != "backend" {
		t.Fatalf("recent tags after save = %+v, want [backend]", h.app.recent)
	}
}
