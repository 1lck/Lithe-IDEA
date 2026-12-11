package pluginservice

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func installTxFixture(t *testing.T, root string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		pkg := filepath.Join(root, id, "1.0.0")
		if err := os.MkdirAll(pkg, 0o700); err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","version":"1.0.0"}`
		if err := os.WriteFile(filepath.Join(pkg, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func writeTxArchive(t *testing.T, id, version string) string {
	t.Helper()
	archive := filepath.Join(t.TempDir(), id+"-"+version+".zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	manifest := `{"schemaVersion":0,"id":"` + id + `","displayName":"Tx Fixture","version":"` + version + `","pluginAPIVersion":0,"requires":{"outputLinkMatchers":0},"outputLinkMatchers":[{"id":"frame","pattern":"at (?P<path>[\\w/.]+\\.txt):(?P<line>\\d+)","scope":"run"}],"vendor":{"id":"io.github.example","displayName":"Example","signatureRequirement":"none"},"permissions":[],"activationEvents":[],"languages":[]}`
	entry, err := writer.Create(id + "/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(writer.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
	return archive
}

func prepareTxPlan(t *testing.T, service *Service, id, version string) plugininstall.Plan {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	plan, err := service.Installer.Prepare(ctx, plugininstall.Request{
		ArchivePath: writeTxArchive(t, id, version),
		Root:        service.Root,
		Source:      plugintrust.Disk,
	})
	if err != nil {
		t.Fatalf("prepare %s@%s: %v", id, version, err)
	}
	return plan
}

type overlapKernel struct {
	fakeKernel
	armed        atomic.Bool
	enableCalled chan struct{}
	enableOnce   sync.Once
}

func (k *overlapKernel) PlanPluginLifecycle(ctx context.Context, request core.PluginLifecycleRequest) (core.PluginLifecycle, error) {
	if k.armed.Load() && request.Action == core.PluginEnable {
		k.enableOnce.Do(func() { close(k.enableCalled) })
	}
	return k.fakeKernel.PlanPluginLifecycle(ctx, request)
}

func TestLifecycleDifferentPluginsRunInParallel(t *testing.T) {
	const alpha, beta = "dev.lithe.test.alpha", "dev.lithe.test.beta"
	root := t.TempDir()
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), root)
	if err != nil {
		t.Fatal(err)
	}
	installTxFixture(t, root, alpha, beta)
	if err := service.Manager.SetEnabled(alpha, true); err != nil {
		t.Fatal(err)
	}
	if err := service.Manager.SetEnabled(beta, true); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stopping, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unlockStop := func() { releaseOnce.Do(func() { close(release) }) }

	alphaDone := make(chan struct{})
	var alphaErr error
	go func() {
		defer close(alphaDone)
		alphaErr = service.Uninstall(ctx, alpha, nil, func(stopCtx context.Context) error {
			close(stopping)
			select {
			case <-release:
				return nil
			case <-stopCtx.Done():
				return stopCtx.Err()
			}
		})
	}()
	t.Cleanup(func() {
		cancel()
		unlockStop()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		select {
		case <-alphaDone:
		case <-deadline.C:
			t.Error("alpha uninstall did not finish in cleanup")
		}
	})

	select {
	case <-stopping:
	case <-ctx.Done():
		t.Fatalf("alpha uninstall never reached native stop: %v", ctx.Err())
	}

	betaCtx, betaCancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer betaCancel()
	if err := service.Disable(betaCtx, beta, nil); err != nil {
		t.Fatalf("disable of unrelated plugin %s blocked behind %s stop: %v", beta, alpha, err)
	}
	if _, err := service.Enable(betaCtx, beta); err != nil {
		t.Fatalf("enable of unrelated plugin %s blocked behind %s stop: %v", beta, alpha, err)
	}
	if err := service.Uninstall(betaCtx, beta, nil); err != nil {
		t.Fatalf("uninstall of unrelated plugin %s blocked behind %s stop: %v", beta, alpha, err)
	}

	// Verify queued same-plugin cancellation does not wedge the lane for later callers.
	cancelledCtx, cancelWaiter := context.WithCancel(ctx)
	waiterTicket := service.ReserveLifecycle(alpha)
	waiterDone := make(chan error, 1)
	go func() {
		defer waiterTicket.Release()
		waiterDone <- waiterTicket.Acquire(cancelledCtx)
	}()
	cancelWaiter()
	select {
	case err := <-waiterDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled waiter = %v, want context.Canceled", err)
		}
	case <-ctx.Done():
		t.Fatalf("cancelled waiter never exited: %v", ctx.Err())
	}

	unlockStop()
	select {
	case <-alphaDone:
	case <-ctx.Done():
		t.Fatalf("alpha uninstall did not finish: %v", ctx.Err())
	}
	if alphaErr != nil {
		t.Fatalf("alpha uninstall failed: %v", alphaErr)
	}
	if err := service.Uninstall(ctx, alpha, nil); !errors.Is(err, pluginmanager.ErrUnknownPlugin) {
		t.Fatalf("post-cancel lane check = %v, want ErrUnknownPlugin", err)
	}
}

func TestLifecycleOverlapUninstallThenEnableDoesNotRace(t *testing.T) {
	const id = "dev.lithe.test.overlap"
	root := t.TempDir()
	prefs := store.At(t.TempDir())
	kernel := &overlapKernel{enableCalled: make(chan struct{})}
	service, err := Open(kernel, prefs, root)
	if err != nil {
		t.Fatal(err)
	}
	installTxFixture(t, root, id)
	if err := service.Manager.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stopping, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unlockStop := func() { releaseOnce.Do(func() { close(release) }) }

	uninstallDone := make(chan struct{})
	var uninstallErr error
	go func() {
		defer close(uninstallDone)
		uninstallErr = service.Uninstall(ctx, id, nil, func(stopCtx context.Context) error {
			close(stopping)
			select {
			case <-release:
				return nil
			case <-stopCtx.Done():
				return stopCtx.Err()
			}
		})
	}()
	enableDone := make(chan struct{})
	var enableErr error
	t.Cleanup(func() {
		cancel()
		unlockStop()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		for _, ch := range []chan struct{}{uninstallDone, enableDone} {
			select {
			case <-ch:
			case <-deadline.C:
				t.Error("lifecycle worker did not finish in cleanup")
			}
		}
	})

	select {
	case <-stopping:
	case <-ctx.Done():
		t.Fatalf("uninstall never reached native stop: %v", ctx.Err())
	}

	kernel.armed.Store(true)
	go func() {
		defer close(enableDone)
		_, enableErr = service.Enable(ctx, id)
	}()

	select {
	case <-kernel.enableCalled:
		t.Fatal("enable reached Core planning before ongoing uninstall finished")
	case <-enableDone:
		t.Fatalf("enable completed (%v) before ongoing uninstall finished", enableErr)
	default:
	}

	unlockStop()
	select {
	case <-uninstallDone:
	case <-ctx.Done():
		t.Fatalf("uninstall failed to finish: %v", ctx.Err())
	}
	if uninstallErr != nil {
		t.Fatalf("uninstall failed: %v", uninstallErr)
	}
	select {
	case <-enableDone:
	case <-ctx.Done():
		t.Fatalf("enable never finished after uninstall: %v", ctx.Err())
	}
	if !errors.Is(enableErr, pluginmanager.ErrUnknownPlugin) {
		t.Fatalf("enable after uninstall = %v, want %v", enableErr, pluginmanager.ErrUnknownPlugin)
	}
	entries, err := service.Manager.Installed()
	if err != nil || len(entries) != 0 {
		t.Fatalf("installed after uninstall+enable = %v, err = %v", entries, err)
	}
}

func TestLifecycleOverlapInstallAndUninstallInBothOrders(t *testing.T) {
	t.Run("install then uninstall leaves uninstalled", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		const id = "io.github.example.install-then-uninstall"
		root := t.TempDir()
		service, err := Open(core.NewClient(), store.At(t.TempDir()), root)
		if err != nil {
			t.Fatal(err)
		}
		plan := prepareTxPlan(t, service, id, "1.0.0")
		installTicket := service.ReserveLifecycle(id)
		uninstallTicket := service.ReserveLifecycle(id)

		inPrepare, releasePrepare := make(chan struct{}), make(chan struct{})
		var releaseOnce sync.Once
		unlockPrepare := func() { releaseOnce.Do(func() { close(releasePrepare) }) }

		var out InstallOutcome
		installDone := make(chan struct{})
		uninstallDone := make(chan struct{})
		var uninstallErr error
		t.Cleanup(func() {
			cancel()
			unlockPrepare()
			deadline := time.NewTimer(5 * time.Second)
			defer deadline.Stop()
			for _, ch := range []chan struct{}{installDone, uninstallDone} {
				select {
				case <-ch:
				case <-deadline.C:
					t.Error("install/uninstall worker did not exit in cleanup")
				}
			}
		})

		go func() {
			defer close(installDone)
			out = service.CommitInstall(ctx, installTicket, plan, func() {
				close(inPrepare)
				select {
				case <-releasePrepare:
				case <-ctx.Done():
				}
			})
		}()

		select {
		case <-inPrepare:
		case <-ctx.Done():
			t.Fatalf("install never reached preparing hook: %v", ctx.Err())
		}

		go func() {
			defer close(uninstallDone)
			uninstallErr = service.UninstallWithTicket(ctx, uninstallTicket, id, nil)
		}()

		if installTicket.IsCurrent() {
			t.Fatal("install ticket remained current after uninstall was reserved")
		}
		if !uninstallTicket.IsCurrent() {
			t.Fatal("uninstall ticket is not current")
		}

		unlockPrepare()
		for _, ch := range []chan struct{}{installDone, uninstallDone} {
			select {
			case <-ch:
			case <-ctx.Done():
				t.Fatalf("install/uninstall worker did not finish: %v", ctx.Err())
			}
		}
		if !out.Installed || out.CommitErr != nil || out.EnableErr != nil {
			t.Fatalf("install outcome = %+v", out)
		}
		if uninstallErr != nil {
			t.Fatalf("uninstall failed: %v", uninstallErr)
		}
		if _, err := os.Stat(filepath.Join(root, id)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("package survived uninstall: %v", err)
		}
	})

	t.Run("uninstall then install leaves installed and enabled", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		const id = "io.github.example.uninstall-then-install"
		root := t.TempDir()
		service, err := Open(core.NewClient(), store.At(t.TempDir()), root)
		if err != nil {
			t.Fatal(err)
		}
		installTxFixture(t, root, id)
		if err := service.Manager.SetEnabled(id, false); err != nil {
			t.Fatal(err)
		}
		plan := prepareTxPlan(t, service, id, "2.0.0")

		uninstallTicket := service.ReserveLifecycle(id)
		installTicket := service.ReserveLifecycle(id)

		stopping, release := make(chan struct{}), make(chan struct{})
		var releaseOnce sync.Once
		unlock := func() { releaseOnce.Do(func() { close(release) }) }

		uninstallDone := make(chan struct{})
		installDone := make(chan struct{})
		var uninstallErr error
		var out InstallOutcome
		t.Cleanup(func() {
			cancel()
			unlock()
			deadline := time.NewTimer(5 * time.Second)
			defer deadline.Stop()
			for _, ch := range []chan struct{}{uninstallDone, installDone} {
				select {
				case <-ch:
				case <-deadline.C:
					t.Error("uninstall/install worker did not exit in cleanup")
				}
			}
		})

		go func() {
			defer close(uninstallDone)
			uninstallErr = service.UninstallWithTicket(ctx, uninstallTicket, id, nil, func(stopCtx context.Context) error {
				close(stopping)
				select {
				case <-release:
					return nil
				case <-stopCtx.Done():
					return stopCtx.Err()
				}
			})
		}()

		select {
		case <-stopping:
		case <-ctx.Done():
			t.Fatalf("uninstall never reached stop: %v", ctx.Err())
		}

		go func() {
			defer close(installDone)
			out = service.CommitInstall(ctx, installTicket, plan, nil)
		}()

		unlock()
		for _, ch := range []chan struct{}{uninstallDone, installDone} {
			select {
			case <-ch:
			case <-ctx.Done():
				t.Fatalf("uninstall/install worker did not finish: %v", ctx.Err())
			}
		}
		if uninstallErr != nil {
			t.Fatalf("uninstall failed: %v", uninstallErr)
		}
		if !out.Installed || !out.Enabled || out.CommitErr != nil || out.EnableErr != nil {
			t.Fatalf("reinstall outcome = %+v, want installed and enabled after prior uninstall cleared disabled choice", out)
		}
		entries, err := service.Manager.Installed()
		if err != nil || len(entries) != 1 || entries[0].Installed.Version != "2.0.0" || !entries[0].Enabled {
			t.Fatalf("installed entries = %+v, err = %v", entries, err)
		}
	})

	t.Run("update preserves explicit disable choice", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		const id = "io.github.example.disabled-update"
		root := t.TempDir()
		service, err := Open(core.NewClient(), store.At(t.TempDir()), root)
		if err != nil {
			t.Fatal(err)
		}
		installTxFixture(t, root, id)
		if err := service.Manager.SetEnabled(id, false); err != nil {
			t.Fatal(err)
		}
		plan := prepareTxPlan(t, service, id, "2.0.0")
		out := service.CommitInstall(ctx, nil, plan, nil)
		if !out.Installed || out.Enabled || out.CommitErr != nil || out.EnableErr != nil {
			t.Fatalf("disabled update outcome = %+v, want installed=true enabled=false", out)
		}
	})
}

