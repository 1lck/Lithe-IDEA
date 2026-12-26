package workbench

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/draftstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

type navEventLog struct {
	logwindow.Source
	mu       sync.Mutex
	rejected []struct {
		operation string
		reason    string
	}
	failed []string
}

func (l *navEventLog) Emit(_ core.LogLevel, event, _ string, fields map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch event {
	case "app.notification.operation_rejected":
		op, _ := fields["operation"].(string)
		reason, _ := fields["reason"].(string)
		l.rejected = append(l.rejected, struct {
			operation string
			reason    string
		}{op, reason})
	case "app.notification.operation_failed":
		if op, ok := fields["operation"].(string); ok {
			l.failed = append(l.failed, op)
		}
	}
}

func (l *navEventLog) hasRejection(operation, reason string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.rejected {
		if r.operation == operation && r.reason == reason {
			return true
		}
	}
	return false
}

func (l *navEventLog) hasFailure(operation string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.failed {
		if f == operation {
			return true
		}
	}
	return false
}

type navClassifyKernel struct {
	*semanticTestKernel
	classifyFn func(context.Context, core.NavigationTargetClassificationRequest) (core.NavigationTargetClassificationResult, error)
}

func (k *navClassifyKernel) ClassifyNavigationTarget(ctx context.Context, request core.NavigationTargetClassificationRequest) (core.NavigationTargetClassificationResult, error) {
	if k.classifyFn != nil {
		return k.classifyFn(ctx, request)
	}
	return k.semanticTestKernel.ClassifyNavigationTarget(ctx, request)
}

func navTestStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	// An explicit theme keeps New from asking macOS for system appearance in headless runs.
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return store.At(dir)
}

func newSemanticFixtureWithLogs(t *testing.T, logger *navEventLog) *semanticFixture {
	t.Helper()
	kernel := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Store:     navTestStore(t),
		Logs:      logger,
		Languages: []string{"zh-Hans"},
	})
	return openSemanticFixture(t, h, kernel)
}

func fileTargetURI(path string) string {
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

func TestNavigationTargetOpensWorkspaceSourceAndConfigWritable(t *testing.T) {
	f := newSemanticFixture(t)
	javaFile := filepath.Join(f.p.root, "B.java")
	jsonFile := filepath.Join(f.p.root, "config.json")
	if err := os.WriteFile(javaFile, []byte("class B {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonFile, []byte(`{"ok":true}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{javaFile, jsonFile} {
		f.h.app.openNavigationTargetWith(locationAt(path, 0, 0), f.d.languageID, false)
		awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(path) != nil })
		opened := f.p.docs.byPath(path)
		if opened.view.ReadOnly() {
			t.Fatalf("workspace file %q opened read-only; want writable", path)
		}
	}
}

func TestNavigationTargetRespectsServerReadOnlyFlagInsideWorkspace(t *testing.T) {
	f := newSemanticFixture(t)
	genFile := filepath.Join(f.p.root, "Generated.java")
	if err := os.WriteFile(genFile, []byte("class Generated {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := locationAt(genFile, 0, 6)
	target.IsReadOnly = true
	f.h.app.openNavigationTargetWith(target, f.d.languageID, false)
	awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(genFile) != nil })
	if !f.p.docs.byPath(genFile).view.ReadOnly() {
		t.Fatalf("server read-only workspace target %q opened writable; want read-only", genFile)
	}
}

