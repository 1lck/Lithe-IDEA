package pluginservice

import "os"

func openKeymapImportFile(path string) (*os.File, error) {
	return os.Open(path)
}
