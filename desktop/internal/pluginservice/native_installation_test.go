package pluginservice

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

func TestBundledNativeUpdateContinuity(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	base := newNativeFixture(t, true)
	second := nativeVersion(t, true, "2.0.0")
	third := nativeVersion(t, true, "3.0.0")
	b := nativeArchive(t, base).pinned(t, second.catalog).pinned(t, third.catalog)
	s := openBundleService(t, t.TempDir())
	if err := b.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	commit := func(f nativeFixture) {
		t.Helper()
		plan := nativeArchive(t, f).prepare(t, ctx, s, plugintrust.Marketplace)
		if out := s.CommitInstall(ctx, nil, plan, nil); !out.Installed || out.ApprovalErr != nil || out.EnableErr != nil {
			t.Fatalf("commit: %+v", out)
		}
	}
	check := func(version string, want error) {
		t.Helper()
		for _, source := range nativeEntries(t, ctx, s) {
			if _, err := s.ResolveNative(ctx, source, NativeCheck); source.Version != version || !errors.Is(err, want) {
				t.Fatalf("%s@%s: %v, want %s: %v", source.Surface, source.Version, err, version, want)
			}
		}
	}
	commit(second)
	check("2.0.0", nil)
	record, found, err := s.Manager.Approval(second.source.PluginID, second.source.Version)
	if err != nil || !found {
		t.Fatal(err)
	}
	if err := s.Installer.StageAutomatic(nativeArchive(t, third).prepare(t, ctx, s, plugintrust.Marketplace), record); err != nil {
		t.Fatal(err)
	}
	s = openBundleService(t, s.Root)
	if err := b.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivatePendingUpdates(ctx); err != nil {
		t.Fatal(err)
	}
	check("3.0.0", nil)
	commit(nativeVersion(t, false, "4.0.0"))
	check("4.0.0", ErrNativeConsent)
}

func TestBundledNativeRejectsForgedProvenance(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	f := newNativeFixture(t, true)
	b := nativeArchive(t, f)
	s := openBundleService(t, t.TempDir())
	if err := b.install(ctx, s); err != nil {
		t.Fatal(err)
	}
	record, ok, err := s.Manager.Approval(f.source.PluginID, f.source.Version)
	if err != nil || !ok {
		t.Fatal(err)
	}
	// A different root already contains the same signed version. Even copying
	// the real bundled approval and observing the tombstone grants nothing.
	f.approve(t, record)
	if err := b.install(ctx, f.service); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ResolveNative(ctx, f.source, NativeCheck); !errors.Is(err, ErrNativeConsent) {
		t.Fatalf("forged source: %v", err)
	}
	source := nativeEntries(t, ctx, s)[0]
	if _, err := f.service.ResolveNative(ctx, source, NativeCheck); err == nil {
		t.Fatal("cross-root load")
	}
	if err := os.RemoveAll(source.Package); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(source.Package, os.DirFS(f.source.Package)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveNative(ctx, source, NativeCheck); !errors.Is(err, ErrNativeConsent) {
		t.Fatalf("identical replacement: %v", err)
	}
	if err := os.WriteFile(filepath.Join(source.Package, "extra"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []NativeConsent{NativeCheck, NativeOnce, NativeSession} {
		if _, err := s.ResolveNative(ctx, source, mode); !errors.Is(err, ErrPackageRead) {
			t.Fatalf("mode %d: %v", mode, err)
		}
	}
	f.write(t, "extra", []byte("not signed"))
	other := openBundleService(t, t.TempDir())
	if err := nativeArchive(t, f).install(ctx, other); !errors.Is(err, ErrPackageRead) {
		t.Fatalf("bad preinstall: %v", err)
	}
	if entries, err := other.CurrentInstalled(ctx); err != nil || len(entries) != 0 {
		t.Fatal("invalid bundle published", err)
	}
}
