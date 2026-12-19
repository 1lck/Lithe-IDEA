// Package installedpackage is the only place the client locates its own installed package: the
// macOS app bundle or the Windows installation folder.
//
// That package is part of the release baseline. Its exact bytes carry the code signature, and
// each release builds its update patch against them, so a file written, created, moved or
// removed there at run time breaks the signature and turns the next update into a full download.
// Everything here is therefore read-only. Executable returns the running executable so another
// client can be started from it; it is never a place to write. Caches, indexes, logs, downloads
// and other state belong to the platform's data and cache directories. Optional
// distribution sidecars are read-only and pinned by the client.
// scripts/desktop/verify/verify-runtime-bundle-immutability.sh allows package lookups only in this
// package and fails if it ever writes to the file system; installedpackagetest runs the workflows
// that write local files from a copy of the client in an installed package and compares the package
// before and after.
package installedpackage

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Executable returns the path of the running client executable. Its only use is starting another
// client of the same build or protecting its installation; nothing is written beside it.
func Executable() (string, error) {
	return os.Executable()
}

// Root returns the read-only installation boundary, including all macOS bundle
// resources or the Windows executable's installation directory. Mutable state
// never derives a destination from it.
func Root() (string, error) {
	executable, err := Executable()
	if err != nil {
		return "", err
	}
	return rootForExecutable(executable), nil
}

// PluginSidecars locates the read-only directory delivered alongside the app
// (not inside the signed macOS bundle), or beside the executable on other OSes.
func PluginSidecars() (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" && strings.EqualFold(filepath.Ext(root), ".app") {
		root = filepath.Dir(root)
	}
	return filepath.Join(root, "lithe-plugins"), nil
}

func rootForExecutable(executable string) string {
	directory := filepath.Dir(executable)
	if runtime.GOOS == "darwin" {
		for parent := directory; filepath.Dir(parent) != parent; parent = filepath.Dir(parent) {
			if strings.EqualFold(filepath.Ext(parent), ".app") {
				return parent
			}
		}
	}
	return directory
}
