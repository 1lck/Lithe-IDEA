package pluginservice

import (
	"os"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeroot"
)

// openKeymapImportFile opens a regular source file relative to rootHandle,
// relying on nativeroot to reject reparse points and parent escapes.
func openKeymapImportFile(rootHandle *nativeroot.Root, rel string) (*os.File, error) {
	return rootHandle.OpenFile(rel, os.O_RDONLY, 0)
}
