// Package hctest has herdr-cores for tests: the installed one, and a small one
// that runs in the test's own process.
package hctest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"alma-herdr/hc"
)

// Real returns a dialer to an installed herdr-core that is started for this
// test alone, apart from the user's: with a session name and folders of its own.
// It skips the test unless ALMA_HERDR_TEST_HC is set.
func Real(t testing.TB, env ...string) hc.Dialer {
	t.Helper()
	path := hc.Find()
	if os.Getenv("ALMA_HERDR_TEST_HC") == "" || path == "" {
		t.Skip("set ALMA_HERDR_TEST_HC=1 to test with the installed herdr-core")
	}
	// Not t.TempDir: a socket's path may only be about 100 bytes long.
	tmp := ""
	if runtime.GOOS != "windows" {
		tmp = "/tmp"
	}
	dir, err := os.MkdirTemp(tmp, "hv")
	if err != nil {
		t.Fatal(err)
	}
	var own []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HC_") && !strings.HasPrefix(kv, "HERDR_") && !strings.HasPrefix(kv, "XDG_") {
			own = append(own, kv)
		}
	}
	own = append(own, "HC_SESSION=hvtest")
	if runtime.GOOS == "windows" {
		own = append(own, "LOCALAPPDATA="+dir, "APPDATA="+dir)
	}
	for _, kind := range []string{"STATE", "CONFIG", "CACHE", "DATA"} {
		own = append(own, "XDG_"+kind+"_HOME="+filepath.Join(dir, strings.ToLower(kind)))
	}
	run := filepath.Join(dir, "run")
	if err := os.Mkdir(run, 0o700); err != nil {
		t.Fatal(err)
	}
	own = append(own, "XDG_RUNTIME_DIR="+run)
	own = append(own, env...)
	t.Cleanup(func() {
		stop := exec.Command(path, "server", "stop")
		stop.Env = own
		if out, err := stop.CombinedOutput(); err != nil {
			t.Errorf("stop the test's herdr-core: %v %s", err, out)
		}
		_ = os.RemoveAll(dir)
	})
	return hc.Command(path, own)
}
