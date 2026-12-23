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

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type spyGitTagsKernel struct {
	Kernel
	mu      sync.Mutex
	calls   atomic.Int64
	failErr error
	started chan struct{}
	release chan struct{}
	tags    []core.GitTag
	useTags bool
}

func (k *spyGitTagsKernel) GitTags(ctx context.Context, root string) ([]core.GitTag, error) {
	k.calls.Add(1)
	k.mu.Lock()
	failErr := k.failErr
	started := k.started
	release := k.release
	tags := k.tags
	useTags := k.useTags
	k.mu.Unlock()
	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if failErr != nil {
		return nil, failErr
	}
	if useTags {
		return tags, nil
	}
	return k.Kernel.GitTags(ctx, root)
}

func newTagDialogTestRepo(t *testing.T) (dir, head string) {
	t.Helper()
	dir = newTestRepository(t)
	gitRun(t, dir, "-c", "tag.gpgSign=false", "tag", "-a", "v1.0.0", "-m", "Release 1.0")
	gitRun(t, dir, "tag", "v0.9.0")
	head = gitRun(t, dir, "rev-parse", "HEAD")
	return dir, head
}

func TestBranchPopupShowsTagMetadataAndTooltip(t *testing.T) {
	dir, head := newTagDialogTestRepo(t)
	shortHead := shortTagTarget(head)
	prefs, _ := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	h.openBranches(dir)
	h.await("tag metadata loaded", func() bool {
		return h.app.branch.loaded && !h.app.branch.loading && len(h.app.branch.tags) == 2
	})
	if !h.shows("Release 1.0") {
		t.Fatalf("branch popup does not show annotated tag message %q", "Release 1.0")
	}
	if !h.shows(shortHead) {
		t.Fatalf("branch popup does not show lightweight tag target hash %q", shortHead)
	}

	annotatedTip, _ := h.restForTip(h.branchRow("v1.0.0"))
	wantAnnotatedSummary := i18n.SharedFormat(h.app.language(), "desktop.tags.summaryAnnotated", map[string]string{"hash": shortHead})
	wantMessage := i18n.SharedFormat(h.app.language(), "desktop.tags.annotationMessage", map[string]string{"message": "Release 1.0"})
	if !strings.Contains(annotatedTip, wantAnnotatedSummary) || !strings.Contains(annotatedTip, wantMessage) {
		t.Fatalf("annotated tag tooltip = %q, want %q and %q", annotatedTip, wantAnnotatedSummary, wantMessage)
	}
	if !strings.Contains(annotatedTip, "Created:") {
		t.Fatalf("annotated tag tooltip = %q, want creator date line", annotatedTip)
	}

	lightTip, _ := h.restForTip(h.branchRow("v0.9.0"))
	wantLightSummary := i18n.SharedFormat(h.app.language(), "desktop.tags.summaryLightweight", map[string]string{"hash": shortHead})
	if !strings.Contains(lightTip, wantLightSummary) {
		t.Fatalf("lightweight tag tooltip = %q, want %q", lightTip, wantLightSummary)
	}

	// Open Delete Tag dialog from the Branch popup and verify metadata card is shown.
	h.click(center(h.branchRow("v1.0.0")))
	h.click(center(h.popupHit(h.app.text.Branch.Delete)))
	h.settle()
	if h.app.branch.dialog != branchDialogTagDelete {
		t.Fatalf("branch dialog = %v, want branchDialogTagDelete", h.app.branch.dialog)
	}
	if !h.shows(wantAnnotatedSummary) || !h.shows(wantMessage) {
		t.Fatalf("delete tag dialog missing metadata (%q / %q)", wantAnnotatedSummary, wantMessage)
	}
	h.click(center(h.popupHit(i18n.Shared(h.app.language(), "desktop.tags.delete"))))
	h.await("tag deleted and cache updated", func() bool {
		return h.app.branch.dialog == branchDialogNone && !h.app.branch.busy
	})
	if _, stillCached := h.app.branch.tags["v1.0.0"]; stillCached {
		t.Fatal("deleted tag v1.0.0 stayed in branch.tags cache")
	}

	// Verify adoptLogBranches copies p.log.tags so Git Log Delete Tag dialog also shows metadata.
	p := h.app.project
	h.openLog(t, dir)
	h.await("log references and tags loaded", func() bool {
		return !p.log.loading && len(p.log.tags) == 1
	})
	h.app.adoptLogBranches(p)
	if _, ok := h.app.branch.tags["v0.9.0"]; !ok {
		t.Fatal("adoptLogBranches did not copy v0.9.0 tag metadata from p.log.tags")
	}
	h.app.beginDeleteTag(core.GitReference{FullName: "refs/tags/v0.9.0", ShortName: "v0.9.0", Kind: "tag"})
	h.redraw()
	if !h.shows(wantLightSummary) {
		t.Fatalf("delete tag dialog opened via adoptLogBranches missing %q", wantLightSummary)
	}
}

