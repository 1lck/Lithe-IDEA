package documentio

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReadFilePreservesContentAndEnforcesSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := ReadFile(path)
	if err != nil || string(data) != "hello\n" {
		t.Fatalf("read = %q, %v", data, err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxBytes + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(path); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("large file error = %v", err)
	}
}

func TestReadBoundsBytesWhenSizeChanges(t *testing.T) {
	reader := strings.NewReader(strings.Repeat("x", maxBytes+1))
	if data, err := readBoundedLimit(reader, 0, maxBytes); !errors.Is(err, ErrTooLarge) || data != nil {
		t.Fatalf("growing stream returned %d bytes and %v", len(data), err)
	}
}

func TestReadFileLimitEnforcesSmallMetadataBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata")
	if err := os.WriteFile(path, []byte("1234"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadFileLimit(path, 4); err != nil || string(data) != "1234" {
		t.Fatalf("bounded read = %q, %v", data, err)
	}
	if _, err := ReadFileLimit(path, 3); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized metadata error = %v", err)
	}
	for _, tc := range []struct {
		content string
		limit   int64
	}{{"x", 0}, {"12345", 4}, {strings.Repeat("x", 4097), 4096}} {
		if data, err := readBoundedLimit(strings.NewReader(tc.content), 0, tc.limit); !errors.Is(err, ErrTooLarge) || data != nil {
			t.Fatalf("growing content of %d bytes with limit %d returned %d bytes, %v", len(tc.content), tc.limit, len(data), err)
		}
	}
}

func TestReadFilePrefixReadsUpToLimitAndRefusesNonRegular(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(path, []byte("abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadFilePrefix(path, 16); err != nil || string(data) != "abcdef" {
		t.Fatalf("ReadFilePrefix under limit = %q, %v", data, err)
	}
	medium := filepath.Join(dir, "medium.txt")
	mediumContent := strings.Repeat("m", 600)
	if err := os.WriteFile(medium, []byte(mediumContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadFilePrefix(medium, 4096); err != nil || string(data) != mediumContent {
		t.Fatalf("ReadFilePrefix medium file len=%d, err=%v", len(data), err)
	}
	if data, err := ReadFilePrefix(path, 3); err != nil || string(data) != "abc" {
		t.Fatalf("ReadFilePrefix over limit = %q, %v", data, err)
	}
	if data, err := ReadFilePrefix(path, 0); err != nil || len(data) != 0 {
		t.Fatalf("ReadFilePrefix limit=0 = %q, %v", data, err)
	}
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadFilePrefix(empty, 16); err != nil || len(data) != 0 {
		t.Fatalf("ReadFilePrefix empty = %q, %v", data, err)
	}
	for _, limit := range []int64{-1, maxNativeBytes + 1} {
		if _, err := ReadFilePrefix(path, limit); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("ReadFilePrefix invalid limit %d = %v, want ErrTooLarge", limit, err)
		}
	}
	if _, err := ReadFilePrefix(dir, 16); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("ReadFilePrefix dir = %v, want ErrNotRegular", err)
	}
	if data, err := readBoundedPrefix(strings.NewReader("abcdefgh"), 2, 5); err != nil || string(data) != "abcde" {
		t.Fatalf("readBoundedPrefix growing stream = %q, %v", data, err)
	}
	if runtime.GOOS != "windows" {
		sub := filepath.Join(dir, "sub")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, target := range map[string]string{
			"link":     path,
			"dangling": filepath.Join(dir, "missing"),
			"dirlink":  sub,
		} {
			linkPath := filepath.Join(dir, name)
			if err := os.Symlink(target, linkPath); err != nil {
				t.Fatal(err)
			}
			for _, limit := range []int64{0, 16} {
				if _, err := ReadFilePrefix(linkPath, limit); !errors.Is(err, ErrSymbolicLink) {
					t.Fatalf("ReadFilePrefix(%q, %d) = %v, want ErrSymbolicLink", name, limit, err)
				}
			}
		}
	}
}
