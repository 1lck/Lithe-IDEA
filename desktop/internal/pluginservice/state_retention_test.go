package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type stateRetentionKernel struct {
	*fakeKernel
	client    *core.Client
	planLS    bool
	retention func(context.Context, core.LanguageServerStateRetentionRequest) ([]string, error)
}

func (k *stateRetentionKernel) PlanPluginLanguageServer(ctx context.Context, manifest json.RawMessage, languageID string, directories core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	if k.planLS {
		return k.client.PlanPluginLanguageServer(ctx, manifest, languageID, directories)
	}
	return k.fakeKernel.PlanPluginLanguageServer(ctx, manifest, languageID, directories)
}

func (k *stateRetentionKernel) PlanLanguageServerStateRetention(ctx context.Context, request core.LanguageServerStateRetentionRequest) ([]string, error) {
	if k.retention != nil {
		return k.retention(ctx, request)
	}
	return k.client.PlanLanguageServerStateRetention(ctx, request)
}

func syntheticRetentionPlugin(t *testing.T, root, id, version, languageID string, maxEntries, maxAgeDays int) pluginmanager.Entry {
	t.Helper()
	manifest := map[string]any{
		"schemaVersion":    0,
		"id":               id,
		"displayName":      "State Retention Test Plugin",
		"version":          version,
		"pluginAPIVersion": 0,
		"requires": map[string]any{
			"languages":       0,
			"languageServers": 0,
		},
		"vendor": map[string]any{
			"id":                   "dev.lithe.test",
			"displayName":          "Test Vendor",
			"signatureRequirement": "publisherPackage",
		},
		"permissions":      []string{"languageServer.launch"},
		"activationEvents": []string{"onLanguage:" + languageID},
		"languages": []any{map[string]any{
			"id":             languageID,
			"displayName":    "RetentionTest",
			"fileExtensions": []string{"rt"},
		}},
		"languageServers": []any{map[string]any{
			"languageID": languageID,
			"launch": map[string]any{
				"kind": "packaged",
				"path": "server/bin/fake-lsp",
			},
			"arguments": []string{"--workspace-state=${workspaceStateDir}"},
			"state": map[string]any{
				"scope": "workspace",
				"retention": map[string]any{
					"maxEntries": maxEntries,
					"maxAgeDays": maxAgeDays,
				},
			},
		}},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, id, version)
	exe := filepath.Join(dir, "server", "bin", "fake-lsp")
	if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return pluginmanager.Entry{
		Installed: pluginpkg.Installed{ID: id, Version: version, Path: dir},
		Enabled:   true,
	}
}

