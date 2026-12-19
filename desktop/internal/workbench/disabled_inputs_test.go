package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteserver"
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

// assertReadOnlyControlRejectsEdits verifies that a read-only text field or area keeps focusable
// read-only semantics while rejecting typing, Backspace, and Delete.
func assertReadOnlyControlRejectsEdits(t testing.TB, h *harness, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	hit := h.pageHit(label)
	if hit.Role != gfx.RoleTextField || !hit.ReadOnly || hit.Disabled {
		t.Fatalf("%q hit = role %v readOnly=%v disabled=%v, want RoleTextField readOnly=true disabled=false", label, hit.Role, hit.ReadOnly, hit.Disabled)
	}
	if got := current(); got != want {
		t.Fatalf("%q value before readOnly probes = %q, want %q", label, got, want)
	}
	if !priorFocusID.IsZero() {
		if hit.ID != priorFocusID {
			t.Fatalf("%q hit ID = %v, want preserved %v", label, hit.ID, priorFocusID)
		}
		if focused := h.driver.Snapshot().Focused; focused != hit.ID {
			t.Fatalf("%q lost focus across readOnly transition: got %v, want %v", label, focused, hit.ID)
		}
		if err := h.driver.Type("blocked"); !errors.Is(err, app.ErrNoTextInput) {
			t.Fatalf("%q while focused+readOnly accepted typing: %v (want app.ErrNoTextInput)", label, err)
		}
		if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
			t.Fatalf("%q backspace while focused+readOnly: %v", label, err)
		}
		if err := h.driver.Key(gfx.KeyDelete, 0); err != nil {
			t.Fatalf("%q delete while focused+readOnly: %v", label, err)
		}
		if got := current(); got != want {
			t.Fatalf("%q text changed while focused+readOnly: got %q, want %q", label, got, want)
		}
	}

	h.sendClick(center(hit.Bounds))
	if focused := h.driver.Snapshot().Focused; focused != hit.ID {
		t.Fatalf("%q focus after click = %v, want %v (readOnly field should allow focus)", label, focused, hit.ID)
	}
	if err := h.driver.Type("clicked"); !errors.Is(err, app.ErrNoTextInput) {
		t.Fatalf("%q after click while readOnly accepted typing: %v (want app.ErrNoTextInput)", label, err)
	}
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatalf("%q backspace after click+readOnly: %v", label, err)
	}
	if err := h.driver.Key(gfx.KeyDelete, 0); err != nil {
		t.Fatalf("%q delete after click+readOnly: %v", label, err)
	}
	if got := current(); got != want {
		t.Fatalf("%q text changed after click+readOnly: got %q, want %q", label, got, want)
	}
}

func assertFocusedInputReadOnlyAndRejectsEdits(t testing.TB, h *harness, label string, priorFocusID gfx.ID, current func() string, want string) {
	t.Helper()
	if priorFocusID.IsZero() {
		t.Fatalf("%q expected non-zero priorFocusID before transition", label)
	}
	assertReadOnlyControlRejectsEdits(t, h, label, priorFocusID, current, want)
}

func assertClickedReadOnlyInputRejectsEdits(t testing.TB, h *harness, label string, current func() string, want string) {
	t.Helper()
	assertReadOnlyControlRejectsEdits(t, h, label, gfx.ID{}, current, want)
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
	// Pump the UI callback that hands the completed checks to prepare before
	// blocking on the worker gate, which does not wake the window itself.
	h.await("commit checks before preparation", func() bool { return p.commit.busy && !p.commit.checking })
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

func defaultTestDriver(config app.Config) (*app.Driver, func(), error) {
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		return nil, nil, err
	}
	return driver, driver.Close, nil
}

type blockingVcsKernel struct {
	*testKernel
	gate atomic.Pointer[blockingGate]
	err  error
}

func (k *blockingVcsKernel) VcsDecodeReply(ctx context.Context, operation string, capabilities map[string]int, request, reply json.RawMessage) (json.RawMessage, error) {
	if operation == core.VcsCheckin {
		if gate := k.gate.Load(); gate != nil {
			if err := gate.SignalAndWait(ctx); err != nil {
				return nil, err
			}
			if k.err != nil {
				return nil, k.err
			}
		}
	}
	return k.testKernel.VcsDecodeReply(ctx, operation, capabilities, request, reply)
}

func newVcsDisabledHarness(t testing.TB, kernel Kernel, languages []string, prefs *store.Store) *harness {
	t.Helper()
	return newVcsDisabledHarnessWithDriver(t, kernel, languages, prefs, defaultTestDriver)
}

func newVcsDisabledHarnessWithDriver(t testing.TB, kernel Kernel, languages []string, prefs *store.Store, openDriver func(app.Config) (*app.Driver, func(), error)) *harness {
	t.Helper()
	if prefs == nil {
		prefs = newTestDarkStore(t)
	}
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.provider-tests", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(vcsFixtureManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(filepath.Join(installed, "provider"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		source.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(target, source)
	closeTargetErr := target.Close()
	closeSourceErr := source.Close()
	if copyErr != nil || closeTargetErr != nil || closeSourceErr != nil {
		t.Fatalf("copy provider: %v, close: %v, %v", copyErr, closeTargetErr, closeSourceErr)
	}
	if err := pluginstate.New(prefs).SetEnabled("dev.lithe.test.provider-tests", true); err != nil {
		t.Fatal(err)
	}
	return newHarnessWithDriver(t, Options{
		Kernel:                  kernel,
		PluginKernel:            &testKernel{Client: core.NewClient()},
		PluginRoot:              pluginRoot,
		Store:                   prefs,
		Languages:               languages,
		PluginInitializeTimeout: 60 * time.Second,
	}, openDriver)
}

func openVcsDisabledTarget(t *testing.T, h *harness) (*project, *vcsView, *vcsRootView) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".fakevcs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.txt"), []byte("base line\nnew line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(root)
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.app.reloadPluginLanguages()
	h.settle()
	p := h.app.project
	awaitStateWithin(t, h, 20*time.Second, "the plugin's version control window", func() bool {
		_, ok := h.app.chrome.index[vcsFixtureID]
		return ok
	})
	h.chromeAction(core.SetChromeOpen(vcsFixtureID, true))
	var view *vcsView
	var state *vcsRootView
	awaitStateWithin(t, h, 60*time.Second, "the provider's status", func() bool {
		view = p.vcs.views[vcsFixtureID]
		if view == nil {
			return false
		}
		state = view.roots[view.root]
		return state != nil && !state.loading && (state.status != nil || state.failure != "")
	})
	if state.failure != "" || view.failure != "" {
		t.Fatalf("the status failed: %q %q", state.failure, view.failure)
	}
	h.settle()
	return p, view, state
}

func TestVcsCommitAreaDisabledMessageRejectsInputWhileBusy(t *testing.T) {
	kernel := &blockingVcsKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		err:        errors.New("vcs checkin blocked"),
	}
	h := newVcsDisabledHarness(t, kernel, []string{"en-US"}, nil)
	_, view, state := openVcsDisabledTarget(t, h)
	gate := newBlockingGate(t)
	kernel.gate.Store(gate)

	tc := h.app.text.Commit
	msgHit := h.pageHit(tc.MessageLabel)
	if msgHit.Disabled {
		t.Fatal("vcs commit message field is disabled while idle")
	}
	h.sendClick(center(msgHit.Bounds))
	if err := h.driver.Type("fix: vcs commit"); err != nil {
		t.Fatalf("typing vcs commit message while idle: %v", err)
	}
	h.settle()
	if got := view.message.Text(); got != "fix: vcs commit" {
		t.Fatalf("vcs message before commit = %q, want %q", got, "fix: vcs commit")
	}
	msgFocusID := h.driver.Snapshot().Focused
	if msgFocusID != h.pageHit(tc.MessageLabel).ID {
		t.Fatalf("focused ID = %v, want vcs message field %v", msgFocusID, h.pageHit(tc.MessageLabel).ID)
	}

	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("submitting vcs commit from focused message field: %v", err)
	}
	// Pump the UI callback that hands the completed pre-commit checks to checkin
	// before blocking on the worker gate, which does not wake the window itself.
	h.await("vcs commit checks before checkin", func() bool { return view.busy == core.VcsCheckin && !view.checking })
	gate.AwaitStarted(t, "VcsDecodeReply checkin")
	pumpBusyFrame(t, h)
	if view.busy != core.VcsCheckin {
		t.Fatalf("vcs busy = %q, want %q", view.busy, core.VcsCheckin)
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, tc.MessageLabel, msgFocusID, view.message.Text, "fix: vcs commit")
	committingHit := h.pageHit(tc.Committing)
	if !committingHit.Disabled {
		t.Fatalf("%q button hit disabled = false while busy, want true", tc.Committing)
	}
	h.sendClick(center(committingHit.Bounds))
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("Primary+Enter on disabled vcs message: %v", err)
	}
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("VcsDecodeReply checkin calls while busy = %d, want 1", got)
	}

	kernel.gate.Store(nil)
	gate.Release()
	awaitStateWithin(t, h, 20*time.Second, "vcs checkin recovery", func() bool {
		return view.busy == "" && !state.loading
	})
	pumpBusyFrame(t, h)
	msgHit = h.pageHit(tc.MessageLabel)
	if msgHit.Disabled {
		t.Fatal("vcs commit message remained disabled after checkin finished")
	}
	h.sendClick(center(msgHit.Bounds))
	if err := h.driver.Type(" retry"); err != nil {
		t.Fatalf("typing vcs commit message after recovery: %v", err)
	}
	h.settle()
	if got := view.message.Text(); got != "fix: vcs commit retry" {
		t.Fatalf("vcs message after recovery = %q, want %q", got, "fix: vcs commit retry")
	}
}

type blockingAgentCore struct {
	*agentCore
	gate atomic.Pointer[blockingGate]
	err  error
}

func (k *blockingAgentCore) Execute(ctx context.Context, command string, args, result any) error {
	if command == "agents.respondQuestion" {
		if gate := k.gate.Load(); gate != nil {
			if err := gate.SignalAndWait(ctx); err != nil {
				return err
			}
			if k.err != nil {
				return k.err
			}
		}
	}
	return k.agentCore.Execute(ctx, command, args, result)
}

