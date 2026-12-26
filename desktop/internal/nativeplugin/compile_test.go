//go:build cgo

package nativeplugin

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func compileNativeArgs(goos, include, fixture, outPath string, flags ...string) ([]string, error) {
	args := []string{"-shared", "-fPIC", "-I.", "-I" + include, "testdata/" + fixture + ".c", "-o", outPath}
	if goos == "darwin" {
		args[0] = "-dynamiclib"
	}
	for _, flag := range flags {
		if flag == "" {
			// GNU gcc passes empty arguments to ld and fails on Linux/Windows,
			// while macOS clang silently ignores them. Reject here so every platform catches it.
			return nil, errors.New("nativeplugin test: empty compiler flag")
		}
		args = append(args, flag)
	}
	return args, nil
}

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
	if strings.HasPrefix(fixture, "terminal") {
		header, err := os.ReadFile(filepath.Join(include, "viva.h"))
		if err != nil {
			t.Fatal(err)
		}
		flags = append(flags, fmt.Sprintf("-DTEST_VIVA_SHA256=%x", sha256.Sum256(header)))
	}
	name := fixture + libraryExt
	args, err := compileNativeArgs(runtime.GOOS, include, fixture, filepath.Join(root, name), flags...)
	if err != nil {
		t.Fatal(err)
	}
	run(run("go", "env", "CC"), args...)
	return options(t, root, name)
}

func TestCompileNativeArgsRejectsEmptyFlag(t *testing.T) {
	if _, err := compileNativeArgs("linux", "/inc", "process_view", "/out/lib.so", "-DTEST_NAME=bind", ""); err == nil {
		t.Fatal("expected error for empty compiler flag")
	}
	args, err := compileNativeArgs("linux", "/inc", "process_view", "/out/lib.so", "-DTEST_NAME=bind")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if args[0] != "-shared" || args[len(args)-1] != "-DTEST_NAME=bind" {
		t.Fatalf("unexpected linux args: %q", args)
	}
	darwinArgs, err := compileNativeArgs("darwin", "/inc", "process_view", "/out/lib.dylib", "-DTEST_NAME=bind")
	if err != nil {
		t.Fatalf("unexpected darwin error: %v", err)
	}
	if darwinArgs[0] != "-dynamiclib" {
		t.Fatalf("unexpected darwin args: %q", darwinArgs)
	}
}
