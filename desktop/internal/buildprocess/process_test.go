package buildprocess

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const helperMode = "LITHE_TEST_BUILD_PROCESS"

// TestBuildProcessHelper is a private subprocess for the tests below. It never
// runs in a product path.
func TestBuildProcessHelper(t *testing.T) {
	mode := os.Getenv(helperMode)
	if mode == "" {
		return
	}
	switch mode {
	case "echo":
		fmt.Fprintln(os.Stdout, "stdout line")
		fmt.Fprintln(os.Stderr, "stderr line")
		os.Exit(0)
	case "sleep":
		fmt.Fprintln(os.Stdout, "started")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "trap-term":
		// Saves its work and exits when asked to stop.
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGTERM)
		fmt.Fprintln(os.Stdout, "started")
		select {
		case <-stop:
			fmt.Fprintln(os.Stdout, "saved")
			os.Exit(0)
		case <-time.After(30 * time.Second):
			os.Exit(6)
		}
	case "ignore-term":
		signal.Ignore(syscall.SIGTERM)
		fmt.Fprintln(os.Stdout, "started")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "orphan-parent":
		child := exec.Command(os.Args[0], "-test.run=^TestBuildProcessHelper$")
		child.Env = append(os.Environ(), helperMode+"=orphan-child")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		fmt.Fprintln(os.Stdout, "parent exited")
		os.Exit(0)
	case "orphan-child":
		fmt.Fprintln(os.Stdout, "child holds the pipe")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "stdin":
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			os.Exit(5)
		}
		fmt.Fprintf(os.Stdout, "got:%s\n", data)
		os.Exit(0)
	case "pwd":
		directory, err := os.Getwd()
		if err != nil {
			os.Exit(7)
		}
		fmt.Fprintf(os.Stdout, "PWD=%s\ngetwd=%s\n", os.Getenv("PWD"), directory)
		os.Exit(0)
	case "bulk":
		chunk := strings.Repeat("x", 4096) + "\n"
		for i := 0; i < 128; i++ {
			if _, err := os.Stdout.WriteString(chunk); err != nil {
				os.Exit(4)
			}
		}
		os.Exit(0)
	default:
		os.Exit(2)
	}
}

func processSpec(t *testing.T, mode string) Spec {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Spec{
		Executable:       executable,
		Arguments:        []string{"-test.run=^TestBuildProcessHelper$"},
		WorkingDirectory: t.TempDir(),
		Environment:      map[string]string{helperMode: mode},
	}
}