func TestAgentQuestionDisabledAnswerRejectsInputWhileBusy(t *testing.T) {
	agentKernel := &blockingAgentCore{
		agentCore: &agentCore{answers: map[string]string{"agents.prompt": `{"turn":1}`}},
		err:       errors.New("question blocked"),
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:      &testKernel{Client: core.NewClient()},
		Store:       newTestDarkStore(t),
		Languages:   []string{"en-US"},
		AgentKernel: agents.NewClient(agentKernel),
	})
	h.open(t.TempDir())
	gate := newBlockingGate(t)
	agentKernel.gate.Store(gate)

	conversation := sampleAgentConversation()
	request := agents.QuestionRequest{
		Turn:    1,
		Request: "q1",
		Questions: []agents.Question{{
			ID:        "one",
			Title:     "Scope",
			Text:      "Which scope?",
			AllowText: true,
			Options:   []agents.QuestionOption{{ID: "a", Label: "Current file"}},
		}},
	}
	fixtureEvent(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 1,
			CanStop:    true,
			Questions:  []agents.QuestionRequest{request},
		},
	})
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{conversation.agent}
	v.configured = true
	v.conversations = []*agentConversation{conversation}
	h.chromeAction(core.SetChromeOpen(itemAgents, true))
	h.settle()

	draft := conversation.questionDraft("q1", "one")
	answerText := func() string { return draft.Text }
	scopeHit := h.pageHit("Scope")
	if scopeHit.Disabled {
		t.Fatal("agent question answer field is disabled while idle")
	}
	h.sendClick(center(scopeHit.Bounds))
	if err := h.driver.Type("include tests"); err != nil {
		t.Fatalf("typing agent answer while idle: %v", err)
	}
	h.settle()
	if got := answerText(); got != "include tests" {
		t.Fatalf("question draft before busy = %q, want %q", got, "include tests")
	}
	scopeFocusID := h.driver.Snapshot().Focused
	if scopeFocusID != h.pageHit("Scope").ID {
		t.Fatalf("focused ID = %v, want agent question field %v", scopeFocusID, h.pageHit("Scope").ID)
	}

	// Verify focused -> disabled transition when Core marks the question Answering.
	fixtureEvent(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 1,
			CanStop:    true,
			Questions:  []agents.QuestionRequest{request},
			Answering:  []string{"q1"},
		},
	})
	pumpBusyFrame(t, h)
	assertFocusedInputDisabledAndRejectsEdits(t, h, "Scope", scopeFocusID, answerText, "include tests")

	submitLabel := i18n.Shared(h.app.language(), "desktop.agents.dock.questionSubmit")
	cancelLabel := i18n.Shared(h.app.language(), "desktop.agents.dock.questionSkip")
	if !h.pageHit(submitLabel).Disabled || !h.pageHit(cancelLabel).Disabled {
		t.Fatalf("question buttons disabled = submit:%v cancel:%v, want both true", h.pageHit(submitLabel).Disabled, h.pageHit(cancelLabel).Disabled)
	}

	fixtureEvent(conversation.transcript, agents.Event{
		Kind: "interactionState",
		InteractionState: agents.InteractionState{
			ActiveTurn: 1,
			CanStop:    true,
			Questions:  []agents.QuestionRequest{request},
		},
	})
	pumpBusyFrame(t, h)
	h.sendClick(center(h.pageHit("Scope").Bounds))
	if err := h.driver.Type(" now"); err != nil {
		t.Fatalf("typing agent answer after Answering cleared: %v", err)
	}
	h.settle()
	if got := answerText(); got != "include tests now" {
		t.Fatalf("question draft after Answering cleared = %q, want %q", got, "include tests now")
	}

	// Verify conversation.questionAnswering != "" disables the answer field when submitted.
	h.sendClick(center(h.pageHit(submitLabel).Bounds))
	gate.AwaitStarted(t, "agents.respondQuestion")
	pumpBusyFrame(t, h)
	if conversation.questionAnswering != "q1" {
		t.Fatalf("questionAnswering = %q, want %q", conversation.questionAnswering, "q1")
	}
	assertClickedDisabledInputRejectsEdits(t, h, "Scope", answerText, "include tests now")
	if !h.pageHit(submitLabel).Disabled || !h.pageHit(cancelLabel).Disabled {
		t.Fatalf("question buttons while questionAnswering = submit:%v cancel:%v, want both true", h.pageHit(submitLabel).Disabled, h.pageHit(cancelLabel).Disabled)
	}
	h.sendClick(center(h.pageHit(submitLabel).Bounds))
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("agents.respondQuestion calls while busy = %d, want 1", got)
	}

	agentKernel.gate.Store(nil)
	gate.Release()
	h.settle()
	if conversation.questionAnswering != "" {
		t.Fatalf("questionAnswering stayed %q after error", conversation.questionAnswering)
	}
	scopeHit = h.pageHit("Scope")
	if scopeHit.Disabled {
		t.Fatal("agent question answer remained disabled after submit finished")
	}
	h.sendClick(center(scopeHit.Bounds))
	if err := h.driver.Type(" retry"); err != nil {
		t.Fatalf("typing agent answer after recovery: %v", err)
	}
	h.settle()
	if got := answerText(); got != "include tests now retry" {
		t.Fatalf("question draft after recovery = %q, want %q", got, "include tests now retry")
	}
}

type blockingAgentStartCore struct {
	*agentCore
	gate atomic.Pointer[blockingGate]
	err  error
}

func (k *blockingAgentStartCore) Execute(ctx context.Context, command string, args, result any) error {
	if command == "agents.start" {
		if gate := k.gate.Load(); gate != nil {
			if err := gate.SignalAndWait(ctx); err != nil {
				return err
			}
			if k.err != nil {
				return k.err
			}
		}
	}
	return k.agentCore.Execute(ctx, command, args, result)
}

func newAgentResumeHarness(t testing.TB, prefs *store.Store, languages []string, makeDriver func(app.Config) (*app.Driver, func(), error), startErr error) (*harness, *blockingAgentStartCore, agents.CatalogAgent) {
	t.Helper()
	agentKernel := &blockingAgentStartCore{
		agentCore: &agentCore{answers: resumeHistoryAnswers()},
		err:       startErr,
	}
	opts := Options{
		Kernel:      &testKernel{Client: core.NewClient()},
		Store:       prefs,
		Languages:   languages,
		AgentKernel: agents.NewClient(agentKernel),
	}
	var h *harness
	if makeDriver != nil {
		h = newHarnessWithDriver(t, opts, makeDriver)
	} else {
		h = newHarnessWithOptions(t, opts)
	}
	h.open(t.TempDir())
	agent := sampleAgentConversation().agent
	agent.Modes, agent.ReadsSessions, agent.MayReadSessions = []string{"native"}, true, true
	h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	h.app.agentsView.pumping = true
	h.app.agentsView.catalog = []agents.CatalogAgent{agent}
	h.app.agentsView.configured = true
	return h, agentKernel, agent
}

func openAgentRecordViewerForTest(h *harness, agent agents.CatalogAgent) *agentRecord {
	record := h.app.recordViewer(&agentRecord{
		agent:     agent.Key(),
		pluginID:  agent.PluginID,
		agentID:   agent.AgentID,
		sessionID: "recorded-1",
		title:     "Earlier work",
		cwd:       h.app.project.root,
	})
	h.app.agentsView.history.record = record
	h.app.agentsView.tab = agentsTabHistory
	return record
}

func openDormantAgentConversationForTest(h *harness, agent agents.CatalogAgent) *agentConversation {
	conversation := sampleAgentConversation()
	conversation.agent = agent
	conversation.transcript.AgentSessionID = "recorded-1"
	conversation.transcript.Exit = &agents.Exit{Reason: "exited"}
	h.app.agentsView.conversations = []*agentConversation{conversation}
	h.app.agentsView.tab = agentsTabChat
	return conversation
}

// TestAgentRecordComposerReadOnlyRejectsInputWhileContinuing verifies that the History session
// viewer's prompt TextArea stays read-only and rejects edits across both warm-and-continue and
// direct-continue start transitions, blocks duplicate starts, and recovers when agents.start fails.
func TestAgentRecordComposerReadOnlyRejectsInputWhileContinuing(t *testing.T) {
	h, agentKernel, agent := newAgentResumeHarness(t, newTestDarkStore(t), []string{"en-US"}, nil, errors.New("record resume blocked"))
	record := openAgentRecordViewerForTest(h, agent)
	h.chromeAction(core.SetChromeOpen(itemAgents, true))
	h.settle()

	lang := h.app.language()
	promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
	sendLabel := i18n.Shared(lang, "desktop.agents.send")
	attachLabel := i18n.Shared(lang, "desktop.agents.attach")
	openInEditorLabel := i18n.Shared(lang, "desktop.agents.openInEditor")
	continuingText := i18n.Shared(lang, "desktop.agents.record.continuing")

	promptHit := h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit while idle = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}

	// Path 1: focusing the record prompt triggers background warmRecord; submitting while warming
	// marks record.continuing=true and makes the focused TextArea ReadOnly without starting a second session.
	warmGate := newBlockingGate(t)
	agentKernel.gate.Store(warmGate)
	h.sendClick(center(promptHit.Bounds))
	warmGate.AwaitStarted(t, "agents.start warm")
	pumpBusyFrame(t, h)
	if !record.warming || record.continuing {
		t.Fatalf("record state while warming = warming:%v continuing:%v, want warming=true continuing=false", record.warming, record.continuing)
	}
	if err := h.driver.Type("Continue work"); err != nil {
		t.Fatalf("typing into record prompt while warming: %v", err)
	}
	pumpBusyFrame(t, h)
	if got := record.conversation.prompt; got != "Continue work" {
		t.Fatalf("record prompt before continuing = %q, want %q", got, "Continue work")
	}
	priorFocusID := h.driver.Snapshot().Focused
	if priorFocusID != h.pageHit(promptLabel).ID {
		t.Fatalf("focused ID = %v, want record prompt %v", priorFocusID, h.pageHit(promptLabel).ID)
	}
	if h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button disabled before continue with non-empty prompt", sendLabel)
	}

	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("submitting record prompt via Primary+Enter while warming: %v", err)
	}
	pumpBusyFrame(t, h)
	if !record.continuing {
		t.Fatal("record did not enter continuing state while warming")
	}
	assertFocusedInputReadOnlyAndRejectsEdits(t, h, promptLabel, priorFocusID, func() string { return record.conversation.prompt }, "Continue work")
	if !h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while continuing, want true", sendLabel)
	}
	if !h.pageHit(openInEditorLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while continuing, want true", openInEditorLabel)
	}
	if _, ok := h.findPageHit(attachLabel); ok {
		t.Fatalf("%q button remained visible while continuing", attachLabel)
	}
	if !h.shows(continuingText) {
		t.Fatalf("missing continuing status text %q", continuingText)
	}
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("re-entering Primary+Enter while continuing: %v", err)
	}
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	if got := warmGate.calls.Load(); got != 1 {
		t.Fatalf("agents.start calls while warm+continuing = %d, want 1", got)
	}

	agentKernel.gate.Store(nil)
	warmGate.Release()
	h.settleUntil("record warm+continue failure recovery", func() bool {
		return !record.continuing && !record.warming && len(h.app.agentsView.starts) == 0
	})
	pumpBusyFrame(t, h)
	if got := record.conversation.prompt; got != "Continue work" {
		t.Fatalf("record prompt lost after start failure: got %q, want %q", got, "Continue work")
	}
	promptHit = h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit after warm+continue failure = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}
	if h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button stayed disabled after failure recovery", sendLabel)
	}
	h.sendClick(center(promptHit.Bounds))
	n := len([]rune(record.conversation.prompt))
	if err := h.driver.SelectText(n, n); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type(" retry"); err != nil {
		t.Fatalf("typing into record prompt after warm+continue failure: %v", err)
	}
	pumpBusyFrame(t, h)
	if got := record.conversation.prompt; got != "Continue work retry" {
		t.Fatalf("record prompt after recovery edit = %q, want %q", got, "Continue work retry")
	}

	// Path 2: once warmed, clicking Send starts agents.start directly via continueRecord ->
	// resumeSessionWith (which flips to the Chat tab), and navigating back to History shows the
	// viewer's prompt locked ReadOnly until the start finishes.
	historyLabel := i18n.Shared(lang, "desktop.agents.history")
	h.app.agentsView.history.refreshedAt = h.app.now()
	directGate := newBlockingGate(t)
	agentKernel.gate.Store(directGate)
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	directGate.AwaitStarted(t, "agents.start direct continue")
	pumpBusyFrame(t, h)
	if h.app.agentsView.tab != agentsTabChat {
		t.Fatalf("tab during direct continue = %v, want agentsTabChat", h.app.agentsView.tab)
	}
	h.sendClick(center(h.pageHit(historyLabel).Bounds))
	pumpBusyFrame(t, h)
	if h.app.agentsView.tab != agentsTabHistory {
		t.Fatalf("tab after clicking History during direct continue = %v, want agentsTabHistory", h.app.agentsView.tab)
	}
	if !record.continuing || record.warming {
		t.Fatalf("record state during direct continue = continuing:%v warming:%v, want continuing=true warming=false", record.continuing, record.warming)
	}
	assertClickedReadOnlyInputRejectsEdits(t, h, promptLabel, func() string { return record.conversation.prompt }, "Continue work retry")
	if !h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button hit disabled = false during direct continue, want true", sendLabel)
	}
	if !h.pageHit(openInEditorLabel).Disabled {
		t.Fatalf("%q button hit disabled = false during direct continue, want true", openInEditorLabel)
	}
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("Primary+Enter during direct continue: %v", err)
	}
	if got := directGate.calls.Load(); got != 1 {
		t.Fatalf("agents.start calls during direct continue = %d, want 1", got)
	}

	agentKernel.gate.Store(nil)
	directGate.Release()
	h.settleUntil("record direct continue failure recovery", func() bool {
		return !record.continuing && len(h.app.agentsView.starts) == 0
	})
	pumpBusyFrame(t, h)
	promptHit = h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit after direct continue failure = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}
	h.sendClick(center(promptHit.Bounds))
	n = len([]rune(record.conversation.prompt))
	if err := h.driver.SelectText(n, n); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type(" done"); err != nil {
		t.Fatalf("typing into record prompt after direct continue failure: %v", err)
	}
	pumpBusyFrame(t, h)
	if got := record.conversation.prompt; got != "Continue work retry done" {
		t.Fatalf("record prompt after direct continue recovery = %q, want %q", got, "Continue work retry done")
	}
}

