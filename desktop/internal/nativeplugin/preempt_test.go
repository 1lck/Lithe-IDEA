//go:build cgo && (darwin || linux)

package nativeplugin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin/testdata/sigaction"
	"github.com/ebitengine/purego"
)

func preemptionAction(t *testing.T) sigaction.Action {
	t.Helper()
	action, err := sigaction.ReadPreemption()
	if err != nil {
		t.Fatalf("read SIGURG action: %v", err)
	}
	return action
}

func TestGoLibraryDoesNotTakeHostPreemption(t *testing.T) {
	// The loader deliberately keeps each image for the process lifetime. A
	// second load of the same fixture (e.g. -count=2) cannot take SIGURG again.
	const childDir = "LITHE_TEST_PREEMPTION_LIBRARY_DIR"
	name := "goruntime" + libraryExt
	if dir := os.Getenv(childDir); dir != "" {
		checkHostPreemption(t, dir, name)
		return
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "-buildmode=c-shared", "-o", filepath.Join(dir, name), "./testdata/goruntime")
	build.WaitDelay = time.Second
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.v", "-test.timeout=15s")
	child.Env = append(os.Environ(), childDir+"="+dir)
	child.WaitDelay = time.Second
	out, err := child.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" ") {
		t.Fatalf("isolated preemption check: %v\n%s", err, out)
	}
}

func checkHostPreemption(t *testing.T, dir, name string) {
	t.Helper()
	if err := keepPreemption(); err != nil {
		t.Fatal(err)
	}
	host := preemptionAction(t)
	s, err := Open(t.Context(), options(t, dir, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	// The call waits for the library's runtime, which takes the signal over.
	var open func() int32
	purego.RegisterFunc(&open, s.module.open)
	if open() != 1 {
		t.Fatal("unexpected fixture result")
	}
	if preemptionAction(t).Handler() == host.Handler() {
		t.Fatal("the fixture no longer replaces the handler, so this test proves nothing")
	}
	if err := s.View(); err == nil {
		t.Fatal("the fixture must refuse to open")
	}
	restored := preemptionAction(t)
	if restored.Handler() != host.Handler() {
		t.Fatal("mounting left the library's SIGURG handler in place")
	}
	if restored != host {
		t.Fatal("mounting did not restore the host's SIGURG flags and signal mask")
	}
}
