package toolchain

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Observe the deadline handed to a probe without running a slow command.
// A neighbouring system installation keeps the short interactive budget.
func TestManagedVersionProbeKeepsSeparateDeadline(t *testing.T) {
	parent := t.TempDir()
	managed, ordinary := filepath.Join(parent, "runtime"), filepath.Join(parent, "runtime-other")
	executable := func(home string) string {
		file := filepath.Join(home, "jre", "bin", "vm")
		writeExecutable(t, file)
		return canonical(t, file)
	}
	first, other := executable(managed), executable(ordinary)
	opts := fixtureOptions(t.TempDir(), ordinary, nil)
	opts.ManagedHomes = map[string][]string{"dev.example.runtime:vm": {managed}}
	opts.ManagedTools = map[string]string{"dev.example.runtime:vm": "dev.example.runtime"}
	var mu sync.Mutex
	seen := make(map[string]bool)
	start := time.Now()
	opts.Probe = func(ctx context.Context, path string, args []string) (string, int, error) {
		end := time.Now()
		expected := 5 * time.Second
		if path == first {
			expected = 15 * time.Second
		}
		deadline, ok := ctx.Deadline()
		if !ok || deadline.Before(start.Add(expected)) || deadline.After(end.Add(expected)) {
			t.Errorf("deadline for %q = %v, want bounded by %v from probe creation", path, deadline, expected)
		}
		mu.Lock()
		seen[path] = true
		mu.Unlock()
		return "vm 7.1\n", 0, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if _, err := Load(ctx, core.NewClient(), t.TempDir(), ".", []json.RawMessage{readManifest(t, "runtime.plugin.json")}, opts); err != nil {
		t.Fatal(err)
	}
	if !seen[first] || !seen[other] {
		t.Fatalf("both installed runtimes must be checked, got %v", seen)
	}
}
