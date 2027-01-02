package toolchain

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// One operation that resolves a tool several times must not start every
// installation again, while the next operation must see a changed answer.
func TestSharedProbesAskEachInstallationOncePerOperation(t *testing.T) {
	vmHome := t.TempDir()
	vm := filepath.Join(vmHome, "jre", "bin", "vm")
	writeExecutable(t, vm)
	var starts atomic.Int32
	options := fixtureOptions(t.TempDir(), vmHome, nil)
	options.Probe = func(context.Context, string, []string) (string, int, error) {
		starts.Add(1)
		return "vm 7.1\n", 0, nil
	}
	manifests := []json.RawMessage{readManifest(t, "runtime.plugin.json")}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	load := func(ctx context.Context) {
		t.Helper()
		snapshot, err := Load(ctx, core.NewClient(), t.TempDir(), ".", manifests, options)
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Tools) != 1 || snapshot.Tools[0].Effective == nil || snapshot.Tools[0].Effective.Version != "7.1" {
			t.Fatalf("no effective runtime: %+v", snapshot.Tools)
		}
	}
	load(ctx)
	single := starts.Swap(0)
	if single == 0 {
		t.Fatal("the fixture runs no version command")
	}
	operation := ShareProbes(ctx)
	load(operation)
	load(ShareProbes(operation))
	if got := starts.Swap(0); got != single {
		t.Fatalf("one operation ran %d version commands, want %d", got, single)
	}
	load(ShareProbes(ctx))
	if got := starts.Load(); got != single {
		t.Fatalf("the next operation ran %d version commands, want %d", got, single)
	}
}

func TestSharedProbesKeepNoFailure(t *testing.T) {
	failure := errors.New("the tool did not start")
	calls := 0
	w := workspace{caseSensitive: true, probe: func(context.Context, string, []string) (string, int, error) {
		calls++
		if calls == 1 {
			return "", -1, failure
		}
		return "vm 7.1\n", 0, nil
	}}
	ctx := ShareProbes(t.Context())
	if _, _, err := w.probeVersion(ctx, "/opt/vm", []string{"-version"}, nil); !errors.Is(err, failure) {
		t.Fatalf("first probe error = %v", err)
	}
	for range 2 {
		if output, _, err := w.probeVersion(ctx, "/opt/vm", []string{"-version"}, nil); err != nil || output != "vm 7.1\n" {
			t.Fatalf("probe after a failure = %q, %v", output, err)
		}
	}
	// Different arguments ask a different question.
	if _, _, err := w.probeVersion(ctx, "/opt/vm", []string{"--version"}, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("ran %d commands, want 3", calls)
	}
}