// TestAgentDormantConversationReadOnlyRejectsInputWhileContinuing verifies that the dormant
// conversation prompt TextArea in agentDormantPromptCard becomes ReadOnly and preserves focus
// while rejecting edits during resume, blocks duplicate starts, and recovers on failure.
func TestAgentDormantConversationReadOnlyRejectsInputWhileContinuing(t *testing.T) {
	h, agentKernel, agent := newAgentResumeHarness(t, newTestDarkStore(t), []string{"en-US"}, nil, errors.New("dormant resume blocked"))
	conversation := openDormantAgentConversationForTest(h, agent)
	h.chromeAction(core.SetChromeOpen(itemAgents, true))
	h.settle()

	if conversation.transcript.Live() || !h.app.canContinueDormant(conversation) {
		t.Fatalf("conversation dormant precondition failed: live=%v canContinue=%v", conversation.transcript.Live(), h.app.canContinueDormant(conversation))
	}

	lang := h.app.language()
	promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
	sendLabel := i18n.Shared(lang, "desktop.agents.send")
	attachLabel := i18n.Shared(lang, "desktop.agents.attach")
	continuingText := i18n.Shared(lang, "desktop.agents.record.continuing")

	promptHit := h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit while idle = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}
	h.sendClick(center(promptHit.Bounds))
	if err := h.driver.Type("Follow up"); err != nil {
		t.Fatalf("typing into dormant prompt while idle: %v", err)
	}
	h.settle()
	if got := conversation.prompt; got != "Follow up" {
		t.Fatalf("dormant prompt before continuing = %q, want %q", got, "Follow up")
	}
	priorFocusID := h.driver.Snapshot().Focused
	if priorFocusID != h.pageHit(promptLabel).ID {
		t.Fatalf("focused ID = %v, want dormant prompt %v", priorFocusID, h.pageHit(promptLabel).ID)
	}
	if h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button disabled before continue with non-empty prompt", sendLabel)
	}

	startGate := newBlockingGate(t)
	agentKernel.gate.Store(startGate)
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("submitting dormant prompt via Primary+Enter: %v", err)
	}
	startGate.AwaitStarted(t, "agents.start dormant")
	pumpBusyFrame(t, h)
	if !conversation.continuing {
		t.Fatal("dormant conversation did not enter continuing state")
	}
	assertFocusedInputReadOnlyAndRejectsEdits(t, h, promptLabel, priorFocusID, func() string { return conversation.prompt }, "Follow up")
	if !h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while continuing, want true", sendLabel)
	}
	if _, ok := h.findPageHit(attachLabel); ok {
		t.Fatalf("%q button remained visible while continuing", attachLabel)
	}
	if !h.shows(continuingText) {
		t.Fatalf("missing continuing status text %q", continuingText)
	}
	if err := h.driver.Key(gfx.KeyEnter, primaryModifier()); err != nil {
		t.Fatalf("re-entering Primary+Enter while continuing: %v", err)
	}
	h.sendClick(center(h.pageHit(sendLabel).Bounds))
	if got := startGate.calls.Load(); got != 1 {
		t.Fatalf("agents.start calls while continuing = %d, want 1", got)
	}

	agentKernel.gate.Store(nil)
	startGate.Release()
	h.settleUntil("dormant resume failure recovery", func() bool {
		return !conversation.continuing && len(h.app.agentsView.starts) == 0
	})
	pumpBusyFrame(t, h)
	if got := conversation.prompt; got != "Follow up" {
		t.Fatalf("dormant prompt lost after start failure: got %q, want %q", got, "Follow up")
	}
	promptHit = h.pageHit(promptLabel)
	if promptHit.ReadOnly || promptHit.Disabled {
		t.Fatalf("%q hit after failure = readOnly:%v disabled:%v, want editable", promptLabel, promptHit.ReadOnly, promptHit.Disabled)
	}
	if h.pageHit(sendLabel).Disabled {
		t.Fatalf("%q button stayed disabled after failure recovery", sendLabel)
	}
	h.sendClick(center(promptHit.Bounds))
	n := len([]rune(conversation.prompt))
	if err := h.driver.SelectText(n, n); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type(" again"); err != nil {
		t.Fatalf("typing into dormant prompt after failure recovery: %v", err)
	}
	h.settle()
	if got := conversation.prompt; got != "Follow up again" {
		t.Fatalf("dormant prompt after recovery edit = %q, want %q", got, "Follow up again")
	}
}