func TestNavigationTargetRejectsOutsideNonSourceDefinition(t *testing.T) {
	logger := &navEventLog{}
	f := newSemanticFixtureWithLogs(t, logger)
	outsideDir := t.TempDir()
	secret := filepath.Join(outsideDir, "credentials.json")
	if err := os.WriteFile(secret, []byte(`{"token":"secret"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.d.view.GoToNavigation(0, 0, false)
	if err := f.h.driver.Key(gfx.KeyF12, 0); err != nil {
		t.Fatal(err)
	}
	f.waitForRequests(t, 1)
	f.deliver(t, "op-1", pluginMethodDefinition, locationsResult(t, locationAt(secret, 0, 0)))
	awaitDocumentState(t, f.h, func() bool { return logger.hasRejection("plugin_navigation", "target_outside_workspace") })
	f.h.settle()
	if f.p.docs.byPath(secret) != nil {
		t.Fatalf("outside non-source definition %q should have been rejected, not opened", secret)
	}
	if msg := f.h.shared("desktop.semantics.targetRejected"); msg == "" || !f.h.shows(msg) {
		t.Fatalf("missing targetRejected notice (%q): %v", msg, f.h.driver.Snapshot().Labels)
	}
}

func TestNavigationTargetOpensOutsideSameLanguageSourceReadOnly(t *testing.T) {
	f := newSemanticFixture(t)
	outsideDir := t.TempDir()
	external := filepath.Join(outsideDir, "External.java")
	if err := os.WriteFile(external, []byte("class External {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.d.view.GoToNavigation(0, 0, false)
	if err := f.h.driver.Key(gfx.KeyF12, 0); err != nil {
		t.Fatal(err)
	}
	f.waitForRequests(t, 1)
	f.deliver(t, "op-1", pluginMethodDefinition, locationsResult(t, locationAt(external, 0, 6)))
	awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(external) != nil })
	opened := f.p.docs.byPath(external)
	if !opened.view.ReadOnly() {
		t.Fatalf("outside same-language source %q opened writable; want read-only", external)
	}

	// Right-split also keeps external same-language sources read-only.
	externalSplit := filepath.Join(outsideDir, "ExternalSplit.java")
	if err := os.WriteFile(externalSplit, []byte("class ExternalSplit {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.h.app.openNavigationTargetWith(locationAt(externalSplit, 0, 6), f.d.languageID, true)
	awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(externalSplit) != nil })
	splitDoc := f.p.docs.byPath(externalSplit)
	if !splitDoc.view.ReadOnly() {
		t.Fatalf("right-split external source %q opened writable; want read-only", externalSplit)
	}
	if len(f.p.terms.bench.Groups) < 2 {
		t.Fatalf("right split was not created: groups=%d", len(f.p.terms.bench.Groups))
	}
}

func TestNavigationTargetRejectsWorkspaceSymlinkToOutsideSecret(t *testing.T) {
	logger := &navEventLog{}
	f := newSemanticFixtureWithLogs(t, logger)
	outsideDir := t.TempDir()
	secret := filepath.Join(outsideDir, "id_rsa")
	if err := os.WriteFile(secret, []byte("secret-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.p.root, "secret.java")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	f.d.view.GoToNavigation(0, 0, false)
	if err := f.h.driver.Key(gfx.KeyF12, 0); err != nil {
		t.Fatal(err)
	}
	f.waitForRequests(t, 1)
	f.deliver(t, "op-1", pluginMethodDefinition, locationsResult(t, locationAt(link, 0, 0)))
	awaitDocumentState(t, f.h, func() bool { return logger.hasRejection("plugin_navigation", "target_outside_workspace") })
	f.h.settle()
	if f.p.docs.byPath(link) != nil {
		t.Fatalf("in-workspace symlink to outside secret %q should have been rejected", link)
	}
	if msg := f.h.shared("desktop.semantics.targetRejected"); msg == "" || !f.h.shows(msg) {
		t.Fatalf("missing targetRejected notice (%q): %v", msg, f.h.driver.Snapshot().Labels)
	}
}

func TestNavigationTargetStandaloneAcceptsExternalFile(t *testing.T) {
	f := newSemanticFixture(t)
	f.p.standalone = true
	outsideDir := t.TempDir()
	external := filepath.Join(outsideDir, "notes.json")
	if err := os.WriteFile(external, []byte(`{"standalone":true}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.h.app.openNavigationTargetWith(locationAt(external, 0, 0), f.d.languageID, false)
	awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(external) != nil })
	if f.p.docs.byPath(external).view.ReadOnly() {
		t.Fatalf("standalone external file %q opened read-only; want writable", external)
	}
}

