package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestVcsOwnerOfSelectsNestedWorkingCopyAndRespectsAmbiguity(t *testing.T) {
	h, p, d := essentialsDocument(t, "current file")
	window := &vcsWindow{Vcs: "fakevcs"}
	view := p.vcs.view("owner-test")
	view.root = "unrelated"
	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{
		{ID: "", Vcs: "fakevcs", Path: p.root},
		{ID: "nested", Vcs: "fakevcs", Path: filepath.Join(p.root, "nested")},
	}
	target := vcsTarget{id: "owner-test", window: window, view: view}
	d.path = filepath.Join(p.root, "nested", "file.txt")
	h.app.locateVcsOwner(p, target)
	h.await("nested working-copy owner", func() bool { return !view.locating })
	if view.root != "nested" || view.rootView("nested").selected != "file.txt" {
		t.Fatalf("owner selection = %q, %q", view.root, view.rootView("nested").selected)
	}
	// Ambiguous descendants must not fall back to the enclosing root.
	p.vcs.detection.Ambiguous = []core.VcsAmbiguous{{ID: "mixed", Vcs: []string{"fakevcs", "other"}}}
	d.path = filepath.Join(p.root, "mixed", "file.txt")
	h.app.locateVcsOwner(p, target)
	h.await("ambiguous ownership", func() bool { return !view.locating })
	if view.root != "nested" || h.app.notice != h.shared("desktop.vcsOwner.unowned") {
		t.Fatalf("ambiguous owner selected %q with notice %q", view.root, h.app.notice)
	}
	// Another provider's deeper root also prevents this window claiming the file.
	p.vcs.detection.Roots = append(p.vcs.detection.Roots, core.VcsRoot{ID: "other", Vcs: "other", Path: filepath.Join(p.root, "other")})
	d.path = filepath.Join(p.root, "other", "file.txt")
	h.app.locateVcsOwner(p, target)
	h.await("other provider ownership", func() bool { return !view.locating })
	if view.root != "nested" {
		t.Fatalf("another provider's file changed selection to %q", view.root)
	}
	p.vcs.detection.Truncated = true
	d.path = filepath.Join(p.root, "file.txt")
	h.app.locateVcsOwner(p, target)
	if view.locating || view.root != "nested" || h.app.notice != h.shared("desktop.vcsOwner.unowned") {
		t.Fatal("truncated root discovery allowed an incomplete ownership answer")
	}
}

type gatedOwnerKernel struct {
	*testKernel
	started chan struct{}
	gate    chan struct{}
}

func (k *gatedOwnerKernel) VcsOwnerOf(ctx context.Context, roots, ambiguous, paths []string) ([]core.VcsFileOwner, error) {
	close(k.started)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-k.gate:
		return k.Client.VcsOwnerOf(ctx, roots, ambiguous, paths)
	}
}

func TestVcsOwnerOfIgnoresAnswerAfterCurrentFileChanges(t *testing.T) {
	kernel := &gatedOwnerKernel{testKernel: conflictTestKernel(""), started: make(chan struct{}), gate: make(chan struct{})}
	h, p, d := conflictDocument(t, kernel, "current file\n")
	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{{ID: "", Vcs: "fakevcs", Path: p.root}}
	view := p.vcs.view("owner-test")
	view.root = "previous"
	target := vcsTarget{id: "owner-test", window: &vcsWindow{Vcs: "fakevcs"}, view: view}
	released := false
	t.Cleanup(func() {
		if !released {
			close(kernel.gate)
		}
	})
	h.app.locateVcsOwner(p, target)
	awaitTaskGroupSignal(t, kernel.started, "ownership query start")
	d.path = filepath.Join(p.root, "different.txt")
	close(kernel.gate)
	released = true
	h.await("stale ownership answer", func() bool { return !view.locating })
	if view.root != "previous" {
		t.Fatalf("late ownership answer selected %q", view.root)
	}
}

func createWorkbenchSymlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", filepath.Dir(link), err)
	}
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, os.ErrPermission) {
			t.Skipf("symlink creation unavailable on Windows without developer mode/privilege: %v", err)
		}
		t.Fatalf("Symlink(%s -> %s): %v", link, target, err)
	}
}