func TestGitHubMarkdownDraftDisabledInputsRejectEditsWhileBusy(t *testing.T) {
	t.Run("pr-reply", func(t *testing.T) {
		h, client := newPullRequestHarnessIn(t, newTestRepository(t))
		gate := newBlockingGate(t)
		client.respond = func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
			if request.Operation == "createPullRequestComment" {
				if err := gate.SignalAndWait(ctx); err != nil {
					return nil, err
				}
				return nil, errors.New("comment blocked")
			}
			return pullRequestFixtureResponse(request)
		}

		lang := h.app.language()
		p := h.app.project
		pr := p.pullRequestTabs.list[0]
		editLabel := i18n.Shared(lang, "desktop.github.markdown.edit")
		previewLabel := i18n.Shared(lang, "desktop.github.markdown.preview")
		replyLabel := i18n.Shared(lang, "desktop.github.reply")
		commentLabel := i18n.Shared(lang, "desktop.github.comment")
		approveLabel := i18n.Shared(lang, "desktop.github.approve")
		changesLabel := i18n.Shared(lang, "desktop.github.requestChanges")

		h.sendClick(center(h.pageHit(editLabel).Bounds))
		if !pr.replyMarkdown.editing {
			t.Fatal("PR reply did not enter markdown edit mode")
		}
		replyHit := h.pageHit(replyLabel)
		if replyHit.Disabled {
			t.Fatal("PR reply editor is disabled while idle")
		}
		h.sendClick(center(replyHit.Bounds))
		if err := h.driver.Type("Looks solid"); err != nil {
			t.Fatalf("typing PR reply while idle: %v", err)
		}
		h.settle()
		if got := pr.replyField.Text(); got != "Looks solid" {
			t.Fatalf("PR reply draft = %q, want %q", got, "Looks solid")
		}
		replyFocusID := h.driver.Snapshot().Focused
		if replyFocusID != h.pageHit(replyLabel).ID {
			t.Fatalf("focused ID = %v, want PR reply editor %v", replyFocusID, h.pageHit(replyLabel).ID)
		}

		// Submit while reply editor still holds focus.
		h.app.postPullRequestComment(p, pr)
		gate.AwaitStarted(t, "createPullRequestComment")
		pumpBusyFrame(t, h)
		if !pr.replyPending {
			t.Fatal("PR reply did not enter pending state")
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, replyLabel, replyFocusID, pr.replyField.Text, "Looks solid")
		for _, btn := range []string{commentLabel, approveLabel, changesLabel, previewLabel} {
			if !h.pageHit(btn).Disabled {
				t.Fatalf("%q button hit disabled = false while replyPending, want true", btn)
			}
		}
		h.sendClick(center(h.pageHit(commentLabel).Bounds))
		if got := gate.calls.Load(); got != 1 {
			t.Fatalf("createPullRequestComment calls while pending = %d, want 1", got)
		}

		gate.Release()
		h.settle()
		if pr.replyPending {
			t.Fatal("PR reply remained pending after error")
		}
		replyHit = h.pageHit(replyLabel)
		if replyHit.Disabled {
			t.Fatal("PR reply editor remained disabled after submit finished")
		}
		h.sendClick(center(replyHit.Bounds))
		if err := h.driver.Type(" retry"); err != nil {
			t.Fatalf("typing PR reply after recovery: %v", err)
		}
		h.settle()
		if got := pr.replyField.Text(); got != "Looks solid retry" {
			t.Fatalf("PR reply after recovery = %q, want %q", got, "Looks solid retry")
		}
	})

	t.Run("create-pr-body", func(t *testing.T) {
		state := newCreatePRDisabledHarness(t)
		h := state.h
		p := h.app.project
		cr := &h.app.prCreate
		cr.title.SetText("Fix bug")
		h.app.invalidator.Invalidate()
		h.settle()

		lang := h.app.language()
		bodyLabel := i18n.Shared(lang, "desktop.github.prBody")
		createLabel := i18n.Shared(lang, "desktop.github.createPullRequest")
		generateLabel := i18n.Shared(lang, "desktop.github.generateDescription")

		bodyHit := h.pageHit(bodyLabel)
		if bodyHit.Disabled {
			t.Fatal("create PR body editor is disabled while idle")
		}
		h.sendClick(center(bodyHit.Bounds))
		if err := h.driver.Type("Initial body"); err != nil {
			t.Fatalf("typing create PR body while idle: %v", err)
		}
		h.settle()
		if got := cr.body.Text(); got != "Initial body" {
			t.Fatalf("create PR body before busy = %q, want %q", got, "Initial body")
		}
		bodyFocusID := h.driver.Snapshot().Focused
		if bodyFocusID != h.pageHit(bodyLabel).ID {
			t.Fatalf("focused ID = %v, want create PR body editor %v", bodyFocusID, h.pageHit(bodyLabel).ID)
		}

		// Phase 1: cr.busy == true (submitting PR).
		busyGate := newBlockingGate(t)
		state.submitGate.Store(busyGate)
		h.app.submitCreatePullRequest(p)
		busyGate.AwaitStarted(t, "createPullRequest")
		pumpBusyFrame(t, h)
		if !cr.busy {
			t.Fatal("create PR form did not enter busy state")
		}
		assertFocusedInputDisabledAndRejectsEdits(t, h, bodyLabel, bodyFocusID, cr.body.Text, "Initial body")
		if !h.pageHit(createLabel).Disabled || !h.pageHit(generateLabel).Disabled {
			t.Fatalf("buttons while cr.busy = create:%v generate:%v, want both disabled", h.pageHit(createLabel).Disabled, h.pageHit(generateLabel).Disabled)
		}
		h.sendClick(center(h.pageHit(createLabel).Bounds))
		if got := busyGate.calls.Load(); got != 1 {
			t.Fatalf("createPullRequest calls while busy = %d, want 1", got)
		}

		state.submitGate.Store(nil)
		busyGate.Release()
		h.settle()
		if cr.busy {
			t.Fatal("create PR form remained busy after error")
		}
		h.sendClick(center(h.pageHit(bodyLabel).Bounds))
		if err := h.driver.Type(" updated"); err != nil {
			t.Fatalf("typing create PR body after cr.busy recovery: %v", err)
		}
		h.settle()
		if got := cr.body.Text(); got != "Initial body updated" {
			t.Fatalf("create PR body after cr.busy recovery = %q, want %q", got, "Initial body updated")
		}
		genFocusID := h.driver.Snapshot().Focused

		// Phase 2: cr.generating == true (AI description generation).
		genGate := newBlockingGate(t)
		state.aiKernel.gate.Store(genGate)
		h.app.generatePullRequestDescription(p)
		genGate.AwaitStarted(t, "AI ConfigurationSources for PR description")
		pumpBusyFrame(t, h)
		if !cr.generating {
			t.Fatal("create PR form did not enter generating state")
		}
		assertFocusedInputDisabledAndRejectsEdits(t, h, bodyLabel, genFocusID, cr.body.Text, "Initial body updated")
		if !h.pageHit(generateLabel).Disabled {
			t.Fatalf("%q button hit disabled = false while generating, want true", generateLabel)
		}
		h.sendClick(center(h.pageHit(generateLabel).Bounds))

		state.aiKernel.gate.Store(nil)
		genGate.Release()
		h.settle()
		if cr.generating {
			t.Fatal("create PR form remained generating after error")
		}
		h.sendClick(center(h.pageHit(bodyLabel).Bounds))
		if err := h.driver.Type(" after-gen"); err != nil {
			t.Fatalf("typing create PR body after generating recovery: %v", err)
		}
		h.settle()
		if got := cr.body.Text(); got != "Initial body updated after-gen" {
			t.Fatalf("create PR body after generating recovery = %q, want %q", got, "Initial body updated after-gen")
		}
	})
}

type createPRDisabledHarness struct {
	h                 *harness
	aiKernel          *blockingAIKernel
	client            *pullRequestClientStub
	submitGate        atomic.Pointer[blockingGate]
	submittedTitleMu  sync.Mutex
	submittedTitle    string
	submittedTitleSet bool
}

func (s *createPRDisabledHarness) lastSubmittedTitle() (string, bool) {
	s.submittedTitleMu.Lock()
	defer s.submittedTitleMu.Unlock()
	return s.submittedTitle, s.submittedTitleSet
}

func newCreatePRDisabledHarness(t *testing.T) *createPRDisabledHarness {
	t.Helper()
	return newCreatePRDisabledHarnessWithDriver(t, newTestDarkStore(t), []string{"en-US"}, defaultTestDriver)
}

func newCreatePRDisabledHarnessWithDriver(t *testing.T, prefs *store.Store, languages []string, openDriver func(app.Config) (*app.Driver, func(), error)) *createPRDisabledHarness {
	t.Helper()
	if prefs == nil {
		prefs = newTestDarkStore(t)
	}
	coreClient := core.NewClient()
	aiKernel := &blockingAIKernel{Client: ai.NewClient(coreClient)}
	h := newHarnessWithDriver(t, Options{
		Kernel:    &testKernel{Client: coreClient},
		AIKernel:  aiKernel,
		Store:     prefs,
		Languages: languages,
	}, openDriver)
	h.open(newTestRepository(t))

	state := &createPRDisabledHarness{
		h:        h,
		aiKernel: aiKernel,
	}
	client := &pullRequestClientStub{
		respond: func(ctx context.Context, request core.GitHubRequest) (json.RawMessage, error) {
			if request.Operation == "createPullRequest" {
				state.submittedTitleMu.Lock()
				if request.Title != nil {
					state.submittedTitle = *request.Title
					state.submittedTitleSet = true
				}
				state.submittedTitleMu.Unlock()
				if err := state.submitGate.Load().SignalAndWait(ctx); err != nil {
					return nil, err
				}
				return nil, errors.New("create PR blocked")
			}
			return pullRequestFixtureResponse(request)
		},
	}
	state.client = client
	h.app.github.mu.Lock()
	h.app.github.client, h.app.github.token = client, "fixture-token"
	h.app.github.mu.Unlock()

	p := h.app.project
	repo := &core.GitHubRepo{Owner: "fixture", Name: "workspace"}
	h.app.pullRequests = pullRequestState{
		open:   true,
		owner:  p,
		root:   p.git.repositoryRoot(p.root),
		repo:   repo,
		filter: "open",
		loaded: true,
	}
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	h.chromeAction(core.SetChromeOpen(itemGitHub, true))

	cr := &h.app.prCreate
	*cr = prCreateState{
		open:         true,
		gen:          1,
		repo:         repo,
		branches:     []string{"main"},
		base:         "main",
		head:         "topic",
		bodyMarkdown: pullRequestMarkdownDraft{editing: true},
	}
	h.app.invalidator.Invalidate()
	h.settle()
	return state
}

func TestGitHubCreatePullRequestTitleDisabledRejectsEditsWhileBusyAndGenerating(t *testing.T) {
	state := newCreatePRDisabledHarness(t)
	h := state.h
	p := h.app.project
	cr := &h.app.prCreate

	lang := h.app.language()
	titleLabel := i18n.Shared(lang, "desktop.github.prTitle")
	titleHit := h.pageHit(titleLabel)
	if titleHit.Role != gfx.RoleTextField || titleHit.Disabled {
		t.Fatalf("create PR title hit = role %v disabled %v, want RoleTextField disabled=false while idle", titleHit.Role, titleHit.Disabled)
	}
	h.sendClick(center(titleHit.Bounds))
	if err := h.driver.Type("Initial title"); err != nil {
		t.Fatalf("typing create PR title while idle: %v", err)
	}
	h.settle()
	if got := cr.title.Text(); got != "Initial title" {
		t.Fatalf("create PR title before busy = %q, want %q", got, "Initial title")
	}
	titleFocusID := h.driver.Snapshot().Focused
	if titleFocusID != h.pageHit(titleLabel).ID {
		t.Fatalf("focused ID = %v, want create PR title field %v", titleFocusID, h.pageHit(titleLabel).ID)
	}

	// Phase 1: cr.busy == true (submitting PR).
	busyGate := newBlockingGate(t)
	state.submitGate.Store(busyGate)
	h.app.submitCreatePullRequest(p)
	busyGate.AwaitStarted(t, "createPullRequest")
	pumpBusyFrame(t, h)
	if !cr.busy {
		t.Fatal("create PR form did not enter busy state")
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, titleLabel, titleFocusID, cr.title.Text, "Initial title")

	state.submitGate.Store(nil)
	busyGate.Release()
	h.settle()
	if cr.busy {
		t.Fatal("create PR form remained busy after error")
	}
	if submitted, ok := state.lastSubmittedTitle(); !ok || submitted != "Initial title" {
		t.Fatalf("submitted PR title = (%q, %v), want (%q, true)", submitted, ok, "Initial title")
	}
	titleHit = h.pageHit(titleLabel)
	if titleHit.Disabled {
		t.Fatal("create PR title remained disabled after submit failed")
	}
	h.sendClick(center(titleHit.Bounds))
	if err := h.driver.Type(" v2"); err != nil {
		t.Fatalf("typing create PR title after cr.busy recovery: %v", err)
	}
	h.settle()
	if got := cr.title.Text(); got != "Initial title v2" {
		t.Fatalf("create PR title after cr.busy recovery = %q, want %q", got, "Initial title v2")
	}
	genFocusID := h.driver.Snapshot().Focused
	if genFocusID != h.pageHit(titleLabel).ID {
		t.Fatalf("focused ID before generating = %v, want create PR title field %v", genFocusID, h.pageHit(titleLabel).ID)
	}

	// Phase 2: cr.generating == true (AI description generation failure preserves user title).
	genGate := newBlockingGate(t)
	state.aiKernel.gate.Store(genGate)
	h.app.generatePullRequestDescription(p)
	genGate.AwaitStarted(t, "AI ConfigurationSources for PR description")
	pumpBusyFrame(t, h)
	if !cr.generating {
		t.Fatal("create PR form did not enter generating state")
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, titleLabel, genFocusID, cr.title.Text, "Initial title v2")

	state.aiKernel.gate.Store(nil)
	genGate.Release()
	h.settle()
	if cr.generating {
		t.Fatal("create PR form remained generating after error")
	}
	if got := cr.title.Text(); got != "Initial title v2" {
		t.Fatalf("create PR title after failed AI generation = %q, want %q", got, "Initial title v2")
	}
	titleHit = h.pageHit(titleLabel)
	if titleHit.Disabled {
		t.Fatal("create PR title remained disabled after AI generation failed")
	}
	h.sendClick(center(titleHit.Bounds))
	if err := h.driver.Type(" edit"); err != nil {
		t.Fatalf("typing create PR title after generating recovery: %v", err)
	}
	h.settle()
	if got := cr.title.Text(); got != "Initial title v2 edit" {
		t.Fatalf("create PR title after generating recovery = %q, want %q", got, "Initial title v2 edit")
	}
	draftFocusID := h.driver.Snapshot().Focused
	if draftFocusID != h.pageHit(titleLabel).ID {
		t.Fatalf("focused ID before draft completion = %v, want create PR title field %v", draftFocusID, h.pageHit(titleLabel).ID)
	}

	// Phase 3: cr.generating == true -> finishPullRequestDraft success applies generated title and re-enables editing.
	cr.generating = true
	pumpBusyFrame(t, h)
	assertFocusedInputDisabledAndRejectsEdits(t, h, titleLabel, draftFocusID, cr.title.Text, "Initial title v2 edit")

	h.app.finishPullRequestDraft(cr.gen, "  Generated title  ", "## Summary", nil)(h.app)
	h.app.invalidator.Invalidate()
	h.settle()
	if cr.generating {
		t.Fatal("create PR form remained generating after finishPullRequestDraft")
	}
	if got := cr.title.Text(); got != "Generated title" {
		t.Fatalf("create PR title after finishPullRequestDraft = %q, want %q", got, "Generated title")
	}
	titleHit = h.pageHit(titleLabel)
	if titleHit.Disabled {
		t.Fatal("create PR title remained disabled after finishPullRequestDraft")
	}
	h.sendClick(center(titleHit.Bounds))
	if err := h.driver.Type(" (final)"); err != nil {
		t.Fatalf("typing create PR title after draft completion: %v", err)
	}
	h.settle()
	if got := cr.title.Text(); got != "Generated title (final)" {
		t.Fatalf("create PR title after draft completion = %q, want %q", got, "Generated title (final)")
	}
}

