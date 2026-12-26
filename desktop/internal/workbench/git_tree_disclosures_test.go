package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

func TestGitTreeDisclosuresUseNativeDisclosureBaseAndKeyboard(t *testing.T) {
	t.Run("git-log-details-folder-arrow", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
		if err := h.driver.Resize(1280, 960); err != nil {
			t.Fatal(err)
		}
		h.openLogFiles(t)
		lang := h.app.language()
		collapseLabel := i18n.Shared(lang, "native.collapseDirectory") + " src"
		expandLabel := i18n.Shared(lang, "native.expandDirectory") + " src"

		arrow := firstNonLabelHit(t, h, collapseLabel)
		if arrow.Role != gfx.RoleButton || !arrow.Expandable || !arrow.Expanded {
			t.Fatalf("git log folder arrow hit = %+v, want expanded expandable RoleButton", arrow)
		}
		focusHitByID(t, h, arrow.ID)
		h.settle()
		if !hasFocusRingAround(h.driver.Snapshot(), arrow.Bounds, h.app.theme.Ring) {
			t.Fatalf("git log folder arrow %q missing unclipped 2px focus ring around %+v", collapseLabel, arrow.Bounds)
		}
		h.key(gfx.KeySpace)
		h.settle()
		if h.logFileShown("src/a.txt") {
			t.Fatal("Space did not collapse git log folder src")
		}
		collapsed := firstNonLabelHit(t, h, expandLabel)
		if collapsed.Role != gfx.RoleButton || !collapsed.Expandable || collapsed.Expanded {
			t.Fatalf("collapsed git log folder arrow hit = %+v, want collapsed expandable RoleButton", collapsed)
		}
		h.click(center(collapsed.Bounds))
		h.settle()
		if !h.logFileShown("src/a.txt") {
			t.Fatal("click did not re-expand git log folder src")
		}
		reexpanded := firstNonLabelHit(t, h, collapseLabel)
		focusHitByID(t, h, reexpanded.ID)
		h.settle()
		h.key(gfx.KeyEnter)
		h.settle()
		if h.logFileShown("src/a.txt") {
			t.Fatal("Enter did not collapse git log folder src")
		}
		collapsed = firstNonLabelHit(t, h, expandLabel)
		focusHitByID(t, h, collapsed.ID)
		h.settle()
		h.key(gfx.KeyEnter)
		h.settle()
		if !h.logFileShown("src/a.txt") {
			t.Fatal("Enter did not re-expand git log folder src")
		}
	})

	t.Run("workspace-push-repo-fold-arrow", func(t *testing.T) {
		h := newHarnessWithLanguages(t, gitKernel{core.NewClient()}, []string{"en-US"})
		if err := h.driver.Resize(1280, 960); err != nil {
			t.Fatal(err)
		}
		h.app.openProject(t.TempDir())
		h.settle()
		commit := showSharedCommitPush(h)
		s := &h.app.project.review.workspacePush
		h.app.post(func(a *App) {
			s.folded = map[string]bool{}
			s.checked = map[string]bool{}
		})
		h.settle()
		lang := h.app.language()
		collapseLabel := i18n.Shared(lang, "native.collapseDirectory") + " first"
		expandLabel := i18n.Shared(lang, "native.expandDirectory") + " first"

		arrow := firstNonLabelHit(t, h, collapseLabel)
		if arrow.Role != gfx.RoleButton || !arrow.Expandable || !arrow.Expanded {
			t.Fatalf("workspace push repo fold hit = %+v, want expanded expandable RoleButton", arrow)
		}
		focusHitByID(t, h, arrow.ID)
		h.settle()
		if !hasFocusRingAround(h.driver.Snapshot(), arrow.Bounds, h.app.theme.Ring) {
			t.Fatalf("workspace push repo fold %q missing unclipped 2px focus ring around %+v", collapseLabel, arrow.Bounds)
		}
		h.key(gfx.KeySpace)
		h.settle()
		if !s.folded["first"] {
			t.Fatalf("Space did not collapse workspace push repository first (folded=%v)", s.folded)
		}
		rows := 0
		for _, hit := range h.driver.Snapshot().Hits {
			if hit.Label == commit.Subject && !hit.IsLabel {
				rows++
			}
		}
		if rows != 1 {
			t.Fatalf("visible commit rows after collapsing first = %d, want 1", rows)
		}
		collapsed := firstNonLabelHit(t, h, expandLabel)
		if collapsed.Role != gfx.RoleButton || !collapsed.Expandable || collapsed.Expanded {
			t.Fatalf("collapsed workspace push repo fold hit = %+v, want collapsed expandable RoleButton", collapsed)
		}
		h.click(center(collapsed.Bounds))
		h.settle()
		if s.folded["first"] {
			t.Fatalf("click did not re-expand workspace push repository first (folded=%v)", s.folded)
		}
		reexpanded := firstNonLabelHit(t, h, collapseLabel)
		focusHitByID(t, h, reexpanded.ID)
		h.settle()
		h.key(gfx.KeyEnter)
		h.settle()
		if !s.folded["first"] {
			t.Fatalf("Enter did not collapse workspace push repository first (folded=%v)", s.folded)
		}
		collapsed = firstNonLabelHit(t, h, expandLabel)
		focusHitByID(t, h, collapsed.ID)
		h.settle()
		h.key(gfx.KeyEnter)
		h.settle()
		if s.folded["first"] {
			t.Fatalf("Enter did not re-expand workspace push repository first (folded=%v)", s.folded)
		}
	})

	t.Run("saved-files-folder-arrow", func(t *testing.T) {
		requireTestGit(t)
		root := t.TempDir()
		alphaDir := filepath.Join(root, "alpha")
		remotes := filepath.Join(root, "remotes")
		if err := os.MkdirAll(remotes, 0o700); err != nil {
			t.Fatal(err)
		}
		pushedRepository(t, alphaDir, remotes, "alpha")
		if err := os.MkdirAll(filepath.Join(alphaDir, "src"), 0o700); err != nil {
			t.Fatal(err)
		}
		commitFile(t, alphaDir, "src/a.txt", "nested change")

		h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
		if err := h.driver.Resize(1280, 960); err != nil {
			t.Fatal(err)
		}
		p := h.openCommit(alphaDir)
		bindings := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: alphaDir}}
		names := map[string]string{commitRepositoryID: "alpha"}
		h.app.post(func(a *App) { a.openWorkspacePush(p, bindings, names, nil, surfaceButton) })
		s := h.awaitWorkspacePush(p)
		h.await("saved files loaded", func() bool { return s.fileState == logFilesReady })
		h.settleChain()

		lang := h.app.language()
		collapseLabel := i18n.Shared(lang, "native.collapseDirectory") + " src"
		expandLabel := i18n.Shared(lang, "native.expandDirectory") + " src"

		arrow := firstNonLabelHit(t, h, collapseLabel)
		if arrow.Role != gfx.RoleButton || !arrow.Expandable || !arrow.Expanded {
			t.Fatalf("saved files folder arrow hit = %+v, want expanded expandable RoleButton", arrow)
		}
		focusHitByID(t, h, arrow.ID)
		h.settle()
		if !hasFocusRingAround(h.driver.Snapshot(), arrow.Bounds, h.app.theme.Ring) {
			t.Fatalf("saved files folder arrow %q missing unclipped 2px focus ring around %+v", collapseLabel, arrow.Bounds)
		}
		h.key(gfx.KeySpace)
		h.settle()
		if !s.files.closed[savedPath{0, "src"}] {
			t.Fatalf("Space did not collapse saved files folder src (closed=%v)", s.files.closed)
		}
		collapsed := firstNonLabelHit(t, h, expandLabel)
		if collapsed.Role != gfx.RoleButton || !collapsed.Expandable || collapsed.Expanded {
			t.Fatalf("collapsed saved files folder arrow hit = %+v, want collapsed expandable RoleButton", collapsed)
		}
		h.click(center(collapsed.Bounds))
		h.settle()
		if s.files.closed[savedPath{0, "src"}] {
			t.Fatalf("click did not re-expand saved files folder src (closed=%v)", s.files.closed)
		}
		reexpanded := firstNonLabelHit(t, h, collapseLabel)
		focusHitByID(t, h, reexpanded.ID)
		h.settle()
		h.key(gfx.KeyEnter)
		h.settle()
		if !s.files.closed[savedPath{0, "src"}] {
			t.Fatalf("Enter did not collapse saved files folder src (closed=%v)", s.files.closed)
		}
		collapsed = firstNonLabelHit(t, h, expandLabel)
		focusHitByID(t, h, collapsed.ID)
		h.settle()
		h.key(gfx.KeyEnter)
		h.settle()
		if s.files.closed[savedPath{0, "src"}] {
			t.Fatalf("Enter did not re-expand saved files folder src (closed=%v)", s.files.closed)
		}
	})
}