func TestNavigationTargetMultiTargetPopupPreservesSourceLanguageID(t *testing.T) {
	logger := &navEventLog{}
	f := newSemanticFixtureWithLogs(t, logger)
	outsideDir := t.TempDir()
	allowed := filepath.Join(outsideDir, "Lib.java")
	rejected := filepath.Join(outsideDir, "secret.json")
	if err := os.WriteFile(allowed, []byte("class Lib {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rejected, []byte(`{"k":"v"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.d.view.GoToNavigation(0, 0, false)
	if err := f.h.driver.Key(gfx.KeyF12, 0); err != nil {
		t.Fatal(err)
	}
	f.waitForRequests(t, 1)
	f.deliver(t, "op-1", pluginMethodDefinition, locationsResult(t,
		locationAt(allowed, 0, 6),
		locationAt(rejected, 0, 0),
	))
	if !f.h.app.semantics.definition.open || f.h.app.semantics.definition.sourceLanguageID != "java" {
		t.Fatalf("definition state = %+v, want open with sourceLanguageID=java", f.h.app.semantics.definition)
	}
	// Choosing rejected outside JSON is blocked.
	f.h.app.choosePluginDefinition(1)
	awaitDocumentState(t, f.h, func() bool { return logger.hasRejection("plugin_navigation", "target_outside_workspace") })
	if f.p.docs.byPath(rejected) != nil {
		t.Fatalf("multi-target rejected item %q should not open", rejected)
	}
	// Re-open popup and choose same-language external Java file -> opens read-only.
	f.d.view.GoToNavigation(0, 0, false)
	if err := f.h.driver.Key(gfx.KeyF12, 0); err != nil {
		t.Fatal(err)
	}
	f.waitForRequests(t, 2)
	f.deliver(t, "op-2", pluginMethodDefinition, locationsResult(t,
		locationAt(allowed, 0, 6),
		locationAt(rejected, 0, 0),
	))
	f.h.app.choosePluginDefinition(0)
	awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(allowed) != nil })
	if !f.p.docs.byPath(allowed).view.ReadOnly() {
		t.Fatalf("multi-target external source %q opened writable; want read-only", allowed)
	}
}