func TestProcessStreamsBothStreamsAndWaits(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output := make(chan string, 8)
	process, err := Start(ctx, processSpec(t, "echo"), func(_ Stream, text string) {
		output <- text
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	close(output)
	var combined strings.Builder
	for text := range output {
		combined.WriteString(text)
	}
	if !strings.Contains(combined.String(), "stdout line") || !strings.Contains(combined.String(), "stderr line") {
		t.Fatalf("output = %q", combined.String())
	}
}

func TestProcessStopEndsASleepingProcess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started := make(chan struct{}, 1)
	process, err := Start(ctx, processSpec(t, "sleep"), func(_ Stream, text string) {
		if strings.Contains(text, "started") {
			select {
			case started <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		process.Stop()
		t.Fatal("the helper did not report that it started")
	}
	process.Stop()
	wait := make(chan error, 1)
	go func() { wait <- process.Wait() }()
	select {
	case <-wait:
	case <-ctx.Done():
		t.Fatal("the process did not end after Stop")
	}
}

// A protocol already asked the process to exit. Sending a platform signal at
// this point can kill it before it consumes that request, especially on Windows.
func TestProcessStopAfterRequestAllowsProtocolExit(t *testing.T) {
	previous := StopGrace()
	SetStopGrace(10 * time.Second)
	t.Cleanup(func() { SetStopGrace(previous) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	spec := processSpec(t, "stdin")
	spec.Stdin = reader
	var mu sync.Mutex
	var output strings.Builder
	process, err := Start(ctx, spec, func(_ Stream, text string) {
		mu.Lock()
		output.WriteString(text)
		mu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		process.Kill()
		_ = writer.Close()
		_ = process.Wait()
	})
	process.StopAfterRequest()
	// Release the protocol input only after the stop was requested. This
	// process must still be able to handle it and exit successfully.
	if _, err := io.WriteString(writer, "finish"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := process.Wait(); err != nil {
		t.Fatalf("the protocol's exit was interrupted: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := output.String(); !strings.Contains(got, "got:finish") {
		t.Fatalf("the protocol request was not processed: %q", got)
	}
}

func TestProcessStopAfterRequestKillsAfterGrace(t *testing.T) {
	previous := StopGrace()
	grace := 300 * time.Millisecond
	SetStopGrace(grace)
	t.Cleanup(func() { SetStopGrace(previous) })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	started := make(chan struct{})
	var once sync.Once
	process, err := Start(ctx, processSpec(t, "sleep"), func(_ Stream, text string) {
		if strings.Contains(text, "started") {
			once.Do(func() { close(started) })
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		process.Kill()
		_ = process.Wait()
	})
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("the helper did not start")
	}
	stopped := time.Now()
	process.StopAfterRequest()
	process.Stop()
	if err := process.Wait(); err == nil {
		t.Fatal("the unresponsive process exited successfully")
	}
	if elapsed := time.Since(stopped); elapsed < grace {
		t.Fatalf("the process was killed after %v, before its grace of %v", elapsed, grace)
	}
}

// A root process that exits normally must not keep Wait blocked on a
// background child that inherited stdout and stderr. The job or process group
// owns the descendants, so root exit ends them and the pipes drain in bounded
// time.
func TestProcessRootExitEndsDetachedChildPipes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output := make(chan string, 16)
	process, err := Start(ctx, processSpec(t, "orphan-parent"), func(_ Stream, text string) {
		output <- text
	})
	if err != nil {
		t.Fatal(err)
	}
	wait := make(chan error, 1)
	go func() { wait <- process.Wait() }()
	select {
	case <-wait:
	case <-ctx.Done():
		process.Stop()
		t.Fatal("Wait did not return after the root process exited; a detached child kept the pipes open")
	}
	close(output)
	var combined strings.Builder
	for text := range output {
		combined.WriteString(text)
	}
	if !strings.Contains(combined.String(), "parent exited") {
		t.Fatalf("the root output was lost: %q", combined.String())
	}
}

// A root that writes a large buffer immediately before exit must have every byte
// drained; waiting for root exit must not close the read side early.
func TestProcessDrainsOutputWrittenBeforeRootExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var output strings.Builder
	var outputMu sync.Mutex
	process, err := Start(ctx, processSpec(t, "bulk"), func(_ Stream, text string) {
		outputMu.Lock()
		output.WriteString(text)
		outputMu.Unlock()
	})
	if err != nil {
		t.Fatal(err)
	}
	want := 128 * 4096
	if err := process.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	outputMu.Lock()
	defer outputMu.Unlock()
	if got := strings.Count(output.String(), "x"); got != want {
		t.Fatalf("drained %d bytes, want %d", got, want)
	}
}

// Stop after Wait must be harmless. The platform layer clears ownership when
// the tree is released, so a late Stop cannot signal a reused process ID.
func TestProcessStopAfterWaitIsHarmless(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	process, err := Start(ctx, processSpec(t, "echo"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	process.Stop()
	process.Stop()
}

// Stop racing with the root's normal exit must not hang, panic, or double-signal
// the tree. The platform ownership flag serializes the two paths.
func TestProcessStopRacesWithNormalExit(t *testing.T) {
	for i := 0; i < 12; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		process, err := Start(ctx, processSpec(t, "echo"), nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			process.Stop()
			done <- process.Wait()
		}()
		select {
		case <-done:
		case <-ctx.Done():
			process.Stop()
			cancel()
			t.Fatalf("iteration %d did not finish after Stop raced with exit", i)
		}
		cancel()
	}
}

func TestProcessReadsInjectedStdin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	output := make(chan string, 8)
	spec := processSpec(t, "stdin")
	spec.Stdin = reader
	process, err := Start(ctx, spec, func(_ Stream, text string) {
		output <- text
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("frame")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := process.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	close(output)
	var combined strings.Builder
	for text := range output {
		combined.WriteString(text)
	}
	if !strings.Contains(combined.String(), "got:frame") {
		t.Fatalf("output = %q, want the bytes written to stdin", combined.String())
	}
}

// TestProcessSeesItsDirectoryAsTheHostSpelledIt starts a process in a directory
// reached through a symbolic link. The process must find that spelling, not the
// link's target, or a tool it runs on a path under the directory would treat
// the path as outside it.
func TestProcessSeesItsDirectoryAsTheHostSpelledIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no PWD")
	}
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "project")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output := make(chan string, 8)
	spec := processSpec(t, "pwd")
	spec.WorkingDirectory = link
	process, err := Start(ctx, spec, func(_ Stream, text string) {
		output <- text
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Wait(); err != nil {
		t.Fatalf("wait: %v", err)
	}
	close(output)
	var combined strings.Builder
	for text := range output {
		combined.WriteString(text)
	}
	want := "PWD=" + link + "\ngetwd=" + link + "\n"
	if combined.String() != want {
		t.Fatalf("output = %q, want %q", combined.String(), want)
	}
}

// TestSpecEnvironmentKeepsItsOwnPWD keeps a PWD the provider set on purpose.
func TestSpecEnvironmentKeepsItsOwnPWD(t *testing.T) {
	environment := mergedEnvironment(map[string]string{"PWD": "/chosen"}, t.TempDir())
	var values []string
	for _, entry := range environment {
		if key, value, ok := splitEnvironment(entry); ok && key == "PWD" {
			values = append(values, value)
		}
	}
	if len(values) != 1 || values[0] != "/chosen" {
		t.Fatalf("PWD = %q, want the spec's /chosen", values)
	}
}

func TestMergeEnvironmentEntriesCaseInsensitiveOnWindows(t *testing.T) {
	base := []string{
		`Path=C:\Windows\System32`,
		`TEMP=C:\Temp`,
	}
	extra := map[string]string{
		"PATH": `C:\Git\usr\bin;C:\Windows\System32`,
	}
	got := mergeEnvironmentEntries(base, extra, "", true)
	var pathEntries []string
	for _, entry := range got {
		if key, _, ok := splitEnvironment(entry); ok && strings.EqualFold(key, "PATH") {
			pathEntries = append(pathEntries, entry)
		}
	}
	want := `PATH=C:\Git\usr\bin;C:\Windows\System32`
	if len(pathEntries) != 1 || pathEntries[0] != want {
		t.Fatalf("PATH entries = %q, want single entry %q (all=%q)", pathEntries, want, got)
	}
}

func TestMergeEnvironmentEntriesCaseSensitiveOnUnix(t *testing.T) {
	base := []string{"path=/a", "HOME=/home/user"}
	extra := map[string]string{"PATH": "/b"}
	got := mergeEnvironmentEntries(base, extra, "/work", false)
	var foundLower, foundUpper, foundPWD string
	for _, entry := range got {
		key, value, ok := splitEnvironment(entry)
		if !ok {
			continue
		}
		switch key {
		case "path":
			foundLower = value
		case "PATH":
			foundUpper = value
		case "PWD":
			foundPWD = value
		}
	}
	if foundLower != "/a" || foundUpper != "/b" || foundPWD != "/work" {
		t.Fatalf("got path=%q PATH=%q PWD=%q (all=%q)", foundLower, foundUpper, foundPWD, got)
	}
}