func makeWorkspaceStateDir(t *testing.T, root, pluginID, languageID, workspacePath string, modified time.Time) string {
	t.Helper()
	dir, err := languageServerWorkspaceStateDir(root, pluginID, languageID, workspacePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "index"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dir, modified, modified); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPruneLanguageServerStateKeepsActiveAndNewestAndIgnoresNonDirectories(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const (
		pluginID   = "dev.lithe.test.state-retention"
		languageID = "retentiontest"
	)
	now := time.Unix(100*86_400, 0).UTC()
	root := t.TempDir()
	prefs := store.At(t.TempDir())
	kernel := &stateRetentionKernel{fakeKernel: &fakeKernel{}, client: core.NewClient()}
	first, err := Open(kernel, prefs, root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := OpenAnother(kernel, prefs, root)
	if err != nil {
		t.Fatal(err)
	}
	first.now = func() time.Time { return now }
	second.now = func() time.Time { return now }
	t.Cleanup(func() {
		first.Contexts.CloseAll()
		second.Contexts.CloseAll()
	})

	wsFirstOpen := filepath.Join(t.TempDir(), "first-open")
	wsSecondOpen := filepath.Join(t.TempDir(), "second-open")
	wsRecent := filepath.Join(t.TempDir(), "recent")
	wsOlder := filepath.Join(t.TempDir(), "older")
	wsStale := filepath.Join(t.TempDir(), "stale")

	first.Contexts.Open(wsFirstOpen)
	second.Contexts.Open(wsSecondOpen)

	dirFirstOpen := makeWorkspaceStateDir(t, root, pluginID, languageID, wsFirstOpen, now.Add(-90*24*time.Hour))
	dirSecondOpen := makeWorkspaceStateDir(t, root, pluginID, languageID, wsSecondOpen, now.Add(-90*24*time.Hour))
	dirRecent := makeWorkspaceStateDir(t, root, pluginID, languageID, wsRecent, now.Add(-1*24*time.Hour))
	dirOlder := makeWorkspaceStateDir(t, root, pluginID, languageID, wsOlder, now.Add(-2*24*time.Hour))
	dirStale := makeWorkspaceStateDir(t, root, pluginID, languageID, wsStale, now.Add(-45*24*time.Hour))
	dirOtherLang := makeWorkspaceStateDir(t, root, pluginID, "otherlang", wsStale, now.Add(-45*24*time.Hour))

	parent, err := languageServerWorkspaceStatesDir(root, pluginID, languageID)
	if err != nil {
		t.Fatal(err)
	}
	strayFile := filepath.Join(parent, "not-a-directory")
	if err := os.WriteFile(strayFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	externalTarget := t.TempDir()
	symlinkPath := filepath.Join(parent, "linked-outside")
	if err := os.Symlink(externalTarget, symlinkPath); err != nil {
		t.Fatal(err)
	}

	removed, err := first.PruneLanguageServerState(ctx, pluginID, languageID, core.LanguageServerStateRetention{
		MaxEntries: 3,
		MaxAgeDays: 30,
	})
	if err != nil {
		t.Fatalf("PruneLanguageServerState failed: %v", err)
	}
	wantRemoved := []string{WorkspaceKey(wsOlder), WorkspaceKey(wsStale)}
	slices.Sort(wantRemoved)
	if !slices.Equal(removed, wantRemoved) {
		t.Fatalf("removed = %v, want %v", removed, wantRemoved)
	}
	for _, kept := range []string{dirFirstOpen, dirSecondOpen, dirRecent, dirOtherLang, strayFile, symlinkPath, externalTarget} {
		if _, statErr := os.Lstat(kept); statErr != nil {
			t.Fatalf("expected %s to remain, stat error: %v", kept, statErr)
		}
	}
	for _, gone := range []string{dirOlder, dirStale} {
		if _, statErr := os.Lstat(gone); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("expected %s to be deleted, stat error: %v", gone, statErr)
		}
	}
}

func TestPruneLanguageServerStateRefusesUnlistedAndActiveNamesFromKernel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const (
		pluginID   = "dev.lithe.test.state-retention-guard"
		languageID = "retentiontest"
	)
	now := time.Unix(100*86_400, 0).UTC()
	root := t.TempDir()
	wsActive := filepath.Join(t.TempDir(), "active")
	wsUnlisted := filepath.Join(t.TempDir(), "unlisted")
	dirActive := makeWorkspaceStateDir(t, root, pluginID, languageID, wsActive, now.Add(-60*24*time.Hour))
	outsideTarget := t.TempDir()
	parent, err := languageServerWorkspaceStatesDir(root, pluginID, languageID)
	if err != nil {
		t.Fatal(err)
	}
	siblingDir := filepath.Join(filepath.Dir(parent), "sibling")
	if err := os.MkdirAll(siblingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	kernel := &stateRetentionKernel{
		fakeKernel: &fakeKernel{},
		client:     core.NewClient(),
		retention: func(context.Context, core.LanguageServerStateRetentionRequest) ([]string, error) {
			return []string{WorkspaceKey(wsActive), WorkspaceKey(wsUnlisted), "../sibling", outsideTarget}, nil
		},
	}
	service, err := Open(kernel, store.At(t.TempDir()), root)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }
	service.Contexts.Open(wsActive)
	t.Cleanup(service.Contexts.CloseAll)

	removed, err := service.PruneLanguageServerState(ctx, pluginID, languageID, core.LanguageServerStateRetention{
		MaxEntries: 1,
		MaxAgeDays: 1,
	})
	if err != nil {
		t.Fatalf("PruneLanguageServerState failed: %v", err)
	}
	if len(removed) != 0 {
		t.Fatalf("removed = %v, want empty", removed)
	}
	for _, kept := range []string{dirActive, siblingDir, outsideTarget} {
		if _, statErr := os.Lstat(kept); statErr != nil {
			t.Fatalf("expected %s to remain, stat error: %v", kept, statErr)
		}
	}
}

func TestPruneLanguageServerStateReportsFailureAndTimeoutButNotCancel(t *testing.T) {
	const (
		pluginID   = "dev.lithe.test.state-retention-log"
		languageID = "retentiontest"
	)
	now := time.Unix(100*86_400, 0).UTC()
	root := t.TempDir()
	makeWorkspaceStateDir(t, root, pluginID, languageID, filepath.Join(t.TempDir(), "one"), now.Add(-10*24*time.Hour))

	cases := []struct {
		name    string
		err     error
		wantLog bool
	}{
		{name: "cancel is silent", err: context.Canceled, wantLog: false},
		{name: "joined cancel preserves real failure", err: errors.Join(os.ErrPermission, context.Canceled), wantLog: true},
		{name: "deadline exceeded is logged", err: context.DeadlineExceeded, wantLog: true},
		{name: "core failure is logged", err: errors.New("retention boom"), wantLog: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			var (
				mu     sync.Mutex
				logged []error
			)
			kernel := &stateRetentionKernel{
				fakeKernel: &fakeKernel{},
				client:     core.NewClient(),
				retention: func(context.Context, core.LanguageServerStateRetentionRequest) ([]string, error) {
					return nil, tc.err
				},
			}
			service, err := Open(kernel, store.At(t.TempDir()), root)
			if err != nil {
				t.Fatal(err)
			}
			service.now = func() time.Time { return now }
			service.StateRetentionFailed = func(_ context.Context, err error) {
				mu.Lock()
				logged = append(logged, err)
				mu.Unlock()
			}
			service.pruneLanguageServerState(ctx, pluginID, languageID, core.LanguageServerStateRetention{
				MaxEntries: 1,
				MaxAgeDays: 30,
			}, "")
			mu.Lock()
			got := len(logged)
			mu.Unlock()
			if tc.wantLog && got != 1 {
				t.Fatalf("logged %d failures, want 1", got)
			}
			if !tc.wantLog && got != 0 {
				t.Fatalf("logged %d failures for cancel, want 0", got)
			}
		})
	}
}