func TestGitHubCreatePullRequestGeneratingGuardsAndDisabledControls(t *testing.T) {
	state := newCreatePRDisabledHarness(t)
	h := state.h
	p := h.app.project
	cr := &h.app.prCreate
	cr.branches = []string{"main", "release"}
	cr.base = "main"
	cr.title.SetText("Initial title")
	cr.body.SetText("Initial body")
	cr.bodyMarkdown.editing = true
	h.app.invalidator.Invalidate()
	h.settle()

	lang := h.app.language()
	baseLabel := i18n.Shared(lang, "desktop.github.create.base")
	draftLabel := i18n.Shared(lang, "desktop.github.draftChoice")
	createLabel := i18n.Shared(lang, "desktop.github.createPullRequest")
	generateLabel := i18n.Shared(lang, "desktop.github.generateDescription")

	for _, label := range []string{baseLabel, draftLabel, createLabel, generateLabel} {
		if hit := h.pageHit(label); hit.Disabled {
			t.Fatalf("%q disabled while idle, want enabled", label)
		}
	}

	// Phase 1: cr.generating == true disables base branch selection, draft checkbox, and Create PR button,
	// and blocks direct submitCreatePullRequest / re-entrant generatePullRequestDescription calls.
	genGate := newBlockingGate(t)
	state.aiKernel.gate.Store(genGate)
	h.app.generatePullRequestDescription(p)
	genGate.AwaitStarted(t, "AI ConfigurationSources for PR description")
	pumpBusyFrame(t, h)
	if !cr.generating {
		t.Fatal("create PR form did not enter generating state")
	}

	if hit := h.pageHit(draftLabel); !hit.Disabled {
		t.Fatalf("%q hit disabled = false while generating, want true", draftLabel)
	}
	h.sendClick(center(h.pageHit(draftLabel).Bounds))
	pumpBusyFrame(t, h)
	if cr.draft {
		t.Fatal("clicking disabled draft checkbox toggled cr.draft while generating")
	}

	if hit := h.pageHit(createLabel); !hit.Disabled {
		t.Fatalf("%q hit disabled = false while generating, want true", createLabel)
	}
	h.sendClick(center(h.pageHit(createLabel).Bounds))
	if cr.busy || len(state.client.requests("createPullRequest")) != 0 {
		t.Fatalf("clicking Create PR while generating triggered submit: busy=%v requests=%d", cr.busy, len(state.client.requests("createPullRequest")))
	}

	if hit := h.pageHit(baseLabel); !hit.Disabled {
		t.Fatalf("%q hit disabled = false while generating, want true", baseLabel)
	}
	h.sendClick(center(h.pageHit(baseLabel).Bounds))
	pumpBusyFrame(t, h)
	if _, ok := h.findPageHit("release"); ok {
		t.Fatal("clicking disabled base select opened branch popup while generating")
	}
	if cr.base != "main" {
		t.Fatalf("base changed while generating: got %q, want %q", cr.base, "main")
	}

	h.app.submitCreatePullRequest(p)
	if cr.busy || len(state.client.requests("createPullRequest")) != 0 {
		t.Fatalf("direct submitCreatePullRequest while generating was not rejected: busy=%v requests=%d", cr.busy, len(state.client.requests("createPullRequest")))
	}
	h.app.setCreatePullRequestBase("release")
	if cr.base != "main" {
		t.Fatalf("direct setCreatePullRequestBase while generating changed base to %q", cr.base)
	}
	h.app.generatePullRequestDescription(p)
	if got := genGate.calls.Load(); got != 1 {
		t.Fatalf("AI ConfigurationSources calls while generating = %d, want 1", got)
	}
	// publishCreateBranch must also be disabled and guarded if cr.generating is active.
	cr.blocked = "Branch is not published"
	cr.publishable = true
	pumpBusyFrame(t, h)
	publishLabel := i18n.Shared(lang, "desktop.github.publishBranch")
	if hit := h.pageHit(publishLabel); !hit.Disabled {
		t.Fatalf("%q hit disabled = false while generating, want true", publishLabel)
	}
	h.app.publishCreateBranch(p)
	if cr.busy {
		t.Fatal("publishCreateBranch entered busy while generating")
	}
	cr.blocked = ""
	cr.publishable = false

	state.aiKernel.gate.Store(nil)
	genGate.Release()
	h.settle()
	if cr.generating {
		t.Fatal("create PR form remained generating after generation finished")
	}
	for _, label := range []string{baseLabel, draftLabel, createLabel} {
		if hit := h.pageHit(label); hit.Disabled {
			t.Fatalf("%q remained disabled after generation finished", label)
		}
	}

	// Phase 2: generatePullRequestDescription rejects cr.busy and cr.blocked != "",
	// submitCreatePullRequest advances cr.gen, and finishPullRequestDraft rejects cr.busy.
	genBeforeSubmit := cr.gen
	busyGate := newBlockingGate(t)
	state.submitGate.Store(busyGate)
	h.app.submitCreatePullRequest(p)
	busyGate.AwaitStarted(t, "createPullRequest")
	pumpBusyFrame(t, h)
	if !cr.busy || cr.gen <= genBeforeSubmit {
		t.Fatalf("submitCreatePullRequest state = busy:%v gen:%d (before %d), want busy=true and gen incremented", cr.busy, cr.gen, genBeforeSubmit)
	}

	h.app.setCreatePullRequestBase("release")
	if cr.base != "main" {
		t.Fatalf("direct setCreatePullRequestBase while busy changed base to %q", cr.base)
	}
	unexpectedAIGate := newBlockingGate(t)
	state.aiKernel.gate.Store(unexpectedAIGate)
	h.app.generatePullRequestDescription(p)
	if cr.generating || unexpectedAIGate.calls.Load() != 0 {
		t.Fatalf("generatePullRequestDescription ran while cr.busy: generating=%v calls=%d", cr.generating, unexpectedAIGate.calls.Load())
	}
	h.app.finishPullRequestDraft(cr.gen, "Stale busy title", "Stale busy body", nil)(h.app)
	if cr.title.Text() != "Initial title" || cr.body.Text() != "Initial body" || !cr.bodyMarkdown.editing {
		t.Fatalf("finishPullRequestDraft mutated form while cr.busy: title=%q body=%q editing=%v", cr.title.Text(), cr.body.Text(), cr.bodyMarkdown.editing)
	}

	state.submitGate.Store(nil)
	state.aiKernel.gate.Store(nil)
	busyGate.Release()
	h.settle()
	if cr.busy {
		t.Fatal("create PR form remained busy after submit error")
	}

	cr.blocked = "Branch is not published"
	blockedAIGate := newBlockingGate(t)
	state.aiKernel.gate.Store(blockedAIGate)
	h.app.generatePullRequestDescription(p)
	if cr.generating || blockedAIGate.calls.Load() != 0 {
		t.Fatalf("generatePullRequestDescription ran while cr.blocked != \"\": generating=%v calls=%d", cr.generating, blockedAIGate.calls.Load())
	}
	cr.blocked = ""
	state.aiKernel.gate.Store(nil)
	h.app.invalidator.Invalidate()
	h.settle()

	// Phase 3: Switching base via UI advances cr.gen so stale drafts for the previous base are discarded.
	genBeforeSwitch := cr.gen
	staleFinish := h.app.finishPullRequestDraft(genBeforeSwitch, "Old main title", "Old main body", nil)
	h.sendClick(center(h.pageHit(baseLabel).Bounds))
	h.settle()
	h.sendClick(center(h.pageHit("release").Bounds))
	h.settle()
	if cr.base != "release" || cr.gen <= genBeforeSwitch {
		t.Fatalf("switching base branch = base:%q gen:%d (before %d), want base=release and gen incremented", cr.base, cr.gen, genBeforeSwitch)
	}
	cr.generating = true
	staleFinish(h.app)
	if cr.title.Text() != "Initial title" || cr.body.Text() != "Initial body" || !cr.bodyMarkdown.editing || !cr.generating {
		t.Fatalf("stale finishPullRequestDraft for previous base mutated form: title=%q body=%q editing=%v generating=%v", cr.title.Text(), cr.body.Text(), cr.bodyMarkdown.editing, cr.generating)
	}
	cr.generating = false

	// Phase 4: finishPullRequestDraft requires cr.generating && !cr.busy and applies valid drafts cleanly.
	h.app.finishPullRequestDraft(cr.gen, "Unexpected title", "Unexpected body", nil)(h.app)
	if cr.title.Text() != "Initial title" || cr.body.Text() != "Initial body" || !cr.bodyMarkdown.editing {
		t.Fatalf("finishPullRequestDraft mutated form when cr.generating=false: title=%q body=%q editing=%v", cr.title.Text(), cr.body.Text(), cr.bodyMarkdown.editing)
	}
	cr.generating = true
	cr.busy = true
	h.app.finishPullRequestDraft(cr.gen, "Race title", "Race body", nil)(h.app)
	if cr.title.Text() != "Initial title" || cr.body.Text() != "Initial body" || !cr.bodyMarkdown.editing || !cr.generating {
		t.Fatalf("finishPullRequestDraft mutated form when cr.busy=true: title=%q body=%q editing=%v generating=%v", cr.title.Text(), cr.body.Text(), cr.bodyMarkdown.editing, cr.generating)
	}
	cr.busy = false
	h.app.finishPullRequestDraft(cr.gen, "  Generated for release  ", "## Release summary", nil)(h.app)
	if cr.generating || cr.title.Text() != "Generated for release" || cr.body.Text() != "## Release summary" || cr.bodyMarkdown.editing {
		t.Fatalf("finishPullRequestDraft did not apply valid draft: generating=%v title=%q body=%q editing=%v", cr.generating, cr.title.Text(), cr.body.Text(), cr.bodyMarkdown.editing)
	}
}

