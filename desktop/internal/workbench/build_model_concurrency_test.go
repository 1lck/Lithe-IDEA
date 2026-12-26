package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

const siblingModelPluginID = "dev.lithe.test.sibling-build"

func siblingBuildManifest(systemID string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{
		"schemaVersion": 0,
		"id": %q,
		"displayName": "Sibling Build Fixture",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "none"},
		"permissions": ["process.build"],
		"activationEvents": ["onBuildSystem:%s"],
		"buildSystems": [{
			"id": %q,
			"displayName": "Sibling Build",
			"detection": {"markers": ["fixture.xml"], "nesting": "outermost"},
			"invocation": {"executables": [{"kind": "command", "command": "fixture-tool"}]},
			"model": {
				"source": "command",
				"arguments": ["model", "${outputFile}"],
				"output": "outputFile",
				"decoder": "litheBuildModel",
				"executesProjectCode": true,
				"mayUseNetwork": false
			}
		}]
	}`, siblingModelPluginID, systemID, systemID))
}

func makeSiblingInstances(t *testing.T, root string, count int, modelSource string) []buildInstance {
	t.Helper()
	manifest := siblingBuildManifest("sibling-sys")
	instances := make([]buildInstance, count)
	for i := range count {
		dir := fmt.Sprintf("mod-%02d", i)
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "fixture.xml"), []byte("<project/>"), 0o600); err != nil {
			t.Fatal(err)
		}
		instances[i] = buildInstance{
			BuildInstance: core.BuildInstance{
				ID:            "sibling-sys:" + dir,
				PluginID:      siblingModelPluginID,
				BuildSystemID: "sibling-sys",
				DisplayName:   "Sibling Build",
				Root:          dir,
				ModelSource:   modelSource,
			},
			Manifest: manifest,
		}
	}
	return instances
}

func TestBuildModelLoadLimiterFIFOAndCancelSafety(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		limiter := newBuildModelLoadLimiter(2)

		t1 := limiter.enqueue()
		t2 := limiter.enqueue()
		if err := t1.wait(ctx); err != nil {
			t.Fatalf("wait 1: %v", err)
		}
		if err := t2.wait(ctx); err != nil {
			t.Fatalf("wait 2: %v", err)
		}

		// Enqueue deterministically in order before starting waiter goroutines.
		t3 := limiter.enqueue()
		tCanceled := limiter.enqueue()
		tPreReleased := limiter.enqueue()
		t4 := limiter.enqueue()

		order := make([]string, 0, 2)
		var orderMu sync.Mutex
		var err3, err4, errCanceled error

		go func() {
			err3 = t3.wait(ctx)
			if err3 == nil {
				orderMu.Lock()
				order = append(order, "w1")
				orderMu.Unlock()
			}
		}()
		cancelCtx, stopCanceled := context.WithCancel(ctx)
		defer stopCanceled()
		go func() {
			errCanceled = tCanceled.wait(cancelCtx)
		}()
		go func() {
			err4 = t4.wait(ctx)
			if err4 == nil {
				orderMu.Lock()
				order = append(order, "w2")
				orderMu.Unlock()
			}
		}()
		synctest.Wait()

		// Remove one waiter before wait() runs, and cancel another while blocked.
		tPreReleased.release()
		stopCanceled()
		synctest.Wait()
		if !errors.Is(errCanceled, context.Canceled) {
			t.Fatalf("canceled waiter err = %v, want context.Canceled", errCanceled)
		}

		t1.release()
		synctest.Wait()
		if err3 != nil || !t3.granted || t4.granted {
			t.Fatalf("after first release: err3=%v t3.granted=%v t4.granted=%v", err3, t3.granted, t4.granted)
		}
		t2.release()
		synctest.Wait()
		if err4 != nil || !t4.granted {
			t.Fatalf("after second release: err4=%v t4.granted=%v", err4, t4.granted)
		}
		t3.release()
		t4.release()
		// Double-release must be idempotent.
		t3.release()
		limiter.mu.Lock()
		active, waiters := limiter.active, len(limiter.waiters)
		limiter.mu.Unlock()
		if active != 0 || waiters != 0 {
			t.Fatalf("limiter leaked state: active=%d waiters=%d", active, waiters)
		}
		if len(order) != 2 || order[0] != "w1" || order[1] != "w2" {
			t.Fatalf("FIFO order = %v, want [w1 w2]", order)
		}
	})
}

func TestBuildModelLoadBoundsSiblingConcurrencyAndPrioritizesSelected(t *testing.T) {
	const total = 15
	root := t.TempDir()
	entered := make(chan string, total)
	release := make(chan struct{})
	var active, peak, plannedTotal atomic.Int32
	var mu sync.Mutex
	var firstWave []string

	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, _ string, req core.BuildPlanRequest) (core.BuildPlan, error) {
		plannedTotal.Add(1)
		cur := active.Add(1)
		for {
			prev := peak.Load()
			if cur <= prev || peak.CompareAndSwap(prev, cur) {
				break
			}
		}
		mu.Lock()
		if len(firstWave) < buildModelLoadsAtOnce {
			firstWave = append(firstWave, req.Root)
		}
		mu.Unlock()
		entered <- req.Root
		select {
		case <-release:
		case <-ctx.Done():
			active.Add(-1)
			return core.BuildPlan{}, ctx.Err()
		}
		active.Add(-1)
		return core.BuildPlan{}, errors.New("synthetic command plan done")
	}

	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   t.TempDir(),
		Store:        newBuildReloadStore(t),
	})
	h.app.trustEveryWorkspace = true
	h.open(root)
	p := h.app.project
	instances := makeSiblingInstances(t, root, total, "command")
	const selectedIdx = 7

	var closeOnce sync.Once
	releaseAll := func() { closeOnce.Do(func() { close(release) }) }
	defer releaseAll()

	h.app.post(func(a *App) {
		p.build.selected = selectedIdx
		p.build.generation++
		gen := p.build.generation
		a.finishBuildDetectionWith(p, gen, instances, nil, nil, nil, nil, "", nil, nil, nil)
	})
	h.settleUntil("sibling build detection posted", func() bool {
		return p.build.loaded && len(p.build.instances) == total
	})

	// Wait until the first wave fills the concurrency cap.
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for range buildModelLoadsAtOnce {
		select {
		case <-entered:
		case <-timer.C:
			t.Fatalf("timed out waiting for first wave (entered=%d)", len(entered))
		}
	}
	// Ensure no extra loads slip past the cap while the first wave is blocked.
	if got := active.Load(); got != buildModelLoadsAtOnce {
		t.Fatalf("active model loads = %d, want %d", got, buildModelLoadsAtOnce)
	}
	mu.Lock()
	selectedFirst := slices.Contains(firstWave, instances[selectedIdx].Root)
	waveCopy := append([]string(nil), firstWave...)
	mu.Unlock()
	if !selectedFirst {
		t.Fatalf("selected root %q was not in first wave %v", instances[selectedIdx].Root, waveCopy)
	}

	releaseAll()
	h.settleUntil("all sibling model loads to settle", func() bool {
		return p.runConfigsSettled()
	})

	if got := peak.Load(); got > buildModelLoadsAtOnce {
		t.Fatalf("peak concurrent model loads = %d, want <= %d", got, buildModelLoadsAtOnce)
	}
	if got := plannedTotal.Load(); got != total {
		t.Fatalf("planned %d sibling instances, want %d", got, total)
	}
	for i := range total {
		if p.build.instances[i].modelLoading {
			t.Fatalf("instance %d still loading after settle", i)
		}
	}
}

func TestBuildModelLoadQueuedStopSkipsBuildToolAndStaticBypassesLimiter(t *testing.T) {
	root := t.TempDir()
	entered := make(chan string, 8)
	release := make(chan struct{})
	var mu sync.Mutex
	plannedRoots := make(map[string]int)

	kernel := &buildBackendTestKernel{
		testKernel: &testKernel{Client: core.NewClient()},
	}
	kernel.onPlanModel = func(ctx context.Context, _ string, req core.BuildPlanRequest) (core.BuildPlan, error) {
		mu.Lock()
		plannedRoots[req.Root]++
		mu.Unlock()
		entered <- req.Root
		select {
		case <-release:
		case <-ctx.Done():
			return core.BuildPlan{}, ctx.Err()
		}
		return core.BuildPlan{}, errors.New("synthetic command plan done")
	}

	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   t.TempDir(),
		Store:        newBuildReloadStore(t),
	})
	h.app.trustEveryWorkspace = true
	h.open(root)
	p := h.app.project
	totalInstances := buildModelLoadsAtOnce + 2
	queuedIdx := buildModelLoadsAtOnce
	staticIdx := buildModelLoadsAtOnce + 1
	instances := makeSiblingInstances(t, root, totalInstances, "command")
	// staticIdx uses a static model source and must bypass the limiter.
	instances[staticIdx].ModelSource = "static"
	instances[staticIdx].BuildSystemID = "static-sys"

	var closeOnce sync.Once
	releaseAll := func() { closeOnce.Do(func() { close(release) }) }
	defer releaseAll()

	h.app.post(func(a *App) {
		p.build.selected = 0
		p.build.generation++
		gen := p.build.generation
		a.finishBuildDetectionWith(p, gen, instances, nil, nil, nil, nil, "", nil, nil, nil)
	})
	h.settleUntil("mixed sibling and static detection posted", func() bool {
		return p.build.loaded && len(p.build.instances) == totalInstances
	})

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for range buildModelLoadsAtOnce {
		select {
		case <-entered:
		case <-timer.C:
			t.Fatal("timed out waiting for active model loads to occupy limiter")
		}
	}

	// staticIdx must finish while non-static slots remain blocked.
	h.settleUntil("static model instance to bypass limiter and finish", func() bool {
		return !p.build.instances[staticIdx].modelLoading
	})

	// Cancel queued queuedIdx before any slot frees up.
	h.app.post(func(a *App) {
		if p.build.instances[queuedIdx].modelCancel != nil {
			p.build.instances[queuedIdx].modelCancel()
		}
	})
	h.settleUntil("queued canceled model instance to finish", func() bool {
		return !p.build.instances[queuedIdx].modelLoading
	})

	releaseAll()
	h.settleUntil("remaining model loads to settle", func() bool {
		return p.runConfigsSettled()
	})

	mu.Lock()
	canceledPlanned := plannedRoots[instances[queuedIdx].Root]
	mu.Unlock()
	if canceledPlanned != 0 {
		t.Fatalf("queued canceled root %q executed %d times, want 0", instances[queuedIdx].Root, canceledPlanned)
	}
	p.build.modelLoadLimiter.mu.Lock()
	active, waiters := p.build.modelLoadLimiter.active, len(p.build.modelLoadLimiter.waiters)
	p.build.modelLoadLimiter.mu.Unlock()
	if active != 0 || waiters != 0 {
		t.Fatalf("limiter not drained: active=%d waiters=%d", active, waiters)
	}
}

func TestInvalidateBuildPreservesModelLoadLimiter(t *testing.T) {
	h := newHarnessWithOptions(t, Options{
		Kernel:       &testKernel{Client: core.NewClient()},
		PluginKernel: &testKernel{Client: core.NewClient()},
		PluginRoot:   t.TempDir(),
		Store:        newBuildReloadStore(t),
	})
	h.open(t.TempDir())
	p := h.app.project
	original := newBuildModelLoadLimiter(buildModelLoadsAtOnce)
	p.build.modelLoadLimiter = original
	h.app.invalidateBuild(p)
	if p.build.modelLoadLimiter != original {
		t.Fatal("invalidateBuild replaced modelLoadLimiter; canceled prior-generation loads must remain bounded with the next generation")
	}
}
