package appearance

import (
	"fmt"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeterm"
	"github.com/1lck/Lithe-IDEA/desktop/internal/themeslot"
)

// Snapshot is what windows draw one slot with.
type Snapshot = themeslot.Snapshot

// Compile makes the snapshot of a resolved slot.
func Compile(slot core.ThemeSlot) (*Snapshot, error) { return themeslot.Compile(slot) }

// NativeANSI supplies observations to Core. The terminal profile reader
// already caches its result, so neither a paint nor reload opens the profile.
var NativeANSI = sync.OnceValue(func() []*string {
	profile := nativeterm.ANSI()
	if profile == nil {
		return nil
	}
	result := make([]*string, 16)
	for i, rgb := range profile.ANSI {
		if profile.Set[i] {
			value := fmt.Sprintf("#%02X%02X%02X", rgb[0], rgb[1], rgb[2])
			result[i] = &value
		}
	}
	return result
})
