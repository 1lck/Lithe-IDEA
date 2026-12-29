package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

const buildProbeHelperEnv = "LITHE_TEST_BUILD_PROBE_HELPER"

func probeSidecarPath(exePath string) string {
	if strings.EqualFold(filepath.Ext(exePath), ".exe") {
		return strings.TrimSuffix(exePath, filepath.Ext(exePath)) + ".probe"
	}
	return exePath + ".probe"
}

func maybeRunBuildProbeHelper() bool {
	if os.Getenv(buildProbeHelperEnv) != "1" {
		return false
	}
	modeBytes, err := os.ReadFile(probeSidecarPath(os.Args[0]))
	if err != nil {
		return false
	}
	mode := strings.TrimSpace(string(modeBytes))
	if len(os.Args) > 1 && os.Args[1] == "--require-env" {
		key, want, _ := strings.Cut(os.Args[2], "=")
		if os.Getenv(key) != want {
			fmt.Fprintf(os.Stderr, "missing env %s=%s (got %q)\n", key, want, os.Getenv(key))
			os.Exit(4)
		}
	}
	switch {
	case strings.HasPrefix(mode, "ok:"):
		fmt.Println(strings.TrimPrefix(mode, "ok:"))
		os.Exit(0)
	case strings.HasPrefix(mode, "fail:"):
		fmt.Fprintln(os.Stderr, strings.TrimPrefix(mode, "fail:"))
		os.Exit(2)
	case strings.HasPrefix(mode, "hang:"):
		marker := strings.TrimPrefix(mode, "hang:")
		if marker != "" {
			_ = os.WriteFile(marker, []byte("started\n"), 0o600)
		}
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		<-timer.C
		os.Exit(7)
	default:
		fmt.Fprintf(os.Stderr, "unknown probe mode %q\n", mode)
		os.Exit(3)
	}
	return true
}

// unixProbeTool is the helper of maybeRunBuildProbeHelper as a script.
const unixProbeTool = `#!/bin/sh
IFS= read -r mode < "$0.probe" || exit 3
if [ "$1" = "--require-env" ]; then
	key=${2%%=*}
	want=${2#*=}
	eval "got=\${$key}"
	if [ "$got" != "$want" ]; then
		echo "missing env $key=$want (got $got)" >&2
		exit 4
	fi
fi
case "$mode" in
ok:*) echo "${mode#ok:}" ;;
fail:*) echo "${mode#fail:}" >&2; exit 2 ;;
hang:*) echo started > "${mode#hang:}"; exec sleep 30 ;;
*) echo "unknown probe mode $mode" >&2; exit 3 ;;
esac
`