func TestStartLanguageServerPrunesExpiredWorkspaceStateAndRefreshesCurrent(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const (
		pluginID   = "dev.lithe.test.state-retention-start"
		languageID = "retentiontest"
	)
	now := time.Unix(100*86_400, 0).UTC()
	root := t.TempDir()
	entry := syntheticRetentionPlugin(t, root, pluginID, "1.0.0", languageID, 2, 30)
	kernel := &stateRetentionKernel{
		fakeKernel: &fakeKernel{started: core.PluginBackendStarted{SessionID: "ls-retention-1"}},
		client:     core.NewClient(),
		planLS:     true,
	}
	service, err := Open(kernel, store.At(t.TempDir()), root)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }
	var (
		retMu         sync.Mutex
		retentionErrs []error
	)
	service.StateRetentionFailed = func(_ context.Context, err error) {
		retMu.Lock()
		retentionErrs = append(retentionErrs, err)
		retMu.Unlock()
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })

	currentWS := t.TempDir()
	recentWS := t.TempDir()
	staleWS := t.TempDir()
	currentDir := makeWorkspaceStateDir(t, root, pluginID, languageID, currentWS, now.Add(-60*24*time.Hour))
	recentDir := makeWorkspaceStateDir(t, root, pluginID, languageID, recentWS, now.Add(-1*24*time.Hour))
	staleDir := makeWorkspaceStateDir(t, root, pluginID, languageID, staleWS, now.Add(-45*24*time.Hour))

	wsCtx := service.Contexts.Open(currentWS)
	session, err := service.StartLanguageServer(ctx, []pluginmanager.Entry{entry}, languageID, BackendRequest{
		RootURI:            core.NativeDocumentPath{Path: currentWS, Platform: "auto"},
		WorkingDirectory:   currentWS,
		Context:            wsCtx.ContextRef,
		Architecture:       core.PluginArchitecture(),
		ProjectCodeAllowed: true,
	})
	if err != nil {
		t.Fatalf("StartLanguageServer failed: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		if stopErr := service.StopLanguageServer(stopCtx, session); stopErr != nil {
			t.Errorf("StopLanguageServer failed: %v", stopErr)
		}
	})
	retMu.Lock()
	gotRetentionErrs := len(retentionErrs)
	retMu.Unlock()
	if gotRetentionErrs != 0 {
		t.Fatalf("unexpected retention errors: %v", retentionErrs)
	}
	info, err := os.Stat(currentDir)
	if err != nil {
		t.Fatalf("current state dir missing: %v", err)
	}
	if !info.ModTime().Equal(now) {
		t.Fatalf("current state mtime = %v, want %v", info.ModTime(), now)
	}
	if _, err := os.Stat(recentDir); err != nil {
		t.Fatalf("recent state dir should remain: %v", err)
	}
	if _, err := os.Stat(staleDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale state dir should be deleted, stat err = %v", err)
	}
}

