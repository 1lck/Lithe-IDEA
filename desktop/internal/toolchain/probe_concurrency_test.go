package toolchain

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestSiblingLoadsShareOnlyOverlappingVersionProbes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		release := make(chan struct{})
		var starts atomic.Int32
		start := func(ctx context.Context, executable string, arguments []string) (string, int, error) {
			starts.Add(1)
			select {
			case <-release:
				return executable + arguments[0], 0, nil
			case <-ctx.Done():
				return "", -1, ctx.Err()
			}
		}
		probe := (&probePool{start: start}).run
		// Each sibling build root resolves its own workspace snapshot.
		load := func() []core.ToolchainProbe {
			w := workspace{probe: probe, caseSensitive: true}
			def := core.ToolchainToolDefinition{Version: core.ToolchainVersionRule{Arguments: []string{"--version"}}}
			return w.probeAll(ctx, def, []string{"compiler"}, true)
		}
		const roots = 15
		results := make([][]core.ToolchainProbe, roots)
		for i := range results {
			go func() { results[i] = load() }()
		}
		synctest.Wait()
		if n := starts.Load(); n != 1 {
			t.Errorf("%d concurrent loads started %d identical probes, want 1", roots, n)
		}
		close(release)
		synctest.Wait()
		for i, result := range results {
			if len(result) != 1 || result[0].Output != "compiler--version" || result[0].ExitCode != 0 {
				t.Fatalf("load %d got %+v", i, result)
			}
		}
		load()
		if n := starts.Load(); n != 2 {
			t.Fatalf("got %d starts, want a fresh probe after completion", n)
		}
	})
}

func TestVersionProbeOwnerAndWaiterCancelIndependently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		var starts atomic.Int32
		pool := probePool{start: func(ctx context.Context, _ string, _ []string) (string, int, error) {
			if starts.Add(1) == 1 {
				<-ctx.Done()
				return "", -1, ctx.Err()
			}
			return "retry", 0, nil
		}}
		owner, stopOwner := context.WithCancel(ctx)
		defer stopOwner()
		waiter, stopWaiter := context.WithCancel(ctx)
		defer stopWaiter()
		var ownerErr, waiterErr, survivorErr error
		var output string
		go func() { _, _, ownerErr = pool.run(owner, "compiler", nil) }()
		synctest.Wait()
		go func() { _, _, waiterErr = pool.run(waiter, "compiler", nil) }()
		go func() { output, _, survivorErr = pool.run(ctx, "compiler", nil) }()
		synctest.Wait()
		stopWaiter()
		synctest.Wait()
		if waiterErr != context.Canceled || ownerErr != nil || starts.Load() != 1 {
			t.Errorf("waiter cancellation: waiter=%v owner=%v starts=%d", waiterErr, ownerErr, starts.Load())
		}
		stopOwner()
		synctest.Wait()
		if ownerErr != context.Canceled || survivorErr != nil || output != "retry" || starts.Load() != 2 {
			t.Errorf("owner cancellation: owner=%v survivor=(%q, %v) starts=%d", ownerErr, output, survivorErr, starts.Load())
		}
	})
}

func TestVersionProbeBudgetAcrossDistinctCommands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		release := make(chan struct{})
		var starts atomic.Int32
		pool := probePool{start: func(ctx context.Context, executable string, args []string) (string, int, error) {
			starts.Add(1)
			select {
			case <-release:
				return executable + args[0], 7, nil
			case <-ctx.Done():
				return "", -1, ctx.Err()
			}
		}}
		commands := [][2]string{{"a", "1"}, {"a", "2"}, {"b", "1"}, {"c", "1"}, {"d", "1"}}
		outputs := make([]string, len(commands))
		codes := make([]int, len(commands))
		errs := make([]error, len(commands))
		for i, cmd := range commands {
			go func() {
				outputs[i], codes[i], errs[i] = pool.run(ctx, cmd[0], []string{cmd[1]})
			}()
		}
		synctest.Wait()
		if n := starts.Load(); n != maxConcurrentProbes {
			t.Errorf("started %d probes, budget %d", n, maxConcurrentProbes)
		}
		queued, stop := context.WithCancel(ctx)
		defer stop()
		var queuedErr error
		go func() { _, _, queuedErr = pool.run(queued, "canceled", []string{"1"}) }()
		synctest.Wait()
		stop()
		synctest.Wait()
		close(release)
		synctest.Wait()
		if queuedErr != context.Canceled || int(starts.Load()) != len(commands) {
			t.Errorf("canceled probe: err=%v total starts=%d", queuedErr, starts.Load())
		}
		for i, cmd := range commands {
			if outputs[i] != cmd[0]+cmd[1] || codes[i] != 7 || errs[i] != nil {
				t.Errorf("command %v: got %q, %d, %v", cmd, outputs[i], codes[i], errs[i])
			}
		}
	})
}

