package pluginservice

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// serverPackage writes an installed package whose manifest declares language
// servers for the given languages.
func serverPackage(t *testing.T, version string, enabled bool, languages ...string) pluginmanager.Entry {
	t.Helper()
	declaration, err := contractfixture.ServerManifest("dev.lithe.test.example", version, languages...)
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(t.TempDir(), "example", version)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), declaration, 0o600); err != nil {
		t.Fatal(err)
	}
	return pluginmanager.Entry{
		Installed: pluginpkg.Installed{ID: "example", Version: version, Path: directory},
		Enabled:   enabled,
	}
}

func TestLanguageServerProviderFindsAnEnabledPlugin(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	entry := serverPackage(t, "1.0.0", true, "java")
	found, ok, err := service.LanguageServerProvider(context.Background(), []pluginmanager.Entry{entry}, "java")
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	if !ok || found.Installed.Version != "1.0.0" {
		t.Fatalf("found = %+v, ok = %v", found, ok)
	}
}

func TestLanguageServerProviderSkipsDisabledPlugins(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	entry := serverPackage(t, "1.0.0", false, "java")
	if _, ok, err := service.LanguageServerProvider(context.Background(), []pluginmanager.Entry{entry}, "java"); ok || err != nil {
		t.Fatalf("ok = %v, err = %v", ok, err)
	}
}

func TestLanguageServerProviderIgnoresUndeclaredLanguages(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	entry := serverPackage(t, "1.0.0", true, "java")
	if _, ok, err := service.LanguageServerProvider(context.Background(), []pluginmanager.Entry{entry}, "kotlin"); ok || err != nil {
		t.Fatalf("ok = %v, err = %v", ok, err)
	}
	if _, ok, err := service.LanguageServerProvider(context.Background(), []pluginmanager.Entry{entry}, ""); ok || err != nil {
		t.Fatalf("ok = %v, err = %v", ok, err)
	}
}

func TestLanguageServerProviderUsesTheNewestVersion(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Both versions are installed and enabled; the newer one must answer.
	older := serverPackage(t, "1.0.0", true, "java")
	newer := serverPackage(t, "1.1.0", true, "java")
	found, ok, err := service.LanguageServerProvider(context.Background(), []pluginmanager.Entry{older, newer}, "java")
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	if !ok || found.Installed.Version != "1.1.0" {
		t.Fatalf("found = %+v, ok = %v", found, ok)
	}
}

func TestLanguageServerProviderReportsABrokenPackage(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	broken := pluginmanager.Entry{
		Installed: pluginpkg.Installed{ID: "broken", Version: "1.0.0", Path: filepath.Join(t.TempDir(), "absent")},
		Enabled:   true,
	}
	healthy := serverPackage(t, "1.0.0", true, "java")
	found, ok, err := service.LanguageServerProvider(context.Background(), []pluginmanager.Entry{broken, healthy}, "java")
	if !errors.Is(err, ErrPackageRead) {
		t.Fatalf("err = %v", err)
	}
	// A broken package does not hide the working provider.
	if !ok || found.Installed.Version != "1.0.0" {
		t.Fatalf("found = %+v, ok = %v", found, ok)
	}
}

func TestLanguageServerProviderSelectsNumericNewestVersionIndependentlyOfDirectoryOrder(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(map[bool]string{false: "numeric-order", true: "lexical-directory-order"}[reverse], func(t *testing.T) {
			service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			older := serverPackage(t, "0.9.0", true, "fixture")
			newer := serverPackage(t, "0.10.0", true, "fixture")
			entries := []pluginmanager.Entry{older, newer}
			if reverse {
				entries = []pluginmanager.Entry{newer, older}
			}
			selected, ok, err := service.LanguageServerProvider(context.Background(), entries, "fixture")
			if err != nil || !ok || selected.Installed.Version != "0.10.0" {
				t.Fatalf("numeric newest version not selected: version=%q, found=%v, error=%v", selected.Installed.Version, ok, err)
			}
		})
	}
}