func TestNavigationTargetBlocksOutsideNonSourceReferenceReadPreviewAndOpen(t *testing.T) {
	logger := &navEventLog{}
	f := newSemanticFixtureWithLogs(t, logger)
	outsideDir := t.TempDir()
	secret := filepath.Join(outsideDir, "credentials.json")
	if err := os.WriteFile(secret, []byte("top-secret-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.d.view.GoToNavigation(0, 0, false)
	if err := f.h.driver.Key(gfx.KeyF12, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	f.waitForRequests(t, 1)
	f.deliver(t, "op-1", pluginMethodReferences, locationsResult(t, locationAt(secret, 0, 0)))
	s := &f.h.app.editor.refs
	awaitDocumentState(t, f.h, func() bool { return s.linesLoaded })
	f.h.settle()
	if len(s.lines) > 0 && s.lines[0].Text != "" {
		t.Fatalf("outside non-source reference line leaked: %q", s.lines[0].Text)
	}
	if s.preview.path != "" || s.preview.view != nil {
		t.Fatalf("outside non-source reference previewed: path=%q view=%v", s.preview.path, s.preview.view)
	}
	f.h.app.openReference(s.targets[0])
	awaitDocumentState(t, f.h, func() bool { return logger.hasRejection("plugin_navigation", "target_outside_workspace") })
	if f.p.docs.byPath(secret) != nil {
		t.Fatalf("openReference opened rejected target %q", secret)
	}

	// Same-language outside source reference IS previewed and opens read-only.
	external := filepath.Join(outsideDir, "ExternalRef.java")
	if err := os.WriteFile(external, []byte("class ExternalRef { one(); }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.d.view.GoToNavigation(0, 0, false)
	if err := f.h.driver.Key(gfx.KeyF12, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	f.waitForRequests(t, 2)
	f.deliver(t, "op-2", pluginMethodReferences, locationsResult(t, locationAt(external, 0, 20)))
	awaitDocumentState(t, f.h, func() bool { return s.linesLoaded && s.preview.view != nil && s.preview.path == external })
	f.h.app.openReference(s.targets[0])
	awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(external) != nil })
	if !f.p.docs.byPath(external).view.ReadOnly() {
		t.Fatalf("external same-language reference %q opened writable; want read-only", external)
	}
}

func TestNavigationTargetDocumentLinksEnforceClassification(t *testing.T) {
	logger := &navEventLog{}
	f := newSemanticFixtureWithLogs(t, logger)
	outsideDir := t.TempDir()
	secret := filepath.Join(outsideDir, "credentials.json")
	external := filepath.Join(outsideDir, "Linked.java")
	if err := os.WriteFile(secret, []byte(`{"token":"secret"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(external, []byte("class Linked {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.h.app.openDocumentLink(f.d, pluginservice.EditorLink{Target: fileTargetURI(secret)})
	awaitDocumentState(t, f.h, func() bool { return logger.hasRejection("plugin_navigation", "target_outside_workspace") })
	if f.p.docs.byPath(secret) != nil {
		t.Fatalf("document link opened rejected target %q", secret)
	}
	f.h.app.openDocumentLink(f.d, pluginservice.EditorLink{Target: fileTargetURI(external)})
	awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(external) != nil })
	if !f.p.docs.byPath(external).view.ReadOnly() {
		t.Fatalf("document link to external source %q opened writable; want read-only", external)
	}
}

func TestNavigationTargetFailsClosedOnCoreError(t *testing.T) {
	logger := &navEventLog{}
	base := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernel := &navClassifyKernel{
		semanticTestKernel: base,
		classifyFn: func(context.Context, core.NavigationTargetClassificationRequest) (core.NavigationTargetClassificationResult, error) {
			return core.NavigationTargetClassificationResult{}, errors.New("classifier boom")
		},
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Store:     navTestStore(t),
		Logs:      logger,
		Languages: []string{"zh-Hans"},
	})
	f := openSemanticFixture(t, h, base)
	target := filepath.Join(f.p.root, "B.java")
	if err := os.WriteFile(target, []byte("class B {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.h.app.openNavigationTargetWith(locationAt(target, 0, 0), f.d.languageID, false)
	awaitDocumentState(t, f.h, func() bool { return logger.hasFailure("lsp_navigation_target") })
	f.h.settle()
	if f.p.docs.byPath(target) != nil {
		t.Fatalf("target %q opened despite classifier error", target)
	}
	if msg := f.h.shared("desktop.semantics.operationFailed"); msg == "" || !f.h.shows(msg) {
		t.Fatalf("missing operationFailed notice (%q): %v", msg, f.h.driver.Snapshot().Labels)
	}
}

func TestNavigationTargetDropsSupersededClassification(t *testing.T) {
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var closeRelease sync.Once
	t.Cleanup(func() { closeRelease.Do(func() { close(releaseFirst) }) })

	base := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	firstPath := ""
	kernel := &navClassifyKernel{
		semanticTestKernel: base,
		classifyFn: func(ctx context.Context, req core.NavigationTargetClassificationRequest) (core.NavigationTargetClassificationResult, error) {
			if req.Path == firstPath {
				close(firstStarted)
				select {
				case <-releaseFirst:
				case <-ctx.Done():
					return core.NavigationTargetClassificationResult{}, ctx.Err()
				}
			}
			return base.ClassifyNavigationTarget(ctx, req)
		},
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:    kernel,
		Store:     navTestStore(t),
		Languages: []string{"zh-Hans"},
	})
	f := openSemanticFixture(t, h, base)
	firstPath = filepath.Join(f.p.root, "First.java")
	secondPath := filepath.Join(f.p.root, "Second.java")
	for _, p := range []string{firstPath, secondPath} {
		if err := os.WriteFile(p, []byte("class X {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.h.app.openNavigationTargetWith(locationAt(firstPath, 0, 0), f.d.languageID, false)
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first classification to start")
	}
	f.h.app.openNavigationTargetWith(locationAt(secondPath, 0, 0), f.d.languageID, false)
	awaitDocumentState(t, f.h, func() bool { return f.p.docs.byPath(secondPath) != nil })
	closeRelease.Do(func() { close(releaseFirst) })
	f.h.settle()
	if f.p.docs.byPath(firstPath) != nil || f.p.docs.opening[firstPath] {
		t.Fatalf("superseded first target %q opened after second target", firstPath)
	}
}

func TestResolveRealPathHandlesMissingChildAndDanglingSymlink(t *testing.T) {
	root := t.TempDir()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(t.TempDir(), "root-link")
	if err := os.Symlink(root, linkRoot); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	missing := filepath.Join(linkRoot, "sub", "Future.java")
	got, err := resolveRealPath(missing)
	if err != nil {
		t.Fatalf("resolveRealPath(missing under symlinked root) err = %v", err)
	}
	want := filepath.Join(realRoot, "sub", "Future.java")
	if got != want {
		t.Fatalf("resolveRealPath = %q, want %q", got, want)
	}
	dangling := filepath.Join(root, "dangling.java")
	if err := os.Symlink(filepath.Join(t.TempDir(), "absent"), dangling); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveRealPath(dangling); err == nil {
		t.Fatalf("resolveRealPath(dangling) = %q, nil; want error", got)
	}
}

func TestNavigationTargetRemoteUsesHostForLinksAndReferenceLines(t *testing.T) {
	h, host, _, logger := remoteWorkspaceHarness(t)
	host.put(remoteTestReadme, "source\n")
	const name = "Target #1.java"
	host.put(remoteTestHome+"/project/"+name, "class Target {}\n")
	p := h.openRemoteTestProject(t)
	source := h.openRemoteFile(t, p, "README.md")
	if source == nil {
		t.Fatal("remote source did not open")
	}
	local := filepath.Join(p.root, name)
	target := locationAt(local, 0, 6)
	h.app.showReferences(p, []core.PluginSemanticLocation{target}, referenceQuery{documentID: source.id}, "Target")
	s := &h.app.editor.refs
	h.await("remote reference text and preview", func() bool { return s.linesLoaded && s.preview.view != nil })
	if len(s.lines) != 1 || s.lines[0].Text != "class Target {}" || s.preview.path != local {
		t.Fatalf("remote reference lines = %+v, preview = %q", s.lines, s.preview.path)
	}
	h.app.openDocumentLink(source, pluginservice.EditorLink{Target: "file:///home/dev/project/Target%20%231.java"})
	h.await("host file URI mapped to the remote workspace", func() bool { return p.docs.byPath(local) != nil })
	if got := p.docs.byPath(local).view.TextSnapshot().String(); got != "class Target {}\n" {
		t.Fatalf("remote text = %q", got)
	}
	if _, err := os.Lstat(local); err == nil {
		t.Fatalf("the remote placeholder should have no local file, got %v", err)
	}
	if event := loggedAny(t, logger, remoteTestHome, name); event != "" {
		t.Fatalf("remote navigation log exposed a path: %s", event)
	}
}

func TestNavigationTargetReadOnlyPreservesDirtyDocument(t *testing.T) {
	logger := &navEventLog{}
	f := newSemanticFixtureWithLogs(t, logger)
	typeAtCaret(t, f.d, "edited ")
	before := f.d.view.TextSnapshot()
	row, col := f.d.view.CaretUTF16()
	target := locationAt(f.d.path, 0, 0)
	target.IsReadOnly = true
	f.h.app.openNavigationTargetWith(target, f.d.languageID, false)
	f.h.await("read-only jump refused without locking unsaved work", func() bool {
		return logger.hasRejection("plugin_navigation", "target_unsaved") || f.d.view.ReadOnly()
	})
	if !logger.hasRejection("plugin_navigation", "target_unsaved") || f.d.view.ReadOnly() || !f.d.dirty() || !before.Same(f.d.view.TextSnapshot()) {
		t.Fatalf("dirty document after jump: dirty=%v readOnly=%v", f.d.dirty(), f.d.view.ReadOnly())
	}
	if line, column := f.d.view.CaretUTF16(); line != row || column != col {
		t.Fatalf("refused jump moved the caret to %d:%d", line, column)
	}
}

func TestNavigationTargetLogsNoFileName(t *testing.T) {
	const privateName = "PrivateNavigationTarget.java"
	logger := &treeRecordingLog{}
	base := &semanticTestKernel{testKernel: &testKernel{Client: core.NewClient()}}
	kernel := &navClassifyKernel{
		semanticTestKernel: base,
		classifyFn: func(_ context.Context, req core.NavigationTargetClassificationRequest) (core.NavigationTargetClassificationResult, error) {
			return core.NavigationTargetClassificationResult{}, &os.PathError{Op: "lstat", Path: req.Path, Err: os.ErrPermission}
		},
	}
	h := newHarnessWithOptions(t, Options{Kernel: kernel, Store: navTestStore(t), Logs: logger, Languages: []string{"zh-Hans"}})
	f := openSemanticFixture(t, h, base)
	target := locationAt(filepath.Join(f.p.root, privateName), 0, 0)
	h.app.openNavigationTargetWith(target, f.d.languageID, false)
	h.await("failed jump", func() bool { return countFailures(logger, "lsp_navigation_target") == 1 })
	h.app.showReferences(f.p, []core.PluginSemanticLocation{target}, referenceQuery{documentID: f.d.id}, "Target")
	h.await("failed reference classification", func() bool { return h.app.editor.refs.linesLoaded })
	if failures := countFailures(logger, "lsp_navigation_target"); failures != 2 {
		t.Fatalf("navigation failures = %d, want one foreground and one background", failures)
	}
	if event := loggedAny(t, logger, privateName); event != "" {
		t.Fatalf("navigation log exposed a filename: %s", event)
	}
}

func TestNavigationTargetIgnoresAnswerAfterCaretMoved(t *testing.T) {
	f := newSemanticFixture(t)
	f.d.view.GoToNavigation(0, 0, false)
	f.h.app.openNavigationTargetWith(locationAt(f.d.path, 0, 1), f.d.languageID, false)
	// A queued result cannot run before the next drain of the window's work queue.
	f.d.view.GoToNavigation(0, 2, false)
	f.h.settle()
	if row, col := f.d.view.CaretUTF16(); row != 0 || col != 2 {
		t.Fatalf("stale jump moved caret to %d:%d", row, col)
	}
}

func TestNavigationTargetVirtualRequestSupersedesFile(t *testing.T) {
	f := newSemanticFixture(t)
	f.d.view.GoToNavigation(0, 0, false)
	f.h.app.openNavigationTargetWith(locationAt(f.d.path, 0, 1), f.d.languageID, false)
	// A newer virtual-document request must win even if its provider has gone away.
	f.h.app.openNavigationTargetWith(core.PluginSemanticLocation{URI: "example-virtual:source"}, f.d.languageID, false)
	f.h.settle()
	if row, col := f.d.view.CaretUTF16(); row != 0 || col != 0 {
		t.Fatalf("superseded file jump moved caret to %d:%d", row, col)
	}
}

func TestNavigationTargetReadOnlyDuringTablessOpen(t *testing.T) {
	f := newSemanticFixture(t)
	path := filepath.Join(f.p.root, "Preview.java")
	if err := os.WriteFile(path, []byte("class Preview {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Queue both requests before the UI can install the tabless document.
	f.h.app.openTablessDocument(f.p, path)
	f.h.app.openFileAtPositionWithReadOnly(f.p, path, 0, 1, false, true)
	f.h.app.openFileAtPositionWithReadOnly(f.p, path, 0, 2, false, false)
	f.h.await("preview upgraded to a tab", func() bool {
		d := f.p.docs.byPath(path)
		return d != nil && !d.tabless
	})
	d := f.p.docs.byPath(path)
	if line, col := d.view.CaretUTF16(); line != 0 || col != 2 || !d.view.ReadOnly() {
		t.Fatalf("upgraded tab at %d:%d readOnly=%v", line, col, d.view.ReadOnly())
	}
}

func TestNavigationTargetReadOnlyPreservesRecoveryDraft(t *testing.T) {
	logger := &navEventLog{}
	f := newSemanticFixtureWithLogs(t, logger)
	path := filepath.Join(f.p.root, "Draft.java")
	data := []byte("class Draft {}\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	const draft = "class Draft { int pending; }\n"
	if err := f.h.app.recovery.store.Save(draftstore.Entry{Root: f.p.root, Path: path, Name: filepath.Base(path), BaseHash: draftstore.Hash(data), Text: draft}); err != nil {
		t.Fatal(err)
	}
	f.h.app.openFileAtPositionWithReadOnly(f.p, path, 0, 0, false, true)
	f.h.await("read-only jump finished", func() bool { return !f.p.docs.opening[path] })
	if !logger.hasRejection("plugin_navigation", "target_unsaved") || f.p.docs.byPath(path) != nil {
		t.Fatal("read-only jump should leave a pending recovery draft alone")
	}
	f.h.app.openFile(f.p, path)
	f.h.await("manual open restores the draft", func() bool { return f.p.docs.byPath(path) != nil })
	d := f.p.docs.byPath(path)
	if !d.dirty() || d.view.ReadOnly() || d.view.TextSnapshot().String() != draft {
		t.Fatalf("recovered draft: dirty=%v readOnly=%v text=%q", d.dirty(), d.view.ReadOnly(), d.view.TextSnapshot().String())
	}
}

func TestNavigationTargetLocksWorkingCopyDiff(t *testing.T) {
	h, p := newEditableDiffProject(t)
	tab := openDiffTab(t, h, p, "long.txt")
	h.app.setDiffMode(p, tab, true, false)
	h.app.setDiffWhitespace(p, tab, true)
	h.await("working copy in the diff", func() bool {
		d := h.app.diffDocument(tab)
		return !tab.loading && d != nil && d.tabless && tab.after != nil && !tab.after.view.ReadOnly()
	})
	d := h.app.diffDocument(tab)
	h.app.openFileAtPositionWithReadOnly(p, d.path, 0, 0, false, true)
	if d.tabless || !d.view.ReadOnly() || !tab.after.view.ReadOnly() {
		t.Fatal("read-only navigation left the working-copy diff editable")
	}
	h.app.presentDiff(tab)
	if !tab.after.view.ReadOnly() {
		t.Fatal("laying out the diff again lifted the navigation restriction")
	}
}

func TestNavigationTargetChecksOwnershipAfterDecode(t *testing.T) {
	for _, tc := range []struct {
		name              string
		explicit, tabless bool
	}{
		{name: "superseded"},
		{name: "explicit open takes over", explicit: true},
		{name: "superseded while promoting preview", tabless: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			slow := filepath.Join(root, "slow.py")
			fast := filepath.Join(root, "fast.py")
			source := filepath.Join(root, "source.py")
			for name, text := range map[string]string{source: "source\n", slow: "\xef\xbb\xbfSLOW_MARKER\nsecond\n", fast: "fast\n"} {
				if err := os.WriteFile(name, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			gate := &gatedDecodeKernel{testKernel: &testKernel{Client: core.NewClient()}, marker: "SLOW_MARKER", entered: make(chan struct{}), release: make(chan struct{})}
			var once sync.Once
			release := func() { once.Do(func() { close(gate.release) }) }
			defer release()
			h := newHarness(t, gate)
			gate.wake = func() { h.app.post(func(*App) {}) }
			h.open(root)
			p := h.app.project
			h.app.openFile(p, source)
			h.await("source selected", func() bool { return p.docs.byPath(source) != nil })
			if tc.tabless {
				h.app.openTablessDocument(p, slow)
			}
			h.app.openNavigationTargetWith(locationAt(slow, 1, 0), "python", false)
			h.await("classified target enters slow decode", func() bool {
				select {
				case <-gate.entered:
					return !tc.tabless || p.docs.openingWantsTab[slow]
				default:
					return false
				}
			})
			h.app.openNavigationTargetWith(locationAt(fast, 0, 0), "python", false)
			h.await("newer target selected", func() bool {
				d := p.selectedDocument(p.docs.group)
				return d != nil && d.path == fast
			})
			want := fast
			if tc.explicit {
				h.app.openFile(p, slow)
				want = slow
			}
			release()
			h.await("slow read completed", func() bool { return !p.docs.opening[slow] })
			h.settle()
			if d := p.selectedDocument(p.docs.group); d == nil || d.path != want {
				t.Fatalf("late decode selected %v, want %q", d, want)
			}
			if d := p.docs.byPath(slow); !tc.explicit && d != nil && !d.tabless {
				t.Fatal("superseded read installed a tab")
			}
			if h.app.contentOpen != nil || len(p.docs.openWaiters[slow]) != 0 || len(p.docs.openingOptions) != 0 {
				t.Fatal("navigation ownership remained after both reads finished")
			}
		})
	}
}