func TestVersionProbeClonesArgumentsAndReleasesSlotOnPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		var starts atomic.Int32
		started := make(chan struct{})
		release := make(chan struct{})
		pool := probePool{start: func(ctx context.Context, _ string, args []string) (string, int, error) {
			switch starts.Add(1) {
			case 1:
				close(started)
				<-release
				panic("boom")
			default:
				return args[0], 0, nil
			}
		}}
		ownerArgs := []string{"--version"}
		var ownerPanicked bool
		var waiterOut string
		var waiterErr error
		go func() {
			defer func() {
				if recover() != nil {
					ownerPanicked = true
				}
			}()
			_, _, _ = pool.run(ctx, "compiler", ownerArgs)
		}()
		<-started
		// Mutate caller slice while probe is in flight; match key must remain intact.
		ownerArgs[0] = "--mutated"
		go func() {
			waiterOut, _, waiterErr = pool.run(ctx, "compiler", []string{"--version"})
		}()
		synctest.Wait()
		if starts.Load() != 1 {
			t.Fatalf("expected waiter to coalesce with cloned key, starts=%d", starts.Load())
		}
		close(release)
		synctest.Wait()
		if !ownerPanicked || waiterErr != nil || waiterOut != "--version" || starts.Load() != 2 {
			t.Fatalf("after panic: ownerPanicked=%v waiter=(%q,%v) starts=%d", ownerPanicked, waiterOut, waiterErr, starts.Load())
		}
		for i, slot := range pool.active {
			if slot != nil {
				t.Fatalf("slot %d remained occupied after panic", i)
			}
		}
	})
}

func TestVersionProbeExecutableKeyCaseSensitivity(t *testing.T) {
	t.Run("case-insensitive coalesces differing casing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			release := make(chan struct{})
			var starts atomic.Int32
			pool := probePool{
				caseInsensitive: true,
				start: func(ctx context.Context, _ string, _ []string) (string, int, error) {
					starts.Add(1)
					select {
					case <-release:
						return "25.0.1", 0, nil
					case <-ctx.Done():
						return "", -1, ctx.Err()
					}
				},
			}
			var outA, outB string
			var errA, errB error
			go func() { outA, _, errA = pool.run(ctx, `C:\Tools\JDK\bin\java.exe`, []string{"-version"}) }()
			go func() { outB, _, errB = pool.run(ctx, `c:\tools\jdk\bin\JAVA.EXE`, []string{"-version"}) }()
			synctest.Wait()
			if n := starts.Load(); n != 1 {
				t.Errorf("case-insensitive probes started %d times, want 1", n)
			}
			close(release)
			synctest.Wait()
			if errA != nil || errB != nil || outA != "25.0.1" || outB != "25.0.1" {
				t.Fatalf("results: A=(%q,%v) B=(%q,%v)", outA, errA, outB, errB)
			}
		})
	})

	t.Run("case-sensitive keeps differing casing separate", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			release := make(chan struct{})
			var starts atomic.Int32
			pool := probePool{
				caseInsensitive: false,
				start: func(ctx context.Context, executable string, _ []string) (string, int, error) {
					starts.Add(1)
					select {
					case <-release:
						return executable, 0, nil
					case <-ctx.Done():
						return "", -1, ctx.Err()
					}
				},
			}
			var outA, outB string
			var errA, errB error
			go func() { outA, _, errA = pool.run(ctx, "/opt/JDK/bin/java", []string{"-version"}) }()
			go func() { outB, _, errB = pool.run(ctx, "/opt/jdk/bin/java", []string{"-version"}) }()
			synctest.Wait()
			if n := starts.Load(); n != 2 {
				t.Errorf("case-sensitive probes started %d times, want 2", n)
			}
			close(release)
			synctest.Wait()
			if errA != nil || errB != nil || outA != "/opt/JDK/bin/java" || outB != "/opt/jdk/bin/java" {
				t.Fatalf("results: A=(%q,%v) B=(%q,%v)", outA, errA, outB, errB)
			}
		})
	})
}