func TestGitLogRefPaneAndDetailChipTagTooltips(t *testing.T) {
	dir, head := newTagDialogTestRepo(t)
	shortHead := shortTagTarget(head)

	// Nested repository with its own annotated tag exercises nested_refs.go + foreign tag row tooltips.
	nestedDir := filepath.Join(dir, "sub")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, nestedDir, "init", "-b", "main")
	gitRun(t, nestedDir, "config", "user.email", "test@example.com")
	gitRun(t, nestedDir, "config", "user.name", "Lithe Test")
	if err := os.WriteFile(filepath.Join(nestedDir, "nested.txt"), []byte("nested\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, nestedDir, "add", "nested.txt")
	gitRun(t, nestedDir, "commit", "-qm", "nested initial")
	gitRun(t, nestedDir, "-c", "tag.gpgSign=false", "tag", "-a", "sub-v1", "-m", "Nested Release 1")
	nestedHead := gitRun(t, nestedDir, "rev-parse", "HEAD")

	prefs, _ := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	if err := h.driver.Resize(1280, 900); err != nil {
		t.Fatal(err)
	}
	p := h.openLog(t, dir)
	h.await("log tags and nested refs loaded", func() bool {
		if p.log.loading || len(p.log.tags) != 2 || len(p.log.commits) == 0 {
			return false
		}
		repos := p.workspaceRepositories()
		if len(repos) < 2 {
			return false
		}
		for _, repo := range repos {
			if repo.id != p.logRepoID() && len(p.nested.references[repo.id].tags) == 0 {
				return false
			}
		}
		return true
	})

	// Reference pane tooltip for primary repository annotated tag.
	wantMessage := i18n.SharedFormat(h.app.language(), "desktop.tags.annotationMessage", map[string]string{"message": "Release 1.0"})
	wantSummary := i18n.SharedFormat(h.app.language(), "desktop.tags.summaryAnnotated", map[string]string{"hash": shortHead})
	refHit := findTreeLabelHit(t, h, "v1.0.0")
	refTip, _ := h.restForTip(refHit)
	if !strings.Contains(refTip, wantSummary) || !strings.Contains(refTip, wantMessage) {
		t.Fatalf("Git Log ref pane tooltip for v1.0.0 = %q, want %q and %q", refTip, wantSummary, wantMessage)
	}

	// Select HEAD commit so the detail pane displays the v1.0.0 tag chip with tooltip.
	h.app.selectCommit(p, head)
	h.await("commit detail loaded", func() bool {
		return p.log.detail != nil && p.log.detail.Commit.Hash == head
	})
	h.settle()
	chipHit := findStatusHit(t, h, "v1.0.0")
	chipTip, _ := h.restForTip(chipHit)
	if !strings.Contains(chipTip, wantSummary) || !strings.Contains(chipTip, wantMessage) {
		t.Fatalf("commit detail tag chip tooltip = %q, want %q and %q", chipTip, wantSummary, wantMessage)
	}

	// Foreign tag row tooltip inside multi-repository Git Log reference pane.
	wantNestedMsg := i18n.SharedFormat(h.app.language(), "desktop.tags.annotationMessage", map[string]string{"message": "Nested Release 1"})
	wantNestedSummary := i18n.SharedFormat(h.app.language(), "desktop.tags.summaryAnnotated", map[string]string{"hash": shortTagTarget(nestedHead)})
	nestedHit := findTreeLabelHit(t, h, "sub-v1")
	nestedTip, _ := h.restForTip(nestedHit)
	if !strings.Contains(nestedTip, wantNestedSummary) || !strings.Contains(nestedTip, wantNestedMsg) {
		t.Fatalf("foreign tag row tooltip = %q (hit=%+v, repos=%d, nestedRefs=%+v), want %q and %q", nestedTip, nestedHit, len(p.workspaceRepositories()), p.nested.references, wantNestedSummary, wantNestedMsg)
	}

	// Exercise multi-repo loadLogRepos path explicitly by choosing all repositories.
	var allIDs []string
	for _, repo := range p.workspaceRepositories() {
		allIDs = append(allIDs, repo.id)
	}
	h.app.chooseLogRepos(p, allIDs)
	h.await("multi-repo log loaded", func() bool {
		return !p.log.loading && p.walksSeveral() && len(p.log.tags) == 2
	})
	if _, ok := p.log.tags["v1.0.0"]; !ok {
		t.Fatal("multi-repo loadLogRepos lost active repo tag metadata")
	}
}

func findTreeLabelHit(t *testing.T, h *harness, label string) gfx.Rect {
	t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && hit.Role != gfx.RoleStatus {
			return hit.Bounds
		}
	}
	t.Fatalf("no tree row hit labeled %q in snapshot", label)
	return gfx.Rect{}
}