// writeProbeTool installs a build tool whose version probe behaves as mode says. Unix tools are
// scripts, because these tests shorten the probe's timeout: macOS validates the whole test binary
// again on the first launch after any hard link to it is removed, as an earlier test's cleanup
// does, and that takes seconds for hundreds of megabytes. Windows has no such script an
// executable lookup accepts under the .exe name, and starts the test binary itself.
func writeProbeTool(t *testing.T, dir, name, mode string) string {
	t.Helper()
	dest := filepath.Join(dir, name)
	if runtime.GOOS == "windows" {
		dest += ".exe"
		copyTestBinary(t, dest)
	} else if err := os.WriteFile(dest, []byte(unixProbeTool), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(probeSidecarPath(dest), []byte(mode+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dest
}

type probeVersionKernel struct {
	*invocationKernel
	calls []string
}

func (k *probeVersionKernel) CheckBuildToolVersion(_ context.Context, _ json.RawMessage, _, reqID, output string) (core.BuildToolVersion, error) {
	k.calls = append(k.calls, reqID+":"+strings.TrimSpace(output))
	if strings.Contains(output, "Version 2.0.0") || strings.Contains(output, "Runtime 21.0.0") {
		return core.BuildToolVersion{Satisfied: true, Version: "2.0.0"}, nil
	}
	if strings.Contains(output, "Version 1.0.0") || strings.Contains(output, "Runtime 8.0.0") {
		return core.BuildToolVersion{Satisfied: false, Version: "1.0.0"}, nil
	}
	return core.BuildToolVersion{}, fmt.Errorf("unrecognized version output %q", output)
}

func TestProbeBuildToolReturnsOutputOnZeroExit(t *testing.T) {
	t.Setenv(buildProbeHelperEnv, "1")
	dir := t.TempDir()
	tool := writeProbeTool(t, dir, "good-tool", "ok:Version 2.0.0")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	out, err := probeBuildTool(ctx, tool, []string{"--version"}, dir, nil)
	if err != nil {
		t.Fatalf("probeBuildTool returned error on exit 0: %v", err)
	}
	if !strings.Contains(out, "Version 2.0.0") {
		t.Fatalf("output = %q, want Version 2.0.0", out)
	}
}

func TestProbeBuildToolRejectsNonZeroExitWithOutput(t *testing.T) {
	t.Setenv(buildProbeHelperEnv, "1")
	dir := t.TempDir()
	tool := writeProbeTool(t, dir, "broken-tool", "fail:broken banner Version 2.0.0")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	out, err := probeBuildTool(ctx, tool, []string{"--version"}, dir, nil)
	if err == nil {
		t.Fatalf("probeBuildTool succeeded on non-zero exit (output=%q), want error", out)
	}
}

func TestProbeBuildToolBoundsHangingProcess(t *testing.T) {
	t.Setenv(buildProbeHelperEnv, "1")
	origTimeout := buildToolProbeTimeout
	buildToolProbeTimeout = 1200 * time.Millisecond
	t.Cleanup(func() { buildToolProbeTimeout = origTimeout })

	dir := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	tool := writeProbeTool(t, dir, "hang-tool", "hang:"+started)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	begin := time.Now()
	_, err := probeBuildTool(ctx, tool, []string{"--version"}, dir, nil)
	elapsed := time.Since(begin)
	if err == nil {
		t.Fatal("probeBuildTool succeeded on hanging process")
	}
	if elapsed > 6*time.Second {
		t.Fatalf("probeBuildTool took %s, expected bound near %s", elapsed, buildToolProbeTimeout)
	}
	if _, statErr := os.Stat(started); statErr != nil {
		t.Fatalf("hanging probe did not start before timing out: %v", statErr)
	}
}

func TestResolveBuildExecutableFallsBackAcrossAutomaticCandidates(t *testing.T) {
	t.Setenv(buildProbeHelperEnv, "1")
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".EXE")
	}
	origTimeout := buildToolProbeTimeout
	buildToolProbeTimeout = 1500 * time.Millisecond
	t.Cleanup(func() { buildToolProbeTimeout = origTimeout })

	t.Run("non-zero command falls back to next command", func(t *testing.T) {
		bin := t.TempDir()
		writeProbeTool(t, bin, "tool-broken", "fail:broken candidate")
		good := writeProbeTool(t, bin, "tool-good", "ok:Version 2.0.0")
		t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))

		kernel := &probeVersionKernel{invocationKernel: &invocationKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			invocation: core.BuildInvocation{
				MinimumVersion: "2.0.0",
				Version:        &core.BuildVersionProbe{Arguments: []string{"--version"}},
				Executables: []core.BuildExecutableCandidate{
					{Kind: "command", Command: "tool-broken"},
					{Kind: "command", Command: "tool-good"},
				},
			},
		}}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		exec, err := h.app.resolveBuildExecutableWithTools(t.Context(), h.app.kernel, h.app.project, buildInstance{BuildInstance: core.BuildInstance{Root: "."}}, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(good) {
			t.Fatalf("executable = %q, want fallback %q", exec.Executable, good)
		}
	})

	t.Run("old automatic toolchain falls back to command and applies runtime env before probing", func(t *testing.T) {
		bin := t.TempDir()
		oldRT := writeProbeTool(t, bin, "rt-old", "ok:Runtime 8.0.0")
		goodRT := writeProbeTool(t, bin, "rt-good", "ok:Runtime 21.0.0")
		oldTool := writeProbeTool(t, bin, "tool-old", "ok:Version 1.0.0")
		goodTool := writeProbeTool(t, bin, "tool-env", "ok:Version 2.0.0")
		t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))

		kernel := &probeVersionKernel{invocationKernel: &invocationKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			invocation: core.BuildInvocation{
				MinimumVersion: "2.0.0",
				Version:        &core.BuildVersionProbe{Arguments: []string{"--require-env", "RUNTIME_OK=yes"}},
				RuntimeDependencies: []core.BuildRuntimeRequirement{{
					ID:             "jdk",
					MinimumVersion: "21",
					Version:        &core.BuildVersionProbe{Arguments: []string{"--version"}},
					Executables: []core.BuildExecutableCandidate{
						{Kind: "toolchain", ToolchainID: "dev.example:jdk"},
						{Kind: "command", Command: "rt-good"},
					},
				}},
				Executables: []core.BuildExecutableCandidate{
					{Kind: "toolchain", ToolchainID: "dev.example:tool"},
					{Kind: "command", Command: "tool-env"},
				},
			},
		}}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		h.app.toolchainResolve = func(_ context.Context, _, _, tool, _ string) (core.ToolchainSelection, error) {
			switch tool {
			case "dev.example:jdk":
				return core.ToolchainSelection{Executable: oldRT, Layer: "automatic", Version: "8.0.0"}, nil
			case "dev.example:tool":
				return core.ToolchainSelection{Executable: oldTool, Layer: "global", Version: "1.0.0"}, nil
			default:
				return core.ToolchainSelection{}, fmt.Errorf("unexpected tool %q", tool)
			}
		}
		// Inject an environment variable from a second runtime requirement after the first runtime passes, or wait:
		// Wait: since rt-good is a command, test runtime env propagation via a non-pinned toolchain replacement or second runtime!
		_ = goodRT
		kernel.invocation.RuntimeDependencies = []core.BuildRuntimeRequirement{
			{
				ID:             "jdk",
				MinimumVersion: "21",
				Version:        &core.BuildVersionProbe{Arguments: []string{"--version"}},
				Executables: []core.BuildExecutableCandidate{
					{Kind: "toolchain", ToolchainID: "dev.example:jdk-old"},
					{Kind: "toolchain", ToolchainID: "dev.example:jdk-new"},
				},
			},
		}
		h.app.toolchainResolve = func(_ context.Context, _, _, tool, _ string) (core.ToolchainSelection, error) {
			switch tool {
			case "dev.example:jdk-old":
				return core.ToolchainSelection{Executable: oldRT, Layer: "automatic", Environment: map[string]string{"RUNTIME_OK": "no"}}, nil
			case "dev.example:jdk-new":
				return core.ToolchainSelection{Executable: goodRT, Layer: "automatic", Environment: map[string]string{"RUNTIME_OK": "yes"}}, nil
			case "dev.example:tool":
				return core.ToolchainSelection{Executable: oldTool, Layer: "global"}, nil
			default:
				return core.ToolchainSelection{}, fmt.Errorf("unexpected tool %q", tool)
			}
		}
		exec, err := h.app.resolveBuildExecutableWithTools(t.Context(), h.app.kernel, h.app.project, buildInstance{BuildInstance: core.BuildInstance{Root: "."}}, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(goodTool) {
			t.Fatalf("executable = %q, want %q", exec.Executable, goodTool)
		}
		if exec.Environment["RUNTIME_OK"] != "yes" {
			t.Fatalf("runtime environment was not applied: %+v", exec.Environment)
		}
	})

	t.Run("hanging projectFile falls back to command", func(t *testing.T) {
		workspace := t.TempDir()
		hung := filepath.Join(workspace, "hung")
		writeProbeTool(t, workspace, "wrapperw", "hang:"+hung)
		bin := t.TempDir()
		good := writeProbeTool(t, bin, "tool-good", "ok:Version 2.0.0")
		t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))

		wrapperRel := "wrapperw"
		if runtime.GOOS == "windows" {
			wrapperRel += ".exe"
		}
		kernel := &probeVersionKernel{invocationKernel: &invocationKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			invocation: core.BuildInvocation{
				MinimumVersion: "2.0.0",
				Version:        &core.BuildVersionProbe{Arguments: []string{"--version"}},
				Executables: []core.BuildExecutableCandidate{
					{Kind: "projectFile", Path: wrapperRel},
					{Kind: "command", Command: "tool-good"},
				},
			},
		}}
		h := newHarness(t, kernel)
		h.open(workspace)
		exec, err := h.app.resolveBuildExecutableWithTools(t.Context(), h.app.kernel, h.app.project, buildInstance{BuildInstance: core.BuildInstance{Root: "."}}, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(good) {
			t.Fatalf("executable = %q, want %q", exec.Executable, good)
		}
		if _, err := os.Stat(hung); err != nil {
			t.Fatalf("the hanging wrapper was never started: %v", err)
		}
	})
}

