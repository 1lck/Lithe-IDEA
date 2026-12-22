//go:build cgo && (darwin || linux)

package nativeplugin

import (
	"context"
	"os/exec"
	"path/filepath"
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
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	name := "goruntime" + libraryExt
	build := exec.CommandContext(ctx, "go", "build", "-buildmode=c-shared", "-o", filepath.Join(dir, name), "./testdata/goruntime")
	build.WaitDelay = time.Second
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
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