func findStatusHit(t *testing.T, h *harness, label string) gfx.Rect {
	t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == label && hit.Role == gfx.RoleStatus {
			if hit.Focusable {
				t.Fatalf("status chip hit %q must not be focusable", label)
			}
			return hit.Bounds
		}
	}
	t.Fatalf("no status chip hit labeled %q in snapshot", label)
	return gfx.Rect{}
}

func TestGitTagsSkippedWhenRepoHasNoTags(t *testing.T) {
	dir := newTestRepository(t)
	gitRun(t, dir, "branch", "feature")
	spy := &spyGitTagsKernel{Kernel: gitKernel{core.NewClient()}}
	prefs, _ := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    spy,
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	h.openBranches(dir)
	p := h.openLog(t, dir)
	h.await("log loaded without tags", func() bool { return !p.log.loading })
	if got := spy.calls.Load(); got != 0 {
		t.Fatalf("GitTags called %d times on a repository without tags, want 0", got)
	}
}

func TestGitTagsFailureDegradesGracefullyAndLogsOnce(t *testing.T) {
	dir, _ := newTagDialogTestRepo(t)
	logger := &locateCaptureLog{}
	spy := &spyGitTagsKernel{
		Kernel:  gitKernel{core.NewClient()},
		failErr: errors.New("simulated git.tags failure"),
	}
	prefs, _ := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    spy,
		Store:     prefs,
		Logs:      logger,
		Languages: []string{"en-US"},
	})
	h.openBranches(dir)
	p := h.app.project
	h.await("branch popup and initial log loaded despite git.tags failure", func() bool {
		return !p.log.loading && h.app.branch.loaded && !h.app.branch.loading
	})
	if h.app.branch.err != nil {
		t.Fatalf("branch popup reported fatal error %v when only git.tags failed", h.app.branch.err)
	}
	if !h.shows("v1.0.0") {
		t.Fatal("branch popup dropped tag v1.0.0 when git.tags failed")
	}
	// openProject triggers loadLog (1) and openBranches triggers loadBranches (2).
	if got := logger.find("app.background.operation_failed", "git_tags", ""); got != 2 {
		t.Fatalf("git_tags backgroundFailed count = %d, want 2 (loadLog + loadBranches)", got)
	}

	// context.Canceled must stay silent (log-exempt: user cancel / close).
	spy.mu.Lock()
	spy.failErr = context.Canceled
	spy.mu.Unlock()
	h.app.loadBranches(h.app.project)
	h.await("branch popup reloaded with canceled git.tags", func() bool {
		return h.app.branch.loaded && !h.app.branch.loading
	})
	if got := logger.find("app.background.operation_failed", "git_tags", ""); got != 2 {
		t.Fatalf("git_tags backgroundFailed count after context.Canceled = %d, want still 2", got)
	}

	// Superseded load generation must drop stale tag results.
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseNow()
	msgOld := "Old Generation Tag"
	spy.mu.Lock()
	spy.failErr = nil
	spy.started = started
	spy.release = release
	spy.useTags = true
	spy.tags = []core.GitTag{{Name: "v1.0.0", ObjectID: "1111111", TargetID: "2222222", Message: &msgOld, IsAnnotated: true}}
	spy.mu.Unlock()

	h.app.loadBranches(h.app.project)
	waitStarted := time.NewTimer(8 * time.Second)
	defer waitStarted.Stop()
	select {
	case <-started:
	case <-waitStarted.C:
		t.Fatalf("timed out waiting for first gated GitTags started (%s)", h.taskState())
	}
	msgNew := "New Generation Tag"
	spy.mu.Lock()
	spy.started = nil
	spy.release = nil
	spy.tags = []core.GitTag{{Name: "v1.0.0", ObjectID: "3333333", TargetID: "4444444", Message: &msgNew, IsAnnotated: true}}
	spy.mu.Unlock()
	h.app.loadBranches(h.app.project)
	h.await("newer branch load finished", func() bool {
		return h.app.branch.loaded && !h.app.branch.loading && h.app.branch.tags["v1.0.0"].ObjectID == "3333333"
	})
	releaseNow()
	h.settle()
	if got := h.app.branch.tags["v1.0.0"].ObjectID; got != "3333333" {
		t.Fatalf("stale generation overwrote branch.tags ObjectID = %q, want 3333333", got)
	}
}

