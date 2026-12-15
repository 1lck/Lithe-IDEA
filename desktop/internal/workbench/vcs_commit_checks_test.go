package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

type stubPreCommitChecker struct {
	on      bool
	runFunc func(context.Context, preCommitCheckContext) (preCommitCheckContribution, error)
}

func (s stubPreCommitChecker) enabled(preCommitCheckContext) bool { return s.on }
func (s stubPreCommitChecker) run(ctx context.Context, c preCommitCheckContext) (preCommitCheckContribution, error) {
	return s.runFunc(ctx, c)
}

func TestPreCommitPipelineComposesHostAndExtraCheckers(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	mainFile := filepath.Join(root, "main.go")
	diagSet := h.app.pluginDiagnosticSet("dev.lithe.test.diag")
	if err := diagSet.Replace(mainFile, []plugindiag.Diagnostic{{
		FileKey:  mainFile,
		Line:     2,
		Severity: plugindiag.SeverityWarning,
		Message:  "unused value",
	}}); err != nil {
		t.Fatal(err)
	}

	h.app.settings.SkipCommitMessageChecks = false
	h.app.settings.CommitAnalyzeCode = true

	var state preCommitCheckState
	var proceeded atomic.Bool
	extraCalled := false
	started := h.app.runPreCommitChecks(p, &state, preCommitCheckRequest{
		logOperation: "test_precommit_compose",
		message:      "subject\nmissing blank line",
		defaultRoot:  root,
		scopes:       []preCommitCheckScope{{root: root, paths: []string{"main.go"}}},
		capabilities: preCommitCheckCapabilities{allowAnalyze: true},
		extraCheckers: []preCommitChecker{stubPreCommitChecker{
			on: true,
			runFunc: func(context.Context, preCommitCheckContext) (preCommitCheckContribution, error) {
				extraCalled = true
				return preCommitCheckContribution{
					todos:      []core.GitCommitFinding{{Kind: core.CommitFindingTODO, Path: "main.go", Line: 4, Text: "// TODO: custom"}},
					todoRoots:  []string{root},
					todoLabels: []string{""},
				}, nil
			},
		}},
		onProceed: func(*App) { proceeded.Store(true) },
	})
	if !started {
		t.Fatal("expected async pre-commit pipeline to start")
	}
	h.await("composed pre-commit checks", func() bool { return !state.checking })
	if !extraCalled || proceeded.Load() || state.checks == nil {
		t.Fatalf("extraCalled=%v proceeded=%v checks=%+v", extraCalled, proceeded.Load(), state.checks)
	}
	if len(state.checks.message) != 1 || len(state.checks.problems) != 1 || len(state.checks.todos) != 1 {
		t.Fatalf("combined findings = %+v, want 1 message + 1 problem + 1 extra", state.checks)
	}
}

func TestPreCommitPipelineAdvisoryErrorKeepsFindingsAndProceedsWhenClean(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	h.app.settings.SkipCommitMessageChecks = true

	// Advisory error alone does not block proceeding.
	var state preCommitCheckState
	var proceeded atomic.Bool
	started := h.app.runPreCommitChecks(p, &state, preCommitCheckRequest{
		logOperation: "test_precommit_advisory",
		message:      "clean message",
		defaultRoot:  root,
		scopes:       []preCommitCheckScope{{root: root}},
		extraCheckers: []preCommitChecker{stubPreCommitChecker{
			on: true,
			runFunc: func(context.Context, preCommitCheckContext) (preCommitCheckContribution, error) {
				return preCommitCheckContribution{}, errors.New("checker failed")
			},
		}},
		onProceed: func(*App) { proceeded.Store(true) },
	})
	if !started {
		t.Fatal("expected failing checker run to start")
	}
	h.await("advisory failure settled", func() bool { return !state.checking && proceeded.Load() })
	if state.checks != nil {
		t.Fatalf("advisory failure alone opened modal: %+v", state.checks)
	}

	// Advisory error in one checker preserves findings from another checker.
	state = preCommitCheckState{}
	proceeded.Store(false)
	h.app.settings.SkipCommitMessageChecks = false
	started = h.app.runPreCommitChecks(p, &state, preCommitCheckRequest{
		logOperation: "test_precommit_partial",
		message:      "subject\nmissing blank line",
		defaultRoot:  root,
		scopes:       []preCommitCheckScope{{root: root}},
		extraCheckers: []preCommitChecker{stubPreCommitChecker{
			on: true,
			runFunc: func(context.Context, preCommitCheckContext) (preCommitCheckContribution, error) {
				return preCommitCheckContribution{}, errors.New("extra checker failed")
			},
		}},
		onProceed: func(*App) { proceeded.Store(true) },
	})
	if !started {
		t.Fatal("expected partial failure run to start")
	}
	h.await("partial failure settled", func() bool { return !state.checking })
	if proceeded.Load() || state.checks == nil || len(state.checks.message) != 1 {
		t.Fatalf("proceeded=%v checks=%+v, want message finding preserved", proceeded.Load(), state.checks)
	}
}