func TestVcsOwnerOfThroughSymlinkedWorkspaceSelectsNestedAndEnclosingRoots(t *testing.T) {
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	realParent := filepath.Join(sandbox, "real-parent")
	realSub := filepath.Join(realParent, "sub")
	realNested := filepath.Join(realSub, "nested")
	ambigDir := filepath.Join(realSub, "ambig")
	outsideDir := filepath.Join(sandbox, "outside")
	externalRepo := filepath.Join(sandbox, "external-repo")

	for _, dir := range []string{
		filepath.Join(realParent, ".fakevcs"),
		filepath.Join(realNested, ".fakevcs"),
		filepath.Join(ambigDir, ".git"),
		filepath.Join(ambigDir, ".fakevcs"),
		outsideDir,
		filepath.Join(externalRepo, ".fakevcs"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", dir, err)
		}
	}
	for _, f := range []struct {
		path string
		body string
	}{
		{filepath.Join(realParent, "sibling.txt"), "sibling\n"},
		{filepath.Join(realSub, "top.txt"), "top\n"},
		{filepath.Join(realNested, "file.txt"), "nested\n"},
		{filepath.Join(ambigDir, "file.txt"), "ambig\n"},
		{filepath.Join(outsideDir, "target.txt"), "outside\n"},
	} {
		if err := os.WriteFile(f.path, []byte(f.body), 0o600); err != nil {
			t.Fatalf("WriteFile(%s): %v", f.path, err)
		}
	}

	// Symlinked file inside nested working copy pointing outside, and symlinked subdir that
	// Core must not traverse into as a nested root.
	createWorkbenchSymlinkOrSkip(t, filepath.Join(outsideDir, "target.txt"), filepath.Join(realNested, "sym.txt"))
	createWorkbenchSymlinkOrSkip(t, externalRepo, filepath.Join(realSub, "linked-external"))
	linkWS := filepath.Join(sandbox, "link-parent", "link-ws")
	createWorkbenchSymlinkOrSkip(t, realSub, linkWS)

	kernel := &testKernel{Client: core.NewClient()}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	h.open(linkWS)
	p := h.app.project

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	detection, err := kernel.VcsDetectRoots(ctx, linkWS, []json.RawMessage{json.RawMessage(vcsFixtureManifest)}, nil)
	if err != nil {
		t.Fatalf("VcsDetectRoots(linkWS) error: %v", err)
	}
	if len(detection.Roots) != 2 || detection.Roots[0].ID != ".." || detection.Roots[1].ID != "nested" {
		t.Fatalf("detection.Roots = %+v, want [.. nested] without linked-external", detection.Roots)
	}
	if len(detection.Ambiguous) != 1 || detection.Ambiguous[0].ID != "ambig" {
		t.Fatalf("detection.Ambiguous = %+v, want [ambig]", detection.Ambiguous)
	}

	p.vcs.detected = true
	p.vcs.detection = detection
	window := &vcsWindow{Vcs: "fakevcs"}
	view := p.vcs.view("owner-symlink-test")
	view.root = "unrelated"
	target := vcsTarget{id: "owner-symlink-test", window: window, view: view}

	h.app.openFile(p, filepath.Join(linkWS, "nested", "file.txt"))
	h.settleChain()
	d := p.selectedDocument(p.docs.group)
	if d == nil {
		t.Fatal("nested document did not open")
	}

	locateAndAwait := func(docPath, label string) {
		t.Helper()
		d.path = docPath
		h.app.notice = ""
		h.app.locateVcsOwner(p, target)
		h.await(label, func() bool { return !view.locating })
	}

	// 1. Nested file opened via symlinked workspace selects "nested" with clean relative path.
	locateAndAwait(filepath.Join(linkWS, "nested", "file.txt"), "nested via symlinked workspace")
	if view.root != "nested" || view.rootView("nested").selected != "file.txt" {
		t.Fatalf("nested via linkWS = (%q, %q), want (nested, file.txt)", view.root, view.rootView("nested").selected)
	}

	// 2. Top-level workspace file selects enclosing ".." root with clean "sub/top.txt", not "../link-ws/top.txt".
	locateAndAwait(filepath.Join(linkWS, "top.txt"), "enclosing root via symlinked workspace")
	if view.root != ".." || view.rootView("..").selected != "sub/top.txt" {
		t.Fatalf("enclosing via linkWS = (%q, %q), want (.., sub/top.txt)", view.root, view.rootView("..").selected)
	}

	// 3. Canonical document path under symlinked workspace root also resolves cleanly.
	locateAndAwait(filepath.Join(realNested, "file.txt"), "canonical nested document under symlinked workspace")
	if view.root != "nested" || view.rootView("nested").selected != "file.txt" {
		t.Fatalf("canonical doc under linkWS = (%q, %q), want (nested, file.txt)", view.root, view.rootView("nested").selected)
	}

	// 4. Symlinked file inside working copy keeps its working-copy path rather than jumping to target outside.
	locateAndAwait(filepath.Join(linkWS, "nested", "sym.txt"), "symlinked file inside working copy")
	if view.root != "nested" || view.rootView("nested").selected != "sym.txt" {
		t.Fatalf("symlinked file inside working copy = (%q, %q), want (nested, sym.txt)", view.root, view.rootView("nested").selected)
	}

	// 5. Ambiguous directory inside symlinked workspace does not fall back to enclosing "..".
	locateAndAwait(filepath.Join(linkWS, "ambig", "file.txt"), "ambiguous directory via symlinked workspace")
	if view.root != "nested" || h.app.notice != h.shared("desktop.vcsOwner.unowned") {
		t.Fatalf("ambiguous under linkWS = root %q notice %q, want (nested, unowned)", view.root, h.app.notice)
	}

	// 6. Sibling file outside workspace (even inside enclosing realParent) is reported unowned.
	locateAndAwait(filepath.Join(realParent, "sibling.txt"), "sibling outside workspace")
	if view.root != "nested" || h.app.notice != h.shared("desktop.vcsOwner.unowned") {
		t.Fatalf("outside sibling = root %q notice %q, want (nested, unowned)", view.root, h.app.notice)
	}

	// 7. Reverse alias: canonical workspace root with symlinked document path resolves cleanly.
	p.root = realSub
	locateAndAwait(filepath.Join(linkWS, "nested", "file.txt"), "symlinked doc under canonical workspace")
	if view.root != "nested" || view.rootView("nested").selected != "file.txt" {
		t.Fatalf("symlinked doc under canonical p.root = (%q, %q), want (nested, file.txt)", view.root, view.rootView("nested").selected)
	}
}