func TestResetLanguageServerStateRemovesOnlyTargetAndRefusesSymlink(t *testing.T) {
	const (
		pluginID   = "dev.lithe.test.state-retention-reset"
		languageID = "retentiontest"
	)
	now := time.Unix(100*86_400, 0).UTC()
	root := t.TempDir()
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), root)
	if err != nil {
		t.Fatal(err)
	}
	targetWS := filepath.Join(t.TempDir(), "target")
	neighbourWS := filepath.Join(t.TempDir(), "neighbour")
	missingWS := filepath.Join(t.TempDir(), "missing")
	symlinkWS := filepath.Join(t.TempDir(), "symlink")

	targetDir := makeWorkspaceStateDir(t, root, pluginID, languageID, targetWS, now)
	neighbourDir := makeWorkspaceStateDir(t, root, pluginID, languageID, neighbourWS, now)

	if err := service.ResetLanguageServerState(pluginID, languageID, targetWS); err != nil {
		t.Fatalf("ResetLanguageServerState(target) failed: %v", err)
	}
	if _, err := os.Lstat(targetDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("target dir should be removed, stat err = %v", err)
	}
	if _, err := os.Lstat(neighbourDir); err != nil {
		t.Fatalf("neighbour dir should remain: %v", err)
	}
	if err := service.ResetLanguageServerState(pluginID, languageID, missingWS); err != nil {
		t.Fatalf("ResetLanguageServerState(missing) failed: %v", err)
	}

	symlinkPath, err := languageServerWorkspaceStateDir(root, pluginID, languageID, symlinkWS)
	if err != nil {
		t.Fatal(err)
	}
	external := t.TempDir()
	if err := os.Symlink(external, symlinkPath); err != nil {
		t.Fatal(err)
	}
	if err := service.ResetLanguageServerState(pluginID, languageID, symlinkWS); err == nil {
		t.Fatal("ResetLanguageServerState(symlink) succeeded, want refusal")
	}
	if _, err := os.Lstat(external); err != nil {
		t.Fatalf("external target should remain untouched: %v", err)
	}
	if _, err := os.Lstat(symlinkPath); err != nil {
		t.Fatalf("symlink itself should remain untouched: %v", err)
	}
	if _, err := service.PruneLanguageServerState(t.Context(), "../escape", languageID, core.LanguageServerStateRetention{MaxEntries: 1, MaxAgeDays: 1}); err == nil {
		t.Fatal("PruneLanguageServerState(../escape) succeeded, want invalid plugin ID error")
	}
	if err := service.ResetLanguageServerState("../escape", languageID, targetWS); err == nil {
		t.Fatal("ResetLanguageServerState(../escape) succeeded, want invalid plugin ID error")
	}
	linkedLangRoot := filepath.Join(t.TempDir(), "linked-lang")
	const linkedPluginID = "dev.lithe.test.linked-parent"
	if err := os.MkdirAll(pluginpkg.StateRoot(root, linkedPluginID)+"/servers", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(linkedLangRoot, filepath.Join(pluginpkg.StateRoot(root, linkedPluginID), "servers", languageID)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PruneLanguageServerState(t.Context(), linkedPluginID, languageID, core.LanguageServerStateRetention{MaxEntries: 1, MaxAgeDays: 1}); err == nil {
		t.Fatal("PruneLanguageServerState with linked parent succeeded, want refusal")
	}
	if err := service.ResetLanguageServerState(linkedPluginID, languageID, targetWS); err == nil {
		t.Fatal("ResetLanguageServerState with linked parent succeeded, want refusal")
	}
}

func TestPruneLanguageServerStateKeepsWorkspaceOpenedDuringPlan(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const (
		pluginID   = "dev.lithe.test.state-retention-race"
		languageID = "retentiontest"
	)
	now := time.Unix(100*86_400, 0).UTC()
	root := t.TempDir()
	wsOpenedDuringPlan := filepath.Join(t.TempDir(), "opened-during-plan")
	dirOpened := makeWorkspaceStateDir(t, root, pluginID, languageID, wsOpenedDuringPlan, now.Add(-60*24*time.Hour))

	var service *Service
	kernel := &stateRetentionKernel{
		fakeKernel: &fakeKernel{},
		client:     core.NewClient(),
		retention: func(context.Context, core.LanguageServerStateRetentionRequest) ([]string, error) {
			service.Contexts.Open(wsOpenedDuringPlan)
			return []string{WorkspaceKey(wsOpenedDuringPlan)}, nil
		},
	}
	var err error
	service, err = Open(kernel, store.At(t.TempDir()), root)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }
	t.Cleanup(service.Contexts.CloseAll)

	removed, err := service.PruneLanguageServerState(ctx, pluginID, languageID, core.LanguageServerStateRetention{
		MaxEntries: 1,
		MaxAgeDays: 30,
	})
	if err != nil {
		t.Fatalf("PruneLanguageServerState failed: %v", err)
	}
	if len(removed) != 0 {
		t.Fatalf("removed = %v, want empty when workspace opened during plan", removed)
	}
	if _, statErr := os.Lstat(dirOpened); statErr != nil {
		t.Fatalf("expected %s to remain after opening during plan: %v", dirOpened, statErr)
	}
}

func TestLanguageServerStateRetentionLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	root, err := pluginpkg.DefaultRoot()
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, root)
	const (
		pluginID   = "dev.lithe.test.state-retention-pkg"
		languageID = "retentiontest"
	)
	entry := syntheticRetentionPlugin(t, root, pluginID, "1.0.0", languageID, 1, 30)
	defer installedpackagetest.Record(t, entry.Installed.Path).Unchanged(t)

	now := time.Unix(100*86_400, 0).UTC()
	kernel := &stateRetentionKernel{
		fakeKernel: &fakeKernel{started: core.PluginBackendStarted{SessionID: "ls-retention-pkg"}},
		client:     core.NewClient(),
		planLS:     true,
	}
	service, err := Open(kernel, store.At(filepath.Join(root, ".prefs")), root)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }
	t.Cleanup(func() { service.DetachWorkspaces()() })

	currentWS := t.TempDir()
	staleWS := t.TempDir()
	staleDir := makeWorkspaceStateDir(t, root, pluginID, languageID, staleWS, now.Add(-45*24*time.Hour))
	wsCtx := service.Contexts.Open(currentWS)
	session, err := service.StartLanguageServer(ctx, []pluginmanager.Entry{entry}, languageID, BackendRequest{
		RootURI:            core.NativeDocumentPath{Path: currentWS, Platform: "auto"},
		WorkingDirectory:   currentWS,
		Context:            wsCtx.ContextRef,
		Architecture:       core.PluginArchitecture(),
		ProjectCodeAllowed: true,
	})
	if err != nil {
		t.Fatalf("StartLanguageServer failed: %v", err)
	}
	if _, err := os.Lstat(staleDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale dir should be pruned, stat err = %v", err)
	}
	if err := service.StopLanguageServer(ctx, session); err != nil {
		t.Fatalf("StopLanguageServer failed: %v", err)
	}
	if err := service.ResetLanguageServerState(pluginID, languageID, currentWS); err != nil {
		t.Fatalf("ResetLanguageServerState failed: %v", err)
	}
	if !strings.HasPrefix(entry.Installed.Path, root) {
		t.Fatalf("plugin package unexpectedly outside root: %s", entry.Installed.Path)
	}
}
