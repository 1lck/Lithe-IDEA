//go:build cgo

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// The whole way, set up as the application does it: a plugin's library is loaded into this
// process and crashes it, and the next start knows which plugin that was and records it, so that
// a plugin that does it again can be kept out of this process.
func TestNextStartNamesThePluginThatCrashedLithe(t *testing.T) {
	const plugin, childDir = "org.example.crashing", "LITHE_TEST_CRASHING_PLUGIN_DIR"
	library := "terminal" + map[string]string{"darwin": ".dylib", "linux": ".so", "windows": ".dll"}[runtime.GOOS]
	start := func(dir string) *logstore.Store {
		logs, err := logstore.Open(logstore.Options{Kernel: core.NewClient(), Dir: filepath.Join(dir, "logs"), Version: "1.0.0"})
		if err != nil {
			t.Fatal(err)
		}
		captureCrashes(logs, store.At(filepath.Join(dir, "preferences")))
		return logs
	}
	if dir := os.Getenv(childDir); dir != "" {
		start(dir)
		image, err := os.ReadFile(filepath.Join(dir, library))
		if err != nil {
			t.Fatal(err)
		}
		terminal, err := nativeplugin.OpenTerminal(t.Context(), nativeplugin.TerminalOptions{
			Package: dir, Library: library, SHA256: fmt.Sprintf("%x", sha256.Sum256(image)), PluginID: plugin, Version: "1.2.3",
			Execution: nativeplugin.Execution{Mode: nativeplugin.InProcess},
			Selection: nativeplugin.TerminalSelection{Provider: plugin + ".main", Variant: "prefix", Session: "managed", Surface: "canvas"},
			Wake:      func() {}, Emit: func(json.RawMessage) nativeplugin.TerminalStatus { return nativeplugin.TerminalOK },
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf("the plugin did not crash this process: %v", terminal.Mount())
	}

	dir := t.TempDir()
	t.Run("build", func(t *testing.T) {
		t.Chdir("../../internal/workbench") // the fixture's source is found from a package beside it
		contractfixture.TerminalLibrary(t, dir, plugin, filepath.Ext(library), "-DCRASH_ON_OPEN")
	})
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$")
	child.Env = append(os.Environ(), childDir+"="+dir)
	child.WaitDelay = time.Second
	out, err := child.CombinedOutput()
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || ctx.Err() != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}

	mapping := nativeplugin.Mapping
	t.Cleanup(func() { nativeplugin.Mapping = mapping })
	logs := start(dir)
	t.Cleanup(logs.Close)
	crashes := logs.PluginCrashes()
	if len(crashes) != 1 || crashes[0].Plugin != plugin || crashes[0].Version != "1.2.3" || crashes[0].File != library {
		t.Fatalf("crashes = %+v, child:\n%s", crashes, out)
	}
	recorded, err := pluginstate.Crashes(store.At(filepath.Join(dir, "preferences")))
	if err != nil || len(recorded) != 1 || len(recorded[plugin]) != 1 || recorded[plugin][0].Version != "1.2.3" {
		t.Fatalf("recorded = %+v, %v", recorded, err)
	}
	if age := time.Since(time.UnixMilli(recorded[plugin][0].AtMS)); age < -time.Minute || age > 5*time.Minute {
		t.Errorf("recorded as %v old", age)
	}
	want := "SIGSEGV"
	if runtime.GOOS == "windows" {
		want = "0xC0000005"
	}
	if got := crashes[0].CauseName(); got != want && !(runtime.GOOS == "darwin" && got == "SIGBUS") {
		t.Errorf("cause = %s, want %s", got, want)
	}
}