func TestPreCommitPipelineStaleGenerationGuardDropsLateResult(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root := t.TempDir()
	h.open(root)
	p := h.app.project
	h.app.settings.SkipCommitMessageChecks = true

	gate := newBlockingGate(t)
	var state preCommitCheckState
	var proceeded atomic.Bool
	started := h.app.runPreCommitChecks(p, &state, preCommitCheckRequest{
		logOperation: "test_precommit_stale",
		message:      "clean message",
		defaultRoot:  root,
		scopes:       []preCommitCheckScope{{root: root}},
		extraCheckers: []preCommitChecker{stubPreCommitChecker{
			on: true,
			runFunc: func(ctx context.Context, _ preCommitCheckContext) (preCommitCheckContribution, error) {
				if err := gate.SignalAndWait(ctx); err != nil {
					return preCommitCheckContribution{}, err
				}
				return preCommitCheckContribution{
					message: []core.GitCommitFinding{{Kind: core.CommitFindingMissingBlank}},
				}, nil
			},
		}},
		onProceed: func(*App) { proceeded.Store(true) },
	})
	if !started {
		t.Fatal("expected blocked check run to start")
	}
	gate.AwaitStarted(t, "blocking pre-commit checker")
	h.app.cancelPreCommitChecks(&state)
	if state.checking {
		t.Fatal("state remained checking after cancel")
	}
	gate.Release()
	h.settle()
	if proceeded.Load() || state.checks != nil || state.checking {
		t.Fatalf("stale completion mutated state: proceeded=%v checks=%+v checking=%v", proceeded.Load(), state.checks, state.checking)
	}
}

func TestVcsCommitChecksOptionsCancelAndCommitAnyway(t *testing.T) {
	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, []string{"en-US"}, nil)
	p, view, state := openVcsDisabledTarget(t, h)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()
	var workingCopy string
	for _, candidate := range p.vcs.detection.Roots {
		if candidate.ID == view.root {
			workingCopy = candidate.Path
		}
	}

	optsHit, ok := h.findPageHit(h.app.text.Commit.Options)
	if !ok {
		t.Fatalf("version control commit area does not offer %q", h.app.text.Commit.Options)
	}
	h.click(center(optsHit.Bounds))
	if _, ok := h.findPageHit(h.shared("desktop.commitChecks.checkTodo")); ok {
		t.Fatal("plugin VCS offered Git-only Check TODO option")
	}
	msgCheck := h.shared("desktop.commitChecks.checkMessage")
	analyzeCheck := h.shared("desktop.commitChecks.analyzeCode")
	h.clickNamed(msgCheck)
	if !h.app.settings.SkipCommitMessageChecks {
		t.Fatal("message check did not turn off from VCS options")
	}
	h.clickNamed(msgCheck)
	h.clickNamed(analyzeCheck)
	if h.app.settings.SkipCommitMessageChecks || !h.app.settings.CommitAnalyzeCode {
		t.Fatalf("settings = %+v, want message and code analysis checks enabled", h.app.settings)
	}
	h.click(center(optsHit.Bounds))

	draft := strings.Repeat("x", 73)
	h.sendClick(center(h.pageHit(h.app.text.Commit.MessageLabel).Bounds))
	if err := h.driver.Type(draft); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.click(center(h.vcsCommitButton("notes.txt")))
	h.await("pre-commit checks modal", func() bool {
		_, ok := h.findPageHit(h.shared("desktop.commitChecks.commitAnyway"))
		return ok
	})
	if _, err := os.Stat(filepath.Join(workingCopy, ".fakevcs", "checkin.json")); err == nil {
		t.Fatal("provider checkin ran before Commit Anyway")
	}

	h.clickNamed(h.shared("desktop.commitChecks.cancel"))
	if view.message.Text() != draft {
		t.Fatalf("cancel lost draft: %q", view.message.Text())
	}
	if _, err := os.Stat(filepath.Join(workingCopy, ".fakevcs", "checkin.json")); err == nil {
		t.Fatal("cancel ran provider checkin")
	}

	h.click(center(h.vcsCommitButton("notes.txt")))
	h.await("second pre-commit checks modal", func() bool {
		_, ok := h.findPageHit(h.shared("desktop.commitChecks.commitAnyway"))
		return ok
	})
	h.sendNamed(h.shared("desktop.commitChecks.commitAnyway"))
	awaitStateWithin(t, h, 20*time.Second, "vcs checkin after Commit Anyway", func() bool {
		return view.busy == "" && state.change("src/main.txt") == nil
	})
	got := readVcsFixtureRequest(t, workingCopy, "checkin.json")
	if got.Message != draft || !slices.Equal(got.Paths, []string{"src/gone.txt", "src/main.txt"}) {
		t.Fatalf("checkin request = %+v, want draft and versioned paths", got)
	}
}

