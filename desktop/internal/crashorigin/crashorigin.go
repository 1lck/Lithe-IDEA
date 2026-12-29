// Package crashorigin finds out which plugin crashed Lithe.
//
// A native plugin library that runs in Lithe's own process takes Lithe down with it, and what
// the Go runtime reports then never names a plugin; for a crash on a thread the library made
// itself it reports nothing at all. So before such a library is mapped, this package puts itself
// in front of the runtime's crash handler. In a crash it follows the calls of the crashed thread
// outward to the first code that is a plugin's or Lithe's own. If that is a plugin's, it writes
// one line naming the plugin to the session's crash file, which the next start reads (logstore).
// Then the runtime's handler goes on as if nothing had been there.
//
// Lithe's own code comes first when a plugin calls back into it, so a mistake of Lithe is never
// put down to a plugin. A process that never maps a plugin library keeps the handlers it had.
package crashorigin

// #include <stdlib.h>
// #include "crash_origin.h"
import "C"

import (
	"bytes"
	"encoding/json"
	"runtime"
	"time"
	"unsafe"
)

// Library is a plugin library that Lithe runs in its own process.
type Library struct {
	Plugin  string `json:"plugin"`
	Version string `json:"version,omitempty"`
	File    string `json:"library"` // inside the plugin's package
}

// Crash is what ended an earlier session.
type Crash struct {
	Library
	Cause  uint32 `json:"cause"`  // the signal; on Windows the exception code
	Offset uint64 `json:"offset"` // where in the library, from its start; 0 when it had not finished loading

	At time.Time `json:"-"` // when, which the reader of the crash file knows from the file
}

// Record has crashes written to file, the crash file of this session, from now on. It is
// called once, before any plugin library is mapped, and file stays open until Stop.
func Record(file uintptr) { C.origin_output(C.intptr_t(file)) }

// Stop ends what Record began.
func Stop() { C.origin_output(-1) }

// Loading is called right before library is mapped, whose code runs from then on. The caller
// maps it in the same goroutine and then calls loaded with the name of the mapped file, which is
// unique in this process, or with "" when mapping failed. One library is loaded at a time.
func Loading(library Library) (loaded func(file string)) {
	label, err := json.Marshal(library)
	if err != nil {
		panic(err) // three strings
	}
	runtime.LockOSThread()
	text := C.CBytes(label)
	known := C.origin_loading((*C.char)(text), C.size_t(len(label)))
	C.free(text)
	return func(file string) {
		defer runtime.UnlockOSThread()
		if !known {
			return
		}
		if file == "" {
			C.origin_loaded(nil)
			return
		}
		name := C.CString(file)
		C.origin_loaded(name)
		C.free(unsafe.Pointer(name))
	}
}

// Read splits what a crashed session left into the plugin crash, if a plugin was the cause, and
// the report of the Go runtime.
func Read(report []byte) (crash Crash, ok bool, rest []byte) {
	line, rest, whole := bytes.Cut(report, []byte("\n"))
	if !whole || !bytes.HasPrefix(line, []byte(`{"plugin":`)) || json.Unmarshal(line, &crash) != nil || crash.Plugin == "" {
		return Crash{}, false, report
	}
	return crash, true, rest
}
