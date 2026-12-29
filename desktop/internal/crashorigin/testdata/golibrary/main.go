// Golibrary is a plugin library with a Go runtime of its own, as Go builds them.
package main

import "C"

import (
	"runtime"
	"runtime/debug"
	"time"
)

type page struct{ title string }

// Windows delivers the access violation on the faulting goroutine's stack.
// On CI the handler's frame was almost 5 KiB below an 8 KiB stack.
// Force stack growth here, including when missing runs in a new goroutine.
//
//go:noinline
func length(p *page) int {
	if runtime.GOOS == "windows" {
		var frame [32 << 10]byte
		runtime.KeepAlive(&frame)
	}
	return len(p.title)
}

func fails()   { panic("the plugin gave up") }
func missing() { println(length(nil)) }

//export go_panics
func go_panics() { fails() }

//export go_missing
func go_missing() { missing() }

//export goroutine_panics
func goroutine_panics() { go fails(); time.Sleep(time.Minute) }

//export goroutine_missing
func goroutine_missing() { go missing(); time.Sleep(time.Minute) }

// recovers handles its own fault, so nothing crashed.
//
//export recovers
func recovers() {
	defer func() {
		if recover() == nil {
			panic("nothing to recover")
		}
		debug.FreeOSMemory()
	}()
	missing()
}

func main() {}
