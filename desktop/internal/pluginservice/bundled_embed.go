//go:build lithe_bundled_plugins

package pluginservice

import (
	_ "embed"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
)

// Only the build-time identity and digest pins belong in the executable.
//
//go:embed bundled/index.json
var distributionIndex []byte

func init() {
	var err error
	packagedDistribution, err = readDistribution(distributionIndex, installedpackage.PluginSidecars)
	if err != nil {
		panic(err) // The index is compiled into the executable by bundle-plugins.
	}
}