func TestLifecycleDuplicateUninstallAndRetryAfterStopFailure(t *testing.T) {
	const id = "dev.lithe.test.retry"
	root := t.TempDir()
	service, err := Open(&fakeKernel{}, store.At(t.TempDir()), root)
	if err != nil {
		t.Fatal(err)
	}
	installTxFixture(t, root, id)
	if err := service.Manager.SetEnabled(id, true); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stopFailure := errors.New("fixture stop failed")
	if err := service.Uninstall(ctx, id, nil, func(context.Context) error { return stopFailure }); !errors.Is(err, stopFailure) {
		t.Fatalf("failed uninstall = %v, want %v", err, stopFailure)
	}
	if _, err := os.Stat(filepath.Join(root, id, "1.0.0")); err != nil {
		t.Fatalf("failed stop deleted package: %v", err)
	}

	// Retry succeeds and releases lane cleanly; duplicate uninstall gets ErrUnknownPlugin.
	if err := service.Uninstall(ctx, id, nil); err != nil {
		t.Fatalf("retry uninstall failed: %v", err)
	}
	if err := service.Uninstall(ctx, id, nil); !errors.Is(err, pluginmanager.ErrUnknownPlugin) {
		t.Fatalf("duplicate uninstall = %v, want ErrUnknownPlugin", err)
	}
	if service.HasActiveLifecycle(id) {
		t.Fatal("lifecycle lane stayed active after uninstall completed")
	}
}