func TestVcsOwnerOfReportsFailureOnSymlinkLoopOutsideWorkspace(t *testing.T) {
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	loopDir := filepath.Join(sandbox, "loop-dir")
	if err := os.MkdirAll(loopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	loopLink := filepath.Join(loopDir, "self")
	createWorkbenchSymlinkOrSkip(t, loopLink, loopLink)

	h, p, d := essentialsDocument(t, "loop test")
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	t.Cleanup(func() { h.app.logSink = nil })

	p.vcs.detected = true
	p.vcs.detection.Roots = []core.VcsRoot{{ID: "", Vcs: "fakevcs", Path: p.root}}
	view := p.vcs.view("owner-loop-test")
	view.root = "previous"
	target := vcsTarget{id: "owner-loop-test", window: &vcsWindow{Vcs: "fakevcs"}, view: view}

	d.path = filepath.Join(loopLink, "file.txt")
	h.app.notice = ""
	h.app.locateVcsOwner(p, target)
	h.await("symlink loop failure", func() bool { return !view.locating })

	if view.root != "previous" {
		t.Fatalf("view.root changed to %q on symlink loop error", view.root)
	}
	if h.app.notice != h.shared("desktop.vcsOwner.failed") {
		t.Fatalf("notice = %q, want %q", h.app.notice, h.shared("desktop.vcsOwner.failed"))
	}
	events := loggedEvents(logger, operationFailedEvent)
	matched := 0
	for _, ev := range events {
		if ev.Fields["operation"] != "vcs_owner_of" {
			continue
		}
		matched++
		errText, _ := ev.Fields["error"].(string)
		if errText == "" || strings.Contains(errText, loopDir) || strings.Contains(errText, "loop-dir") {
			t.Fatalf("logged vcs_owner_of error invalid or leaked path: %#v", ev.Fields)
		}
	}
	if matched != 1 {
		t.Fatalf("logged vcs_owner_of operation_failed count = %d, want 1 (all=%+v)", matched, events)
	}
}

func TestVcsDetectRootsAndMapAmbiguousThroughSymlinkedWorkspace(t *testing.T) {
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(TempDir): %v", err)
	}
	realSub := filepath.Join(sandbox, "real", "sub")
	mixedDir := filepath.Join(realSub, "mixed")
	for _, dir := range []string{
		filepath.Join(mixedDir, ".git"),
		filepath.Join(mixedDir, ".fakevcs"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(mixedDir, "a.txt"), []byte("ambiguous\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkWS := filepath.Join(sandbox, "links", "ws")
	createWorkbenchSymlinkOrSkip(t, realSub, linkWS)

	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.settings.DisableAutoSave = true
	window := vcsWindow{
		PluginID:    "dev.lithe.test.provider-tests",
		Vcs:         "fakevcs",
		DisplayName: "Fake VCS",
		Manifest:    json.RawMessage(vcsFixtureManifest),
	}
	h.app.setPluginTools(nil, []vcsWindow{window})
	h.open(linkWS)
	p := h.app.project

	h.app.detectVcsRoots(p)
	h.await("initial vcs root detection", func() bool { return !p.vcs.detecting && p.vcs.detected })
	if len(p.vcs.detection.Ambiguous) != 1 || p.vcs.detection.Ambiguous[0].ID != "mixed" {
		t.Fatalf("Ambiguous = %+v, want [mixed]", p.vcs.detection.Ambiguous)
	}

	h.app.openFile(p, filepath.Join(linkWS, "mixed", "a.txt"))
	h.settleChain()
	id := vcsItemID(&window)
	view := p.vcs.view(id)
	target := vcsTarget{id: id, window: &window, view: view}

	h.app.locateVcsOwner(p, target)
	h.await("unowned before mapping", func() bool { return !view.locating })
	if h.app.notice != h.shared("desktop.vcsOwner.unowned") {
		t.Fatalf("notice before mapping = %q, want unowned", h.app.notice)
	}

	beforeGen := p.vcs.generation
	h.app.mapVcsRoot(p, "mixed", "fakevcs")
	h.await("mapped vcs root detection", func() bool {
		return p.vcs.generation > beforeGen && !p.vcs.detecting && slices.ContainsFunc(p.vcs.detection.Roots, func(r core.VcsRoot) bool {
			return r.ID == "mixed" && r.Vcs == "fakevcs" && r.Mapped
		})
	})

	h.app.notice = ""
	h.app.locateVcsOwner(p, target)
	h.await("owned after mapping", func() bool { return !view.locating })
	if view.root != "mixed" || view.rootView("mixed").selected != "a.txt" {
		t.Fatalf("after mapping = (%q, %q), want (mixed, a.txt)", view.root, view.rootView("mixed").selected)
	}
}

func TestVcsOwnerDetectionIDsPreservesOrderAndNonNilEmptySlices(t *testing.T) {
	rootIDs, ambiguousIDs := vcsDetectionIDs(nil, nil)
	if rootIDs == nil || len(rootIDs) != 0 {
		t.Fatalf("nil roots produced %#v, want non-nil empty slice", rootIDs)
	}
	if ambiguousIDs == nil || len(ambiguousIDs) != 0 {
		t.Fatalf("nil ambiguous produced %#v, want non-nil empty slice", ambiguousIDs)
	}

	rootIDs, ambiguousIDs = vcsDetectionIDs([]core.VcsRoot{}, []core.VcsAmbiguous{})
	if rootIDs == nil || len(rootIDs) != 0 {
		t.Fatalf("empty roots produced %#v, want non-nil empty slice", rootIDs)
	}
	if ambiguousIDs == nil || len(ambiguousIDs) != 0 {
		t.Fatalf("empty ambiguous produced %#v, want non-nil empty slice", ambiguousIDs)
	}

	roots := []core.VcsRoot{
		{ID: "..", Vcs: "git", Path: filepath.FromSlash("parent")},
		{ID: "", Vcs: "fakevcs", Path: filepath.FromSlash("parent/ws")},
		{ID: "nested/sub", Vcs: "other", Path: filepath.FromSlash("parent/ws/nested/sub")},
	}
	ambiguous := []core.VcsAmbiguous{
		{ID: "mixed", Vcs: []string{"fakevcs", "git"}},
		{ID: "deep/mixed", Vcs: []string{"other", "git"}},
	}
	rootIDs, ambiguousIDs = vcsDetectionIDs(roots, ambiguous)
	wantRoots := []string{"..", "", "nested/sub"}
	wantAmbiguous := []string{"mixed", "deep/mixed"}
	if !slices.Equal(rootIDs, wantRoots) || cap(rootIDs) != len(wantRoots) {
		t.Fatalf("rootIDs = %#v (cap=%d), want %#v", rootIDs, cap(rootIDs), wantRoots)
	}
	if !slices.Equal(ambiguousIDs, wantAmbiguous) || cap(ambiguousIDs) != len(wantAmbiguous) {
		t.Fatalf("ambiguousIDs = %#v (cap=%d), want %#v", ambiguousIDs, cap(ambiguousIDs), wantAmbiguous)
	}
}
