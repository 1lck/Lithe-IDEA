//go:build cgo && (darwin || linux)

package nativeplugin

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

func preemptionHandler(t *testing.T) (now sigactionBuffer) {
	t.Helper()
	if hostPreemption.call(int32(unix.SIGURG), nil, &now) != 0 {
		t.Fatal("cannot read the signal handler")
	}
	return now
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
	host := preemptionHandler(t)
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
	if preemptionHandler(t) == host {
		t.Fatal("the fixture no longer replaces the handler, so this test proves nothing")
	}
	if err := s.View(); err == nil {
		t.Fatal("the fixture must refuse to open")
	}
	if preemptionHandler(t) != host {
		t.Fatal("mounting left the library's handler in place")
	}
}
