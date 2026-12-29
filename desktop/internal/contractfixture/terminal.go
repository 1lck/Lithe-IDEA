//go:build cgo

package contractfixture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TerminalLibrary compiles the native host's test provider with an owned provider ID, not
// its standalone "test" ID. Use the exact header selected by the Go build.
func TerminalLibrary(t *testing.T, root, id, ext string, flags ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	run := func(input []byte, name string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.WaitDelay = time.Second
		cmd.Stdin = bytes.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", name, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	include := run(nil, "go", "list", "-f", "{{.Dir}}", "github.com/vivaui/viva/capi")
	source, err := os.ReadFile("../nativeplugin/testdata/terminal.c")
	if err != nil {
		t.Fatal(err)
	}
	source = bytes.Replace(source, []byte(`\"test\"`), []byte(`\"`+id+`.main\"`), 1)
	flag := "-shared"
	if runtime.GOOS == "darwin" {
		flag = "-dynamiclib"
	}
	name := "terminal" + ext
	out := filepath.Join(root, name)
	header, err := os.ReadFile(filepath.Join(include, "viva.h"))
	if err != nil {
		t.Fatal(err)
	}
	args := []string{flag, "-fPIC", "-I../nativeplugin", "-I" + include, fmt.Sprintf("-DTEST_VIVA_SHA256=%x", sha256.Sum256(header)), "-x", "c", "-", "-o", out}
	run(source, run(nil, "go", "env", "CC"), append(args, flags...)...)
	return name
}
