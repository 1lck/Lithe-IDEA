//go:build windows

package workbench

import (
	"strings"
	"testing"
)

func TestAllocateWorkspaceNumberIsUniqueStableAndReleased(t *testing.T) {
	dir := t.TempDir()
	first, releaseFirst, err := allocateWorkspaceNumber(dir)
	if err != nil || first != 1 {
		t.Fatalf("first workspace number = %d, err = %v; want 1", first, err)
	}
	t.Cleanup(func() { _ = releaseFirst() })

	// Windows paths are case-insensitive, so the same data directory with different casing
	// shares its number pool and sees the first number as taken.
	second, releaseSecond, err := allocateWorkspaceNumber(strings.ToUpper(dir))
	if err != nil || second != 2 {
		t.Fatalf("same directory with different casing = %d, err = %v; want 2", second, err)
	}
	t.Cleanup(func() { _ = releaseSecond() })

	otherDir, releaseOther, err := allocateWorkspaceNumber(t.TempDir())
	if err != nil || otherDir != 1 {
		t.Fatalf("another data directory = %d, err = %v; want 1", otherDir, err)
	}
	t.Cleanup(func() { _ = releaseOther() })
	if err := releaseOther(); err != nil {
		t.Fatalf("release other: %v", err)
	}
	if err := releaseOther(); err != nil {
		t.Fatalf("releasing an already released number should be a no-op: %v", err)
	}

	if err := releaseFirst(); err != nil {
		t.Fatalf("release first: %v", err)
	}
	third, releaseThird, err := allocateWorkspaceNumber(dir)
	if err != nil || third != 1 {
		t.Fatalf("reused workspace number = %d, err = %v; want 1", third, err)
	}
	t.Cleanup(func() { _ = releaseThird() })

	if err := releaseSecond(); err != nil {
		t.Fatalf("release second: %v", err)
	}
	if err := releaseThird(); err != nil {
		t.Fatalf("release third: %v", err)
	}
}
