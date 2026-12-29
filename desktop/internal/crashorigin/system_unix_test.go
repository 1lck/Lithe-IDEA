//go:build darwin || linux

package crashorigin

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"syscall"

	"github.com/ebitengine/purego"
)

func openLibrary(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
}

func librarySymbol(handle uintptr, name string) (uintptr, error) { return purego.Dlsym(handle, name) }

// captureCrashes has the runtime report to file, as logstore does.
func captureCrashes(path string) uintptr {
	file, err := os.Create(path)
	if err == nil {
		err = debug.SetCrashOutput(file, debug.CrashOptions{})
	}
	if err != nil {
		panic(err)
	}
	crashFile = file
	return file.Fd()
}

var crashFile *os.File // stays open

// endWaitingChild waits until the child is inside the plugin. CommandContext
// bounds the handshake and reaps the child even if the plugin never gets ready.
func endWaitingChild(child *exec.Cmd) ([]byte, error) {
	var diagnostic bytes.Buffer
	child.Stderr = &diagnostic
	ready, err := child.StdoutPipe()
	if err != nil {
		return nil, err
	}
	defer ready.Close()
	hold, err := child.StdinPipe()
	if err != nil {
		return nil, err
	}
	defer hold.Close()
	if err := child.Start(); err != nil {
		return nil, err
	}

	var signal [1]byte
	if _, err = io.ReadFull(ready, signal[:]); err == nil {
		if signal[0] != 'R' {
			err = fmt.Errorf("unexpected plugin readiness byte %q", signal[0])
		} else {
			err = child.Process.Signal(syscall.SIGABRT)
		}
	}
	if err != nil {
		// Let the plugin return immediately on a broken handshake.
		hold.Close()
	}
	waitErr := child.Wait()
	if err != nil {
		return diagnostic.Bytes(), err
	}
	return diagnostic.Bytes(), waitErr
}

var systemCases = []crashCase{
	{name: "another process ends Lithe while a plugin waits", function: "waits", lithe: true, report: "SIGABRT", runChild: endWaitingChild},
	// realpath makes room for paths first, where the plugin's calls have left their addresses.
	{name: "Lithe misuses a system library where a plugin ran before", function: "leaves_traces", lithe: true, after: func() {
		realpath, err := purego.Dlsym(purego.RTLD_DEFAULT, "realpath")
		if err != nil {
			panic(err)
		}
		purego.SyscallN(realpath, 8, 0)
	}},
}

func misuseSystem() {
	memset, err := purego.Dlsym(purego.RTLD_DEFAULT, "memset")
	if err != nil {
		panic(err)
	}
	purego.SyscallN(memset, 8, 1, 4096)
}