type blockingRemoteHostKernel struct {
	*remoteHostKernel
	prepareGate atomic.Pointer[blockingGate]
	prepareErr  error
	trustGate   atomic.Pointer[blockingGate]
}

func (k *blockingRemoteHostKernel) RemoteDevcontainerPrepare(ctx context.Context, form core.DevcontainerForm) (core.PreparedDevcontainer, error) {
	if gate := k.prepareGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.PreparedDevcontainer{}, err
		}
		if k.prepareErr != nil {
			return core.PreparedDevcontainer{}, k.prepareErr
		}
	}
	return k.remoteHostKernel.RemoteDevcontainerPrepare(ctx, form)
}

func (k *blockingRemoteHostKernel) RemoteWorkspaceTrust(ctx context.Context, document *string, session, workspace string) (core.RemoteWorkspaceTrustState, error) {
	if session != "" {
		if gate := k.trustGate.Load(); gate != nil {
			if err := gate.SignalAndWait(ctx); err != nil {
				return core.RemoteWorkspaceTrustState{}, err
			}
		}
	}
	return k.remoteHostKernel.RemoteWorkspaceTrust(ctx, document, session, workspace)
}

func newBlockingRemoteWorkspaceHarness(t testing.TB, storeDir ...*store.Store) (*harness, *blockingRemoteHostKernel) {
	t.Helper()
	var prefs *store.Store
	if len(storeDir) > 0 {
		prefs = storeDir[0]
	}
	return newBlockingRemoteWorkspaceHarnessWithDriver(t, prefs, []string{"en-US"}, defaultTestDriver)
}

func newBlockingRemoteWorkspaceHarnessWithDriver(t testing.TB, prefs *store.Store, languages []string, openDriver func(app.Config) (*app.Driver, func(), error)) (*harness, *blockingRemoteHostKernel) {
	t.Helper()
	k := &blockingRemoteHostKernel{
		remoteHostKernel: &remoteHostKernel{testKernel: &testKernel{Client: core.NewClient()}},
	}
	k.git.trust = map[string]string{remoteTestFolder: core.WorkspaceDistrusted}
	if prefs == nil {
		prefs = newTestDarkStore(t)
	}
	h := newHarnessWithDriver(t, Options{
		Kernel:    k,
		Store:     prefs,
		Languages: languages,
	}, openDriver)
	timers := &remoteTimers{}
	anchor := filepath.Join(t.TempDir(), remoteplaceholder.AnchorName)
	h.app.remoteBundle = func() (remoteserver.Bundle, error) {
		return remoteserver.Bundle{Version: "0.0.0-test", Builds: []remoteserver.Build{{
			Target: "x86_64-unknown-linux-musl", Path: "/bundle/lithe-server", SHA256: strings.Repeat("0", 64),
		}}}, nil
	}
	h.app.remoteAnchor = func() (string, error) { return anchor, nil }
	h.app.remoteAfter = timers.start
	h.app.openRemote(surfaceMenu)
	h.settle()
	h.settle()
	r := &h.app.remote
	h.clickLabeled(i18n.Shared(h.app.language(), "desktop.remote.new"))
	r.form.host.SetText(remoteTestHost)
	r.form.user.SetText("dev")
	h.redraw()
	h.clickLabeled(i18n.Shared(h.app.language(), "desktop.remote.save"))
	h.settle()
	if r.entry(r.selected) == nil || r.dirty() {
		t.Fatal("the connection was not saved and selected")
	}
	return h, k
}

func openEmptyDevcontainerForm(t *testing.T, h *harness) *remoteDevcontainer {
	t.Helper()
	if err := h.driver.Resize(1280, 1200); err != nil {
		t.Fatal(err)
	}
	h.app.trustEveryWorkspace = true
	lang := h.app.language()
	h.clickFront(i18n.Shared(lang, "desktop.remote.devcontainer.open"))
	h.settle()
	d := h.app.remote.devcontainer
	if d == nil {
		t.Fatal("Dev Container page did not open")
	}
	d.runtimeID = "test-default"
	d.runtimes.Runtimes = []core.ContainerRuntime{{
		ID:                     d.runtimeID,
		ContainerRuntimeTarget: core.ContainerRuntimeTarget{Engine: core.ContainerEngineDocker},
		Available:              true,
	}}
	h.driver.QueueOpenDirectory(t.TempDir(), nil)
	h.clickFront(i18n.Shared(lang, "desktop.remote.devcontainer.choose"))
	awaitStateWithin(t, h, 10*time.Second, "the folder's configurations", func() bool {
		return d != nil && !d.reading && (d.read != "" || d.err != "")
	})
	h.settle()
	if !d.create {
		t.Fatalf("empty folder did not enter create mode (configs=%+v)", d.configs)
	}
	return d
}

func TestRemoteDevcontainerFormDisabledFieldsRejectInputWhileBusy(t *testing.T) {
	h, k := newBlockingRemoteWorkspaceHarness(t)
	d := openEmptyDevcontainerForm(t, h)
	k.prepareErr = errors.New("prepare blocked")
	gate := newBlockingGate(t)
	k.prepareGate.Store(gate)

	lang := h.app.language()
	nameLabel := i18n.Shared(lang, "desktop.remote.devcontainer.form.name")
	imageLabel := i18n.Shared(lang, "desktop.remote.devcontainer.form.image")
	userLabel := i18n.Shared(lang, "desktop.remote.devcontainer.form.remoteUser")
	folderLabel := i18n.Shared(lang, "desktop.remote.devcontainer.form.workspaceFolder")
	portsLabel := i18n.Shared(lang, "desktop.remote.devcontainer.form.ports")
	postCreateLabel := i18n.Shared(lang, "desktop.remote.devcontainer.form.postCreateCommand")
	createLabel := i18n.Shared(lang, "desktop.remote.devcontainer.createConfig")

	for _, entry := range []struct {
		label string
		text  string
	}{
		{label: nameLabel, text: "API"},
		{label: imageLabel, text: "debian:bookworm-slim"},
	} {
		hit := h.pageHit(entry.label)
		if hit.Disabled {
			t.Fatalf("%q is disabled while idle", entry.label)
		}
		h.sendClick(center(hit.Bounds))
		if err := h.driver.Type(entry.text); err != nil {
			t.Fatalf("typing %q while idle: %v", entry.label, err)
		}
		h.settle()
	}
	imageFocusID := h.driver.Snapshot().Focused
	if imageFocusID != h.pageHit(imageLabel).ID {
		t.Fatalf("focused ID = %v, want image field %v", imageFocusID, h.pageHit(imageLabel).ID)
	}

	h.app.createRemoteDevcontainerConfig()
	gate.AwaitStarted(t, "RemoteDevcontainerPrepare")
	pumpBusyFrame(t, h)
	if !d.creating || !d.busy() {
		t.Fatalf("devcontainer form state = creating:%v busy:%v, want creating && busy", d.creating, d.busy())
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, imageLabel, imageFocusID, d.image.Text, "debian:bookworm-slim")
	for _, sibling := range []struct {
		label string
		read  func() string
		want  string
	}{
		{nameLabel, d.name.Text, "API"},
		{userLabel, d.remoteUser.Text, ""},
		{folderLabel, d.workspaceFolder.Text, ""},
	} {
		assertClickedDisabledInputRejectsEdits(t, h, sibling.label, sibling.read, sibling.want)
	}
	scrollPoint := center(h.pageHit(imageLabel).Bounds)
	if err := h.driver.Scroll(gfx.ScrollEvent{X: scrollPoint.X, Y: scrollPoint.Y, DeltaY: 500, Precise: true}); err != nil {
		t.Fatal(err)
	}
	pumpBusyFrame(t, h)
	for _, sibling := range []struct {
		label string
		read  func() string
		want  string
	}{
		{portsLabel, d.ports.Text, ""},
		{postCreateLabel, d.postCreate.Text, ""},
	} {
		assertClickedDisabledInputRejectsEdits(t, h, sibling.label, sibling.read, sibling.want)
	}
	createHit := h.pageHit(createLabel)
	if !createHit.Disabled {
		t.Fatalf("%q button hit disabled = false while creating, want true", createLabel)
	}
	h.sendClick(center(createHit.Bounds))
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("RemoteDevcontainerPrepare calls while creating = %d, want 1", got)
	}

	k.prepareGate.Store(nil)
	gate.Release()
	h.settle()
	if d.creating || d.busy() {
		t.Fatalf("devcontainer form remained busy after error: creating=%v", d.creating)
	}
	if err := h.driver.Scroll(gfx.ScrollEvent{X: scrollPoint.X, Y: scrollPoint.Y, DeltaY: -500, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	imageHit := h.pageHit(imageLabel)
	if imageHit.Disabled {
		t.Fatal("devcontainer image field remained disabled after prepare finished")
	}
	h.sendClick(center(imageHit.Bounds))
	if err := h.driver.Type("-v2"); err != nil {
		t.Fatalf("typing devcontainer image after recovery: %v", err)
	}
	h.settle()
	if got := d.image.Text(); got != "debian:bookworm-slim-v2" {
		t.Fatalf("devcontainer image after recovery = %q, want %q", got, "debian:bookworm-slim-v2")
	}
}

func TestRemoteBrowserDisabledPathFieldRejectsInputWhileOpening(t *testing.T) {
	h, k := newBlockingRemoteWorkspaceHarness(t)
	b := h.connectAndBrowse(t)
	k.set(func(k *remoteHostKernel) {
		k.git.trustErr = &core.Error{Command: "remote.workspaceTrust", Code: core.CodeWorkspaceNotFound}
	})
	gate := newBlockingGate(t)
	k.trustGate.Store(gate)

	lang := h.app.language()
	pathLabel := i18n.Shared(lang, "desktop.remote.browse.path")
	goLabel := i18n.Shared(lang, "desktop.remote.browse.go")
	backLabel := i18n.Shared(lang, "desktop.remote.browse.back")
	disconnectLabel := i18n.Shared(lang, "desktop.remote.browse.disconnect")
	openingLabel := i18n.Shared(lang, "desktop.remote.browse.opening")

	pathHit := h.pageHit(pathLabel)
	if pathHit.Disabled {
		t.Fatal("remote browser path field is disabled while idle")
	}
	h.sendClick(center(pathHit.Bounds))
	if err := h.driver.Type("/project"); err != nil {
		t.Fatalf("typing remote path while idle: %v", err)
	}
	h.settle()
	wantPath := remoteTestHome + "/project"
	if got := b.path.Text(); got != wantPath {
		t.Fatalf("remote path before opening = %q, want %q", got, wantPath)
	}
	pathFocusID := h.driver.Snapshot().Focused
	if pathFocusID != h.pageHit(pathLabel).ID {
		t.Fatalf("focused ID = %v, want remote path field %v", pathFocusID, h.pageHit(pathLabel).ID)
	}

	h.app.openRemoteFolder()
	gate.AwaitStarted(t, "RemoteWorkspaceTrust")
	pumpBusyFrame(t, h)
	if !b.opening {
		t.Fatal("remote browser did not enter opening state")
	}

	assertFocusedInputDisabledAndRejectsEdits(t, h, pathLabel, pathFocusID, b.path.Text, wantPath)
	for _, btn := range []string{goLabel, backLabel, disconnectLabel, openingLabel} {
		if !h.pageHit(btn).Disabled {
			t.Fatalf("%q button hit disabled = false while opening, want true", btn)
		}
	}
	h.sendClick(center(h.pageHit(openingLabel).Bounds))
	if got := gate.calls.Load(); got != 1 {
		t.Fatalf("RemoteWorkspaceTrust calls while opening = %d, want 1", got)
	}

	k.trustGate.Store(nil)
	gate.Release()
	h.settle()
	if b.opening {
		t.Fatal("remote browser remained opening after error")
	}
	pathHit = h.pageHit(pathLabel)
	if pathHit.Disabled {
		t.Fatal("remote browser path field remained disabled after opening finished")
	}
	h.sendClick(center(pathHit.Bounds))
	if err := h.driver.Type("/src"); err != nil {
		t.Fatalf("typing remote path after recovery: %v", err)
	}
	h.settle()
	if got := b.path.Text(); got != wantPath+"/src" {
		t.Fatalf("remote path after recovery = %q, want %q", got, wantPath+"/src")
	}
}

type blockingRunConfigKernel struct {
	*testKernel
	copyGate    atomic.Pointer[blockingGate]
	arrangeGate atomic.Pointer[blockingGate]
	mu          sync.Mutex
	copyErr     error
	arrangeErr  error
	resolveErr  error
}

func (k *blockingRunConfigKernel) setErrors(copyErr, arrangeErr, resolveErr error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.copyErr, k.arrangeErr, k.resolveErr = copyErr, arrangeErr, resolveErr
}

func (k *blockingRunConfigKernel) CopyRunConfiguration(ctx context.Context, root, configurationID, name string, plugins []core.RunInstalledPlugin) (string, []core.RunConfigChange, error) {
	if gate := k.copyGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return "", nil, err
		}
	}
	k.mu.Lock()
	err := k.copyErr
	k.mu.Unlock()
	if err != nil {
		return "", nil, err
	}
	return k.testKernel.CopyRunConfiguration(ctx, root, configurationID, name, plugins)
}