func TestLifecycleRootNormalizationMatchesEquivalentPaths(t *testing.T) {
	const id = "dev.lithe.test.norm"
	root := t.TempDir()
	prefs := store.At(t.TempDir())
	serviceA, err := Open(&fakeKernel{}, prefs, root)
	if err != nil {
		t.Fatal(err)
	}
	altRoot := filepath.Join(root, "sub", "..") + string(filepath.Separator)
	serviceB, err := OpenAnother(&fakeKernel{}, prefs, altRoot)
	if err != nil {
		t.Fatal(err)
	}
	if !SameRoot(serviceA.Root, serviceB.Root) {
		t.Fatalf("SameRoot(%q, %q) = false", serviceA.Root, serviceB.Root)
	}

	linkParent := t.TempDir()
	linkRoot := filepath.Join(linkParent, "plugins-symlink")
	linkTxDirectory(t, root, linkRoot)
	serviceSym, err := OpenAnother(&fakeKernel{}, prefs, linkRoot)
	if err != nil {
		t.Fatal(err)
	}
	if !SameRoot(root, linkRoot) {
		t.Fatalf("SameRoot(%q, %q) = false for symlink", root, linkRoot)
	}
	if serviceA.NormalizedRoot() != serviceSym.NormalizedRoot() {
		t.Fatalf("NormalizedRoot mismatch across symlink: %q vs %q", serviceA.NormalizedRoot(), serviceSym.NormalizedRoot())
	}
	if !SameRoot(filepath.Join(root, "missing", "child"), filepath.Join(linkRoot, "missing", "child")) {
		t.Fatal("SameRoot failed for non-existent child under symlinked ancestor")
	}
	installTxFixture(t, root, id)

	ticketA := serviceA.ReserveLifecycle(id)
	defer ticketA.Release()
	if !serviceB.HasActiveLifecycle(id) || !serviceSym.HasActiveLifecycle(id) {
		t.Fatal("equivalent normalized/symlink root did not observe active lifecycle")
	}

	ticketEarly := serviceB.ReserveLifecycle(id)
	ticketEarly.Release() // Release before Acquire must not disturb ticketA or future reservations.

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ticketA.Acquire(ctx); err != nil {
		t.Fatalf("ticketA acquire failed: %v", err)
	}
	obs := serviceSym.ObserveDisplaced(id)
	if ticketA.IsCurrent() {
		t.Fatal("ObserveDisplaced on symlinked root did not invalidate ticketA")
	}
	if !obs.IsCurrent() {
		t.Fatal("fresh displacement observation is not current")
	}

	releaseStop := serviceSym.holdRuntimeStop(id)
	if _, _, busyErr := serviceA.BeginRuntimeInstallation(ctx, id); !errors.Is(busyErr, ErrRuntimeBusy) {
		releaseStop()
		t.Fatalf("symlink service holdRuntimeStop did not block installation: %v", busyErr)
	}
	releaseStop()

	ticketA.Release()
	if serviceB.HasActiveLifecycle(id) || serviceSym.HasActiveLifecycle(id) {
		t.Fatal("lane stayed active after ticketA released")
	}

	_ = pluginhost.Declared()
}

