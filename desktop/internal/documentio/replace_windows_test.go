package documentio

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"golang.org/x/sys/windows"
)

func TestGuardedReplaceWaitsForWindowsReaderAndRechecksTarget(t *testing.T) {
	for _, tc := range []struct {
		name, during, want string
		wantErr            error
	}{
		{"reader releases original", "", "saved", nil},
		{"external edit while waiting", "external", "external", ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "document")
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				// os.Open shares reads and writes on Windows, but denies replacement.
				reader, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer reader.Close()
				done := make(chan error, 1)
				go func() { done <- WriteGuarded(path, []byte("saved"), []byte("original")) }()
				synctest.Wait()
				select {
				case err := <-done:
					t.Fatalf("save returned while the reader still held the target: %v", err)
				default:
				}
				if tc.during != "" {
					if err := os.WriteFile(path, []byte(tc.during), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if err := reader.Close(); err != nil {
					t.Fatal(err)
				}
				if err := <-done; !errors.Is(err, tc.wantErr) {
					t.Fatalf("save after reader closed: got %v, want %v", err, tc.wantErr)
				}
			})
			if got, err := os.ReadFile(path); err != nil || string(got) != tc.want {
				t.Fatalf("document = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestWindowsReplacementRetriesOnlyIntactTargets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			err   error
			calls int
		}{
			{windows.ERROR_UNABLE_TO_REMOVE_REPLACED, 4},
			{windows.ERROR_SHARING_VIOLATION, 4},
			{windows.ERROR_UNABLE_TO_MOVE_REPLACEMENT, 1},
			{windows.ERROR_ACCESS_DENIED, 1},
		} {
			calls := 0
			err := retryDocumentReplacement(func() error {
				calls++
				return tc.err
			})
			if err != tc.err || calls != tc.calls {
				t.Errorf("%v: returned %v after %d attempts, want %d", tc.err, err, calls, tc.calls)
			}
		}
	})
}