func (k *blockingRunConfigKernel) ArrangeRunConfigurations(ctx context.Context, request core.RunConfigArrangement) ([]core.RunConfigChange, error) {
	if gate := k.arrangeGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return nil, err
		}
	}
	k.mu.Lock()
	err := k.arrangeErr
	k.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return k.testKernel.ArrangeRunConfigurations(ctx, request)
}

func (k *blockingRunConfigKernel) ResolveRunConfigurations(ctx context.Context, root string, plugins []core.RunInstalledPlugin) (core.RunConfigResolution, error) {
	k.mu.Lock()
	err := k.resolveErr
	k.mu.Unlock()
	if err != nil {
		return core.RunConfigResolution{}, err
	}
	return k.testKernel.ResolveRunConfigurations(ctx, root, plugins)
}

func TestRunConfigDialogCopyAndFolderDisabledFieldsRejectInputWhileSaving(t *testing.T) {
	t.Run("copy-name", func(t *testing.T) {
		root := t.TempDir()
		kernel := &blockingRunConfigKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h, p := loadedRunConfigs(t, kernel, root)
		copyGate := newBlockingGate(t)

		original := p.runConfigs.selected
		d := &p.runConfigs.dialog
		h.app.post(func(a *App) { a.openRunConfigDialog(p, original) })
		awaitStateWithin(t, h, 10*time.Second, "the original's editor", func() bool {
			draft := d.drafts[original]
			return draft != nil && draft.editor != nil && !draft.editor.loading
		})
		h.app.post(func(a *App) { a.copyRunConfigDraft(p) })
		h.settle()

		draft := d.drafts[d.selected]
		if draft == nil || draft.copyOf != original {
			t.Fatalf("copy draft = %+v, want copyOf %q", draft, original)
		}
		lang := h.app.language()
		nameLabel, ok := runConfigFieldLabel(lang, "name")
		if !ok {
			t.Fatal("missing name label for run config copy")
		}
		applyLabel := i18n.Shared(lang, "desktop.runConfig.apply")
		okLabel := i18n.Shared(lang, "desktop.runConfig.ok")

		nameHit := h.pageHit(nameLabel)
		if nameHit.Disabled {
			t.Fatal("copy name field is disabled while idle")
		}
		h.sendClick(center(nameHit.Bounds))
		if err := h.driver.Type(" Draft"); err != nil {
			t.Fatalf("typing copy name while idle: %v", err)
		}
		h.settle()
		wantCopy := draft.copyName
		if !strings.HasSuffix(wantCopy, " Draft") {
			t.Fatalf("copy name = %q, want suffix Draft", wantCopy)
		}
		copyFocusID := h.driver.Snapshot().Focused
		if copyFocusID != h.pageHit(nameLabel).ID {
			t.Fatalf("focused ID = %v, want copy name field %v", copyFocusID, h.pageHit(nameLabel).ID)
		}

		kernel.setErrors(errors.New("copy blocked"), nil, nil)
		kernel.copyGate.Store(copyGate)
		h.app.applyRunConfigDialog(p, runConfigDialogApply)
		copyGate.AwaitStarted(t, "CopyRunConfiguration")
		pumpBusyFrame(t, h)
		if !d.saving {
			t.Fatal("run config dialog did not enter saving state")
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, nameLabel, copyFocusID, func() string { return draft.copyName }, wantCopy)
		if !h.pageHit(applyLabel).Disabled || !h.pageHit(okLabel).Disabled {
			t.Fatalf("footer buttons while saving copy = apply:%v ok:%v, want both disabled", h.pageHit(applyLabel).Disabled, h.pageHit(okLabel).Disabled)
		}
		h.sendClick(center(h.pageHit(applyLabel).Bounds))
		if got := copyGate.calls.Load(); got != 1 {
			t.Fatalf("CopyRunConfiguration calls while saving = %d, want 1", got)
		}

		kernel.copyGate.Store(nil)
		copyGate.Release()
		awaitStateWithin(t, h, 10*time.Second, "copy save failure recovery", func() bool {
			return !d.saving && !p.runConfigs.loading
		})
		pumpBusyFrame(t, h)
		if draft.copied {
			t.Fatal("copy draft marked copied despite copy error")
		}
		nameHit = h.pageHit(nameLabel)
		if nameHit.Disabled {
			t.Fatal("copy name field remained disabled after copy failed")
		}
		h.sendClick(center(nameHit.Bounds))
		if err := h.driver.Type(" Retry"); err != nil {
			t.Fatalf("typing copy name after recovery: %v", err)
		}
		h.settle()
		wantCopiedName := draft.copyName
		if wantCopiedName != wantCopy+" Retry" {
			t.Fatalf("copy name after recovery = %q, want %q", wantCopiedName, wantCopy+" Retry")
		}

		// Verify draft.copied == true alone keeps the copy name field disabled when d.saving == false.
		kernel.setErrors(nil, nil, errors.New("resolve held back"))
		h.app.applyRunConfigDialog(p, runConfigDialogApply)
		awaitStateWithin(t, h, 10*time.Second, "copied state with d.saving false", func() bool {
			return !d.saving && !p.runConfigs.loading && draft.copied
		})
		pumpBusyFrame(t, h)
		assertClickedDisabledInputRejectsEdits(t, h, nameLabel, func() string { return draft.copyName }, wantCopiedName)
	})

	t.Run("folder-name", func(t *testing.T) {
		kernel := &blockingRunConfigKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h := newHarnessWithOptions(t, Options{
			Kernel:    kernel,
			Store:     newTestDarkStore(t),
			Languages: []string{"en-US"},
		})
		h.open(t.TempDir())
		p := h.app.project
		h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
		awaitStateWithin(t, h, 10*time.Second, "the empty configuration list", func() bool {
			s := &p.runConfigs
			return s.generation > 0 && !s.loading && s.types != nil
		})
		ids := savedShellRuns(t, h, p, "Alpha")

		arrangeGate := newBlockingGate(t)
		d := &p.runConfigs.dialog
		h.app.post(func(a *App) {
			a.selectRunConfigDraft(p, ids["Alpha"])
			a.addRunConfigFolder(p)
		})
		h.settle()
		if d.selected != "" || d.node.folder == "" {
			t.Fatalf("expected selected folder node, got selected=%q node=%+v", d.selected, d.node)
		}

		lang := h.app.language()
		nameLabel, ok := runConfigFieldLabel(lang, "name")
		if !ok {
			t.Fatal("missing name label for run config folder")
		}
		applyLabel := i18n.Shared(lang, "desktop.runConfig.apply")
		okLabel := i18n.Shared(lang, "desktop.runConfig.ok")

		nameHit := h.pageHit(nameLabel)
		if nameHit.Disabled {
			t.Fatal("folder name field is disabled while idle")
		}
		h.sendClick(center(nameHit.Bounds))
		if err := h.driver.Type(" Services"); err != nil {
			t.Fatalf("typing folder name while idle: %v", err)
		}
		h.settle()
		wantFolder := d.folderName
		if !strings.HasSuffix(wantFolder, " Services") {
			t.Fatalf("folder name = %q, want suffix Services", wantFolder)
		}
		folderFocusID := h.driver.Snapshot().Focused
		if folderFocusID != h.pageHit(nameLabel).ID {
			t.Fatalf("focused ID = %v, want folder name field %v", folderFocusID, h.pageHit(nameLabel).ID)
		}

		kernel.setErrors(nil, errors.New("arrange blocked"), nil)
		kernel.arrangeGate.Store(arrangeGate)
		h.app.applyRunConfigDialog(p, runConfigDialogApply)
		arrangeGate.AwaitStarted(t, "ArrangeRunConfigurations")
		pumpBusyFrame(t, h)
		if !d.saving {
			t.Fatal("run config dialog did not enter saving state for folder")
		}

		assertFocusedInputDisabledAndRejectsEdits(t, h, nameLabel, folderFocusID, func() string { return d.folderName }, wantFolder)
		if !h.pageHit(applyLabel).Disabled || !h.pageHit(okLabel).Disabled {
			t.Fatalf("footer buttons while saving folder = apply:%v ok:%v, want both disabled", h.pageHit(applyLabel).Disabled, h.pageHit(okLabel).Disabled)
		}
		h.sendClick(center(h.pageHit(applyLabel).Bounds))
		if got := arrangeGate.calls.Load(); got != 1 {
			t.Fatalf("ArrangeRunConfigurations calls while saving = %d, want 1", got)
		}

		kernel.arrangeGate.Store(nil)
		arrangeGate.Release()
		awaitStateWithin(t, h, 10*time.Second, "folder arrange recovery", func() bool {
			return !d.saving && !p.runConfigs.loading
		})
		pumpBusyFrame(t, h)
		nameHit = h.pageHit(nameLabel)
		if nameHit.Disabled {
			t.Fatal("folder name field remained disabled after arrange failed")
		}
		h.sendClick(center(nameHit.Bounds))
		if err := h.driver.Type(" Ops"); err != nil {
			t.Fatalf("typing folder name after recovery: %v", err)
		}
		h.settle()
		if got := d.folderName; got != wantFolder+" Ops" {
			t.Fatalf("folder name after recovery = %q, want %q", got, wantFolder+" Ops")
		}
	})
}

