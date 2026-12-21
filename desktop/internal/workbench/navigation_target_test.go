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
	if f.p.docs.byPath(firstPath) != nil {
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
