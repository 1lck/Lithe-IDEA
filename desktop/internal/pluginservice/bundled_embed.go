//go:build lithe_bundled_plugins

package pluginservice

import (
	"embed"
	"io/fs"
)

// The archives are part of the program because an update, a drag from the macOS
// disk image and the Linux install script each replace the program alone: files
// beside it would be left behind. An archive whose pin did not change is the same
// bytes in the next release, so a delta update does not carry it again.
//
//go:embed bundled
var distributionFiles embed.FS

func init() {
	files, err := fs.Sub(distributionFiles, "bundled")
	if err != nil {
		panic(err)
	}
	index, err := fs.ReadFile(files, "index.json")
	if err != nil {
		panic(err)
	}
	packagedDistribution, err = readDistribution(index, files)
	if err != nil {
		panic(err) // The index is compiled into the executable by bundle-plugins.
	}
}