type blockingBuildOptionsKernel struct {
	*testKernel
	resolveGate atomic.Pointer[blockingGate]
	editGate    atomic.Pointer[blockingGate]
	mu          sync.Mutex
	editErr     error
}

func (k *blockingBuildOptionsKernel) setEditErr(err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.editErr = err
}

func (k *blockingBuildOptionsKernel) ResolveStoredBuildOptions(ctx context.Context, document, local json.RawMessage) (core.BuildStoredOptions, error) {
	if gate := k.resolveGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.BuildStoredOptions{}, err
		}
	}
	return k.testKernel.ResolveStoredBuildOptions(ctx, document, local)
}

func (k *blockingBuildOptionsKernel) EditBuildIgnoredPaths(ctx context.Context, request core.BuildIgnoredPathsEditRequest) (core.BuildIgnoredPathsEdit, error) {
	if gate := k.editGate.Load(); gate != nil {
		if err := gate.SignalAndWait(ctx); err != nil {
			return core.BuildIgnoredPathsEdit{}, err
		}
	}
	k.mu.Lock()
	err := k.editErr
	k.mu.Unlock()
	if err != nil {
		return core.BuildIgnoredPathsEdit{}, err
	}
	return k.testKernel.EditBuildIgnoredPaths(ctx, request)
}

func openIgnoredPathsProjectWithDriver(t testing.TB, prefs *store.Store, languages []string, kernel Kernel, openDriver func(app.Config) (*app.Driver, func(), error)) (*harness, *project) {
	t.Helper()
	if prefs == nil {
		prefs = newTestDarkStore(t)
	}
	pluginRoot := t.TempDir()
	installed := filepath.Join(pluginRoot, "dev.lithe.test.ignored-paths", "1.0.0")
	if err := os.MkdirAll(installed, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(ignoredPathsManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(prefs).SetEnabled("dev.lithe.test.ignored-paths", true); err != nil {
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
	h := newHarnessWithDriver(t, Options{
		Kernel:       kernel,
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   pluginRoot,
		Store:        prefs,
		Languages:    languages,
	}, openDriver)
	h.open(root)
	p := h.app.project
	if p == nil {
		t.Fatal("the project did not open")
	}
	h.app.reduceChrome(core.ToggleChrome(itemBuild))
	h.awaitBuildDetection(p)
	return h, p
}

func TestBuildOptionsIgnoredPathsDisabledAreaRejectsInputWhileBusy(t *testing.T) {
	kernel := &blockingBuildOptionsKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h, p := openIgnoredPathsProject(t, "", kernel)

	lang := h.app.language()
	patternsLabel := i18n.Shared(lang, "desktop.build.ignoredPaths")
	saveLabel := i18n.Shared(lang, "ui.save")
	restoreLabel := i18n.Shared(lang, "native.restoreDefault")

	// Phase 1: !g.loaded / e.loading disables the patterns TextArea while reading stored options.
	resolveGate := newBlockingGate(t)
	kernel.resolveGate.Store(resolveGate)
	h.app.openBuildOptions(p, nil)
	resolveGate.AwaitStarted(t, "ResolveStoredBuildOptions")
	pumpBusyFrame(t, h)
	if !p.build.options.loading || p.build.options.ignored.loaded {
		t.Fatalf("build options loading state = loading:%v loaded:%v, want loading && !loaded", p.build.options.loading, p.build.options.ignored.loaded)
	}
	assertClickedDisabledInputRejectsEdits(t, h, patternsLabel, func() string { return p.build.options.ignored.text }, "")
	if !h.pageHit(saveLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while loading, want true", saveLabel)
	}

	kernel.resolveGate.Store(nil)
	resolveGate.Release()
	h.awaitIgnoredPathsLoaded(p)

	// Phase 2: e.saving transitions the focused patterns TextArea to disabled and blocks duplicate saves.
	patternsHit := h.pageHit(patternsLabel)
	if patternsHit.Disabled {
		t.Fatal("build ignored paths area is disabled after loading")
	}
	h.sendClick(center(patternsHit.Bounds))
	if err := h.driver.Type("\ncustom-out/"); err != nil {
		t.Fatalf("typing ignored paths while idle: %v", err)
	}
	h.settle()
	wantPatterns := p.build.options.ignored.text
	if !strings.Contains(wantPatterns, "custom-out/") {
		t.Fatalf("ignored paths before save = %q, want custom-out/", wantPatterns)
	}
	patternsFocusID := h.driver.Snapshot().Focused
	if patternsFocusID != h.pageHit(patternsLabel).ID {
		t.Fatalf("focused ID = %v, want ignored paths area %v", patternsFocusID, h.pageHit(patternsLabel).ID)
	}

	saveGate := newBlockingGate(t)
	kernel.setEditErr(errors.New("save ignored paths blocked"))
	kernel.editGate.Store(saveGate)
	h.app.saveBuildOptions(p)
	saveGate.AwaitStarted(t, "EditBuildIgnoredPaths save")
	pumpBusyFrame(t, h)
	if !p.build.options.saving {
		t.Fatal("build options dialog did not enter saving state")
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, patternsLabel, patternsFocusID, func() string { return p.build.options.ignored.text }, wantPatterns)
	if !h.pageHit(saveLabel).Disabled {
		t.Fatalf("%q button hit disabled = false while saving, want true", saveLabel)
	}
	h.sendClick(center(h.pageHit(saveLabel).Bounds))
	if got := saveGate.calls.Load(); got != 1 {
		t.Fatalf("EditBuildIgnoredPaths save calls while busy = %d, want 1", got)
	}

	kernel.editGate.Store(nil)
	saveGate.Release()
	h.settleUntil("build options save failure clears busy", func() bool {
		return !p.build.options.saving && !p.build.optionSaving
	})
	patternsHit = h.pageHit(patternsLabel)
	if patternsHit.Disabled {
		t.Fatal("build ignored paths area remained disabled after save failed")
	}
	h.sendClick(center(patternsHit.Bounds))
	if err := h.driver.Type("\nmore/"); err != nil {
		t.Fatalf("typing ignored paths after save failure recovery: %v", err)
	}
	h.settle()

	// Phase 3: Save real local overrides, reopen, and verify g.restoring disables the focused TextArea.
	kernel.setEditErr(nil)
	h.app.saveBuildOptions(p)
	h.settleUntil("build options dialog closed after saving local overrides", func() bool {
		return !p.build.options.open && !p.build.optionSaving
	})
	h.awaitBuildDetection(p)

	h.app.openBuildOptions(p, nil)
	h.awaitIgnoredPathsLoaded(p)
	if p.build.options.ignored.source != core.BuildIgnoredPathsLocal {
		t.Fatalf("ignored paths source = %q, want %q", p.build.options.ignored.source, core.BuildIgnoredPathsLocal)
	}
	if _, ok := h.findPageHit(restoreLabel); !ok {
		t.Fatalf("missing %q button when local override is active", restoreLabel)
	}
	h.sendClick(center(h.pageHit(patternsLabel).Bounds))
	h.settle()
	wantLocal := p.build.options.ignored.text
	restoreFocusID := h.driver.Snapshot().Focused
	if restoreFocusID != h.pageHit(patternsLabel).ID {
		t.Fatalf("focused ID = %v, want ignored paths area %v", restoreFocusID, h.pageHit(patternsLabel).ID)
	}

	restoreGate := newBlockingGate(t)
	kernel.setEditErr(errors.New("restore ignored paths blocked"))
	kernel.editGate.Store(restoreGate)
	h.app.readBuildIgnoredPaths(p, true)
	restoreGate.AwaitStarted(t, "EditBuildIgnoredPaths restore")
	pumpBusyFrame(t, h)
	if !p.build.options.ignored.restoring {
		t.Fatal("build options dialog did not enter restoring state")
	}
	assertFocusedInputDisabledAndRejectsEdits(t, h, patternsLabel, restoreFocusID, func() string { return p.build.options.ignored.text }, wantLocal)
	if !h.pageHit(restoreLabel).Disabled || !h.pageHit(saveLabel).Disabled {
		t.Fatalf("buttons while restoring = restore:%v save:%v, want both disabled", h.pageHit(restoreLabel).Disabled, h.pageHit(saveLabel).Disabled)
	}
	h.sendClick(center(h.pageHit(restoreLabel).Bounds))
	if got := restoreGate.calls.Load(); got != 1 {
		t.Fatalf("EditBuildIgnoredPaths restore calls while busy = %d, want 1", got)
	}

	kernel.editGate.Store(nil)
	restoreGate.Release()
	h.settleUntil("build options restore recovery", func() bool {
		return !p.build.options.ignored.restoring && !p.build.options.loading
	})
	patternsHit = h.pageHit(patternsLabel)
	if patternsHit.Disabled {
		t.Fatal("build ignored paths area remained disabled after restore failed")
	}
	h.sendClick(center(patternsHit.Bounds))
	if err := h.driver.Type("\nafter-restore/"); err != nil {
		t.Fatalf("typing ignored paths after restore recovery: %v", err)
	}
	h.settle()
	if got := p.build.options.ignored.text; got == wantLocal || !strings.Contains(got, "after-restore/") {
		t.Fatalf("ignored paths after restore recovery = %q, want it to include %q", got, "after-restore/")
	}
}