func TestRemoteWorkspaceGitTagsUsesRemoteKernel(t *testing.T) {
	h, k, _, _ := remoteWorkspaceHarness(t)
	t.Cleanup(h.disposeTabs)
	msg := "Remote Release 3.0"
	k.trustAtHost(core.WorkspaceTrusted, ".")
	k.set(func(k *remoteHostKernel) {
		k.git.references = core.GitReferences{
			References: []core.GitReference{
				{FullName: "refs/heads/main", ShortName: "main", Kind: "local", IsCurrent: true},
				{FullName: "refs/tags/v3.0.0", ShortName: "v3.0.0", Kind: "tag", PeelsToCommit: true},
			},
		}
		k.git.tags = []core.GitTag{{
			Name:        "v3.0.0",
			ObjectID:    "abcdef1234567890",
			TargetID:    "1234567890abcdef",
			Message:     &msg,
			Date:        "2026-12-20T10:30:00+08:00",
			IsAnnotated: true,
		}}
	})
	p := h.openRemoteTestProject(t)
	h.awaitRemoteGit(p)
	h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
	h.await("remote branch popup loaded tags", func() bool {
		return h.app.branch.open && h.app.branch.loaded && !h.app.branch.loading && len(h.app.branch.tags) == 1
	})
	if !h.shows("Remote Release 3.0") {
		t.Fatal("remote branch popup did not display remote tag message")
	}
	tip, _ := h.restForTip(h.branchRow("v3.0.0"))
	if !strings.Contains(tip, "Remote Release 3.0") || !strings.Contains(tip, "1234567") || !strings.Contains(tip, "2026-12-20 10:30") {
		t.Fatalf("remote tag tooltip = %q, want message, target hash, and formatted date", tip)
	}
}

