//go:build windows

package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestRetireMappedSnapshot(t *testing.T) {
	root := t.TempDir()
	stage, err := os.MkdirTemp(root, "lithe-native-*")
	if err != nil {
		t.Fatal(err)
	}
	const suffix = "-12345"
	stem := strings.Repeat("a", 64) + suffix
	name := filepath.Join(stage, stem+".dll")
	retired := filepath.Join(root, "lithe-native-retired-"+stem+".tmp")
	write := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(name)
	for _, tc := range []struct {
		mapped bool
		err    error
	}{{false, windows.ERROR_ACCESS_DENIED}, {false, windows.ERROR_SHARING_VIOLATION}, {true, windows.ERROR_INVALID_PARAMETER}} {
		if err := retireMappedSnapshot(name, tc.mapped, tc.err); !errors.Is(err, tc.err) {
			t.Fatalf("mapped=%v, error=%v: got %v", tc.mapped, tc.err, err)
		}
	}
	// An existing target must not be overwritten, even by a verified image.
	write(retired)
	if err := retireMappedSnapshot(name, true, windows.ERROR_ACCESS_DENIED); err == nil {
		t.Fatal("overwrote existing retirement file")
	}
	if err := os.Remove(retired); err != nil {
		t.Fatal(err)
	}
	if err := retireMappedSnapshot(name, true, windows.ERROR_ACCESS_DENIED); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(stage); err != nil {
		t.Fatalf("private staging directory still in use: %v", err)
	}
	if data, err := os.ReadFile(retired); err != nil || string(data) != "fixture" {
		t.Fatalf("retired snapshot: %q, %v", data, err)
	}
	other := filepath.Join(root, "lithe-native-retired-unrelated.tmp")
	write(other)
	directory := filepath.Join(root, "lithe-native-retired-"+stem+"1.tmp")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	// A concurrent host can still hold the retired image. Release our test
	// handle before asserting collection so no sleep or file age is involved.
	path, err := windows.UTF16PtrFromString(retired)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	sweepErr := sweepRetiredSnapshots(root)
	_, statErr := os.Lstat(retired)
	if err := errors.Join(sweepErr, statErr, windows.CloseHandle(handle)); err != nil {
		t.Fatalf("sweeping busy snapshot: %v", err)
	}
	if err := sweepRetiredSnapshots(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(retired); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("released snapshot not collected: %v", err)
	}
	for _, path := range []string{other, directory} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("removed unrelated entry: %v", err)
		}
	}
}
