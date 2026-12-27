package sysinfo

import (
	"testing"
	"unsafe"
)

// TestDisplayStructuresHaveTheSystemsSizes checks the layouts the system fills in.
func TestDisplayStructuresHaveTheSystemsSizes(t *testing.T) {
	if got := unsafe.Sizeof(monitorInfoEx{}); got != 104 {
		t.Errorf("MONITORINFOEXW is %d bytes, want 104", got)
	}
	if got := unsafe.Sizeof(displayMode{}); got != 220 {
		t.Errorf("DEVMODEW is %d bytes, want 220", got)
	}
	if got := unsafe.Offsetof(displayMode{}.frequency); got != 184 {
		t.Errorf("dmDisplayFrequency is at %d, want 184", got)
	}
}

// TestModeHertzRestoresTheCutFraction checks that the rates Windows cuts short read as the
// display's, that other rates stay, and that high rates are not limited.
func TestModeHertzRestoresTheCutFraction(t *testing.T) {
	for frequency, want := range map[uint32]int{
		0: 0, 1: 0, 23: 24, 59: 60, 60: 60, 74: 75, 75: 75, 119: 120, 143: 144, 144: 144,
		164: 165, 165: 165, 170: 170, 175: 175, 239: 240, 240: 240, 359: 360, 500: 500, 540: 540,
	} {
		if got := modeHertz(frequency); got != want {
			t.Errorf("a mode of %d Hz reads %d, want %d", frequency, got, want)
		}
	}
}