func TestResolveBuildExecutableDoesNotFallBackAfterTerminalCandidateFailure(t *testing.T) {
	t.Setenv(buildProbeHelperEnv, "1")
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".EXE")
	}

	t.Run("explicit setting does not fall back when version probe fails", func(t *testing.T) {
		bin := t.TempDir()
		explicit := writeProbeTool(t, t.TempDir(), "explicit-tool", "fail:broken explicit")
		writeProbeTool(t, bin, "tool-fallback", "ok:Version 2.0.0")
		t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))

		kernel := &probeVersionKernel{invocationKernel: &invocationKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			invocation: core.BuildInvocation{
				MinimumVersion: "2.0.0",
				Version:        &core.BuildVersionProbe{Arguments: []string{"--version"}},
				Executables: []core.BuildExecutableCandidate{
					{Kind: "setting", Path: explicit},
					{Kind: "command", Command: "tool-fallback"},
				},
			},
		}}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		if _, err := h.app.resolveBuildExecutableWithTools(t.Context(), h.app.kernel, h.app.project, buildInstance{BuildInstance: core.BuildInstance{Root: "."}}, h.app.text.Build, nil); err == nil {
			t.Fatal("explicit setting fell back to command after probe failure")
		}
	})

	t.Run("pinned toolchain does not fall back when too old", func(t *testing.T) {
		bin := t.TempDir()
		pinned := writeProbeTool(t, t.TempDir(), "pinned-tool", "ok:Version 1.0.0")
		writeProbeTool(t, bin, "tool-fallback", "ok:Version 2.0.0")
		t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))

		kernel := &probeVersionKernel{invocationKernel: &invocationKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			invocation: core.BuildInvocation{
				MinimumVersion: "2.0.0",
				Version:        &core.BuildVersionProbe{Arguments: []string{"--version"}},
				Executables: []core.BuildExecutableCandidate{
					{Kind: "toolchain", ToolchainID: "dev.example:tool"},
					{Kind: "command", Command: "tool-fallback"},
				},
			},
		}}
		h := newHarness(t, kernel)
		h.open(t.TempDir())
		h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
			return core.ToolchainSelection{Executable: pinned, Layer: "pinned", Version: "1.0.0"}, nil
		}
		_, err := h.app.resolveBuildExecutableWithTools(t.Context(), h.app.kernel, h.app.project, buildInstance{BuildInstance: core.BuildInstance{Root: "."}}, i18n.BuildMessages{
			ExecutableMissing: "missing",
			VersionTooOld:     func(want, got string) string { return "too old: " + got + " < " + want },
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "too old") {
			t.Fatalf("err = %v, want too-old error without fallback", err)
		}
	})
}