func TestCommitInstallPreservesCleanupError(t *testing.T) {
	const id = "io.github.example.cleanup-err"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	root := t.TempDir()
	service, err := Open(core.NewClient(), store.At(t.TempDir()), root)
	if err != nil {
		t.Fatal(err)
	}
	plan := prepareTxPlan(t, service, id, "1.0.0")
	wantCleanupErr := errors.New("injected lock release failure")
	out := service.commitInstall(ctx, nil, plan, nil, func(ctx context.Context, pluginID string) (context.Context, func() error, error) {
		work, finish, err := service.BeginRuntimeInstallation(ctx, pluginID)
		if err != nil {
			return nil, nil, err
		}
		return work, func() error {
			return errors.Join(finish(), wantCleanupErr)
		}, nil
	})
	if !out.Installed || !out.Enabled || out.CommitErr != nil || out.EnableErr != nil {
		t.Fatalf("unexpected commit outcome: %+v", out)
	}
	if !errors.Is(out.CleanupErr, wantCleanupErr) {
		t.Fatalf("CleanupErr = %v, want %v (named return regression)", out.CleanupErr, wantCleanupErr)
	}
}

func TestLifecycleCrossProcessUninstallAndInstallDoNotInterleave(t *testing.T) {
	const (
		pluginID    = "io.github.example.crossproc-alpha"
		unrelatedID = "io.github.example.crossproc-beta"
	)
	if step := os.Getenv("LITHE_TEST_CROSS_PROCESS_STEP"); step != "" {
		root := os.Getenv("LITHE_TEST_CROSS_PROCESS_ROOT")
		prefs := os.Getenv("LITHE_TEST_CROSS_PROCESS_PREFS")
		archive := os.Getenv("LITHE_TEST_CROSS_PROCESS_ARCHIVE")
		targetID := os.Getenv("LITHE_TEST_CROSS_PROCESS_ID")
		version := os.Getenv("LITHE_TEST_CROSS_PROCESS_VERSION")
		service, err := OpenAnother(core.NewClient(), store.At(prefs), root)
		if err != nil {
			t.Fatal(err)
		}
		prepCtx, prepCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer prepCancel()
		plan, err := service.Installer.Prepare(prepCtx, plugininstall.Request{
			ArchivePath: archive,
			Root:        root,
			Source:      plugintrust.Disk,
		})
		if err != nil {
			t.Fatalf("child %s prepare: %v", step, err)
		}
		defer func() { _ = service.Installer.Discard(plan) }()
		switch step {
		case "install-busy":
			ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
			defer cancel()
			out := service.CommitInstall(ctx, nil, plan, nil)
			if out.Installed {
				t.Fatalf("child %s installed %s@%s while another process held uninstall stop phase", step, targetID, version)
			}
			if !errors.Is(out.CommitErr, context.DeadlineExceeded) {
				t.Fatalf("child %s CommitErr = %v, want context.DeadlineExceeded", step, out.CommitErr)
			}
		case "unrelated-install", "install-released":
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			out := service.CommitInstall(ctx, nil, plan, nil)
			if !out.Installed || !out.Enabled || out.CommitErr != nil || out.EnableErr != nil {
				t.Fatalf("child %s CommitInstall outcome = %+v", step, out)
			}
		default:
			t.Fatalf("unknown step %q", step)
		}
		return
	}

	root := t.TempDir()
	prefsDir := t.TempDir()
	service, err := Open(core.NewClient(), store.At(prefsDir), root)
	if err != nil {
		t.Fatal(err)
	}
	plan100 := prepareTxPlan(t, service, pluginID, "1.0.0")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if out := service.CommitInstall(ctx, nil, plan100, nil); !out.Installed || !out.Enabled || out.CommitErr != nil || out.EnableErr != nil {
		t.Fatalf("initial install = %+v", out)
	}

	archive200 := writeTxArchive(t, pluginID, "2.0.0")
	archiveBeta := writeTxArchive(t, unrelatedID, "1.0.0")

	stopping, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unlockStop := func() { releaseOnce.Do(func() { close(release) }) }
	uninstallDone := make(chan struct{})
	var uninstallErr error
	go func() {
		defer close(uninstallDone)
		uninstallErr = service.Uninstall(ctx, pluginID, nil, func(stopCtx context.Context) error {
			close(stopping)
			select {
			case <-release:
				return nil
			case <-stopCtx.Done():
				return stopCtx.Err()
			}
		})
	}()
	t.Cleanup(func() {
		cancel()
		unlockStop()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		select {
		case <-uninstallDone:
		case <-deadline.C:
			t.Error("uninstall did not exit in cleanup")
		}
	})

	select {
	case <-stopping:
	case <-ctx.Done():
		t.Fatalf("uninstall never reached stop phase: %v", ctx.Err())
	}

	runChild := func(step, targetID, version, archive string) {
		t.Helper()
		childCtx, childCancel := context.WithTimeout(ctx, 10*time.Second)
		defer childCancel()
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(childCtx, binary, "-test.run=^TestLifecycleCrossProcessUninstallAndInstallDoNotInterleave$")
		cmd.Env = append(os.Environ(),
			"LITHE_TEST_CROSS_PROCESS_STEP="+step,
			"LITHE_TEST_CROSS_PROCESS_ROOT="+root,
			"LITHE_TEST_CROSS_PROCESS_PREFS="+prefsDir,
			"LITHE_TEST_CROSS_PROCESS_ARCHIVE="+archive,
			"LITHE_TEST_CROSS_PROCESS_ID="+targetID,
			"LITHE_TEST_CROSS_PROCESS_VERSION="+version,
		)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("child %s failed: %v\n%s", step, err, output)
		}
	}

	// Same plugin CommitInstall from another process must block until uninstall finishes Phase 3.
	runChild("install-busy", pluginID, "2.0.0", archive200)
	// Unrelated plugin CommitInstall from another process must still proceed while alpha stops.
	runChild("unrelated-install", unrelatedID, "1.0.0", archiveBeta)

	unlockStop()
	select {
	case <-uninstallDone:
	case <-ctx.Done():
		t.Fatalf("uninstall did not finish: %v", ctx.Err())
	}
	if uninstallErr != nil {
		t.Fatalf("uninstall failed: %v", uninstallErr)
	}
	if _, err := os.Stat(filepath.Join(root, pluginID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("uninstalled plugin remained on disk: %v", err)
	}

	// Once uninstall completes Phase 3, installing 2.0.0 from another process succeeds cleanly.
	runChild("install-released", pluginID, "2.0.0", archive200)
	entries, err := service.Manager.Installed()
	if err != nil {
		t.Fatal(err)
	}
	foundAlpha, foundBeta := false, false
	for _, entry := range entries {
		if entry.Installed.ID == pluginID && entry.Installed.Version == "2.0.0" && entry.Enabled {
			foundAlpha = true
		}
		if entry.Installed.ID == unrelatedID && entry.Installed.Version == "1.0.0" && entry.Enabled {
			foundBeta = true
		}
	}
	if !foundAlpha || !foundBeta {
		t.Fatalf("unexpected installed entries after cross-process lifecycle: %+v", entries)
	}
}

func linkTxDirectory(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if output, err := exec.CommandContext(ctx, "cmd.exe", "/d", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("create directory junction: %v\n%s", err, output)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
