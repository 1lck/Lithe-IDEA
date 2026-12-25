package crashorigin

import (
	"os"
	"runtime/debug"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

func openLibrary(path string) (uintptr, error) {
	handle, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	return uintptr(handle), err
}

func librarySymbol(handle uintptr, name string) (uintptr, error) {
	return windows.GetProcAddress(windows.Handle(handle), name)
}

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

var systemCases = []crashCase{{name: "calls that cannot be followed", function: "crashes_without_stack", lithe: true}}

func misuseSystem() {
	memset := windows.NewLazySystemDLL("ntdll.dll").NewProc("memset")
	purego.SyscallN(memset.Addr(), 8, 1, 4096)
}