func TestProbeBuildToolPoolCoalescesIdenticalInFlightProbes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		release := make(chan struct{})
		var starts atomic.Int32
		pool := &buildToolProbePool{
			start: func(ctx context.Context, executable string, arguments []string, workingDir string, environment map[string]string) (string, error) {
				starts.Add(1)
				select {
				case <-release:
					return executable + "|" + strings.Join(arguments, ",") + "|" + workingDir + "|" + environment["JAVA_HOME"], nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			},
		}
		const roots = 15
		outs := make([]string, roots)
		errs := make([]error, roots)
		for i := range roots {
			go func() {
				outs[i], errs[i] = pool.run(ctx, "mvn", []string{"--version"}, "/ws", map[string]string{"JAVA_HOME": "/jdk25"})
			}()
		}
		synctest.Wait()
		if n := starts.Load(); n != 1 {
			t.Errorf("%d identical concurrent probes started %d times, want 1", roots, n)
		}
		close(release)
		synctest.Wait()
		const want = "mvn|--version|/ws|/jdk25"
		for i := range roots {
			if errs[i] != nil || outs[i] != want {
				t.Fatalf("probe %d got (%q, %v), want (%q, nil)", i, outs[i], errs[i], want)
			}
		}
		// Completed entries are never cached.
		if _, err := pool.run(ctx, "mvn", []string{"--version"}, "/ws", map[string]string{"JAVA_HOME": "/jdk25"}); err != nil {
			t.Fatalf("fresh probe failed: %v", err)
		}
		if n := starts.Load(); n != 2 {
			t.Fatalf("after completion got %d starts, want 2", n)
		}
	})
}

