package sysinfo

import (
	"errors"
	"math"
	"testing"
)

func TestWholeHertzRoundsAndDoesNotLimit(t *testing.T) {
	for rate, want := range map[float64]int{
		0: 0, -1: 0, 0.5: 0, 59.94: 60, 60: 60, 119.88: 120, 143.98: 144, 164.8: 165, 360: 360, 540.02: 540, 1000: 1000,
	} {
		if got := wholeHertz(rate); got != want {
			t.Errorf("a display at %v Hz reads %d, want %d", rate, got, want)
		}
	}
	for _, rate := range []float64{math.NaN(), math.Inf(1)} {
		if got := wholeHertz(rate); got != 0 {
			t.Errorf("a rate of %v reads %d, want 0", rate, got)
		}
	}
}

// TestWindowRefreshRateOffEveryDisplayIsUnknown checks that a frame no display or window has is
// not given some other display's rate.
func TestWindowRefreshRateOffEveryDisplayIsUnknown(t *testing.T) {
	rate, err := WindowRefreshRate(WindowFrame{X: -1e6, Y: -1e6, Width: 10, Height: 10})
	if !ReadsRefreshRate {
		if !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("error = %v, want unsupported", err)
		}
		return
	}
	if err != nil || rate != 0 {
		t.Fatalf("a frame off every display reads %d Hz, %v; want 0 and no error", rate, err)
	}
}
