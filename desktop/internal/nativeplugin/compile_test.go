//go:build cgo

package nativeplugin

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Compile against the exact header used by the pinned Viva module, not a
// second copy or a developer's checkout.
func compileNative(t testing.TB, root, fixture string, flags ...string) Options {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	run := func(cmd string, args ...string) string {
		t.Helper()
		c := exec.CommandContext(ctx, cmd, args...)
		c.WaitDelay = time.Second
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", cmd, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	include := run("go", "list", "-f", "{{.Dir}}", "github.com/vivaui/viva/capi")
	name := fixture + libraryExt
	args := []string{"-shared", "-fPIC", "-I.", "-I" + include, "testdata/" + fixture + ".c", "-o", filepath.Join(root, name)}
	if runtime.GOOS == "darwin" {
		args[0] = "-dynamiclib"
	}
	run(run("go", "env", "CC"), append(args, flags...)...)
	return options(t, root, name)
}
