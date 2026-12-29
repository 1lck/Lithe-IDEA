package nativeterm

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestANSICacheReturnsNilWhenReadFails(t *testing.T) {
	var calls atomic.Int32
	cache := ansiCache{
		read: func() (Colors, bool) {
			calls.Add(1)
			return Colors{
				ANSI: [16][3]uint8{{255, 0, 0}},
				Set:  [16]bool{true},
			}, false
		},
	}

	if got := cache.get(); got != nil {
		t.Fatalf("get() = %+v, want nil when read reports ok=false", got)
	}
	if got := cache.get(); got != nil {
		t.Fatalf("second get() = %+v, want nil", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("read call count = %d, want 1", calls.Load())
	}
}

func TestANSICacheReturnsNilWhenNoSlotIsSet(t *testing.T) {
	var calls atomic.Int32
	cache := ansiCache{
		read: func() (Colors, bool) {
			calls.Add(1)
			var colors Colors
			colors.ANSI[3] = [3]uint8{12, 34, 56}
			return colors, true
		},
	}

	if got := cache.get(); got != nil {
		t.Fatalf("get() = %+v, want nil when no ANSI slot is set", got)
	}
	if got := cache.get(); got != nil {
		t.Fatalf("second get() = %+v, want nil", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("read call count = %d, want 1", calls.Load())
	}
}

func TestANSICacheCachesSetColorsAndReturnsStablePointer(t *testing.T) {
	cases := []struct {
		name string
		set  [16]bool
	}{
		{
			name: "first-slot-only",
			set:  [16]bool{0: true},
		},
		{
			name: "last-slot-only",
			set:  [16]bool{15: true},
		},
		{
			name: "partial-slots",
			set:  [16]bool{1: true, 4: true, 12: true},
		},
		{
			name: "all-sixteen-slots",
			set: [16]bool{
				true, true, true, true, true, true, true, true,
				true, true, true, true, true, true, true, true,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := Colors{Set: tc.set}
			for i := range 16 {
				want.ANSI[i] = [3]uint8{uint8(10 + i*7), uint8(20 + i*9), uint8(30 + i*11)}
			}

			var calls atomic.Int32
			cache := ansiCache{
				read: func() (Colors, bool) {
					calls.Add(1)
					return want, true
				},
			}

			first := cache.get()
			if first == nil {
				t.Fatal("get() = nil, want cached Colors")
			}
			if *first != want {
				t.Fatalf("get() = %+v, want %+v", *first, want)
			}

			const workers = 8
			results := make(chan *Colors, workers)
			var wg sync.WaitGroup
			for range workers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					results <- cache.get()
				}()
			}
			wg.Wait()
			close(results)

			for got := range results {
				if got != first {
					t.Fatalf("concurrent get() pointer = %p, want %p", got, first)
				}
			}
			if calls.Load() != 1 {
				t.Fatalf("read call count = %d, want 1", calls.Load())
			}
		})
	}
}