func TestAdoptLogRepositoryAtSyncsTags(t *testing.T) {
	dir, _ := newTagDialogTestRepo(t)
	nestedDir := filepath.Join(dir, "sub")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, nestedDir, "init", "-b", "main")
	gitRun(t, nestedDir, "config", "user.email", "test@example.com")
	gitRun(t, nestedDir, "config", "user.name", "Lithe Test")
	if err := os.WriteFile(filepath.Join(nestedDir, "nested.txt"), []byte("nested\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, nestedDir, "add", "nested.txt")
	gitRun(t, nestedDir, "commit", "-qm", "nested initial")
	gitRun(t, nestedDir, "-c", "tag.gpgSign=false", "tag", "-a", "sub-v1", "-m", "Nested Release 1")

	prefs, _ := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	p := h.openLog(t, dir)
	var nestedRepo workspaceRepository
	h.await("log tags and nested repo tags loaded", func() bool {
		if p.log.loading || len(p.log.tags) != 2 {
			return false
		}
		for _, repo := range p.workspaceRepositories() {
			if repo.id != p.logRepoID() && len(p.nested.references[repo.id].tags) == 1 {
				nestedRepo = repo
				return true
			}
		}
		return false
	})

	// Switching to a nested repository replaces branch.tags with that repository's tags.
	h.app.adoptLogRepositoryAt(p, nestedRepo.root)
	if h.app.branch.repo != nestedRepo.root {
		t.Fatalf("branch.repo = %q, want %q", h.app.branch.repo, nestedRepo.root)
	}
	if _, ok := h.app.branch.tags["sub-v1"]; !ok {
		t.Fatalf("branch.tags missing nested tag sub-v1: %+v", h.app.branch.tags)
	}
	if _, leaked := h.app.branch.tags["v1.0.0"]; leaked {
		t.Fatalf("branch.tags leaked active repo tag v1.0.0: %+v", h.app.branch.tags)
	}

	// Switching to an unknown repository clears branch.tags instead of reusing stale metadata.
	h.app.adoptLogRepositoryAt(p, filepath.Join(dir, "missing"))
	if h.app.branch.tags != nil {
		t.Fatalf("branch.tags = %+v for unknown repo, want nil", h.app.branch.tags)
	}

	// Switching back to the log's own repository restores its tags.
	h.app.adoptLogRepositoryAt(p, p.logRepositoryRoot())
	if h.app.branch.repo != "" {
		t.Fatalf("branch.repo = %q for active repo, want empty", h.app.branch.repo)
	}
	if _, ok := h.app.branch.tags["v1.0.0"]; !ok {
		t.Fatalf("branch.tags missing active tag v1.0.0: %+v", h.app.branch.tags)
	}
	if _, leaked := h.app.branch.tags["sub-v1"]; leaked {
		t.Fatalf("branch.tags leaked nested tag sub-v1: %+v", h.app.branch.tags)
	}
}

func TestLogNewBranchButtonSyncsTagMetadata(t *testing.T) {
	dir, _ := newTagDialogTestRepo(t)
	prefs, _ := newBranchOrgTestStore(t)
	h := newHarnessWithOptions(t, Options{
		Kernel:    gitKernel{core.NewClient()},
		Store:     prefs,
		Languages: []string{"en-US"},
	})
	p := h.openLog(t, dir)
	h.await("log tags loaded", func() bool {
		return !p.log.loading && len(p.log.tags) == 2
	})
	h.app.branch.repo = "stale-repo"
	h.app.branch.tags = map[string]core.GitTag{"stale-tag": {Name: "stale-tag"}}

	h.clickNamed(h.app.text.Git.NewBranch)
	h.await("create branch dialog opened", func() bool {
		return h.app.branch.dialog == branchDialogCreate
	})
	if h.app.branch.repo != "" {
		t.Fatalf("branch.repo = %q, want empty", h.app.branch.repo)
	}
	if _, stale := h.app.branch.tags["stale-tag"]; stale {
		t.Fatalf("branch.tags kept stale-tag after opening New Branch from Git Log: %+v", h.app.branch.tags)
	}
	if _, ok := h.app.branch.tags["v1.0.0"]; !ok {
		t.Fatalf("branch.tags missing v1.0.0 after opening New Branch from Git Log: %+v", h.app.branch.tags)
	}
}

func TestGitLogRepoLabelStatusSkipsFocus(t *testing.T) {
	dir := newTestRepository(t)
	h := newHarness(t, gitKernel{core.NewClient()})
	p := h.openLog(t, dir)
	h.await("initial log loaded", func() bool { return !p.log.loading })
	p.nested.repos = nil
	p.nested.logRepo = "nested-only"
	h.app.invalidator.Invalidate()
	h.redraw()
	wantLabel := h.app.text.Git.Repositories.Current(p.repositoryName(p.logRepoID()))
	findStatusHit(t, h, wantLabel)
}
