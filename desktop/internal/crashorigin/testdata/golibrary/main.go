// Golibrary is a plugin library with a Go runtime of its own, as Go builds them.
package main

import "C"

import (
	"runtime/debug"
	"time"
)

type page struct{ title string }

//go:noinline
func length(p *page) int { return len(p.title) }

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
