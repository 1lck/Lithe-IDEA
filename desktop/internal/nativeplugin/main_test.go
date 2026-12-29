//go:build !windows

package nativeplugin

import (
	"os"
	"testing"
)

// Processes leave the copies of their libraries for the next start of Lithe to delete.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nativeplugin-test-*")
	if err == nil {
		err = os.Setenv("TMPDIR", dir)
	}
	if err != nil {
		panic(err)
	}
	code := m.Run()
	if err := os.RemoveAll(dir); err != nil {
		panic(err)
	}
	os.Exit(code)
}