func TestWorkspacePushBusyGuardsAndStaleDisclosureSafety(t *testing.T) {
	t.Run("tags-select-closes-on-busy-and-uncheck", func(t *testing.T) {
		requireTestGit(t)
		root := t.TempDir()
		alphaDir := filepath.Join(root, "alpha")
		remotes := filepath.Join(root, "remotes")
		if err := os.MkdirAll(remotes, 0o700); err != nil {
			t.Fatal(err)
		}
		pushedRepository(t, alphaDir, remotes, "alpha")
		commitFile(t, alphaDir, "feat.txt", "feature commit")

		kernel := &blockingPushPreviewKernel{gitKernel: &gitKernel{Client: core.NewClient()}}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		if err := h.driver.Resize(1280, 960); err != nil {
			t.Fatal(err)
		}
		p := h.openCommit(alphaDir)
		lang := h.app.language()
		pushTagsLabel := i18n.Shared(lang, "desktop.git.pushAll.pushTags")
		tagsAllLabel := i18n.Shared(lang, "desktop.git.pushAll.tagsAll")

		bindings := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: alphaDir}}
		names := map[string]string{commitRepositoryID: "alpha"}
		h.app.post(func(a *App) { a.openWorkspacePush(p, bindings, names, nil, surfaceButton) })
		s := h.awaitWorkspacePush(p)
		h.settleChain()

		// Toggle Push tags via keyboard Space so Changed() runs outside the pointer pass.
		callsBefore := kernel.wsCalls.Load()
		tagCheck, ok := topmostPageHit(h, pushTagsLabel, gfx.RoleCheckbox)
		if !ok {
			t.Fatalf("missing checkbox %q", pushTagsLabel)
		}
		focusHitByID(t, h, tagCheck.ID)
		h.key(gfx.KeySpace)
		h.await("workspace push reloaded after keyboard tag toggle", func() bool {
			return s.tagsOn && !s.loading && kernel.wsCalls.Load() == callsBefore+1
		})
		h.settleChain()

		openTagsPopup := func() {
			t.Helper()
			selHit, ok := topmostPageHit(h, pushTagsLabel, gfx.RoleCombobox)
			if !ok || selHit.Disabled {
				t.Fatalf("push tags select = %+v (found=%v), want enabled combobox", selHit, ok)
			}
			h.sendClick(center(selHit.Bounds))
			h.settle()
			if !hasOptionHit(h, tagsAllLabel) {
				t.Fatalf("push tags popup did not open (missing option %q)", tagsAllLabel)
			}
		}

		// Loading immediately closes an open Push tags popup.
		openTagsPopup()
		h.app.post(func(a *App) { s.loading = true })
		h.settle()
		if hasOptionHit(h, tagsAllLabel) {
			t.Fatal("push tags popup stayed open after entering loading state")
		}
		h.app.post(func(a *App) { s.loading = false })
		h.settle()
		if hasOptionHit(h, tagsAllLabel) {
			t.Fatal("push tags popup reopened after loading cleared")
		}

		// Busy immediately closes an open Push tags popup.
		openTagsPopup()
		h.app.post(func(a *App) { s.busy = true })
		h.settle()
		if hasOptionHit(h, tagsAllLabel) {
			t.Fatal("push tags popup stayed open after entering busy state")
		}
		h.app.post(func(a *App) { s.busy = false })
		h.settle()
		if hasOptionHit(h, tagsAllLabel) {
			t.Fatal("push tags popup reopened after busy cleared")
		}

		// Unchecking Push tags immediately closes an open Push tags popup.
		openTagsPopup()
		h.app.post(func(a *App) { s.tagsOn = false })
		h.settle()
		if hasOptionHit(h, tagsAllLabel) {
			t.Fatal("push tags popup stayed open after unchecking Push tags")
		}
		h.app.post(func(a *App) { s.tagsOn = true })
		h.settle()
		if hasOptionHit(h, tagsAllLabel) {
			t.Fatal("push tags popup reopened after re-checking Push tags")
		}
		// Manual reopen still works after the popup closed on uncheck -> re-check.
		openTagsPopup()

		// Early return branches in drawWorkspacePushDialog reset tagsSelectActive and advance tagsSelectGen.
		savedRepos := s.repos
		for _, tc := range []struct {
			name   string
			mutate func()
		}{
			{name: "empty-repos", mutate: func() { s.repos = nil }},
			{name: "unreviewed", mutate: func() { s.reviewed = false }},
			{name: "unreviewed-error", mutate: func() { s.reviewed = false; s.err = "preview error" }},
		} {
			genBefore := s.tagsSelectGen
			h.app.post(func(a *App) { tc.mutate() })
			h.settle()
			if s.tagsSelectActive || s.tagsSelectGen != genBefore+1 {
				t.Fatalf("%s: tagsSelectActive=%v tagsSelectGen=%d, want false and %d", tc.name, s.tagsSelectActive, s.tagsSelectGen, genBefore+1)
			}
			if hasOptionHit(h, tagsAllLabel) {
				t.Fatalf("%s: push tags popup stayed open across early return", tc.name)
			}
			h.app.post(func(a *App) {
				s.repos = savedRepos
				s.reviewed = true
				s.err = ""
			})
			h.settle()
			openTagsPopup()
		}

		// Reopener resets tagsSelectActive and advances tagsSelectGen so a fast reopen cannot resurrect an old popup.
		wsGate := newBlockingGate(t)
		kernel.mu.Lock()
		kernel.wsGate = wsGate
		kernel.mu.Unlock()
		defer func() {
			kernel.mu.Lock()
			kernel.wsGate = nil
			kernel.mu.Unlock()
			wsGate.Release()
		}()
		genBefore := s.tagsSelectGen
		reopen := s.reopener(p)
		h.app.post(func(a *App) { reopen(a, nil) })
		pumpBusyFrame(t, h)
		wsGate.AwaitStarted(t, "WorkspacePushPreview(reopen)")
		pumpBusyFrame(t, h)
		if s.tagsSelectActive || s.tagsSelectGen != genBefore+1 {
			t.Fatalf("reopener: tagsSelectActive=%v tagsSelectGen=%d, want false and %d", s.tagsSelectActive, s.tagsSelectGen, genBefore+1)
		}
		if hasOptionHit(h, tagsAllLabel) {
			t.Fatal("push tags popup stayed open across reopener")
		}
		kernel.mu.Lock()
		kernel.wsGate = nil
		kernel.mu.Unlock()
		wsGate.Release()
		h.await("reopened workspace push finished loading", func() bool { return !s.loading })
		h.settleChain()
	})

	t.Run("stale-workspace-push-file-open-discarded", func(t *testing.T) {
		requireTestGit(t)
		root := t.TempDir()
		alphaDir := filepath.Join(root, "alpha")
		remotes := filepath.Join(root, "remotes")
		if err := os.MkdirAll(remotes, 0o700); err != nil {
			t.Fatal(err)
		}
		pushedRepository(t, alphaDir, remotes, "alpha")
		if err := os.MkdirAll(filepath.Join(alphaDir, "src"), 0o700); err != nil {
			t.Fatal(err)
		}
		commitFile(t, alphaDir, "src/a.txt", "nested change")

		h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openCommit(alphaDir)
		bindings := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: alphaDir}}
		names := map[string]string{commitRepositoryID: "alpha"}
		h.app.post(func(a *App) { a.openWorkspacePush(p, bindings, names, nil, surfaceButton) })
		s := h.awaitWorkspacePush(p)
		h.await("saved files loaded", func() bool { return s.fileState == logFilesReady })
		h.settleChain()

		target := savedPath{layer: 0, path: "src/a.txt"}
		for _, tc := range []struct {
			name    string
			mutate  func()
			restore func()
		}{
			{
				name:    "closed",
				mutate:  func() { s.open = false },
				restore: func() { s.open = true },
			},
			{
				name:    "gen-changed",
				mutate:  func() { s.gen++ },
				restore: func() { s.gen-- },
			},
			{
				name: "repo-changed",
				mutate: func() {
					s.selRepo = "other-repo"
				},
				restore: func() {
					s.selRepo = commitRepositoryID
				},
			},
			{
				name: "commit-changed",
				mutate: func() {
					s.selCommit = "other-commit"
				},
				restore: func() {},
			},
		} {
			origCommit := s.selCommit
			var diffCount int
			h.app.post(func(a *App) {
				open := a.workspacePushFileOpener(p, s)
				tc.mutate()
				open(target)
				diffCount = len(p.diffs.list)
				tc.restore()
				s.selCommit = origCommit
			})
			h.settle()
			if diffCount != 0 {
				t.Fatalf("%s: stale openWorkspacePushFile opened %d diff tabs, want 0", tc.name, diffCount)
			}
		}

		var freshDiffCount int
		h.app.post(func(a *App) {
			open := a.workspacePushFileOpener(p, s)
			open(target)
			freshDiffCount = len(p.diffs.list)
		})
		h.settleChain()
		if freshDiffCount != 1 {
			t.Fatalf("fresh openWorkspacePushFile opened %d diff tabs, want 1", freshDiffCount)
		}
	})

	t.Run("stale-folder-toggle-bounds-safe", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &gitKernel{Client: core.NewClient()}, []string{"en-US"})
		p := h.openCommit(newTestRepository(t))
		if got := h.app.logFileIndex(999999); got != -1 {
			t.Fatalf("logFileIndex(missing) = %d, want -1", got)
		}
		h.app.selectLogFileRow(p, 99)
		h.app.toggleLogFolder(p, -1)
		h.app.toggleLogFolder(p, 99)

		var files savedFiles
		files.toggleFolder(-1, 0)
		files.toggleFolder(0, 0)
		files.reset(savedLayer{
			files:   []core.GitDiffFile{{Path: "new-dir/a.txt", Status: "M"}},
			folders: []logFolder{{dir: "new-dir", files: []int{0}}},
		})
		files.toggleFolderMatching(0, 0, "old-dir")
		if files.closed[savedPath{0, "new-dir"}] {
			t.Fatal("toggleFolderMatching toggled unrelated folder new-dir")
		}
		if !files.hasFile(savedPath{0, "new-dir/a.txt"}) || files.hasFile(savedPath{0, "missing.txt"}) || files.hasFile(savedPath{1, "new-dir/a.txt"}) {
			t.Fatal("hasFile returned unexpected result")
		}
		for _, stale := range []savedPath{{layer: 2, path: "a.txt"}, {layer: -1, path: "a.txt"}} {
			files.file = stale
			files.openFolders(false)
			if files.file != (savedPath{}) {
				t.Fatalf("openFolders(false) kept out-of-range selected file %+v", files.file)
			}
			if !files.closed[savedPath{0, "new-dir"}] {
				t.Fatalf("openFolders(false) did not close folder new-dir (closed=%v)", files.closed)
			}
		}
	})
}
