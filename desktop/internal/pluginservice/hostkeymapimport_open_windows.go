package pluginservice

import "os"

// openKeymapImportFile opens a regular source file relative to rootHandle,
// relying on os.Root to reject reparse points and parent escapes.
func openKeymapImportFile(rootHandle *os.Root, rel string) (*os.File, error) {
	return rootHandle.OpenFile(rel, os.O_RDONLY, 0)
}