func TestRejectedManifestCannotStartLanguageServerOrBackend(t *testing.T) {
	const id = "dev.lithe.test.refused"
	kernel := &fakeKernel{}
	service, err := Open(kernel, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })
	declaration := fixtureDeclaration(t, "languages/language-server-backend-launch.plugin.json", id)
	declaration["unexpected"] = true
	dir := filepath.Join(service.Root, id, "0.1.0")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), []byte(encodeManifest(t, declaration)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := service.Manager.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}
	entries, err := service.Manager.Installed()
	if err != nil {
		t.Fatal(err)
	}
	selected := false
	request := BackendRequest{ProviderSelected: func(string, string) { selected = true }}
	if session, err := service.StartLanguageServer(t.Context(), entries, "scala", request); session != nil || !errors.Is(err, ErrPackageRead) || selected || len(kernel.languageStarts) != 0 || len(kernel.operations) != 0 {
		t.Fatalf("rejected server reached launch: session=%v err=%v starts=%d operations=%d", session, err, len(kernel.languageStarts), len(kernel.operations))
	}
	if backend, err := service.Host.EnsureBackend(t.Context(), id); backend != nil || !errors.Is(err, ErrPackageRead) || service.Host.Running(id) != nil {
		t.Fatalf("rejected backend reached launch: backend=%v err=%v", backend, err)
	}
}

func TestLanguageProviderSharesLifecycleInventoryUntilReload(t *testing.T) {
	const id = "dev.lithe.test.shared"
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })
	dir := filepath.Join(service.Root, id, "1.0.0")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(language string) {
		t.Helper()
		data, err := contractfixture.ServerManifest(id, "1.0.0", language)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	if err := service.Manager.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}
	entries, err := service.Manager.Installed()
	if err != nil {
		t.Fatal(err)
	}
	write("second")
	if _, ok, err := service.LanguageServerProvider(t.Context(), entries, "first"); err != nil || !ok {
		t.Fatalf("lost captured server: %v, %v", ok, err)
	}
	if _, ok, err := service.LanguageServerProvider(t.Context(), entries, "second"); err != nil || ok {
		t.Fatalf("mixed inventory: %v, %v", ok, err)
	}
	next, err := service.Manager.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := service.LanguageServerProvider(t.Context(), next, "second"); err != nil || !ok {
		t.Fatalf("stale reload: %v, %v", ok, err)
	}
}

func TestRemoveTemporaryReportsUnexpectedFailuresAndSkipsNotExist(t *testing.T) {
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })

	var (
		calls    []string
		reported []string
	)
	var returnErr error
	service.removeTempDir = func(dir string) error {
		calls = append(calls, dir)
		return returnErr
	}
	service.TempCleanupFailed = func(ctx context.Context, err error) {
		reported = append(reported, core.OriginOf(ctx).Operation+":"+err.Error())
	}

	service.removeTemporary(t.Context(), "")
	if len(calls) != 0 || len(reported) != 0 {
		t.Fatalf("empty directory triggered remove=%v reported=%v", calls, reported)
	}

	returnErr = &os.PathError{Op: "remove", Path: "/tmp/missing", Err: fs.ErrNotExist}
	service.removeTemporary(t.Context(), "/tmp/missing")
	if len(calls) != 1 || len(reported) != 0 {
		t.Fatalf("not-exist error should be exempt: calls=%v reported=%v", calls, reported)
	}

	permErr := &os.PathError{Op: "remove", Path: "/tmp/stuck", Err: os.ErrPermission}
	returnErr = permErr
	opCtx := core.WithOrigin(t.Context(), core.Origin{Operation: "op-ls-tmp-fail"})
	service.removeTemporary(opCtx, "/tmp/stuck")
	if len(reported) != 1 || reported[0] != "op-ls-tmp-fail:"+permErr.Error() {
		t.Fatalf("reported = %v, want [op-ls-tmp-fail:%s]", reported, permErr)
	}

	session := &LanguageSession{
		Session:   pluginbackend.Session{ID: "session-tmp-cleanup"},
		temporary: "/tmp/session-stuck",
	}
	stopCtx := core.WithOrigin(t.Context(), core.Origin{Operation: "op-ls-stop-cleanup"})
	if err := service.StopLanguageServer(stopCtx, session); err != nil {
		t.Fatalf("StopLanguageServer failed: %v", err)
	}
	if len(reported) != 2 || reported[1] != "op-ls-stop-cleanup:"+permErr.Error() {
		t.Fatalf("reported after StopLanguageServer = %v, want second entry op-ls-stop-cleanup:%s", reported, permErr)
	}
}
