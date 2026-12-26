package pastedimage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var picture = []byte("\x89PNG\r\n\x1a\npicture")

// A picture is saved to a new private file of its own, and the pictures older than a week
// beside it go; the new one, newer ones and other files stay.
func TestSaveWritesAPrivateFileAndTidies(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "paste")
	now := time.Date(2026, 11, 16, 9, 30, 0, 0, time.UTC)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(folder, "paste-20261101-080000-1.png")
	recent := filepath.Join(folder, "paste-20261115-080000-2.png")
	other := filepath.Join(folder, "notes.txt")
	for _, path := range []string{old, recent, other} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for path, age := range map[string]time.Duration{old: 8 * 24 * time.Hour, recent: 24 * time.Hour, other: 30 * 24 * time.Hour} {
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}

	path, err := Save(func() (string, error) { return folder, nil }, picture, now)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != folder || !strings.HasPrefix(filepath.Base(path), "paste-20261116-093000-") || filepath.Ext(path) != ".png" {
		t.Fatalf("saved as %q", path)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, picture) {
		t.Fatalf("saved %q, %v", data, err)
	}
	if runtime.GOOS != "windows" {
		for target, want := range map[string]os.FileMode{folder: 0o700, path: 0o600} {
			if info, err := os.Stat(target); err != nil || info.Mode().Perm() != want {
				t.Fatalf("%s mode %v, %v; want %v", target, info.Mode().Perm(), err, want)
			}
		}
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a week-old picture stayed: %v", err)
	}
	for _, kept := range []string{recent, other} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("%s was removed: %v", kept, err)
		}
	}
}

// A folder that cannot be had leaves no file and says why.
func TestSaveReportsAMissingFolder(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if path, err := Save(func() (string, error) { return filepath.Join(blocked, "paste"), nil }, picture, time.Now()); err == nil {
		t.Fatalf("saved into a path under a file: %q", path)
	}
	if _, err := Save(func() (string, error) { return "", errors.New("no cache") }, picture, time.Now()); err == nil {
		t.Fatal("no cache folder was no error")
	}
}
