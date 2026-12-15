package credentials

import (
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/sandboxprofile"
)

func TestProfileStoreWindowsACL(t *testing.T) {
	t.Setenv(sandboxprofile.EnvironmentVariable, t.TempDir())
	b := profileBackend{}
	if err := b.Set("fixture", "account", "synthetic"); err != nil {
		t.Fatal(err)
	}
	name, err := b.path("fixture", "account")
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := secureProfileFile(file); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := secureProfileFile(file); err == nil {
		t.Fatal("accepted unverifiable permissions")
	}
}