func TestProbeBuildToolPoolSeparatesDistinctDimensionsAndRespectsCaseMode(t *testing.T) {
	t.Run("separates distinct args, working directory, and environment", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			release := make(chan struct{})
			var starts atomic.Int32
			pool := &buildToolProbePool{
				start: func(ctx context.Context, _ string, _ []string, _ string, _ map[string]string) (string, error) {
					starts.Add(1)
					select {
					case <-release:
						return "ok", nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				},
			}
			go func() {
				_, _ = pool.run(ctx, "tool", []string{"--version"}, "/ws/a", map[string]string{"JAVA_HOME": "/jdk21"})
			}()
			go func() {
				_, _ = pool.run(ctx, "tool", []string{"-version"}, "/ws/a", map[string]string{"JAVA_HOME": "/jdk21"})
			}()
			go func() {
				_, _ = pool.run(ctx, "tool", []string{"--version"}, "/ws/b", map[string]string{"JAVA_HOME": "/jdk21"})
			}()
			go func() {
				_, _ = pool.run(ctx, "tool", []string{"--version"}, "/ws/a", map[string]string{"JAVA_HOME": "/jdk25"})
			}()
			synctest.Wait()
			if n := starts.Load(); n != 4 {
				t.Errorf("started %d distinct probes, want 4", n)
			}
			close(release)
			synctest.Wait()
		})
	})

	t.Run("case-insensitive folds executable, workingDir, and env keys", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			release := make(chan struct{})
			var starts atomic.Int32
			pool := &buildToolProbePool{
				caseInsensitive: true,
				start: func(ctx context.Context, _ string, _ []string, _ string, _ map[string]string) (string, error) {
					starts.Add(1)
					select {
					case <-release:
						return "ok", nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				},
			}
			go func() {
				_, _ = pool.run(ctx, `C:\Tools\Maven\bin\mvn.cmd`, []string{"--version"}, `C:\Work\Repo`, map[string]string{"JAVA_HOME": `C:\JDK`})
			}()
			go func() {
				_, _ = pool.run(ctx, `c:\tools\maven\bin\MVN.CMD`, []string{"--version"}, `c:\work\repo`, map[string]string{"java_home": `C:\JDK`})
			}()
			synctest.Wait()
			if n := starts.Load(); n != 1 {
				t.Errorf("case-insensitive probes started %d times, want 1", n)
			}
			close(release)
			synctest.Wait()
		})
	})

	t.Run("case-insensitive env duplicate keys match last sorted key wins", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			release := make(chan struct{})
			var starts atomic.Int32
			pool := &buildToolProbePool{
				caseInsensitive: true,
				start: func(ctx context.Context, _ string, _ []string, _ string, _ map[string]string) (string, error) {
					id := fmt.Sprintf("run-%d", starts.Add(1))
					select {
					case <-release:
						return id, nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				},
			}
			var outDup, outLast, outFirst string
			var errDup, errLast, errFirst error
			// Sorted order: "PATH" < "Path", so mergeEnvironmentEntries resolves Path="C:\B".
			go func() {
				outDup, errDup = pool.run(ctx, `C:\tool.exe`, []string{"--version"}, `C:\Work`, map[string]string{"PATH": `C:\A`, "Path": `C:\B`})
			}()
			go func() {
				outLast, errLast = pool.run(ctx, `C:\tool.exe`, []string{"--version"}, `C:\Work`, map[string]string{"Path": `C:\B`})
			}()
			synctest.Wait()
			if n := starts.Load(); n != 1 {
				t.Errorf("duplicate-key and last-sorted-key probes started %d times, want 1", n)
			}
			go func() {
				outFirst, errFirst = pool.run(ctx, `C:\tool.exe`, []string{"--version"}, `C:\Work`, map[string]string{"PATH": `C:\A`})
			}()
			synctest.Wait()
			if n := starts.Load(); n != 2 {
				t.Errorf("adding first-sorted-key probe yielded %d total starts, want 2", n)
			}
			close(release)
			synctest.Wait()
			if errDup != nil || errLast != nil || errFirst != nil {
				t.Fatalf("unexpected errors: dup=%v last=%v first=%v", errDup, errLast, errFirst)
			}
			if outDup != outLast || outDup == outFirst {
				t.Fatalf("coalescing mismatch: dup=%q last=%q first=%q", outDup, outLast, outFirst)
			}
		})
	})

	t.Run("case-sensitive keeps differing case separate", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			release := make(chan struct{})
			var starts atomic.Int32
			pool := &buildToolProbePool{
				caseInsensitive: false,
				start: func(ctx context.Context, _ string, _ []string, _ string, _ map[string]string) (string, error) {
					starts.Add(1)
					select {
					case <-release:
						return "ok", nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				},
			}
			go func() {
				_, _ = pool.run(ctx, "/opt/Tool", []string{"--version"}, "/ws/a", map[string]string{"JAVA_HOME": "/jdk"})
			}()
			go func() {
				_, _ = pool.run(ctx, "/opt/tool", []string{"--version"}, "/ws/a", map[string]string{"JAVA_HOME": "/jdk"})
			}()
			go func() {
				_, _ = pool.run(ctx, "/opt/Tool", []string{"--version"}, "/ws/A", map[string]string{"JAVA_HOME": "/jdk"})
			}()
			go func() {
				_, _ = pool.run(ctx, "/opt/Tool", []string{"--version"}, "/ws/a", map[string]string{"java_home": "/jdk"})
			}()
			synctest.Wait()
			if n := starts.Load(); n != 4 {
				t.Errorf("case-sensitive probes started %d times, want 4", n)
			}
			close(release)
			synctest.Wait()
		})
	})
}