func TestVcsCommitChecksCodeAnalysisAndLocation(t *testing.T) {
	h := newVcsDisabledHarness(t, &testKernel{Client: core.NewClient()}, []string{"en-US"}, nil)
	p, view, _ := openVcsDisabledTarget(t, h)
	if err := h.driver.Resize(1280, 1400); err != nil {
		t.Fatal(err)
	}
	h.settle()
	var workingCopy string
	for _, candidate := range p.vcs.detection.Roots {
		if candidate.ID == view.root {
			workingCopy = candidate.Path
		}
	}

	diagSet := h.app.pluginDiagnosticSet("dev.lithe.test.diag")
	mainFile := filepath.Join(workingCopy, "src", "main.txt")
	unversionedFile := filepath.Join(workingCopy, "notes.txt")
	missingFile := filepath.Join(workingCopy, "src", "gone.txt")
	if err := diagSet.Replace(mainFile, []plugindiag.Diagnostic{{
		FileKey:  mainFile,
		Line:     1,
		Severity: plugindiag.SeverityError,
		Message:  "type mismatch",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := diagSet.Replace(unversionedFile, []plugindiag.Diagnostic{{
		FileKey:  unversionedFile,
		Line:     0,
		Severity: plugindiag.SeverityError,
		Message:  "excluded unversioned error",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := diagSet.Replace(missingFile, []plugindiag.Diagnostic{{
		FileKey:  missingFile,
		Line:     0,
		Severity: plugindiag.SeverityError,
		Message:  "missing file error",
	}}); err != nil {
		t.Fatal(err)
	}

	h.app.settings.SkipCommitMessageChecks = true
	h.app.settings.CommitAnalyzeCode = true
	h.app.post(func(*App) { view.message.SetText("fix: report code analysis") })
	h.settle()
	h.click(center(h.vcsCommitButton("notes.txt")))
	h.await("code analysis finding", func() bool {
		_, ok := h.findPageHit("src/main.txt:2")
		return ok
	})
	if _, ok := h.findPageHit("notes.txt:1"); ok {
		t.Fatal("excluded unversioned file appeared in VCS code analysis")
	}
	if _, ok := h.findPageHit("src/gone.txt:1"); ok {
		t.Fatal("missing file appeared in VCS code analysis")
	}

	h.sendNamed("src/main.txt:2")
	h.await("navigated to main.txt line 2", func() bool {
		d := p.docs.byPath(mainFile)
		if d == nil {
			return false
		}
		line, _ := d.view.Caret()
		return line == 1
	})
}

func TestVcsCommitChecksRootSwitchCancelsModalAndStaleCheck(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	rootA := t.TempDir()
	rootB := t.TempDir()
	h.open(rootA)
	p := h.app.project

	window := vcsWindow{PluginID: "dev.lithe.test.vcs-roots", Vcs: "fakevcs", DisplayName: "Fake VCS"}
	h.app.setPluginTools(nil, []vcsWindow{window})
	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{
		{ID: "repo-a", Vcs: window.Vcs, Path: rootA},
		{ID: "repo-b", Vcs: window.Vcs, Path: rootB},
	}
	id := vcsItemID(&window)
	view := p.vcs.view(id)
	view.root = "repo-a"
	view.optionsOpen = true
	view.checks = &commitCheckReport{
		defaultRoot: rootA,
		message:     []core.GitCommitFinding{{Kind: core.CommitFindingMissingBlank}},
	}
	view.checking = true
	priorGen := view.checkGen

	p.vcsTargetForRoot(id, &window, p.vcs.detection.Roots[1])
	if view.root != "repo-b" || view.checks != nil || view.checking || view.optionsOpen || view.checkGen == priorGen {
		t.Fatalf("root switch did not clear stale check state: root=%q checks=%+v checking=%v optionsOpen=%v gen=%d->%d",
			view.root, view.checks, view.checking, view.optionsOpen, priorGen, view.checkGen)
	}

	// Verify the header root picker UI callback clears check state when switching back to repo-a.
	view.rootView("repo-a").status = &core.VcsStatusReply{}
	view.rootView("repo-b").status = &core.VcsStatusReply{}
	h.chromeAction(core.SetChromeOpen(id, true))
	h.settleUntil("vcs-root selector", func() bool {
		_, ok := h.findPageHit(h.shared("native.workingCopy"))
		return ok
	})
	view.optionsOpen = true
	view.checking = true
	priorGen = view.checkGen
	h.clickNamed(h.shared("native.workingCopy"))
	h.clickNamed("repo-a")
	if view.root != "repo-a" || view.checks != nil || view.checking || view.optionsOpen || view.checkGen == priorGen {
		t.Fatalf("UI root picker did not clear stale check state: root=%q checks=%+v checking=%v optionsOpen=%v gen=%d->%d",
			view.root, view.checks, view.checking, view.optionsOpen, priorGen, view.checkGen)
	}
}
