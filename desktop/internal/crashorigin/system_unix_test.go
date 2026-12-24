//go:build darwin || linux

package crashorigin

import (
	"os"
	"os/exec"
	"runtime/debug"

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

var systemCases = []crashCase{
	{name: "another process ends Lithe while a plugin waits", function: "waits", lithe: true, report: "SIGABRT", before: func() {
		if err := exec.Command("/bin/sh", "-c", "sleep 0.2; kill -ABRT $PPID").Start(); err != nil {
			panic(err)
		}
	}},
}

func misuseSystem() {
	memset, err := purego.Dlsym(purego.RTLD_DEFAULT, "memset")
	if err != nil {
		panic(err)
	}
	purego.SyscallN(memset, 8, 1, 4096)
}