func TestProbeBuildToolPoolBudgetCancellationAndPanicRecovery(t *testing.T) {
	t.Run("bounds concurrency and cancels queued waiters cleanly", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			release := make(chan struct{})
			var starts atomic.Int32
			pool := &buildToolProbePool{
				start: func(ctx context.Context, exe string, _ []string, _ string, _ map[string]string) (string, error) {
					starts.Add(1)
					select {
					case <-release:
						return exe, nil
					case <-ctx.Done():
						return "", ctx.Err()
					}
				},
			}
			cmds := []string{"a", "b", "c", "d", "e"}
			outs := make([]string, len(cmds))
			errs := make([]error, len(cmds))
			for i, cmd := range cmds {
				go func() { outs[i], errs[i] = pool.run(ctx, cmd, nil, "", nil) }()
			}
			synctest.Wait()
			if n := starts.Load(); n != maxConcurrentBuildToolProbes {
				t.Errorf("started %d concurrent probes, budget %d", n, maxConcurrentBuildToolProbes)
			}
			queuedCtx, stopQueued := context.WithCancel(ctx)
			defer stopQueued()
			var queuedErr error
			go func() { _, queuedErr = pool.run(queuedCtx, "canceled", nil, "", nil) }()
			synctest.Wait()
			stopQueued()
			synctest.Wait()
			close(release)
			synctest.Wait()
			if !errors.Is(queuedErr, context.Canceled) || int(starts.Load()) != len(cmds) {
				t.Errorf("queued cancel: err=%v total starts=%d want %d", queuedErr, starts.Load(), len(cmds))
			}
			for i, cmd := range cmds {
				if errs[i] != nil || outs[i] != cmd {
					t.Errorf("cmd %q: got (%q, %v)", cmd, outs[i], errs[i])
				}
			}
		})
	})

	t.Run("owner cancel re-elects surviving waiter and timeout propagates", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			var starts atomic.Int32
			timeoutErr := errors.New("version check timed out")
			pool := &buildToolProbePool{
				start: func(ctx context.Context, _ string, args []string, _ string, _ map[string]string) (string, error) {
					n := starts.Add(1)
					if args[0] == "timeout" {
						return "", timeoutErr
					}
					if n == 1 {
						<-ctx.Done()
						return "", ctx.Err()
					}
					return "retried", nil
				},
			}
			ownerCtx, stopOwner := context.WithCancel(ctx)
			defer stopOwner()
			waiterCtx, stopWaiter := context.WithCancel(ctx)
			defer stopWaiter()
			var ownerErr, waiterErr, survivorErr error
			var survivorOut string
			go func() { _, ownerErr = pool.run(ownerCtx, "tool", []string{"v"}, "", nil) }()
			synctest.Wait()
			go func() { _, waiterErr = pool.run(waiterCtx, "tool", []string{"v"}, "", nil) }()
			go func() { survivorOut, survivorErr = pool.run(ctx, "tool", []string{"v"}, "", nil) }()
			synctest.Wait()
			stopWaiter()
			synctest.Wait()
			if !errors.Is(waiterErr, context.Canceled) || ownerErr != nil || starts.Load() != 1 {
				t.Errorf("waiter cancel: waiter=%v owner=%v starts=%d", waiterErr, ownerErr, starts.Load())
			}
			stopOwner()
			synctest.Wait()
			if !errors.Is(ownerErr, context.Canceled) || survivorErr != nil || survivorOut != "retried" || starts.Load() != 2 {
				t.Errorf("owner cancel: owner=%v survivor=(%q,%v) starts=%d", ownerErr, survivorOut, survivorErr, starts.Load())
			}
			if _, err := pool.run(ctx, "tool", []string{"timeout"}, "", nil); !errors.Is(err, timeoutErr) {
				t.Errorf("timeout propagation: got %v, want %v", err, timeoutErr)
			}
		})
	})

	t.Run("panic releases slot and clones args/env", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			started := make(chan struct{})
			release := make(chan struct{})
			var starts atomic.Int32
			pool := &buildToolProbePool{
				start: func(_ context.Context, _ string, args []string, _ string, env map[string]string) (string, error) {
					if starts.Add(1) == 1 {
						close(started)
						<-release
						panic("boom")
					}
					return args[0] + ":" + env["K"], nil
				},
			}
			args := []string{"--version"}
			env := map[string]string{"K": "v1"}
			var panicked bool
			var waiterOut string
			var waiterErr error
			go func() {
				defer func() {
					if recover() != nil {
						panicked = true
					}
				}()
				_, _ = pool.run(ctx, "tool", args, "", env)
			}()
			<-started
			args[0] = "--mutated"
			env["K"] = "mutated"
			go func() {
				waiterOut, waiterErr = pool.run(ctx, "tool", []string{"--version"}, "", map[string]string{"K": "v1"})
			}()
			synctest.Wait()
			if starts.Load() != 1 {
				t.Fatalf("waiter did not coalesce with cloned key: starts=%d", starts.Load())
			}
			close(release)
			synctest.Wait()
			if !panicked || waiterErr != nil || waiterOut != "--version:v1" || starts.Load() != 2 {
				t.Fatalf("panic recovery: panicked=%v waiter=(%q,%v) starts=%d", panicked, waiterOut, waiterErr, starts.Load())
			}
			for i, slot := range pool.active {
				if slot != nil {
					t.Fatalf("slot %d still occupied after panic", i)
				}
			}
		})
	})
}
